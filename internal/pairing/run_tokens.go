package pairing

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/otal-labs/nexul/internal/harness"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/logging"
)

// ownRunLimit is the longest the token of a run on its starter's own computer lives; the run's end revokes it sooner.
const ownRunLimit = 7 * 24 * time.Hour

// RunTokenKeeper reaches the tokens of the runs going on a computer, through its runner (ADR 0606).
type RunTokenKeeper interface {
	// TokenHelper is the command that prints the headers a session there reaches Nexul with.
	TokenHelper(ctx context.Context, computerID string) (string, error)
	// PutRunToken keeps token for the session, and like KeepRunTokens lets go of every other token but those named going.
	PutRunToken(ctx context.Context, computerID, session string, token RunToken, going []string) error
	KeepRunTokens(ctx context.Context, computerID string, going []string) error
	// KeepsRunTokens is whether a runner of this version can do any of it.
	KeepsRunTokens(runnerVersion string) bool
}

// RunToken is one run's own token, for its computer.
type RunToken struct {
	ID, Value string
	Expires   time.Time
}

// LiveRunToken is an unrevoked token of a run, never its value.
type LiveRunToken struct{ ID, UserID, ComputerID, TrailID string }

// openOwnRun points a play run with every tool, on its starter's own computer, at the provider instance whose agent reaches
// Nexul with the run's own token, and has that token put there right before the prompt goes out. The token outlives the turn:
// EndRunTokens takes it back as the run ends, so an answer, a restart or a lost connection doesn't cut a going run off. The
// returned close ends one whose prompt never went out. A provider whose agent can't be handed one keeps the computer's.
func (s *Service) openOwnRun(ctx context.Context, userID string, computer Computer, client harness.Client, target *harness.Target) (func(context.Context), error) {
	noop := func(context.Context) {}
	providers, err := client.ListProviders(ctx, target.Session)
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(providers, func(p harness.Provider) bool { return p.ID == target.Provider && p.Driver == harness.DriverClaude }) {
		return noop, s.openRuled(ctx, computer, client, target)
	}
	ruled, ok := client.(harness.RuledInstances)
	if !ok {
		return nil, fmt.Errorf("%w: T3 Code on %s is too old to give a run a token of its own; update T3 Code there", apperrs.ErrConflict, computer.Name)
	}
	if s.runTokens == nil || s.tokenKeeper == nil {
		return nil, apperrs.Fatal(fmt.Errorf("%w: run tokens are not wired", apperrs.ErrFatal))
	}
	instance, err := s.openForToken(ctx, computer, ruled, target)
	if err != nil {
		return nil, err
	}
	run := &ownRun{s: s, userID: userID, computerID: computer.ID, hold: target.Hold}
	run.token.Expires = s.now().Add(ownRunLimit)
	if run.token.Value, run.token.ID, err = s.runTokens.MintOwnRunToken(ctx, userID, "Run on "+computer.Name, computer.ID, run.token.Expires); err != nil {
		return nil, fmt.Errorf("mint the run's token: %w", err)
	}
	target.Provider, target.Hold = instance, run.put
	return run.close, nil
}

// openForToken is the instance on the computer whose agent asks the Nexul app there for its headers.
func (s *Service) openForToken(ctx context.Context, computer Computer, ruled harness.RuledInstances, target *harness.Target) (string, error) {
	url, err := s.setupMCPURL(ctx)
	if err != nil {
		return "", err
	}
	helper, err := s.tokenKeeper.TokenHelper(ctx, computer.ID)
	if errors.Is(err, ErrNoRuleKeeping) {
		// It updates itself within minutes, so an answer that meets it waits as for a computer that is away.
		return "", apperrs.Retryable(fmt.Errorf("the Nexul app on %s is too old to give a run a token of its own; it updates itself, then try again", computer.Name))
	}
	if err != nil {
		return "", fmt.Errorf("%s can't give a run a token of its own: %w", computer.Name, err)
	}
	idle, err := s.noRunOn(ctx, computer.ID)
	if err != nil {
		return "", err
	}
	return ruled.OpenRuled(ctx, target.Session, target.Provider, target.Hook, harness.RunMCP{URL: url, HeadersHelper: helper}, idle)
}

// ownRun is one turn of a run with a token of its own.
type ownRun struct {
	s                  *Service
	userID, computerID string
	token              RunToken
	// hold is what the target did before its prompt already, and session where the token was put.
	hold    func(ctx context.Context, session string) error
	session string
}

// put has the token on the computer right before the prompt goes to session.
func (r *ownRun) put(ctx context.Context, session string) error {
	if r.hold != nil {
		if err := r.hold(ctx, session); err != nil {
			return err
		}
	}
	if r.session == session {
		return nil
	}
	defer r.s.holds.computers.Take(r.computerID)()
	going, err := r.s.goingRunTokens(ctx, r.computerID, nil)
	if err != nil {
		return err
	}
	if !slices.Contains(going, r.token.ID) {
		return fmt.Errorf("%w: the run's Nexul token was revoked before it started; start it again", apperrs.ErrConflict)
	}
	if err := r.s.tokenKeeper.PutRunToken(ctx, r.computerID, session, r.token, going); err != nil {
		return fmt.Errorf("the run's token could not be put on the computer, so the run did not start: %w", err)
	}
	r.session = session
	return nil
}

// close ends the token of a turn whose prompt never went out.
func (r *ownRun) close(ctx context.Context) {
	if r.session != "" {
		return
	}
	if err := r.s.runTokens.RevokeRunToken(context.WithoutCancel(ctx), r.userID, r.token.ID); err != nil && !errors.Is(err, apperrs.ErrNotFound) {
		logging.FromCtx(ctx).Error("revoke the token of a run that never started", "computer_id", r.computerID, "error", err)
	}
}

// noRunOn is whether no run holds the computer's copies of a provider, so one may be replaced.
func (s *Service) noRunOn(ctx context.Context, computerID string) (bool, error) {
	holds, err := s.repo.ListRunHolds(ctx, computerID)
	if err != nil {
		return false, fmt.Errorf("list the runs held to rules: %w", err)
	}
	if s.runTokens == nil {
		return !slices.ContainsFunc(holds, going), nil
	}
	live, err := s.runTokens.LiveRunTokens(ctx)
	if err != nil {
		return false, fmt.Errorf("list the runs with a token of their own: %w", err)
	}
	return !slices.ContainsFunc(holds, going) && !slices.ContainsFunc(live, func(t LiveRunToken) bool { return t.ComputerID == computerID }), nil
}

func going(h RunHold) bool { return !h.Ended }

// EndRunTokens ends the tokens the play run trailID had when it ended: off computerID first, where an agent still on the session
// then reaches Nexul as the computer again, and then for good. ended is the id of the event that said so: ids sort by when they
// were made, so a token with a later one is of the run going on since, and one with an earlier one is over whatever the run
// does now.
func (s *Service) EndRunTokens(ctx context.Context, trailID, computerID, ended string) error {
	if s.runTokens == nil || trailID == "" {
		return nil
	}
	over := func(t LiveRunToken) bool { return t.TrailID == trailID && t.ID < ended }
	if err := s.keepRunTokens(ctx, computerID, over); err != nil {
		logging.FromCtx(ctx).Info("a computer keeps an ended run's token until it is heard from again", "computer_id", computerID, "error", err)
	}
	live, err := s.runTokens.LiveRunTokens(ctx)
	if err != nil {
		return fmt.Errorf("list the tokens of run %s: %w", trailID, err)
	}
	var errs []error
	for _, t := range live {
		if !over(t) {
			continue
		}
		if err := s.runTokens.RevokeRunToken(ctx, t.UserID, t.ID); err != nil && !errors.Is(err, apperrs.ErrNotFound) {
			errs = append(errs, fmt.Errorf("revoke a token of run %s: %w", trailID, err))
		}
	}
	return errors.Join(errs...)
}

// keepRunTokens has a computer let go of every run's token but those of its going runs, less any over names. One
// ask at a time, so a list read before a run started never takes away the token put there since.
func (s *Service) keepRunTokens(ctx context.Context, computerID string, over func(LiveRunToken) bool) error {
	if s.runTokens == nil || s.tokenKeeper == nil || computerID == "" {
		return nil
	}
	defer s.holds.computers.Take(computerID)()
	going, err := s.goingRunTokens(ctx, computerID, over)
	if err != nil {
		return err
	}
	return s.tokenKeeper.KeepRunTokens(ctx, computerID, going)
}

func (s *Service) goingRunTokens(ctx context.Context, computerID string, over func(LiveRunToken) bool) ([]string, error) {
	live, err := s.runTokens.LiveRunTokens(ctx)
	if err != nil {
		return nil, fmt.Errorf("list the runs with a token of their own on computer %s: %w", computerID, err)
	}
	going := []string{}
	for _, t := range live {
		if t.ComputerID == computerID && (over == nil || !over(t)) {
			going = append(going, t.ID)
		}
	}
	return going, nil
}
