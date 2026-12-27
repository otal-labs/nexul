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
	"github.com/otal-labs/nexul/internal/pairing"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/plays"
	"github.com/otal-labs/nexul/internal/runner"
	"github.com/otal-labs/nexul/internal/transcripts"
)

// TestIntegration_ACallsSummaryIsATurnThatReachesNothing: the turn runs on its person's own computer with a token that can
// read nothing of Nexul, leaves no trail, is taken back when it is stopped, and starts only while the play is on.
func TestIntegration_ACallsSummaryIsATurnThatReachesNothing(t *testing.T) {
	t.Parallel()
	var held [][]string
	var toolsets []mcptool.Toolset
	var taken []string
	var asked harness.Target
	var stopOnceStarted func()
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
			asked = target
			target.Opening("session-1")
			updates := make(chan harness.Update, 3)
			if stopOnceStarted != nil {
				stopOnceStarted()
			}
			if stopOnceStarted == nil {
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

	text, err := svc.RunText(ctx, pairing.TextTurn{UserID: uOwner, WorkspaceID: wsDefault, Title: "Call summary", Prompt: "Summarise."})
	require.NoError(t, err)
	assert.Equal(t, "### Decisions\nShip Friday", text, "the last message, not the one before it")
	assert.Equal(t, []mcptool.Toolset{mcptool.ToolsetReadOnly}, toolsets)
	assert.Equal(t, [][]string{{"doc:none"}}, held)
	trails, err := f.store.PlayTrails.ListRunningTrails(ctx)
	require.NoError(t, err)
	assert.Empty(t, trails)

	stopped := errors.New("stopped")
	turn, stop := context.WithCancelCause(ctx)
	stopOnceStarted = func() { stop(stopped) }
	_, err = svc.RunText(turn, pairing.TextTurn{UserID: uOwner, WorkspaceID: wsDefault, Title: "Call summary", Prompt: "Summarise."})
	require.ErrorIs(t, err, stopped)
	assert.Equal(t, []string{"session-1"}, taken)

	_, err = svc.RunText(as(uReader), pairing.TextTurn{UserID: uReader, WorkspaceID: wsDefault, Title: "Call summary", Prompt: "Summarise."})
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

	stopOnceStarted = nil
	_, err = f.db.ExecContext(ctx, `UPDATE plays SET model = '{"provider":"provider","model":"model-play","options":[{"id":"effort","value":"medium"}]}' WHERE builtin_key = ?`, plays.SummariseCallKey)
	require.NoError(t, err)
	_, err = sums.Write(ctx, uOwner, f.channel.ID, "Call summary", "Summarise.")
	require.NoError(t, err)
	assert.Equal(t, "model-play", asked.Model, "the play's own model")
	assert.Equal(t, []harness.OptionSetting{{ID: "effort", Value: "medium"}}, asked.ModelOptions)
}

// TestIntegration_AClosedAccountTakesItsCallSummaryBack: the agent holds a whole call's transcript, on a computer Nexul
// reaches no longer once the account's runners are gone, so it is stopped before they go.
func TestIntegration_AClosedAccountTakesItsCallSummaryBack(t *testing.T) {
	parallel(t)
	taken, begun := make(chan string, 1), make(chan struct{})
	client := &harnesstest.Client{
		ListProvidersFn: func(context.Context, harness.Session) ([]harness.Provider, error) {
			return []harness.Provider{{ID: "provider", Driver: "provider", Name: "Provider"}}, nil
		},
		ListProjectsFn: func(context.Context, harness.Session) ([]harness.Project, error) {
			return []harness.Project{{ID: "checkout-a", Title: "A", Path: "/work/app"}}, nil
		},
		OpenGuestFn: func(context.Context, harness.Session, string, string, string, string) (string, error) {
			return "own", nil
		},
		StartTurnFn: func(_ context.Context, target harness.Target, _ string, _ harness.TurnPrompts) (harness.StartResult, error) {
			target.Opening("session-1")
			close(begun)
			return harness.StartResult{SessionID: "session-1", Updates: make(chan harness.Update)}, nil
		},
		TakeBackFn: func(_ context.Context, target harness.Target) (string, error) {
			taken <- target.SessionID
			return "", nil
		},
	}
	f, pairingSvc, _, _ := newPlayLocationFixture(t, client, harness.Session{ServerURL: "https://example.com", BearerToken: "test-token"}, hereShells{})
	ctx := as(uOwner)
	_, err := f.store.Settings.Set(ctx, "https://nexul.example.com")
	require.NoError(t, err)
	require.NoError(t, f.svc.playsSvc.SeedDefaults(ctx, wsDefault))
	for _, stmt := range []string{`UPDATE pairing_computers SET chat_project_id = 'checkout-a'`, `UPDATE plays SET enabled = 1 WHERE builtin_key = '` + plays.SummariseCallKey + `'`} {
		_, err = f.db.ExecContext(ctx, stmt)
		require.NoError(t, err)
	}
	now := time.Now().UTC()
	require.NoError(t, f.store.CallTranscripts.Insert(ctx, transcripts.Transcript{ID: "tr-1", ConversationID: f.channel.ID, RoomSID: "RM_1", StartedBy: uOwner, StartedAt: now, SummaryAgent: true}))
	require.NoError(t, f.store.CallTranscripts.AddLine(ctx, "tr-1", transcripts.Line{ID: "l-1", UserID: uOwner, SpokenAt: now, Text: "Ship Friday"}))
	require.NoError(t, f.store.CallTranscripts.Ready(ctx, "tr-1", now, 0, 0, func(int) eventbus.OutboxEvent {
		return eventbus.OutboxEvent{ID: "evt-ready", Topic: transcripts.TopicNotesReady, Payload: transcripts.NotesReadyEvent{TranscriptID: "tr-1"}}
	}))
	notes := transcripts.NewService(transcripts.Config{
		Repo: f.store.CallTranscripts, Threads: transcriptThreads{svc: f.svc.chatSvc}, Users: voiceUserNames{users: f.store.Users}, Owners: f.svc.accessSvc,
		Summaries: transcriptSummaries{chat: f.svc.chatSvc, plays: f.svc.playsSvc, pairing: pairingSvc},
	})
	computers := &runnerComputers{}
	computers.notes.Store(notes)
	computers.svc.Store(runner.NewService(f.store.Runners, fakeUpgradeDispatch{}))
	require.NoError(t, notes.Summarise(identitytest.OwnDevice(signedIn(uOwner)), "tr-1"))
	<-begun

	require.NoError(t, computers.HandleAccountClosed(t.Context(), eventbus.Event{Topic: "account.disabled", Payload: []byte(`{"account_id":"` + uReader + `"}`)}))
	assert.Empty(t, taken, "another person's account")
	require.NoError(t, computers.HandleAccountClosed(t.Context(), eventbus.Event{Topic: "account.disabled", Payload: []byte(`{"account_id":"` + uOwner + `"}`)}))
	require.Len(t, taken, 1, "told by the time the account's runners go")
	assert.Equal(t, "session-1", <-taken)
	got, err := f.store.CallTranscripts.Get(ctx, "tr-1")
	require.NoError(t, err)
	assert.Equal(t, transcripts.SummaryFailed, got.Summary.State)
	assert.Empty(t, got.Summary.Text)
}
