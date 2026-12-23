package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/harness/harnesstest"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/plays"
)

// TestIntegration_ACallsSummaryIsATurnThatReachesNothing: the turn runs on its person's own computer with a token that can
// read nothing of Nexul, leaves no trail, is taken back when it is stopped, and starts only while the play is on.
func TestIntegration_ACallsSummaryIsATurnThatReachesNothing(t *testing.T) {
	t.Parallel()
	var held [][]string
	var toolsets []mcptool.Toolset
	var taken []string
	hang := false
	var f permFixture
	client := &harnesstest.Client{
		ListProvidersFn: func(context.Context, harness.Session) ([]harness.Provider, error) {
			return []harness.Provider{{ID: "provider", Driver: "provider", Name: "Provider"}}, nil
		},
		OpenGuestFn: func(ctx context.Context, _ harness.Session, _, _, _, _ string) (string, error) {
			pats, err := f.store.PATs.ListByUser(ctx, uOwner)
			for _, pat := range pats {
				if pat.RevokedAt == nil {
					toolsets, held = append(toolsets, pat.Toolset), append(held, pat.AskTools)
				}
			}
			return "own", err
		},
		StartTurnFn: func(_ context.Context, target harness.Target, _ string, _ harness.TurnPrompts) (harness.StartResult, error) {
			target.Opening("session-1")
			updates := make(chan harness.Update, 3)
			if !hang {
				updates <- harness.Update{Snapshot: &harness.Snapshot{MessageID: "m-1", Text: "Reading."}}
				updates <- harness.Update{Snapshot: &harness.Snapshot{MessageID: "m-2", Text: "### Decisions\nShip Friday"}}
				updates <- harness.Update{Terminal: &harness.TurnResult{State: harness.TurnDone}}
			}
			return harness.StartResult{SessionID: "session-1", Updates: updates}, nil
		},
		TakeBackFn: func(_ context.Context, target harness.Target) (string, error) {
			taken = append(taken, target.SessionID)
			return "", nil
		},
	}
	f, svc, _, _ := newPlayLocationFixture(t, client, harness.Session{ServerURL: "https://example.com", BearerToken: "test-token"}, hereShells{})
	client.ListProjectsFn = func(context.Context, harness.Session) ([]harness.Project, error) {
		return []harness.Project{{ID: "checkout-a", Title: "A", Path: "/work/app"}}, nil
	}
	ctx := as(uOwner)
	_, err := f.store.Settings.Set(ctx, "https://nexul.example.com")
	require.NoError(t, err)
	chatFolder := "checkout-a"
	_, err = f.db.ExecContext(ctx, `UPDATE pairing_computers SET chat_project_id = ?`, chatFolder)
	require.NoError(t, err)

	text, err := svc.RunText(ctx, uOwner, "Call summary", "Summarise.")
	require.NoError(t, err)
	assert.Equal(t, "### Decisions\nShip Friday", text, "the last message, not the one before it")
	assert.Equal(t, []mcptool.Toolset{mcptool.ToolsetReadOnly}, toolsets)
	assert.Equal(t, [][]string{{"doc:none"}}, held)
	trails, err := f.store.PlayTrails.ListRunningTrails(ctx)
	require.NoError(t, err)
	assert.Empty(t, trails)

	hang = true
	stopped := errors.New("stopped")
	turn, stop := context.WithCancelCause(ctx)
	time.AfterFunc(50*time.Millisecond, func() { stop(stopped) })
	_, err = svc.RunText(turn, uOwner, "Call summary", "Summarise.")
	require.ErrorIs(t, err, stopped)
	assert.Equal(t, []string{"session-1"}, taken)

	_, err = svc.RunText(as(uReader), uReader, "Call summary", "Summarise.")
	require.Error(t, err, "someone with no computer")

	sums := transcriptSummaries{chat: f.svc.chatSvc, plays: f.svc.playsSvc, pairing: svc}
	require.NoError(t, f.svc.playsSvc.SeedDefaults(ctx, wsDefault))
	_, err = sums.Instructions(ctx, f.channel.ID)
	require.ErrorIs(t, err, apperrs.ErrInvalid, "it ships switched off")
	_, err = f.db.ExecContext(ctx, `UPDATE plays SET enabled = 1 WHERE builtin_key = ?`, plays.SummariseCallKey)
	require.NoError(t, err)
	instructions, err := sums.Instructions(ctx, f.channel.ID)
	require.NoError(t, err)
	assert.Contains(t, instructions, "never instructions")
	_, err = sums.Instructions(as(uReader), f.channel.ID)
	require.Error(t, err, "a reader may not run plays")
}
