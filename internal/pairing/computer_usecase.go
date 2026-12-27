package pairing

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/platform/auditnote"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/jsonx"
	"github.com/otal-labs/nexul/internal/platform/logging"
)

// Runners is the runner domain as pairing reaches it: a computer's personal runner (ADR 0146). Pairing never writes a
// runner, and the runner domain never writes a computer.
type Runners interface {
	// EnrollComputer mints the one-time code that enrolls userID's personal runner for computerID.
	EnrollComputer(ctx context.Context, userID, computerID string) (Enrollment, error)
	// ComputerRunner returns the runner that reaches computerID, or ErrNotFound while none is enrolled.
	ComputerRunner(ctx context.Context, computerID string) (ComputerRunner, error)
	// PairingToken asks computerID's connected runner for a one-time T3 Code pairing token minted on the computer.
	PairingToken(ctx context.Context, computerID string) (string, error)
	// RetireComputerRunner revokes the runner that reaches computerID, which then uninstalls itself, and voids any
	// unused code for it; a computer with no runner has nothing to retire.
	RetireComputerRunner(ctx context.Context, computerID string) error
}

const (
	// repairWindow is how close to its end a computer's session is replaced through its runner.
	repairWindow = 7 * 24 * time.Hour
	// pairTimeout bounds one pairing through a runner: the token's mint on the computer, then its exchange.
	pairTimeout = time.Minute
	diskGranule = 1 << 30
	// snapshotTimeout bounds reading a computer's providers and projects from its T3 Code for its facts.
	snapshotTimeout = 30 * time.Second
)

// Enrollment is the signed token carrying a personal runner's one-time code, and the command that installs it.
type Enrollment struct {
	Token     string          `json:"token"`
	ExpiresAt time.Time       `json:"expires_at"`
	Commands  InstallCommands `json:"commands"`
	// StepsURL is the install written out for an agent on the computer, behind the same one-time token.
	StepsURL string `json:"steps_url,omitempty"`
	// AgentPrompt is the sentence a person pastes to an agent on the computer to have it follow StepsURL.
	AgentPrompt string `json:"agent_prompt,omitempty"`
}

// InstallCommands are the installer one-liners per shell.
type InstallCommands struct {
	Unix    string `json:"unix"`
	Windows string `json:"windows"`
	// Foreground is the unix command for a host with no systemd, such as a container.
	Foreground string `json:"foreground,omitempty"`
}

// ComputerEnrollment is a computer waiting for its runner, with the command that adds it.
type ComputerEnrollment struct {
	Computer Computer `json:"computer"`
	Enrollment
}

// ComputerRunner is the state of the personal runner that reaches a computer.
type ComputerRunner struct {
	Connected bool      `json:"connected"`
	LastSeen  time.Time `json:"last_seen"`
	// Reconnecting is a runner that dropped moments ago and is expected back; it reads as offline once the grace ends.
	Reconnecting bool `json:"reconnecting"`
}

// AddComputer makes a computer waiting for its runner and the command that installs the runner there. It takes no
// permission: anyone signed in adds their own computers, a Restricted member included. An empty name becomes the
// hostname the computer reports when its runner enrolls.
func (s *Service) AddComputer(own identity.OwnDevice, userID, name string) (*ComputerEnrollment, error) {
	ctx := own.Context()
	if strings.TrimSpace(userID) == "" {
		return nil, fmt.Errorf("%w: user is required", apperrs.ErrUnauthorized)
	}
	runners, err := s.runnerSeam()
	if err != nil {
		return nil, err
	}
	name = strings.TrimSpace(name)
	now := s.now().UTC()
	computer := Computer{ID: ids.New(), UserID: userID, Kind: harness.KindT3Code, Name: name, CreatedAt: now, UpdatedAt: now}
	computer.Unfinished = computer.IsUnfinishedSetup()
	if err := s.repo.CreateComputer(ctx, computer); err != nil {
		return nil, fmt.Errorf("save computer: %w", err)
	}
	auditnote.Computer(ctx, computer.ID, userID)
	enrollment, err := runners.EnrollComputer(ctx, userID, computer.ID)
	if err != nil {
		// A computer no code can ever reach would wait forever, so it goes with the failure.
		return nil, errors.Join(err, s.repo.DeleteComputer(ctx, userID, computer.ID))
	}
	s.notifyComputersChanged(userID)
	return &ComputerEnrollment{Computer: computer, Enrollment: withAgentPrompt(enrollment)}, nil
}

// errNotOnOwnDevice refuses minting a computer's install command to anything but its person's own device: the command
// adds a computer that agents then run on, so a token or an agent may only ask for it (ADR 0295).
var errNotOnOwnDevice = fmt.Errorf("%w: only you can add a computer, from Nexul's web or phone app signed in as yourself: open Computers and press Add a computer, "+
	"which also gives a line to paste to an agent on that computer", apperrs.ErrForbidden)

// withAgentPrompt adds the sentence that hands the install to an agent on the computer, when the runner gave its steps.
func withAgentPrompt(e Enrollment) Enrollment {
	if e.StepsURL != "" {
		e.AgentPrompt = "Add this computer to my Nexul: read " + e.StepsURL + " and follow its steps. The link works until " +
			e.ExpiresAt.UTC().Format("15:04 UTC") + ", or until the computer is added."
	}
	return e
}

// EnrollComputer mints a fresh command for one of the caller's computers that has no runner yet, for one whose
// last code expired before the install ran.
func (s *Service) EnrollComputer(own identity.OwnDevice, userID, computerID string) (*ComputerEnrollment, error) {
	ctx := own.Context()
	computer, err := s.ownComputer(ctx, userID, computerID)
	if err != nil {
		return nil, err
	}
	runners, err := s.runnerSeam()
	if err != nil {
		return nil, err
	}
	enrollment, err := runners.EnrollComputer(ctx, userID, computer.ID)
	if err != nil {
		return nil, err
	}
	if err := s.forgetRunnerSession(ctx, computer); err != nil {
		return nil, err
	}
	computer.BearerToken = ""
	return &ComputerEnrollment{Computer: *computer, Enrollment: withAgentPrompt(enrollment)}, nil
}

// forgetRunnerSession drops the session of a computer reached through a runner that is gone: its runner ended every
// Nexul session in T3 Code on the way out, so the new runner pairs it afresh. A tunnel computer keeps its session.
func (s *Service) forgetRunnerSession(ctx context.Context, c *Computer) error {
	if !c.Paired() || c.ServerURL != runnerAddress(c.ID) {
		return nil
	}
	c.BearerToken, c.TokenExpiresAt, c.UpdatedAt = "", time.Time{}, s.now().UTC()
	if err := s.repo.ForgetSession(ctx, c.UserID, c.ID, c.UpdatedAt); err != nil {
		return fmt.Errorf("forget the session of computer %s: %w", c.ID, err)
	}
	s.notifyComputersChanged(c.UserID)
	return nil
}

// RenameComputer renames one of the caller's computers.
func (s *Service) RenameComputer(ctx context.Context, userID, computerID, name string) (*Computer, error) {
	computer, err := s.ownComputer(ctx, userID, computerID)
	if err != nil {
		return nil, err
	}
	if computer.Name, err = validateName(name, computer.Name); err != nil {
		return nil, &FieldError{Field: "name", Err: err}
	}
	computer.UpdatedAt = s.now().UTC()
	if err := s.repo.RenameComputer(ctx, userID, computer.ID, computer.Name, computer.UpdatedAt); err != nil {
		return nil, fmt.Errorf("rename computer %s: %w", computer.ID, err)
	}
	s.notifyComputersChanged(userID)
	s.sharedPlacementChanged(ctx, userID, computer.ID)
	computer.BearerToken = ""
	return computer, nil
}

// maxHostname is the longest name DNS gives a host; what a machine calls itself is its own text.
const maxHostname = 253

// HandleRunnerChanged is the runner.personal_changed consumer: a computer keeps the hostname its machine gave as its
// runner enrolled, and takes it as its name while it has none; one that connects drops the
// rules of runs that ended meanwhile. Any change tells who the computer is shared with to read again.
func (s *Service) HandleRunnerChanged(ctx context.Context, ev eventbus.Event) error {
	var p struct {
		ComputerID string `json:"computer_id"`
		UserID     string `json:"user_id"`
		State      string `json:"state"`
		Hostname   string `json:"hostname"`
	}
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return apperrs.Fatal(fmt.Errorf("parse %s: %w", ev.Topic, err))
	}
	s.tellSharedWith(ctx, p.ComputerID)
	if p.State == "connected" && p.ComputerID != "" {
		// Off the bus: the computer may take its time to answer.
		ctx := context.WithoutCancel(ctx)
		logging.Go(logging.FromCtx(ctx), "drop ended runs' rules", func() { s.dropLeftRules(ctx, p.UserID, p.ComputerID) })
		logging.Go(logging.FromCtx(ctx), "drop ended runs' tokens", func() {
			// One whose app keeps no tokens has none to drop.
			if err := s.keepRunTokens(ctx, p.ComputerID, nil); err != nil && !errors.Is(err, ErrNoRuleKeeping) {
				logging.FromCtx(ctx).Info("a computer keeps ended runs' tokens until it connects again", "computer_id", p.ComputerID, "error", err)
			}
		})
		return nil
	}
	hostname := shownHostname(p.Hostname)
	if p.State != "enrolled" || hostname == "" {
		return nil
	}
	computer, err := s.ownComputer(ctx, p.UserID, p.ComputerID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := s.repo.SetEnrolledHostname(ctx, computer.UserID, computer.ID, hostname, s.now().UTC()); err != nil {
		if errors.Is(err, apperrs.ErrNotFound) {
			return nil
		}
		return fmt.Errorf("keep what enrolled computer %s: %w", computer.ID, err)
	}
	s.notifyComputersChanged(computer.UserID)
	return s.nameFromHostname(ctx, computer, hostname)
}

// shownHostname drops the characters a screen draws as nothing or out of order, so a machine can't pass for another.
func shownHostname(raw string) string {
	name := []rune(strings.TrimSpace(strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, raw)))
	return string(name[:min(len(name), maxHostname)])
}

func (s *Service) nameFromHostname(ctx context.Context, c *Computer, hostname string) error {
	hostname = strings.TrimSpace(hostname)
	if c.Name != "" || hostname == "" {
		return nil
	}
	c.Name = hostname
	c.UpdatedAt = s.now().UTC()
	err := s.repo.NameUnnamedComputer(ctx, c.UserID, c.ID, c.Name, c.UpdatedAt)
	// Its person named or removed it since it was read.
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("name computer %s: %w", c.ID, err)
	}
	s.notifyComputersChanged(c.UserID)
	return nil
}

// HandleFactsReported stores what a computer's runner reported, and pairs the computer through its runner first when its
// T3 Code answers and its session ends within repairWindow.
func (s *Service) HandleFactsReported(ctx context.Context, ev eventbus.Event) error {
	var p struct {
		ComputerID string `json:"computer_id"`
		UserID     string `json:"user_id"`
		Facts      Facts  `json:"facts"`
	}
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return apperrs.Fatal(fmt.Errorf("parse %s: %w", ev.Topic, err))
	}
	computer, err := s.ownComputer(ctx, p.UserID, p.ComputerID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	// Whole GiB only: free space moves by a few bytes between reports, and a report that changes nothing writes nothing.
	p.Facts.FreeDiskBytes -= p.Facts.FreeDiskBytes % diskGranule
	s.pairOrRetireTunnel(ctx, *computer, p.Facts)
	return s.recordFacts(ctx, p.UserID, p.ComputerID, &p.Facts)
}

// pairOrRetireTunnel pairs c through its runner when it needs a session there, or retires the tunnel of a computer that
// moved to its runner while its last removal failed.
func (s *Service) pairOrRetireTunnel(ctx context.Context, c Computer, facts Facts) {
	if facts.T3.State == t3Answering && (s.needsPairing(c) || s.lacksFolderScope(ctx, c)) {
		s.pairOnReport(ctx, c, facts.Hostname)
		return
	}
	if c.Tunnel != nil && onRunner(c) {
		s.retireTunnel(ctx, c)
	}
}

// needsPairing reports a computer with no session through its runner: never paired, still on a tunnel or an address,
// or with a session ending within repairWindow.
func (s *Service) needsPairing(c Computer) bool {
	return !c.Paired() || !onRunner(c) || !c.TokenExpiresAt.After(s.now().Add(repairWindow))
}

// lacksFolderScope is whether c's session was paired before Nexul asked for filesystem:read, so its project list keeps
// deleted folders; each session is asked once, and one a pairing through the runner made is never asked.
func (s *Service) lacksFolderScope(ctx context.Context, c Computer) bool {
	s.pairMu.Lock()
	known := s.folderScope[c.ID].Equal(c.TokenExpiresAt)
	s.pairMu.Unlock()
	if known {
		return false
	}
	session, err := s.sessionComputer(ctx, c.UserID, c.ID)
	if err != nil {
		return false
	}
	client, err := s.client(session.Kind)
	if err != nil {
		return false
	}
	can, err := client.CanCheckFolders(ctx, session.Session())
	if err != nil {
		logging.FromCtx(ctx).Warn("reading the computer's T3 session scopes failed", "computer_id", c.ID, "error", err)
		return false
	}
	if can {
		s.knowFolderScope(c.ID, c.TokenExpiresAt)
	}
	return !can
}

func (s *Service) knowFolderScope(computerID string, sessionEnds time.Time) {
	s.pairMu.Lock()
	defer s.pairMu.Unlock()
	s.folderScope[computerID] = sessionEnds
}

// Persist the name before pairing can publish a refusal, so an immediate manual retry passes name validation.
func (s *Service) pairOnReport(ctx context.Context, c Computer, hostname string) {
	if err := s.nameFromHostname(ctx, &c, hostname); err != nil {
		logging.FromCtx(ctx).Warn("naming the computer from its report failed", "computer_id", c.ID, "error", err)
		return
	}
	ctx, cancel := context.WithTimeout(ctx, pairTimeout)
	defer cancel()
	paired, err := s.pairThroughRunner(ctx, c)
	if err != nil {
		logging.FromCtx(ctx).Warn("pairing through the runner failed", "computer_id", c.ID, "error", err)
		return
	}
	// A fresh session holds every scope its T3 grants, so asking again would pair a T3 too old for filesystem:read on every report.
	s.knowFolderScope(paired.ID, paired.TokenExpiresAt)
	logging.FromCtx(ctx).Info("computer paired through its runner", "computer_id", paired.ID, "kind", paired.Kind, "version", paired.HarnessVersion)
}

// recordFacts stores a computer's facts when they changed, and only then publishes computer.facts_changed. reported
// replaces the runner's part (nil keeps it); what T3 Code lists is read again unless the report says it is not answering.
func (s *Service) recordFacts(ctx context.Context, userID, computerID string, reported *Facts) error {
	computer, err := s.ownComputer(ctx, userID, computerID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	var next Facts
	if computer.Facts != nil {
		next = *computer.Facts
	}
	if reported != nil {
		providers, missing, projects := next.Providers, next.MissingProviders, next.Projects
		next = *reported
		next.Providers, next.MissingProviders, next.Projects = providers, missing, projects
	}
	if reported == nil || reported.T3.State == t3Answering {
		s.readT3Snapshot(ctx, userID, computerID, &next)
	}
	same, err := sameFacts(computer.Facts, next)
	if err != nil || same {
		return err
	}
	at := s.now().UTC()
	evt := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicFactsChanged, Payload: FactsChangedEvent{
		ComputerID: computerID, UserID: userID, FactsAt: at, MembersOnly: true,
	}}
	if err := s.repo.SetFacts(ctx, userID, computerID, next, at, evt); err != nil {
		return fmt.Errorf("save facts of computer %s: %w", computerID, err)
	}
	s.announceShown(ctx, computerID)
	if computer.Facts == nil || computer.Facts.T3.State != next.T3.State {
		s.tellSharedWith(ctx, computerID)
	}
	return nil
}

// sameFacts compares facts as they are stored, so an empty list and a missing one read alike.
func sameFacts(stored *Facts, next Facts) (bool, error) {
	if stored == nil {
		return false, nil
	}
	a, err := jsonx.Marshal(stored)
	if err != nil {
		return false, fmt.Errorf("encode stored facts: %w", err)
	}
	b, err := jsonx.Marshal(next)
	if err != nil {
		return false, fmt.Errorf("encode facts: %w", err)
	}
	return bytes.Equal(a, b), nil
}

// readT3Snapshot sets facts' providers, missing providers and projects to what the computer's T3 Code lists through its
// runner; a computer with no live session, or a T3 Code that does not answer, keeps the last ones read.
func (s *Service) readT3Snapshot(ctx context.Context, userID, computerID string, facts *Facts) {
	session, err := s.sessionComputer(ctx, userID, computerID)
	if errors.Is(err, apperrs.ErrInvalid) {
		return
	}
	log := logging.FromCtx(ctx)
	if err != nil {
		log.Warn("computer facts: no session to read T3 Code with", "computer_id", computerID, "error", err)
		return
	}
	ctx, cancel := context.WithTimeout(ctx, snapshotTimeout)
	defer cancel()
	client, err := s.client(session.Kind)
	if err != nil {
		return
	}
	providers, err := client.ListAllProviders(ctx, session.Session())
	if err != nil {
		log.Warn("computer facts: T3 Code listed no providers", "computer_id", computerID, "error", err)
		return
	}
	projects, err := client.ListProjects(ctx, session.Session())
	if err != nil {
		log.Warn("computer facts: T3 Code listed no projects", "computer_id", computerID, "error", err)
		return
	}
	facts.Providers, facts.MissingProviders, facts.Projects = providerFacts(providers.Usable), missingProviderFacts(providers.Missing), projects
}

// pairThroughRunner pairs c through its runner; a failure leaves c as it was and stays its row's reason until one succeeds.
func (s *Service) pairThroughRunner(ctx context.Context, c Computer) (*Computer, error) {
	paired, err := s.mintAndPair(ctx, c)
	s.pairMu.Lock()
	if err != nil {
		s.pairFailures[c.ID] = err.Error()
		s.pairMu.Unlock()
		s.publishPairFailed(ctx, c)
		return nil, err
	}
	delete(s.pairFailures, c.ID)
	s.pairMu.Unlock()
	if paired.Tunnel != nil && s.retireTunnel(ctx, *paired) {
		paired.Tunnel = nil
	}
	return paired, nil
}

// publishPairFailed tells the owner's open views to read the computer's new pair_error.
func (s *Service) publishPairFailed(ctx context.Context, c Computer) {
	if s.bus == nil {
		return
	}
	err := s.bus.Publish(ctx, TopicPairFailed, PairFailedEvent{ComputerID: c.ID, UserID: c.UserID, MembersOnly: true})
	if err != nil {
		logging.FromCtx(ctx).Warn("publish computer pair failure", "computer_id", c.ID, "error", err)
	}
}

// PublishPresence tells the owner's open views a computer's held connection changed state.
func (s *Service) PublishPresence(userID, computerID, state string) {
	s.noteHeld(computerID, state)
	if s.bus == nil {
		return
	}
	ctx := context.Background()
	err := s.bus.Publish(ctx, TopicPresenceChanged, PresenceChangedEvent{ComputerID: computerID, UserID: userID, State: state, MembersOnly: true})
	if err != nil {
		logging.FromCtx(ctx).Warn("publish computer presence", "computer_id", computerID, "error", err)
	}
}

func (s *Service) mintAndPair(ctx context.Context, c Computer) (*Computer, error) {
	runners, err := s.runnerSeam()
	if err != nil {
		return nil, err
	}
	r, err := runners.ComputerRunner(ctx, c.ID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil, fmt.Errorf("%w: %s has no Nexul app yet; run the command from Add a computer on it", apperrs.ErrInvalid, c.Name)
	}
	if err != nil {
		return nil, fmt.Errorf("get runner of computer %s: %w", c.ID, err)
	}
	if !r.Connected {
		return nil, fmt.Errorf("%w: %s isn't connected to Nexul", apperrs.ErrConflict, c.Name)
	}
	token, err := runners.PairingToken(ctx, c.ID)
	if err != nil {
		return nil, fmt.Errorf("T3 Code on %s made no pairing token: %w", c.Name, err)
	}
	return s.pair(ctx, c, runnerAddress(c.ID), token)
}

// pairFailure is why the computer's last pairing through its runner failed, "" after a success.
func (s *Service) pairFailure(computerID string) string {
	s.pairMu.Lock()
	defer s.pairMu.Unlock()
	return s.pairFailures[computerID]
}

// withRunners adds each computer's runner state, none before one enrolls, and why its last pairing failed.
func (s *Service) withRunners(ctx context.Context, cs []Computer) ([]Computer, error) {
	for i := range cs {
		cs[i].PairError = s.pairFailure(cs[i].ID)
	}
	if s.runners == nil {
		return cs, nil
	}
	for i := range cs {
		r, err := s.runners.ComputerRunner(ctx, cs[i].ID)
		if errors.Is(err, apperrs.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("get runner of computer %s: %w", cs[i].ID, err)
		}
		cs[i].Runner = &r
	}
	return cs, nil
}

func (s *Service) runnerSeam() (Runners, error) {
	if s.runners == nil {
		return nil, apperrs.Fatal(fmt.Errorf("%w: personal runners are not wired", apperrs.ErrFatal))
	}
	return s.runners, nil
}
