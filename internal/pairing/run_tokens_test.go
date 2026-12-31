package pairing

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/harness/harnesstest"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
)

// tokenComputer keeps runs' tokens as the auth service and a computer's runner do, in steps, the order things happened in.
type tokenComputer struct {
	RunTokens
	live      []LiveRunToken
	put       map[string]string
	steps     []string
	helperErr error
	putErr    error
	keepErr   error
}

func (c *tokenComputer) MintOwnRunToken(ctx context.Context, userID, _, computerID string, _ time.Time) (string, string, error) {
	id := fmt.Sprintf("t-%d", len(c.live)+1)
	c.live = append(c.live, LiveRunToken{ID: id, UserID: userID, ComputerID: computerID, TrailID: identity.Trail(ctx)})
	return "value of " + id, id, nil
}

func (c *tokenComputer) LiveRunTokens(context.Context) ([]LiveRunToken, error) {
	return slices.Clone(c.live), nil
}

func (c *tokenComputer) RevokeRunToken(_ context.Context, _, id string) error {
	c.live = slices.DeleteFunc(c.live, func(t LiveRunToken) bool { return t.ID == id })
	c.steps = append(c.steps, "revoke "+id)
	return nil
}

func (c *tokenComputer) TokenHelper(_ context.Context, _, mcpURL string) (harness.RunMCP, error) {
	return harness.RunMCP{URL: mcpURL, HeadersHelper: "helper"}, c.helperErr
}

func (c *tokenComputer) PutRunToken(_ context.Context, _, session string, t RunToken, going []string) error {
	c.steps = append(c.steps, fmt.Sprintf("put %s beside %s", t.ID, going))
	if c.putErr == nil {
		c.put[session] = t.Value
	}
	return c.putErr
}

func (c *tokenComputer) KeepRunTokens(_ context.Context, computerID string, going []string) error {
	c.steps = append(c.steps, fmt.Sprintf("keep %s on %s", going, computerID))
	return c.keepErr
}

func (c *tokenComputer) KeepsRunTokens(v string) bool { return v != "old" }

func newRunTokenService(t *testing.T) (*Service, *tokenComputer) {
	t.Helper()
	s, _ := newRuledService(nil)
	c := &tokenComputer{put: map[string]string{}}
	s.runTokens, s.tokenKeeper, s.instance = c, c, instanceAt("https://nexul.example.com")
	return s, c
}

type instanceAt string

func (i instanceAt) GetInstanceURL(context.Context) (string, error) { return string(i), nil }

func inRun(t *testing.T, trailID string) context.Context {
	t.Helper()
	return identity.WithTrail(t.Context(), trailID)
}

func claudeAndCodex(context.Context, harness.Session) ([]harness.Provider, error) {
	return []harness.Provider{{ID: "claudeAgent", Driver: harness.DriverClaude}, {ID: "codex", Driver: "codex"}}, nil
}

// opensRuns is a client whose computer opens a lasting copy for a run's own token, recording how.
func opensRuns(idle *[]bool) *harnesstest.Client {
	return &harnesstest.Client{ListProvidersFn: claudeAndCodex, OpenRuledFn: func(_ context.Context, _ harness.Session, base string, _ harness.Hook, mcp harness.RunMCP, free bool) (string, error) {
		*idle = append(*idle, free)
		return "runs-" + base + "-" + mcp.HeadersHelper, nil
	}}
}

func TestOpenGuestRun_AComputerThatCantGiveARunItsOwnTokenDoesNotStartIt(t *testing.T) {
	var idle []bool
	s, c := newRunTokenService(t)
	_, err := s.OpenGuestRun(inRun(t, "tr-1"), laptop.UserID, laptop, struct{ harness.Client }{opensRuns(&idle)}, &harness.Target{Provider: "claudeAgent"}, mcptool.ToolsetFull)
	require.ErrorIs(t, err, apperrs.ErrConflict)
	assert.Contains(t, err.Error(), "update T3 Code there")

	c.helperErr = ErrNoRuleKeeping
	_, err = s.OpenGuestRun(inRun(t, "tr-1"), laptop.UserID, laptop, opensRuns(&idle), &harness.Target{Provider: "claudeAgent"}, mcptool.ToolsetFull)
	require.ErrorIs(t, err, apperrs.ErrRetryable, "it updates itself, so an answer waits for it")
	assert.Contains(t, err.Error(), "it updates itself")
	assert.Empty(t, c.live, "nothing is minted for a run that can't start")

	c.helperErr, c.putErr = nil, errors.New("the computer went away")
	target := &harness.Target{Provider: "claudeAgent"}
	closeRun, err := s.OpenGuestRun(inRun(t, "tr-1"), laptop.UserID, laptop, opensRuns(&idle), target, mcptool.ToolsetFull)
	require.NoError(t, err)
	require.ErrorIs(t, target.Hold(t.Context(), "s-1"), c.putErr, "which keeps the prompt back")
	closeRun(t.Context())
	assert.Empty(t, c.live, "nor does one whose prompt never went out keep a token")
}

func TestOpenGuestRun_AFullRunOnOnesOwnComputerHasATokenUntilTheRunEnds(t *testing.T) {
	var idle []bool
	s, c := newRunTokenService(t)
	target := &harness.Target{Provider: "claudeAgent"}
	closeRun, err := s.OpenGuestRun(inRun(t, "tr-1"), laptop.UserID, laptop, opensRuns(&idle), target, mcptool.ToolsetFull)
	require.NoError(t, err)
	assert.Equal(t, "runs-claudeAgent-helper", target.Provider)
	assert.Empty(t, c.put, "not before the prompt")
	require.NoError(t, target.Hold(t.Context(), "s-1"))
	require.NoError(t, target.Hold(t.Context(), "s-1"))
	assert.Equal(t, map[string]string{"s-1": "value of t-1"}, c.put)

	other := &harness.Target{Provider: "claudeAgent"}
	_, err = s.OpenGuestRun(inRun(t, "tr-2"), laptop.UserID, laptop, opensRuns(&idle), other, mcptool.ToolsetFull)
	require.NoError(t, err)
	assert.Equal(t, []bool{true, false}, idle, "the copy isn't replaced under a run on it")

	closeRun(t.Context())
	assert.Len(t, c.live, 2, "a turn that ends leaves its run going: it may wait on an answer or a lost connection")
	c.keepErr = errors.New("the computer is away")
	require.NoError(t, s.EndRunTokens(t.Context(), "tr-1", laptop.ID, "t-9"))
	assert.Equal(t, []string{"put t-1 beside [t-1]", "keep [t-2] on " + laptop.ID, "revoke t-1"}, c.steps, "off the computer before it stops working")
	assert.Equal(t, []LiveRunToken{{ID: "t-2", UserID: laptop.UserID, ComputerID: laptop.ID, TrailID: "tr-2"}}, c.live)
}

// TestRunTokens_OneRevokedWithoutTheComputerIsStillLetGo: cutting the computer off or a restart revokes a going run's
// token, and a computer that was away missed the end of its run.
func TestRunTokens_OneRevokedWithoutTheComputerIsStillLetGo(t *testing.T) {
	s, c := newRunTokenService(t)
	require.NoError(t, s.EndRunTokens(t.Context(), "tr-gone", laptop.ID, "t-9"))
	require.NoError(t, s.keepRunTokens(t.Context(), laptop.ID, nil))
	assert.Equal(t, []string{"keep [] on " + laptop.ID, "keep [] on " + laptop.ID}, c.steps)
}

// TestEndRunTokens_LeavesTheTokenOfTheRunGoingOnSince: a person continues the run while the computer is still being told of its end.
func TestEndRunTokens_LeavesTheTokenOfTheRunGoingOnSince(t *testing.T) {
	var idle []bool
	s, c := newRunTokenService(t)
	open := func() *harness.Target {
		target := &harness.Target{Provider: "claudeAgent"}
		_, err := s.OpenGuestRun(inRun(t, "tr-1"), laptop.UserID, laptop, opensRuns(&idle), target, mcptool.ToolsetFull)
		require.NoError(t, err)
		return target
	}
	require.NoError(t, open().Hold(t.Context(), "s-1"))
	next := open()
	require.NoError(t, s.EndRunTokens(t.Context(), "tr-1", laptop.ID, "t-1z"))
	require.NoError(t, next.Hold(t.Context(), "s-1"))
	assert.Equal(t, []string{"put t-1 beside [t-1]", "keep [t-2] on " + laptop.ID, "revoke t-1", "put t-2 beside [t-2]"}, c.steps)

	cut := open()
	require.NoError(t, s.EndRunTokens(t.Context(), "tr-1", laptop.ID, "t-9"))
	require.ErrorIs(t, cut.Hold(t.Context(), "s-1"), apperrs.ErrConflict, "a token revoked before its prompt never starts a run")
}

func TestOpenGuestRun_WhatKeepsTheComputersToken(t *testing.T) {
	s, c := newRunTokenService(t)
	var idle []bool
	for name, turn := range map[string]struct {
		ctx      context.Context
		client   harness.Client
		provider string
	}{
		"a chat turn is no play run":                         {t.Context(), opensRuns(&idle), "claudeAgent"},
		"an agent no token can be handed to":                 {inRun(t, "tr-1"), opensRuns(&idle), "codex"},
		"such an agent on a T3 Code that could not hand one": {inRun(t, "tr-1"), struct{ harness.Client }{opensRuns(&idle)}, "codex"},
	} {
		target := &harness.Target{Provider: turn.provider}
		_, err := s.OpenGuestRun(turn.ctx, laptop.UserID, laptop, turn.client, target, mcptool.ToolsetFull)
		require.NoError(t, err, name)
		assert.Equal(t, harness.Target{Provider: turn.provider}, *target, name)
	}
	assert.Empty(t, c.live)
}

func TestNoRunToken_PassesOverOnlyAComputerItsRunNeedsOneOn(t *testing.T) {
	s, _ := newRunTokenService(t)
	full, narrowed := &plan{req: RunRequest{UserID: laptop.UserID, OwnToken: true}}, &plan{req: RunRequest{UserID: laptop.UserID}}
	claude, codex := ProviderFacts{Driver: harness.DriverClaude}, ProviderFacts{Driver: "codex"}
	old, current := laptop, laptop
	current.Kind = harness.KindT3CodeV2
	assert.Contains(t, s.noRunToken(full, old, claude), "update T3 Code there")
	assert.Empty(t, s.noRunToken(full, old, codex), "it keeps the computer's token")
	assert.Empty(t, s.noRunToken(narrowed, old, claude), "chat, and a run on an instance of its own")
	assert.Empty(t, s.noRunToken(full, current, claude))
	current.Facts = &Facts{RunnerVersion: "old"}
	assert.Contains(t, s.noRunToken(full, current, claude), "it updates itself")
	old.Facts = &Facts{Providers: []ProviderFacts{{ID: "work", Driver: harness.DriverClaude}}}
	var refusal *NotConfiguredError
	require.ErrorAs(t, s.noTokenThere(laptop.UserID, &ResolvedTarget{Computer: old, Provider: "work", OwnToken: true}), &refusal, "an answer to a run there waits for it, and says so once")
	assert.Equal(t, laptop.Name, refusal.Computer)
	require.NoError(t, s.noTokenThere(laptop.UserID, &ResolvedTarget{Computer: old, Provider: "work"}))
	full.req.UserID = "u-bob"
	assert.Empty(t, s.noRunToken(full, current, claude), "a run on someone else's computer doesn't go through their app")
}
