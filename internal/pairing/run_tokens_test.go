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
	dropErr   error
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

func (c *tokenComputer) TokenHelper(context.Context, string) (string, error) {
	return "helper", c.helperErr
}

func (c *tokenComputer) PutRunToken(_ context.Context, _, session string, t RunToken) error {
	c.steps = append(c.steps, "put "+t.ID)
	if c.putErr == nil {
		c.put[session] = t.Value
	}
	return c.putErr
}

func (c *tokenComputer) DropRunTokens(_ context.Context, computerID string, ids []string) error {
	c.steps = append(c.steps, fmt.Sprintf("drop %s from %s", ids, computerID))
	return c.dropErr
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

// opensRuns is a client whose computer opens a lasting copy for a run's own token, recording how.
func opensRuns(idle *[]bool) *harnesstest.Client {
	return &harnesstest.Client{OpenRuledFn: func(_ context.Context, _ harness.Session, base string, _ harness.Hook, mcp harness.RunMCP, free bool) (string, error) {
		*idle = append(*idle, free)
		return "runs-" + base + "-" + mcp.HeadersHelper, nil
	}}
}

func TestOpenGuestRun_AComputerThatCantGiveARunItsOwnTokenDoesNotStartIt(t *testing.T) {
	var idle []bool
	s, c := newRunTokenService(t)
	_, err := s.OpenGuestRun(inRun(t, "tr-1"), laptop.UserID, laptop, struct{ harness.Client }{}, &harness.Target{Provider: "claudeAgent"}, mcptool.ToolsetFull)
	require.ErrorIs(t, err, apperrs.ErrConflict)
	assert.Contains(t, err.Error(), "update T3 Code there")

	c.helperErr = ErrNoRuleKeeping
	_, err = s.OpenGuestRun(inRun(t, "tr-1"), laptop.UserID, laptop, opensRuns(&idle), &harness.Target{Provider: "claudeAgent"}, mcptool.ToolsetFull)
	require.ErrorIs(t, err, apperrs.ErrConflict)
	assert.Contains(t, err.Error(), "Nexul app on it is too old")
	assert.Empty(t, c.live, "nothing is minted for a run that can't start")

	c.helperErr, c.putErr = nil, errors.New("the computer went away")
	target := &harness.Target{Provider: "claudeAgent"}
	_, err = s.OpenGuestRun(inRun(t, "tr-1"), laptop.UserID, laptop, opensRuns(&idle), target, mcptool.ToolsetFull)
	require.NoError(t, err)
	require.ErrorIs(t, target.Hold(t.Context(), "s-1"), c.putErr, "which keeps the prompt back")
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
	c.dropErr = errors.New("the computer is away")
	require.NoError(t, s.EndRunTokens(t.Context(), "tr-1"))
	assert.Equal(t, []string{"put t-1", "revoke t-1", "drop [t-1] from " + laptop.ID}, c.steps)
	assert.Equal(t, []LiveRunToken{{ID: "t-2", UserID: laptop.UserID, ComputerID: laptop.ID, TrailID: "tr-2"}}, c.live)
}

func TestOpenGuestRun_WhatKeepsTheComputersToken(t *testing.T) {
	s, c := newRunTokenService(t)
	var idle []bool
	for name, ctx := range map[string]context.Context{"a chat turn is no play run": t.Context(), "an agent no token can be handed to": inRun(t, "tr-1")} {
		target := &harness.Target{Provider: harnesstest.NoTokens}
		_, err := s.OpenGuestRun(ctx, laptop.UserID, laptop, opensRuns(&idle), target, mcptool.ToolsetFull)
		require.NoError(t, err, name)
		assert.Equal(t, harness.Target{Provider: harnesstest.NoTokens}, *target, name)
	}
	assert.Empty(t, c.live)
}

func TestNoRunToken_PassesOverAComputerThatCantGiveOne(t *testing.T) {
	s, _ := newRunTokenService(t)
	play, chat := &plan{req: RunRequest{UserID: laptop.UserID, Play: true}}, &plan{req: RunRequest{UserID: laptop.UserID}}
	old, current := laptop, laptop
	current.Kind = harness.KindT3CodeV2
	assert.Contains(t, s.noRunToken(play, old), "update T3 Code there")
	assert.Empty(t, s.noRunToken(chat, old))
	assert.Empty(t, s.noRunToken(play, current))
	current.Facts = &Facts{RunnerVersion: "old"}
	assert.Contains(t, s.noRunToken(play, current), "it updates itself")
	play.req.UserID = "u-bob"
	assert.Empty(t, s.noRunToken(play, current), "a run on someone else's computer doesn't go through their app")
}
