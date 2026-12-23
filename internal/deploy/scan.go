package deploy

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/fence"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/imagescan"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// maxAcceptReason bounds why a finding was accepted.
const maxAcceptReason = 500

// Finding is a known vulnerability in one of a stack's images (ADR 0545). Its texts can come from an image a stranger made.
type Finding struct {
	RowID string `json:"finding_id"`
	imagescan.Finding
	FirstSeenAt time.Time `json:"first_seen_at"`
	// Accepted is set once someone said the stack can live with it.
	Accepted *Acceptance `json:"accepted,omitempty"`

	LastSeenAt time.Time `json:"-"`
	// Gone is one the last scan no longer found, and ToldAt when the stack's people were told of it.
	Gone   bool       `json:"-"`
	ToldAt *time.Time `json:"-"`
}

// Acceptance is who accepted a finding, when and why.
type Acceptance struct {
	Reason string    `json:"reason"`
	UserID string    `json:"user_id"`
	Login  string    `json:"login,omitempty"`
	At     time.Time `json:"at"`
}

// ScanRecord is how a stack's last scan went and when the next one is due.
type ScanRecord struct {
	DueAt time.Time
	// ScannedAt is the last scan that read an image, whose findings are kept; EndedAt the last one however it ended.
	ScannedAt   *time.Time
	EndedAt     *time.Time
	Error       string
	ListBuiltAt *time.Time
	ListNote    string
	Images      []imagescan.Image
	LeftOut     int
}

// FindingCount is how many of a stack's findings share these three.
type FindingCount struct {
	Severity imagescan.Severity
	Accepted bool
	Fixable  bool
	N        int
}

// DueScan is a stack whose scan is due and the machine it runs on.
type DueScan struct{ StackID, Machine string }

// ScanRepo is the persistence contract for scans; each write carries its events in the same transaction.
type ScanRepo interface {
	ScansEnabled(ctx context.Context) (bool, error)
	SetScansEnabled(ctx context.Context, on bool, by string, at time.Time, evt eventbus.OutboxEvent) error
	// DueScans are the stacks due by now, the longest due first: one never scanned is, once it has a container. A branch copy
	// and a stack of an archived workspace never are. NextScanDue is when the soonest after now is, ok false with none.
	DueScans(ctx context.Context, now time.Time) ([]DueScan, error)
	NextScanDue(ctx context.Context, now time.Time) (time.Time, bool, error)
	SetScanDue(ctx context.Context, stackID string, at time.Time, evts ...eventbus.OutboxEvent) error
	// Scan is ErrNotFound for a stack that was never scanned or asked for.
	Scan(ctx context.Context, stackID string) (ScanRecord, error)
	// SaveScan reads every finding kept for the stack inside one write transaction, and stores the scan with the findings and
	// events change answers; findings gone since before are dropped.
	SaveScan(ctx context.Context, stackID string, rec ScanRecord, dropBefore time.Time, change func(kept []*Finding) ([]*Finding, []eventbus.OutboxEvent)) error
	// Findings pages the ones the last scan found, accepted or not, in imagescan.Sort's order.
	Findings(ctx context.Context, stackID string, accepted bool, w paging.Window) ([]*Finding, error)
	CountFindings(ctx context.Context, stackID string) ([]FindingCount, error)
	// StacksWith is which of stackIDs have the vulnerability now, accepted or not; its id is read without case.
	StacksWith(ctx context.Context, stackIDs []string, vulnerability string) ([]string, error)
	// AcceptFinding stores a, or takes an acceptance back when a is nil; ErrNotFound for a finding that is not the stack's.
	AcceptFinding(ctx context.Context, stackID, findingID string, a *Acceptance, evts ...eventbus.OutboxEvent) error
}

// ImageScanner is the runner seam that scans images on their machine.
type ImageScanner interface {
	Online(machine string) bool
	// CanScanOn reports whether a runner new enough to scan is connected on machine.
	CanScanOn(machine string) bool
	// ScanImages scans what the containers run. interrupted is a scan that gave way to a deploy or lost its runner.
	ScanImages(ctx context.Context, machine string, containers []string) (r imagescan.Report, interrupted bool, err error)
	// ClearScanners removes the scanner and its list from every connected machine.
	ClearScanners(ctx context.Context)
}

// scanWiring is what scanning needs, and which stack is being scanned on which machine right now: a restart ends a scan, so
// nothing of that is stored.
type scanWiring struct {
	repo   ScanRepo
	runner ImageScanner
	wake   chan struct{}

	mu      sync.Mutex
	running map[string]string
}

// SetScans wires scan storage and the runner that scans; unset, nothing is scanned.
func (s *Service) SetScans(repo ScanRepo, runner ImageScanner) {
	s.scans = &scanWiring{repo: repo, runner: runner, wake: make(chan struct{}, 1), running: map[string]string{}}
}

func (s *Service) requireScans() error {
	if s.scans == nil {
		return fmt.Errorf("%w: image scans are not available on this server", apperrs.ErrInvalid)
	}
	return nil
}

// ScanSwitch is whether the instance scans its stacks' images.
type ScanSwitch struct {
	Enabled bool `json:"enabled"`
}

// ScanSwitch reads the switch; instance:read may.
func (s *Service) ScanSwitch(ctx context.Context) (ScanSwitch, error) {
	if err := s.requireScans(); err != nil {
		return ScanSwitch{}, err
	}
	if err := s.requireInstance(ctx, permissions.InstanceRead); err != nil {
		return ScanSwitch{}, err
	}
	on, err := s.scans.repo.ScansEnabled(ctx)
	return ScanSwitch{Enabled: on}, err
}

// SetScanSwitch turns scanning on or off for the instance; instance:write may, since it downloads to every machine. Off, the
// machines drop the scanner and its list, and what was found stays stored but is not shown.
func (s *Service) SetScanSwitch(ctx context.Context, on bool) (ScanSwitch, error) {
	if err := s.requireScans(); err != nil {
		return ScanSwitch{}, err
	}
	if err := s.requireInstance(ctx, permissions.InstanceWrite); err != nil {
		return ScanSwitch{}, err
	}
	actor, _ := identity.ActorFromCtx(ctx)
	evt := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicScansSwitched, Payload: ScansSwitchedEvent{Enabled: on, ChangedBy: actor.ID}}
	if err := s.scans.repo.SetScansEnabled(ctx, on, actor.ID, s.now().UTC(), evt); err != nil {
		return ScanSwitch{}, err
	}
	if !on {
		s.scans.runner.ClearScanners(ctx)
	}
	s.WakeScans()
	return ScanSwitch{Enabled: on}, nil
}

func (s *Service) requireInstance(ctx context.Context, action permissions.Action) error {
	if s.gate == nil {
		return permissions.Ungated(ctx)
	}
	return s.gate.RequireAnywhere(ctx, action)
}

// ScanView is a stack's findings as a page shows them, with what the last scan says about itself.
type ScanView struct {
	Enabled bool `json:"enabled"`
	// Running is a scan going on now, and Blocked why none can.
	Running bool `json:"running"`
	// Waiting is a scan that is due and starts once the one of another stack on the machine has ended.
	Waiting     bool              `json:"waiting,omitempty"`
	Blocked     string            `json:"blocked,omitempty"`
	ScannedAt   *time.Time        `json:"scanned_at,omitempty"`
	EndedAt     *time.Time        `json:"ended_at,omitempty"`
	Error       string            `json:"error,omitempty"`
	ListBuiltAt *time.Time        `json:"list_built_at,omitempty"`
	ListNote    string            `json:"list_note,omitempty"`
	Images      []imagescan.Image `json:"images"`
	// Open and Fixable count the findings nobody accepted by severity, Accepted the accepted ones, and LeftOut the ones past
	// what a scan keeps.
	Open     map[imagescan.Severity]int `json:"open"`
	Fixable  map[imagescan.Severity]int `json:"fixable"`
	Accepted int                        `json:"accepted"`
	LeftOut  int                        `json:"left_out,omitempty"`
	Findings mcptool.Page[*Finding]     `json:"findings"`
}

// Scan is a stack's findings, a page of the accepted or of the other ones; whoever may read the stack reads them.
func (s *Service) Scan(ctx context.Context, stackID string, accepted bool, w paging.Window) (*ScanView, error) {
	if err := s.requireScans(); err != nil {
		return nil, err
	}
	stack, err := s.loadStack(ctx, stackID, permissions.StacksRead)
	if err != nil {
		return nil, fmt.Errorf("get stack %s: %w", stackID, err)
	}
	return s.scanView(ctx, stack, accepted, w.Clamped())
}

func (s *Service) scanView(ctx context.Context, stack *Stack, accepted bool, w paging.Window) (*ScanView, error) {
	v := &ScanView{Images: []imagescan.Image{}, Open: map[imagescan.Severity]int{}, Fixable: map[imagescan.Severity]int{}}
	on, err := s.scans.repo.ScansEnabled(ctx)
	if err != nil {
		return nil, err
	}
	if !on {
		return v, nil
	}
	v.Enabled, v.Running, v.Blocked = true, s.scans.scanning(stack.ID), s.scanBlocked(stack)
	behind := v.Blocked == "" && s.scans.busyWithAnother(stack)
	rec, err := s.scans.repo.Scan(ctx, stack.ID)
	if errors.Is(err, apperrs.ErrNotFound) {
		v.Waiting = behind
		return v, nil
	}
	if err != nil {
		return nil, err
	}
	v.Waiting = behind && !rec.DueAt.After(s.now())
	v.ScannedAt, v.EndedAt, v.Error, v.ListBuiltAt, v.ListNote, v.LeftOut = rec.ScannedAt, rec.EndedAt, rec.Error, rec.ListBuiltAt, rec.ListNote, rec.LeftOut
	v.Images = rec.Images
	counts, err := s.scans.repo.CountFindings(ctx, stack.ID)
	if err != nil {
		return nil, err
	}
	total := 0
	for _, c := range counts {
		if c.Accepted == accepted {
			total += c.N
		}
		if c.Accepted {
			v.Accepted += c.N
			continue
		}
		v.Open[c.Severity] += c.N
		if c.Fixable {
			v.Fixable[c.Severity] += c.N
		}
	}
	found, err := s.scans.repo.Findings(ctx, stack.ID, accepted, w)
	if err != nil {
		return nil, err
	}
	if err := s.nameAccepters(ctx, found); err != nil {
		return nil, err
	}
	v.Findings = mcptool.PageOf(found, total, w)
	return v, nil
}

// scanBlocked is why a stack's scan can't start now, "" when it can.
func (s *Service) scanBlocked(stack *Stack) string {
	if stack.DerivedFrom != "" {
		return "A branch copy is not scanned; its stack is."
	}
	if !s.scans.runner.Online(stack.Machine) {
		return fmt.Sprintf("No runner on %s is connected.", stack.Machine)
	}
	if !s.scans.runner.CanScanOn(stack.Machine) {
		return fmt.Sprintf("The runner on %s is too old to scan; it updates itself, then the scan goes through.", stack.Machine)
	}
	return ""
}

func (s *Service) nameAccepters(ctx context.Context, found []*Finding) error {
	var userIDs []string
	for _, f := range found {
		if f.Accepted != nil {
			userIDs = append(userIDs, f.Accepted.UserID)
		}
	}
	if len(userIDs) == 0 || s.people == nil {
		return nil
	}
	logins, err := s.people.Logins(ctx, slices.Compact(slices.Sorted(slices.Values(userIDs))))
	if err != nil {
		return fmt.Errorf("name who accepted findings: %w", err)
	}
	for _, f := range found {
		if f.Accepted != nil {
			f.Accepted.Login = logins[f.Accepted.UserID]
		}
	}
	return nil
}

// StacksWith is which of stacks, all of them read by the caller already, run something with the vulnerability called id. None
// while scanning is off, as their pages then show none either.
func (s *Service) StacksWith(ctx context.Context, stacks []*Stack, id string) ([]string, error) {
	if s.scans == nil || len(stacks) == 0 {
		return nil, nil
	}
	on, err := s.scans.repo.ScansEnabled(ctx)
	if err != nil || !on {
		return nil, err
	}
	stackIDs := make([]string, 0, len(stacks))
	for _, st := range stacks {
		stackIDs = append(stackIDs, st.ID)
	}
	return s.scans.repo.StacksWith(ctx, stackIDs, id)
}

// ScanNow makes a stack's scan due at once; whoever may change the stack may ask.
func (s *Service) ScanNow(ctx context.Context, stackID string) (*ScanView, error) {
	if err := s.requireScans(); err != nil {
		return nil, err
	}
	stack, err := s.loadStack(ctx, stackID, permissions.StacksWrite)
	if err != nil {
		return nil, fmt.Errorf("get stack %s: %w", stackID, err)
	}
	on, err := s.scans.repo.ScansEnabled(ctx)
	if err != nil {
		return nil, err
	}
	if !on {
		return nil, fmt.Errorf("%w: image scans are off for this instance; its settings turn them on", apperrs.ErrConflict)
	}
	if why := s.scanBlocked(stack); why != "" {
		return nil, fmt.Errorf("%w: %s", apperrs.ErrConflict, why)
	}
	evt, err := s.findingsChanged(ctx, stack)
	if err != nil {
		return nil, err
	}
	if err := s.scans.repo.SetScanDue(ctx, stack.ID, s.now().UTC(), evt); err != nil {
		return nil, err
	}
	s.WakeScans()
	return s.scanView(ctx, stack, false, paging.Window{}.Clamped())
}

// AcceptFinding says the stack can live with a finding, and why. It is a person's word, given on their own device: an agent
// that read the finding read text from an image a stranger may have made.
func (s *Service) AcceptFinding(own identity.OwnDevice, stackID, findingID, reason string) error {
	reason = strings.TrimSpace(fence.Plain(reason, maxAcceptReason+1))
	if reason == "" || len([]rune(reason)) > maxAcceptReason {
		return fmt.Errorf("%w: say why in 1 to %d characters", apperrs.ErrInvalid, maxAcceptReason)
	}
	ctx := own.Context()
	actor, _ := identity.ActorFromCtx(ctx)
	return s.setAccepted(ctx, stackID, findingID, &Acceptance{Reason: reason, UserID: actor.ID, At: s.now().UTC()})
}

// ReopenFinding takes an acceptance back, whoever gave it.
func (s *Service) ReopenFinding(own identity.OwnDevice, stackID, findingID string) error {
	return s.setAccepted(own.Context(), stackID, findingID, nil)
}

func (s *Service) setAccepted(ctx context.Context, stackID, findingID string, a *Acceptance) error {
	if err := s.requireScans(); err != nil {
		return err
	}
	stack, err := s.loadStack(ctx, stackID, permissions.StacksWrite)
	if err != nil {
		return fmt.Errorf("get stack %s: %w", stackID, err)
	}
	evt, err := s.findingsChanged(ctx, stack)
	if err != nil {
		return err
	}
	return s.scans.repo.AcceptFinding(ctx, stack.ID, findingID, a, evt)
}

func (s *Service) findingsChanged(ctx context.Context, stack *Stack) (eventbus.OutboxEvent, error) {
	place, err := s.checkPlace(ctx, stack)
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicFindingsChanged, Payload: FindingsChangedEvent(place)}, err
}
