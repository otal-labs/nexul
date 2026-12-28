package tickets

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// Merge states: a proposal waits for a person to confirm it; a merge has folded the ticket into its survivor (ADR 0265).
const (
	MergeProposed = "proposed"
	MergeMerged   = "merged"
)

// Link kinds a LinkEnd carries for a merge record; they are never stored as ticket links.
const (
	LinkMergedInto    LinkKind = "merged_into"
	LinkMergeProposed LinkKind = "merge_proposed"
)

// History fields a merge writes; From and To are ticket ids.
const (
	FieldMergedInto    = "merged_into"
	FieldMergedFrom    = "merged_from"
	FieldMergeProposed = "merge_proposed"
)

// Merge is a ticket's merge record: folded into IntoID, or proposed to be.
type Merge struct {
	TicketID   string
	IntoID     string
	State      string
	ProposedBy string
}

// LinkMove re-points one link row from the folded ticket to the survivor.
type LinkMove struct{ From, To TicketLink }

// MergePlan is one fold as the use-case decided it; the repo moves the rest of what hangs off the ticket.
type MergePlan struct {
	TicketID, IntoID, ActorID string
	At                        time.Time
	// Changes are the history rows each ticket gets, by ticket id.
	Changes map[string][]Change
}

// MergeRepo keeps merge records and makes each merge and un-merge one transaction with its events.
type MergeRepo interface {
	// GetMerge is the ticket's merge record, ErrNotFound when it has none.
	GetMerge(ctx context.Context, ticketID string) (*Merge, error)
	// ProposeMerge records or replaces a proposal; false when the ticket is already merged.
	ProposeMerge(ctx context.Context, m Merge, at time.Time, changes []Change, evts ...eventbus.OutboxEvent) (bool, error)
	// DismissMerge drops a proposal; false when there was none.
	DismissMerge(ctx context.Context, ticketID string, evts ...eventbus.OutboxEvent) (bool, error)
	// Merge folds the ticket into the survivor and records what it moved; ErrConflict when either side is merged by then.
	Merge(ctx context.Context, plan MergePlan, evts ...eventbus.OutboxEvent) error
	// Unmerge puts back what the merge recorded as moved and drops the record.
	Unmerge(ctx context.Context, ticketID string, at time.Time, changes map[string][]Change, evts ...eventbus.OutboxEvent) error
	// RefsOf names tickets by key and title.
	RefsOf(ctx context.Context, ids []string) (map[string]Ref, error)
}

// SetMerges wires the merge records; unset, merging is refused.
func (s *Service) SetMerges(m MergeRepo) { s.merges = m }

// maxSimilarText is how much of a similar_to text is searched: a title's worth, so a pasted page costs what a title does.
const maxSimilarText = 200

// similarText is the part of a similar_to text that is searched, trimmed and cut at maxSimilarText characters.
func similarText(text string) string {
	text = strings.TrimSpace(text)
	if r := []rune(text); len(r) > maxSimilarText {
		return string(r[:maxSimilarText])
	}
	return text
}

// MergeResult says whether the call merged or left a proposal for a person to confirm.
type MergeResult struct {
	TicketID string `json:"ticket_id"`
	IntoID   string `json:"into_id"`
	State    string `json:"state" enum:"merged,proposed"`
}

// personDecides holds for a person on their own signed-in device: never a token, an agent's sign-in, MCP or viewing as someone.
func personDecides(ctx context.Context) bool {
	a, _ := identity.ActorFromCtx(ctx)
	return ctx.Value(viaMCPKey{}) == nil && a.OnOwnDevice()
}

// Merge folds id into intoID when a person asks from their own session; any other caller, an agent included, leaves a
// proposal that a person confirms on the ticket (ADR 0265). Both tickets need tickets:write and share a project.
func (s *Service) Merge(ctx context.Context, id, intoID string) (*MergeResult, error) {
	src, into, err := s.mergePair(ctx, id, intoID)
	if err != nil {
		return nil, fmt.Errorf("merge ticket %s: %w", id, err)
	}
	if !personDecides(ctx) {
		return s.proposeMerge(ctx, src, into)
	}
	if err := s.fold(ctx, src, into); err != nil {
		return nil, fmt.Errorf("merge ticket %s: %w", id, err)
	}
	// The duplicate brought its pull requests, and a merged one with none open finishes the ticket (ADR 0021).
	if err := s.settleFinished(ctx, into.ID); err != nil {
		return nil, fmt.Errorf("ticket %s was merged, but whether that finished %s could not be told: %w", id, into.ID, err)
	}
	return &MergeResult{TicketID: src.ID, IntoID: into.ID, State: MergeMerged}, nil
}

func (s *Service) mergePair(ctx context.Context, id, intoID string) (*Ticket, *Ticket, error) {
	if s.merges == nil {
		return nil, nil, fmt.Errorf("%w: merging is not available", apperrs.ErrInvalid)
	}
	id, intoID = strings.TrimSpace(id), strings.TrimSpace(intoID)
	if id == "" || intoID == "" {
		return nil, nil, fmt.Errorf("%w: the ticket and the ticket to merge it into are required", apperrs.ErrInvalid)
	}
	if id == intoID {
		return nil, nil, fmt.Errorf("%w: a ticket cannot be merged into itself", apperrs.ErrInvalid)
	}
	src, err := s.load(ctx, id, permissions.TicketsWrite)
	if err != nil {
		return nil, nil, err
	}
	into, err := s.load(ctx, intoID, permissions.TicketsWrite)
	if err != nil {
		return nil, nil, err
	}
	if src.ProjectID != into.ProjectID {
		return nil, nil, fmt.Errorf("%w: %q is in another project; move one ticket to the other's project first", apperrs.ErrInvalid, into.Title)
	}
	for _, side := range []struct {
		ticket *Ticket
		hint   string
	}{{src, ""}, {into, "merge into the ticket it was merged into"}} {
		merged, err := mergedInto(ctx, s.merges, side.ticket.ID)
		if err != nil {
			return nil, nil, err
		}
		if merged != "" {
			return nil, nil, s.mergedErr(ctx, side.ticket, side.hint)
		}
	}
	return src, into, nil
}

// MergeReader reads a ticket's merge record, ErrNotFound for one never merged.
type MergeReader interface {
	GetMerge(ctx context.Context, ticketID string) (*Merge, error)
}

// Survivor is the ticket id was merged into, through every later merge, since a merge moved its thread and links there and one
// left on the duplicate would sit where nobody looks; id itself when it is not merged.
func Survivor(ctx context.Context, merges MergeReader, id string) (string, error) {
	for range maxMergeHops {
		into, err := mergedInto(ctx, merges, id)
		if err != nil || into == "" {
			return id, err
		}
		id = into
	}
	return id, nil
}

// mergedInto is the survivor a ticket was merged into, "" when it is not merged.
func mergedInto(ctx context.Context, merges MergeReader, id string) (string, error) {
	m, err := merges.GetMerge(ctx, id)
	if errors.Is(err, apperrs.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if m.State != MergeMerged {
		return "", nil
	}
	return m.IntoID, nil
}

// maxMergeHops bounds following merges; a merge refuses a merged ticket on either side, so a chain grows only by its survivor
// being merged in turn.
const maxMergeHops = 16

// loadKept is load for what belongs to the ticket kept once id was merged into it, through every later merge (ADR 0265).
func (s *Service) loadKept(ctx context.Context, id string, action permissions.Action) (*Ticket, error) {
	t, err := s.load(ctx, id, action)
	if err != nil || s.merges == nil {
		return t, err
	}
	kept, err := Survivor(ctx, s.merges, t.ID)
	if err != nil || kept == t.ID {
		return t, err
	}
	return s.load(ctx, kept, action)
}

// refuseMerged keeps a merged duplicate closed: a move, a test result or a claim on it would read as open work while its
// thread and links sit on the survivor (ADR 0265). Its links and project are refused inside their own writes.
func (s *Service) refuseMerged(ctx context.Context, t *Ticket) error {
	if s.merges == nil {
		return nil
	}
	into, err := mergedInto(ctx, s.merges, t.ID)
	if err != nil || into == "" {
		return err
	}
	return s.mergedErr(ctx, t, "")
}

// mergedErr names the ticket as people see it; hint is what to do instead, "" for un-merging it.
func (s *Service) mergedErr(ctx context.Context, t *Ticket, hint string) error {
	refs, err := s.merges.RefsOf(ctx, []string{t.ID})
	return errors.Join(MergedAwayErr(refs[t.ID], hint), err)
}

// MergedAwayErr refuses a change to a ticket merged into another. Un-merging takes a person at their own device
// (ADR 0265), so the refusal tells an agent whom to ask.
func MergedAwayErr(t Ref, hint string) error {
	if hint == "" {
		hint = "a person must un-merge it first, which an agent can't do"
	}
	return fmt.Errorf("%w: %s is already merged into another ticket; %s", apperrs.ErrConflict, strings.TrimSpace(fmt.Sprintf("%s %q", t.Key, t.Title)), hint)
}

func (s *Service) proposeMerge(ctx context.Context, src, into *Ticket) (*MergeResult, error) {
	actor := ActorOf(ctx)
	at := s.now().UTC()
	changes := s.changed(actor, FieldMergeProposed, "", into.ID)
	ok, err := s.merges.ProposeMerge(ctx, Merge{TicketID: src.ID, IntoID: into.ID, State: MergeProposed, ProposedBy: actor.UserID}, at, changes,
		mergeEvent(TopicMergeProposed, src, into.ID, actor))
	if err != nil {
		return nil, fmt.Errorf("propose merging ticket %s: %w", src.ID, err)
	}
	if !ok {
		return nil, s.mergedErr(ctx, src, "")
	}
	return &MergeResult{TicketID: src.ID, IntoID: into.ID, State: MergeProposed}, nil
}

// fold merges src into into; the write reads what hangs off src itself, so a link added meanwhile moves too.
func (s *Service) fold(ctx context.Context, src, into *Ticket) error {
	actor := ActorOf(ctx)
	plan := MergePlan{TicketID: src.ID, IntoID: into.ID, ActorID: actor.UserID, At: s.now().UTC(), Changes: map[string][]Change{
		src.ID:  s.changed(actor, FieldMergedInto, "", into.ID),
		into.ID: s.changed(actor, FieldMergedFrom, "", src.ID),
	}}
	return s.merges.Merge(ctx, plan, mergeEvent(TopicMerged, src, into.ID, actor))
}

// noneMergedInto refuses to delete a ticket duplicates were merged into: their threads, files and links would go with
// it, and nothing would be left to un-merge (ADR 0265). It names those the caller may read and counts the rest, which
// stayed in a project the kept ticket has left.
func (s *Service) noneMergedInto(ctx context.Context, t *Ticket) error {
	_, to, err := s.repo.ListLinkEnds(ctx, t.ID)
	if err != nil {
		return err
	}
	merged := slices.DeleteFunc(to, func(e LinkEnd) bool { return e.Kind != LinkMergedInto || e.Ticket == nil })
	if len(merged) == 0 {
		return nil
	}
	total := len(merged)
	readable, err := s.readableEnds(ctx, merged)
	if err != nil {
		return err
	}
	var named []string
	for _, e := range readable {
		named = append(named, strings.TrimSpace(fmt.Sprintf("%s %q", linkedKey(*e.Ticket), e.Ticket.Title)))
	}
	switch hidden := total - len(readable); hidden {
	case 0:
	case 1:
		named = append(named, "a ticket you can't open")
	default:
		named = append(named, fmt.Sprintf("%d tickets you can't open", hidden))
	}
	return fmt.Errorf("%w: %s %s merged into %q, and deleting it would delete what was merged in; un-merge first",
		apperrs.ErrConflict, strings.Join(named, ", "), wereOrWas(total), t.Title)
}

func linkedKey(l LinkedTicket) string {
	if l.Prefix == "" {
		return ""
	}
	return fmt.Sprintf("%s-%d", l.Prefix, l.Number)
}

func wereOrWas(n int) string {
	if n == 1 {
		return "was"
	}
	return "were"
}

var errUnmergeOnOwnDevice = fmt.Errorf("%w: un-merge from the ticket in the web or phone app, signed in as yourself; a token, an agent's sign-in or viewing as someone can't", apperrs.ErrForbidden)

// Unmerge puts back what merging id moved, as ADR 0265 lists, and reopens it in the column it left. Like merging, it
// takes a person's own session; the survivor must not itself be merged since.
func (s *Service) Unmerge(own identity.OwnDevice, id string) error {
	ctx := own.Context()
	if s.merges == nil {
		return fmt.Errorf("%w: merging is not available", apperrs.ErrInvalid)
	}
	src, err := s.load(ctx, id, permissions.TicketsWrite)
	if err != nil {
		return fmt.Errorf("un-merge ticket %s: %w", id, err)
	}
	intoID, err := mergedInto(ctx, s.merges, src.ID)
	if err != nil {
		return fmt.Errorf("un-merge ticket %s: %w", id, err)
	}
	if intoID == "" {
		return fmt.Errorf("%w: %q is not merged into another ticket", apperrs.ErrInvalid, src.Title)
	}
	into, err := s.load(ctx, intoID, permissions.TicketsWrite)
	if err != nil {
		return fmt.Errorf("un-merge ticket %s: %w", id, err)
	}
	next, err := mergedInto(ctx, s.merges, into.ID)
	if err != nil {
		return fmt.Errorf("un-merge ticket %s: %w", id, err)
	}
	if next != "" {
		return fmt.Errorf("%w: %q was merged into another ticket since; un-merge it first", apperrs.ErrConflict, into.Title)
	}
	actor := ActorOf(ctx)
	changes := map[string][]Change{
		src.ID:  s.changed(actor, FieldMergedInto, into.ID, ""),
		into.ID: s.changed(actor, FieldMergedFrom, src.ID, ""),
	}
	if err := s.merges.Unmerge(ctx, src.ID, s.now().UTC(), changes, mergeEvent(TopicUnmerged, src, into.ID, actor)); err != nil {
		return fmt.Errorf("un-merge ticket %s: %w", id, err)
	}
	// The duplicate took its pull requests with it, which may have been the survivor's last open one or its only merged one.
	return errors.Join(s.settleFinished(ctx, src.ID), s.settleFinished(ctx, into.ID))
}

// DismissMerge drops a proposed merge without merging; it takes tickets:write on the ticket.
func (s *Service) DismissMerge(ctx context.Context, id string) error {
	if s.merges == nil {
		return fmt.Errorf("%w: merging is not available", apperrs.ErrInvalid)
	}
	src, err := s.load(ctx, id, permissions.TicketsWrite)
	if err != nil {
		return fmt.Errorf("dismiss merge of ticket %s: %w", id, err)
	}
	m, err := s.merges.GetMerge(ctx, src.ID)
	if errors.Is(err, apperrs.ErrNotFound) || (err == nil && m.State != MergeProposed) {
		return fmt.Errorf("%w: %q has no proposed merge", apperrs.ErrNotFound, src.Title)
	}
	if err != nil {
		return fmt.Errorf("dismiss merge of ticket %s: %w", id, err)
	}
	if _, err := s.merges.DismissMerge(ctx, src.ID, mergeEvent(TopicMergeDismissed, src, m.IntoID, ActorOf(ctx))); err != nil {
		return fmt.Errorf("dismiss merge of ticket %s: %w", id, err)
	}
	return nil
}

func mergeEvent(topic string, src *Ticket, intoID string, actor Actor) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: topic, Payload: MergeEvent{TicketID: src.ID, IntoID: intoID, ProjectID: src.ProjectID, Actor: actor}}
}
