package pairing

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/internal/harness"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// guestRunLimit is the longest a run's token lives; the run revokes it at its end, and the expiry covers a server that
// stopped before it could.
const guestRunLimit = 12 * time.Hour

// guestInstanceLabel names the provider instance a run on someone else's computer uses, as T3 Code lists it there.
const guestInstanceLabel = "Nexul shared run"

// sharedRunsListed is how many runs by other people a computer's owner sees on it.
const sharedRunsListed = 10

// SharedRun is one play run someone else ran on a computer, as its owner sees it: never what it did (ADR 0210).
type SharedRun struct {
	TrailID     string     `json:"trail_id"`
	Play        string     `json:"play"`
	StarterID   string     `json:"starter_id"`
	StarterName string     `json:"starter_name"`
	State       string     `json:"state"`
	StartedAt   time.Time  `json:"started_at"`
	EndedAt     *time.Time `json:"ended_at"`
}

// ListSharedRuns is the owner's log of the play runs other people ran on their computer, newest first.
func (s *Service) ListSharedRuns(ctx context.Context, userID, computerID string) ([]SharedRun, error) {
	c, err := s.ownComputer(ctx, userID, computerID)
	if err != nil {
		return nil, err
	}
	runs, err := s.repo.ListSharedRuns(ctx, c.ID, c.UserID, sharedRunsListed)
	if err != nil {
		return nil, fmt.Errorf("list the runs others ran on %s: %w", c.Name, err)
	}
	return runs, nil
}

// RunTokens mints and revokes the short-lived token a run reaches Nexul with (ADR 0210, ADR 0228).
type RunTokens interface {
	// MintRunToken mints a token acting as userID on computerID until expires, served toolset's MCP tools, and returns it
	// once, with its id.
	MintRunToken(ctx context.Context, userID, name, computerID string, expires time.Time, toolset mcptool.Toolset) (token, id string, err error)
	RevokeRunToken(ctx context.Context, userID, id string) error
	// MintOwnRunToken mints the token of a play run with every tool on userID's own computerID: it may do what the computer's
	// token may, asks before the same tools and is held to the same projects. ErrConflict when the computer has none (ADR 0606).
	MintOwnRunToken(ctx context.Context, userID, name, computerID string, expires time.Time) (token, id string, err error)
	LiveRunTokens(ctx context.Context) ([]LiveRunToken, error)
}

// playRunInstanceLabel names the provider instance a narrowed play run uses on its starter's own computer.
const playRunInstanceLabel = "Nexul play run"

// OpenGuestRun readies a turn userID starts on a computer someone else owns, or one held to a narrowed toolset or using outside MCP servers: it runs
// on a provider instance of its own there, whose Nexul MCP token is one minted for userID for this run, never the
// owner's. The returned close removes both. A full play run on one's own computer goes on a token of its own too, on an
// instance that stays (ADR 0606); any other full turn there is left as it is, unless HoldRun gave it a hook (ADR 0210, ADR
// 0228, ADR 0510).
func (s *Service) OpenGuestRun(ctx context.Context, userID string, computer Computer, client harness.Client, target *harness.Target, toolset mcptool.Toolset) (func(context.Context), error) {
	noop := func(context.Context) {}
	own := computer.UserID == userID
	if OwnTokenRun(ctx, own, toolset) && identity.Trail(ctx) != "" {
		return s.openOwnRun(ctx, userID, computer, client, target)
	}
	if OwnTokenRun(ctx, own, toolset) {
		return noop, s.openRuled(ctx, computer, client, target)
	}
	if !own {
		if _, err := s.computerWith(ctx, userID, computer.ID, permissions.ComputersAgents); err != nil {
			return nil, err
		}
	}
	guests, ok := client.(harness.GuestInstances)
	if !ok {
		return nil, wayOut(ctx, own, fmt.Errorf("%w: T3 Code on %s runs on a token of the run's own only on its newer orchestrator; it moves to it once updated", apperrs.ErrConflict, computer.Name))
	}
	if s.runTokens == nil {
		return nil, apperrs.Fatal(fmt.Errorf("%w: run tokens are not wired", apperrs.ErrFatal))
	}
	mcpURL, err := s.setupMCPURL(ctx)
	if err != nil {
		return nil, err
	}
	token, tokenID, err := s.runTokens.MintRunToken(ctx, userID, "Run on "+computer.Name, computer.ID, s.now().Add(guestRunLimit), toolset)
	if err != nil {
		return nil, fmt.Errorf("mint the run's token: %w", err)
	}
	label := guestInstanceLabel
	if own {
		label = playRunInstanceLabel
	}
	instance, err := guests.OpenGuest(ctx, target.Session, target.Provider, mcpURL, token, label, target.Hook)
	if err != nil {
		return nil, wayOut(ctx, own, errors.Join(err, s.runTokens.RevokeRunToken(context.WithoutCancel(ctx), userID, tokenID)))
	}
	target.Provider = instance
	session := target.Session
	return func(ctx context.Context) {
		ctx = context.WithoutCancel(ctx)
		if err := guests.CloseGuest(ctx, session, instance); err != nil {
			logging.FromCtx(ctx).Warn("remove a run's own provider instance", "computer_id", computer.ID, "instance", instance, "error", err)
		}
		if err := s.runTokens.RevokeRunToken(ctx, userID, tokenID); err != nil && !errors.Is(err, apperrs.ErrNotFound) {
			logging.FromCtx(ctx).Error("revoke a run's own token", "computer_id", computer.ID, "error", err)
		}
	}, nil
}

// OwnTokenRun is whether a run may do what its computer's own token may, on that token or one minted like it: a full run on one's own
// computer that no held call set off and whose play lists no outside MCP server; a run held to ask-first tools needs a
// token holding them there too (ADR 0236), and an outside tool answers only a token that names its run (ADR 0530).
func OwnTokenRun(ctx context.Context, own bool, toolset mcptool.Toolset) bool {
	return own && !toolset.Narrowed() && len(eventbus.HeldTo(ctx)) == 0 && !identity.OutsideTools(ctx)
}

// wayOut names the other way out of a run its own computer cannot open, which is never widened silently.
func wayOut(ctx context.Context, own bool, err error) error {
	if !own || !errors.Is(err, apperrs.ErrConflict) {
		return err
	}
	if identity.OutsideTools(ctx) {
		return fmt.Errorf("%w; or untick this play's MCP servers", err)
	}
	return fmt.Errorf("%w; or set this play's Nexul tools to Every tool", err)
}
