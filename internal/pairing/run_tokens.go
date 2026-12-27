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
	PutRunToken(ctx context.Context, computerID, session string, token RunToken) error
	DropRunTokens(ctx context.Context, computerID string, ids []string) error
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
// EndRunTokens takes it back as the run ends, so an answer, a restart or a lost connection doesn't cut a going run off.
func (s *Service) openOwnRun(ctx context.Context, userID string, computer Computer, client harness.Client, target *harness.Target) error {
	ruled, ok := client.(harness.RuledInstances)
	if !ok {
		return fmt.Errorf("%w: T3 Code on %s is too old to give a run a token of its own; update T3 Code there", apperrs.ErrConflict, computer.Name)
	}
	hands, err := ruled.HandsRunTokens(ctx, target.Session, target.Provider)
	if err != nil {
		return err
	}
	if !hands {
		return s.openRuled(ctx, computer, client, target)
	}
	if s.runTokens == nil || s.tokenKeeper == nil {
		return apperrs.Fatal(fmt.Errorf("%w: run tokens are not wired", apperrs.ErrFatal))
	}
	url, err := s.setupMCPURL(ctx)
	if err != nil {
		return err
	}
	helper, err := s.tokenKeeper.TokenHelper(ctx, computer.ID)
	if err != nil {
		return fmt.Errorf("%s can't give a run a token of its own: %w", computer.Name, err)
	}
	idle, err := s.noRunOn(ctx, computer.ID)
	if err != nil {
		return err
	}
	instance, err := ruled.OpenRuled(ctx, target.Session, target.Provider, target.Hook, harness.RunMCP{URL: url, HeadersHelper: helper}, idle)
	if err != nil {
		return err
	}
	expires := s.now().Add(ownRunLimit)
	value, id, err := s.runTokens.MintOwnRunToken(ctx, userID, "Run on "+computer.Name, computer.ID, expires)
	if err != nil {
		return fmt.Errorf("mint the run's token: %w", err)
	}
	target.Provider = instance
	hold, put := target.Hold, ""
	target.Hold = func(ctx context.Context, session string) error {
		if hold != nil {
			if err := hold(ctx, session); err != nil {
				return err
			}
		}
		if put == session {
			return nil
		}
		if err := s.tokenKeeper.PutRunToken(ctx, computer.ID, session, RunToken{ID: id, Value: value, Expires: expires}); err != nil {
			return fmt.Errorf("the run's token could not be put on the computer, so the run did not start: %w", err)
		}
		put = session
		return nil
	}
	return nil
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

// EndRunTokens ends every token of the play run trailID, which is over: off its computer first, where an agent still on the
// session then reaches Nexul as the computer again, and then for good.
func (s *Service) EndRunTokens(ctx context.Context, trailID string) error {
	if s.runTokens == nil || trailID == "" {
		return nil
	}
	live, err := s.runTokens.LiveRunTokens(ctx)
	if err != nil {
		return fmt.Errorf("list the tokens of run %s: %w", trailID, err)
	}
	byComputer := map[string][]string{}
	var errs []error
	for _, t := range live {
		if t.TrailID != trailID {
			continue
		}
		byComputer[t.ComputerID] = append(byComputer[t.ComputerID], t.ID)
		if err := s.runTokens.RevokeRunToken(ctx, t.UserID, t.ID); err != nil && !errors.Is(err, apperrs.ErrNotFound) {
			errs = append(errs, fmt.Errorf("revoke a token of run %s: %w", trailID, err))
		}
	}
	for computerID, ids := range byComputer {
		// shortcut: a computer that is away keeps the dead token until its next run ends there or it expires, so a person's own
		// messages on that thread don't reach Nexul till then; drop it as the computer connects if anyone meets that.
		if s.tokenKeeper == nil {
			continue
		}
		if err := s.tokenKeeper.DropRunTokens(ctx, computerID, ids); err != nil {
			logging.FromCtx(ctx).Info("an ended run's token stays on its computer, revoked", "computer_id", computerID, "error", err)
		}
	}
	return errors.Join(errs...)
}
