package plays

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/harness/harnesstest"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/redact"
)

const mcpToken = "dep_abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNO-_"

// learnedSecret stands for a value the instance opened, such as a connector's key; awsKey is a made-up key shape.
var learnedSecret, awsKey = "acme-learned-7f3a9c2b", "AK" + "IA" + "ACMEACMEACME0000"

// savedText is everything a run persisted: trails, their events, thread posts, and the agent's own chat messages.
func savedText(t *testing.T, f *runnerFixture, convs *agentConvs) string {
	t.Helper()
	replies, notes := convs.snapshot()
	f.trails.mu.Lock()
	events := append(f.trails.events[:0:0], f.trails.events...)
	f.trails.mu.Unlock()
	raw, err := json.Marshal([]any{f.trails.all(), events, f.threads.snapshot(), replies, notes})
	require.NoError(t, err)
	return string(raw)
}

func TestRun_SavedTranscriptNeverContainsAToken(t *testing.T) {
	redact.Learn(learnedSecret)
	tests := []struct {
		name     string
		terminal harness.TurnResult
	}{
		{"done with a reply", harness.TurnResult{State: harness.TurnDone}},
		{"failed with the token in the error", harness.TurnResult{State: harness.TurnError, LastError: "codex rejected " + mcpToken}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newRunnerFixture()
			client := &harnesstest.Client{StartTurnFn: func(context.Context, harness.Target, string, harness.TurnPrompts) (harness.StartResult, error) {
				ch := make(chan harness.Update, 4)
				write := step("Bash", "codex mcp add nexul --bearer "+mcpToken)
				write.Detail = `[mcp_servers.nexul]` + "\n" + `bearer_token = "` + mcpToken + `"`
				read := step("Bash", "cat .env")
				read.Detail = "CF_API=" + learnedSecret + "\nAWS_ACCESS_KEY_ID=" + awsKey
				ch <- harness.Update{Activity: &write}
				ch <- harness.Update{Activity: &read}
				ch <- harness.Update{Snapshot: &harness.Snapshot{MessageID: "m-1", Text: "Connected with " + mcpToken, Streaming: false}}
				terminal := tt.terminal
				ch <- harness.Update{Terminal: &terminal}
				close(ch)
				return harness.StartResult{SessionID: "sess-1", Updates: ch}, nil
			}}
			convs := newHarnessRunner(f, client)
			in := ticketRun()
			in.CustomInstructions = "Use " + mcpToken

			_, err := f.runner.Run(ctxAs(starter), in)
			require.NoError(t, err)
			final := <-f.trails.terminal

			saved := savedText(t, f, convs)
			for _, secret := range []string{mcpToken, learnedSecret, awsKey} {
				assert.NotContains(t, saved, secret)
			}
			assert.Contains(t, saved, redact.Placeholder)
			assert.Contains(t, final.Activity[0].Detail, "bearer_token = \""+redact.Placeholder)
			assert.Equal(t, "CF_API="+redact.Masked+"\nAWS_ACCESS_KEY_ID="+redact.Masked, final.Activity[1].Detail)

			live, err := json.Marshal(f.live.snapshot())
			require.NoError(t, err)
			assert.NotContains(t, string(live), mcpToken, "a live frame reaches everyone who can see the thread")
			assert.NotContains(t, string(live), learnedSecret)
			assert.Contains(t, string(live), redact.Placeholder)
		})
	}
}

func TestRedactTrail_TokenFreeTrailPassesThroughUntouched(t *testing.T) {
	trail := &Trail{ID: "tr-1", LastError: "nothing secret"}
	evt := RunFinishedEvent{Outcome: TrailFailed, LastError: "nothing secret"}
	saved, evts, err := newRedactedTrails(nil).redactTrail(trail, nil)
	require.NoError(t, err)
	assert.Same(t, trail, saved)
	assert.Empty(t, evts)

	_, evts, err = newRedactedTrails(nil).redactTrail(trail, []eventbus.OutboxEvent{{ID: "e1", Payload: evt}})
	require.NoError(t, err)
	assert.Equal(t, evt, evts[0].Payload, "a payload without a token keeps its type")
}

func TestRedactTrail_UnmarshalablePayloadIsAnError(t *testing.T) {
	_, _, err := newRedactedTrails(nil).redactTrail(&Trail{ID: "tr-1"}, []eventbus.OutboxEvent{{ID: "e1", Payload: make(chan int)}})
	require.Error(t, err)
}

// Masking a run's text must not drop what the save needs and JSON leaves out: the tools it asks before, its room, its tokens.
func TestUpdateTrail_ARunThatHoldsASecretKeepsTheFieldsJSONLeavesOut(t *testing.T) {
	for name, trail := range map[string]Trail{
		"in its instructions": {CustomInstructions: "Use " + mcpToken},
		"in a step":           {Activity: []ActivityEntry{{Tool: "Bash", Detail: "bearer " + mcpToken}}},
	} {
		t.Run(name, func(t *testing.T) {
			trail.ID, trail.Usage = "tr-1", &harness.TokenUsage{InputTokens: 7}
			trail.HarnessProjectID, trail.Worktree, trail.RoomFor, trail.RefuseStranger = "app", true, 2, true
			trail.HeldTo, trail.Turns = []string{"ticket_delete"}, []TurnUsage{{StartedAt: time.Unix(1, 0)}}
			repo := &lastSaved{}
			require.NoError(t, newRedactedTrails(repo).UpdateTrail(t.Context(), &trail))
			raw, err := json.Marshal(repo.trail)
			require.NoError(t, err)
			assert.NotContains(t, string(raw), mcpToken)
			assert.Contains(t, string(raw), redact.Placeholder)
			assert.Equal(t, trail.Usage, repo.trail.Usage)
			was, is := reflect.ValueOf(trail), reflect.ValueOf(*repo.trail)
			for i := range was.NumField() {
				field := was.Type().Field(i)
				if field.Tag.Get("json") != "-" {
					continue
				}
				require.Falsef(t, was.Field(i).IsZero(), "a field JSON leaves out was added: give %s a value above", field.Name)
				assert.Equal(t, was.Field(i).Interface(), is.Field(i).Interface(), field.Name)
			}
		})
	}
}

// lastSaved keeps the trail it was last given to save.
type lastSaved struct {
	TrailRepo
	trail  *Trail
	refuse error
}

func (r *lastSaved) CreateTrail(context.Context, *Trail, ...eventbus.OutboxEvent) error {
	return r.refuse
}

func (r *lastSaved) UpdateTrail(_ context.Context, t *Trail, _ ...eventbus.OutboxEvent) error {
	r.trail = t
	return nil
}

func TestRedactTrail_ASecretLearnedDuringTheRunIsMaskedInItsEarlierSteps(t *testing.T) {
	late := newSecret()
	trail := &Trail{ID: "tr-1", State: TrailRunning, Activity: []ActivityEntry{{CallID: "c-1", Detail: "key " + late}, {CallID: "c-2", Detail: "bearer " + mcpToken}}}
	trails := newRedactedTrails(nil)
	saved, _, err := trails.redactTrail(trail, nil)
	require.NoError(t, err)
	require.Equal(t, "key "+late, saved.Activity[0].Detail, "nobody knows it yet")

	redact.Learn(late)
	trail.AppendActivity(ActivityEntry{CallID: "c-3", Detail: "done"})
	saved, _, err = trails.redactTrail(trail, nil)
	require.NoError(t, err)
	assert.Equal(t, "key "+redact.Masked, saved.Activity[0].Detail)
	assert.NotContains(t, saved.Activity[1].Detail, mcpToken)
	assert.Equal(t, "done", saved.Activity[2].Detail)
	assert.Equal(t, "key "+late, trail.Activity[0].Detail, "the live run keeps its own text")
}

// However a run's steps come, change in place and fall off at the cap, each save is what masking the whole trail anew gives.
func TestRedactTrail_EachSaveOfARunIsTheWholeTrailMasked(t *testing.T) {
	step := func(id, i int) ActivityEntry {
		detail := fmt.Sprint("step ", i)
		if i%5 == 0 {
			detail += " " + mcpToken
		}
		return ActivityEntry{Kind: harness.ActivityToolCall, CallID: fmt.Sprint(id), Tool: "Bash", Detail: detail}
	}
	trail, trails := &Trail{ID: "tr-1", State: TrailRunning}, newRedactedTrails(nil)
	first := MaxTrailActivityLines - 15
	for i := range first {
		trail.AppendActivity(step(i, i))
	}
	for i := first; i < first+30; i++ {
		id := i
		if i%3 == 2 {
			id = i - 2 // comes again, changed, with a later step already there
		}
		trail.AppendActivity(step(id, i))
		if i%7 == 0 {
			trail.AppendActivity(ActivityEntry{Kind: harness.ActivityNote, Summary: "note"})
		}
		saved, _, err := trails.redactTrail(trail, nil)
		require.NoError(t, err)
		anew, _, err := newRedactedTrails(nil).redactTrail(trail, nil)
		require.NoError(t, err)
		require.Equal(t, anew.Activity, saved.Activity, "after %d steps", i+1)
	}
	require.NotEqual(t, "0", trail.Activity[0].CallID, "the run went past its cap")
}

// A run saves all its steps on each new one, so masking them must cost what the new one costs, not what the run holds.
func TestRedactTrail_ANewStepCostsTheSameHoweverManyCameBefore(t *testing.T) {
	cost := func(steps int) float64 {
		trail, trails := &Trail{ID: "tr-1", State: TrailRunning}, newRedactedTrails(nil)
		for i := range steps {
			trail.AppendActivity(ActivityEntry{CallID: fmt.Sprint(i), Tool: "Bash", Detail: strings.Repeat("output ", 100)})
		}
		n := 0
		return testing.AllocsPerRun(20, func() {
			n++
			trail.AppendActivity(ActivityEntry{CallID: fmt.Sprint("new ", n), Tool: "Bash", Detail: "one line"})
			_, _, _ = trails.redactTrail(trail, nil) //nolint:errcheck // only the allocations are measured
		})
	}
	assert.Less(t, cost(MaxTrailActivityLines), 1.5*cost(10), "a run at its cap, which drops its oldest step for each new one")
}

// A run that waits may do so for good, and a start that was refused is no run, so only a run that is going keeps its steps.
func TestRedactedTrails_KeepOnlyTheStepsOfRunsThatAreGoing(t *testing.T) {
	trails := newRedactedTrails(&lastSaved{})
	save := func(state TrailState) error {
		return trails.UpdateTrail(t.Context(), &Trail{ID: "tr-1", State: state, Activity: []ActivityEntry{{Detail: "x"}}})
	}
	for _, state := range []TrailState{TrailWaiting, TrailDone, TrailFailed, TrailInterrupted} {
		require.NoError(t, save(TrailRunning))
		require.Len(t, trails.steps.runs, 1)
		require.NoError(t, save(state))
		assert.Empty(t, trails.steps.runs, state)
	}

	refused := errors.New("no room")
	trails = newRedactedTrails(&lastSaved{refuse: refused})
	require.ErrorIs(t, trails.CreateTrail(t.Context(), &Trail{ID: "tr-2", State: TrailStarting}), refused)
	assert.Empty(t, trails.steps.runs, "a refused start")
}

// A secret learned while a save is masking counts as newer than it, whichever steps that save had already passed.
func TestRedactTrail_ASecretLearnedDuringASaveIsMaskedByTheNext(t *testing.T) {
	for range 300 {
		secret := newSecret()
		trail := &Trail{ID: "tr-1", State: TrailRunning, Activity: []ActivityEntry{{CallID: "c-0", Detail: "key " + secret}}}
		for i := range 20 {
			trail.AppendActivity(ActivityEntry{CallID: fmt.Sprint("c-", i+1), Detail: "ok"})
		}
		trails := newRedactedTrails(nil)
		learned := make(chan struct{})
		go func() { redact.Learn(secret); close(learned) }()
		_, _, err := trails.redactTrail(trail, nil)
		require.NoError(t, err)
		<-learned

		saved, _, err := trails.redactTrail(trail, nil)
		require.NoError(t, err)
		require.Equal(t, "key "+redact.Masked, saved.Activity[0].Detail)
	}
}

// newSecret is a value nothing has learned yet, however often the tests run in one process.
func newSecret() string { return "acme-" + rand.Text() }
