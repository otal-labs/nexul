package plays_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/plays"
)

const alice = "u-alice"

func (r *rig) stackPlay(t *testing.T, label string) *plays.Play {
	t.Helper()
	p := &plays.Play{
		ID: ids.New(), WorkspaceID: ws, Label: label, Type: plays.TypeStack, Instructions: "Look.", Enabled: true,
		ExcludedProjectIDs: []string{}, CreatedAt: r.clock, UpdatedAt: r.clock,
	}
	require.NoError(t, r.store.Plays.Create(t.Context(), p, plays.Revision{}))
	return p
}

// asPerson makes the auto play run as alice, on her order.
func asPerson(a *plays.AutoPlay) {
	a.RunOn, a.RunAs = plays.RunOnPerson, alice
}

func (r *rig) crash(t *testing.T, topic, stack, service string, projectID string) {
	t.Helper()
	r.moment(t, topic, map[string]any{
		"workspace_id": ws, "project_id": projectID, "stack_id": stack, "stack_name": "acme-web", "service": service, "outage_id": "o-1",
	})
}

func (r *rig) stackQueue(t *testing.T, stack string) []*plays.QueueItem {
	t.Helper()
	items, err := r.store.PlayQueue.ListQueueByTarget(t.Context(), plays.TargetStack, stack)
	require.NoError(t, err)
	return items
}

func newStackRig(t *testing.T, edit ...func(*plays.AutoPlay)) (*rig, *plays.AutoPlay) {
	t.Helper()
	r := newRig(t, openStore(t))
	r.Grant(alice)
	r.SetStack("st-1", project, "acme-web")
	play := r.stackPlay(t, "Investigate")
	edits := append([]func(*plays.AutoPlay){asPerson}, edit...)
	return r, r.autoPlay(t, play.ID, plays.MomentStackServiceCrashed, edits...)
}

func TestStackMoment_QueuesARunAsTheAutoPlaysPersonNamingNoComputer(t *testing.T) {
	r, _ := newStackRig(t)

	r.crash(t, "service.container_stopped", "st-1", "api", project)

	items := r.stackQueue(t, "st-1")
	require.Len(t, items, 1)
	it := items[0]
	assert.Equal(t, []any{plays.QueueQueued, alice, plays.RunOnPerson, "", []string{}, "api", "o-1", plays.MomentStackServiceCrashed, project},
		[]any{it.Status, it.PersonID, it.RunOn, it.ComputerID, it.ComputerIDs, it.Service, it.OutageID, it.Moment, it.ProjectID})
	assert.True(t, r.Kicked(), "a queued run wakes the dispatcher")

	r.dispatch(t)

	trails, err := r.store.PlayTrails.ListTrailsByTarget(t.Context(), plays.TargetStack, "st-1")
	require.NoError(t, err)
	require.Len(t, trails, 1, "the run is recorded on the stack under the person the auto play runs as")
	assert.Equal(t, []any{alice, plays.TrailStarting, project}, []any{trails[0].StarterID, trails[0].State, trails[0].ProjectID})
	assert.Empty(t, r.LastChoice().ComputerID, "it names no computer; placement picks one from the person's order")
	assert.Equal(t, plays.QueueStarted, r.stackQueue(t, "st-1")[0].Status)
	blocks := strings.Join(r.LastPlayBlocks(t.Context()), "\n")
	assert.Contains(t, blocks, `Stack "acme-web" (stack id st-1, in project id `)
	assert.Contains(t, blocks, "Service: api. Outage id o-1")
}

func TestStackMoment_ConditionsReadTheStackProjectAndService(t *testing.T) {
	rule := func(field plays.Field, op plays.Op, values ...string) func(*plays.AutoPlay) {
		return func(a *plays.AutoPlay) {
			a.Conditions = plays.Conditions{Match: plays.MatchAll, Groups: []plays.Group{{Match: plays.MatchAll, Rules: []plays.Rule{{Field: field, Op: op, Values: values}}}}}
		}
	}
	tests := []struct {
		name   string
		edit   func(*plays.AutoPlay)
		topic  string
		queued bool
	}{
		{"the service is one named", rule(plays.FieldService, plays.OpIs, "api"), "service.container_stopped", true},
		{"the service names are compared without case", rule(plays.FieldService, plays.OpIs, "API"), "service.container_stopped", true},
		{"the service is not one named", rule(plays.FieldService, plays.OpIs, "worker"), "service.container_stopped", false},
		{"the service is excluded", rule(plays.FieldService, plays.OpIsNot, "api"), "service.container_stopped", false},
		{"the stack is the one named", rule(plays.FieldStack, plays.OpIs, "st-1"), "service.container_stopped", true},
		{"the stack is another", rule(plays.FieldStack, plays.OpIs, "st-2"), "service.container_stopped", false},
		{"the project is the one named", rule(plays.FieldProject, plays.OpIs, project), "service.container_stopped", true},
		{"the project is another", rule(plays.FieldProject, plays.OpIs, "p-other"), "service.container_stopped", false},
		{"a recovery is not a crash", nil, "service.container_recovered", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var edits []func(*plays.AutoPlay)
			if tt.edit != nil {
				edits = append(edits, tt.edit)
			}
			r, _ := newStackRig(t, edits...)

			r.crash(t, tt.topic, "st-1", "api", project)

			assert.Equal(t, tt.queued, len(r.stackQueue(t, "st-1")) == 1)
		})
	}
}

func TestStackMoment_ARecoveryMatchesTheRecoveredMoment(t *testing.T) {
	r := newRig(t, openStore(t))
	r.Grant(alice)
	r.SetStack("st-1", project, "acme-web")
	play := r.stackPlay(t, "Note the recovery")
	r.autoPlay(t, play.ID, plays.MomentStackServiceRecovered, asPerson)

	r.crash(t, "service.container_stopped", "st-1", "api", project)
	assert.Empty(t, r.stackQueue(t, "st-1"), "a crash is not what it waits for")
	r.crash(t, "service.container_recovered", "st-1", "api", project)

	items := r.stackQueue(t, "st-1")
	require.Len(t, items, 1)
	assert.Equal(t, plays.MomentStackServiceRecovered, items[0].Moment)
}

func TestStackMoment_NothingWaitsForAnInstanceStackOrADeletedOne(t *testing.T) {
	r, _ := newStackRig(t)

	r.crash(t, "service.container_stopped", "st-1", "api", "")
	r.crash(t, "service.container_stopped", "st-gone", "api", project)
	r.crash(t, "service.container_stopped", "", "api", project)

	assert.Empty(t, r.stackQueue(t, "st-1"), "an instance stack has no project, so no workspace's auto play waits for it")
	assert.Empty(t, r.stackQueue(t, "st-gone"))
}

func TestStackMoment_OffUntilSwitchedOn(t *testing.T) {
	r, _ := newStackRig(t, func(a *plays.AutoPlay) { a.Enabled = false })

	r.crash(t, "service.container_stopped", "st-1", "api", project)

	assert.Empty(t, r.stackQueue(t, "st-1"))
}

func TestRunOnPerson_AnAutoPlayThatNowRunsAsSomeoneElseMovesTheQueuedRun(t *testing.T) {
	r, a := newStackRig(t)
	r.crash(t, "service.container_stopped", "st-1", "api", project)

	a.RunAs = "u-bob"
	require.NoError(t, r.store.Plays.UpdateAutoPlay(t.Context(), a))
	r.dispatch(t)

	it := r.stackQueue(t, "st-1")[0]
	assert.Equal(t, []any{plays.QueueQueued, "u-bob"}, []any{it.Status, it.PersonID}, "the run waits on the new person's order")
	assert.True(t, r.Kicked(), "and is tried again for them at once")
}

func TestRunOnPerson_IsOfferedToEveryPlayType(t *testing.T) {
	r := newRig(t, openStore(t))
	r.Grant(alice)
	fix := r.play(t, "Fix it")
	r.autoPlay(t, fix.ID, plays.MomentTicketUnblocked, asPerson)
	r.ticket("t-1", func(f *plays.Facts) { f.Developer = "" })

	r.unblock(t, "t-1")

	it := r.only(t, "t-1")
	assert.Equal(t, []any{plays.QueueQueued, alice}, []any{it.Status, it.PersonID},
		"a ticket with no developer still runs, as the person picked on the auto play")
}

func TestStackQueue_WaitsOnAGapAndIsReadThroughItsProject(t *testing.T) {
	r, _ := newStackRig(t)
	r.Refuse("no_default")
	r.crash(t, "service.container_stopped", "st-1", "api", project)
	r.dispatch(t)

	q, err := r.Runner.GetQueue(as(t.Context(), alice), plays.TargetStack, "st-1")
	require.NoError(t, err)
	require.Len(t, q.Items, 1)
	assert.Equal(t, []any{plays.QueueQueued, "no_default"}, []any{q.Items[0].Status, q.Items[0].Reason},
		"a run whose picker has no T3 project on that computer waits on the gap instead of failing")

	r.Refuse("")
	r.clock = r.clock.Add(time.Minute)
	r.dispatch(t)
	q, err = r.Runner.GetQueue(as(t.Context(), alice), plays.TargetStack, "st-1")
	require.NoError(t, err)
	assert.Equal(t, plays.QueueStarted, q.Items[0].Status)

	r.HideProject("u-stranger", project)
	_, err = r.Runner.GetQueue(as(t.Context(), "u-stranger"), plays.TargetStack, "st-1")
	assert.ErrorIs(t, err, apperrs.ErrNotFound, "someone who cannot open the project sees no queue")
}

func (r *rig) errorRate(t *testing.T, topic, stack, projectID string) {
	t.Helper()
	r.moment(t, topic, map[string]any{
		"workspace_id": ws, "project_id": projectID, "stack_id": stack, "stack_name": "acme-web", "episode_id": "ep-1",
		"peak_percent": 12.3, "limit_percent": 5, "window_minutes": 5,
	})
}

func TestStackMoment_ErrorRateCrossedQueuesARunThatNamesOnlyTheStack(t *testing.T) {
	r := newRig(t, openStore(t))
	r.Grant(alice)
	r.SetStack("st-1", project, "acme-web")
	r.autoPlay(t, r.stackPlay(t, "Look into the errors").ID, plays.MomentStackErrorRateCrossed, asPerson)

	r.errorRate(t, "stack.error_rate_crossed", "st-1", project)

	items := r.stackQueue(t, "st-1")
	require.Len(t, items, 1)
	it := items[0]
	assert.Equal(t, []any{plays.QueueQueued, alice, plays.RunOnPerson, "", "", "", plays.MomentStackErrorRateCrossed, project},
		[]any{it.Status, it.PersonID, it.RunOn, it.ComputerID, it.Service, it.OutageID, it.Moment, it.ProjectID})
	r.dispatch(t)
	blocks := strings.Join(r.LastPlayBlocks(t.Context()), "\n")
	assert.Contains(t, blocks, `Stack "acme-web" (stack id st-1, in project id `)
	assert.NotContains(t, blocks, "Service:", "an error rate belongs to the stack, not to a service")
}

func TestStackMoment_ErrorRateCrossedIsNotACrashAndARecoveryIsNotACrossing(t *testing.T) {
	r, _ := newStackRig(t)
	r.autoPlay(t, r.stackPlay(t, "Look into the errors").ID, plays.MomentStackErrorRateCrossed, asPerson)

	r.errorRate(t, "stack.error_rate_recovered", "st-1", project)
	assert.Empty(t, r.stackQueue(t, "st-1"), "no auto play waits for a recovery")

	r.errorRate(t, "stack.error_rate_crossed", "st-1", project)
	items := r.stackQueue(t, "st-1")
	require.Len(t, items, 1, "only the play waiting for the crossing runs; the crash one stays idle")
	assert.Equal(t, plays.MomentStackErrorRateCrossed, items[0].Moment)
}

func TestStackMoment_ErrorRateCrossedConditionsReadTheStackAndProject(t *testing.T) {
	rule := func(field plays.Field, values ...string) func(*plays.AutoPlay) {
		return func(a *plays.AutoPlay) {
			a.Conditions = plays.Conditions{Match: plays.MatchAll, Groups: []plays.Group{{Match: plays.MatchAll, Rules: []plays.Rule{{Field: field, Op: plays.OpIs, Values: values}}}}}
		}
	}
	tests := []struct {
		name   string
		edit   func(*plays.AutoPlay)
		queued bool
	}{
		{"the stack is the one named", rule(plays.FieldStack, "st-1"), true},
		{"the stack is another", rule(plays.FieldStack, "st-2"), false},
		{"the project is another", rule(plays.FieldProject, "p-other"), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newRig(t, openStore(t))
			r.Grant(alice)
			r.SetStack("st-1", project, "acme-web")
			r.autoPlay(t, r.stackPlay(t, "Look into the errors").ID, plays.MomentStackErrorRateCrossed, asPerson, tt.edit)

			r.errorRate(t, "stack.error_rate_crossed", "st-1", project)

			assert.Equal(t, tt.queued, len(r.stackQueue(t, "st-1")) == 1)
		})
	}
}

func TestStackMoment_ErrorRateNothingWaitsForAnInstanceStack(t *testing.T) {
	r, _ := newStackRig(t)
	r.autoPlay(t, r.stackPlay(t, "Look into the errors").ID, plays.MomentStackErrorRateCrossed, asPerson)

	r.errorRate(t, "stack.error_rate_crossed", "st-1", "")

	assert.Empty(t, r.stackQueue(t, "st-1"))
}

func TestMomentTopics_IncludeTheErrorRateCrossing(t *testing.T) {
	assert.Contains(t, plays.MomentTopics, "stack.error_rate_crossed")
	assert.NotContains(t, plays.MomentTopics, "stack.error_rate_recovered")
}

// TestStackMoment_AFailedDeployStartsOneRunHowEverOftenItIsPublished: a deploy's later log lines publish its failed
// status again, so the moment is keyed by the deploy: one queued run and one run started per failed deploy.
func TestStackMoment_AFailedDeployStartsOneRunHowEverOftenItIsPublished(t *testing.T) {
	r := newRig(t, openStore(t))
	r.Grant(alice)
	r.SetStack("st-1", project, "acme-web")
	r.SetStackState("st-1", plays.StackState{
		Deploy: &plays.DeployFacts{ID: "d-1", Status: "failed", Commit: "bad1"},
		Output: []plays.StackOutput{{Source: "The log of deploy d-1", Lines: []string{"npm ERR! missing script: build"}}},
	})
	r.autoPlay(t, r.stackPlay(t, "Investigate").ID, plays.MomentStackDeployFailed, asPerson)
	deployUpdated := func(id, status string) {
		r.moment(t, "deploy.updated", map[string]any{"id": id, "status": status, "stack_id": "st-1"})
	}
	started := func() int {
		trails, err := r.store.PlayTrails.ListTrailsByTarget(t.Context(), plays.TargetStack, "st-1")
		require.NoError(t, err)
		return len(trails)
	}

	deployUpdated("d-1", "running")
	assert.Empty(t, r.stackQueue(t, "st-1"), "a deploy still going is no moment")

	for range 3 {
		deployUpdated("d-1", "failed")
	}
	items := r.stackQueue(t, "st-1")
	require.Len(t, items, 1)
	assert.Equal(t, []any{plays.MomentStackDeployFailed, "d-1", "", alice}, []any{items[0].Moment, items[0].DeployID, items[0].Service, items[0].PersonID})

	r.dispatch(t)
	blocks := strings.Join(r.LastPlayBlocks(t.Context()), "\n")
	assert.Contains(t, blocks, "This run diagnoses deploy d-1")
	assert.Contains(t, blocks, "npm ERR! missing script: build")

	deployUpdated("d-1", "failed")
	r.dispatch(t)
	assert.Equal(t, []int{1, 1}, []int{len(r.stackQueue(t, "st-1")), started()}, "the same deploy failing again starts nothing")
}

// TestStackMoment_ARunItsPersonCannotReadTheDeployOfDoesNotStart: a queued run handed nothing of what it diagnoses is
// didn't run, with the reason, and starts no run.
func TestStackMoment_ARunItsPersonCannotReadTheDeployOfDoesNotStart(t *testing.T) {
	r := newRig(t, openStore(t))
	r.Grant(alice)
	r.SetStack("st-1", project, "acme-web")
	r.autoPlay(t, r.stackPlay(t, "Investigate").ID, plays.MomentStackDeployFailed, asPerson)

	r.moment(t, "deploy.updated", map[string]any{"id": "d-gone", "status": "failed", "stack_id": "st-1"})
	r.dispatch(t)

	items := r.stackQueue(t, "st-1")
	require.Len(t, items, 1)
	assert.Equal(t, plays.QueueDidntRun, items[0].Status)
	assert.Equal(t, "could not read the stack: deploy d-gone: not found", items[0].Reason)
	trails, err := r.store.PlayTrails.ListTrailsByTarget(t.Context(), plays.TargetStack, "st-1")
	require.NoError(t, err)
	for _, tr := range trails {
		assert.Equal(t, plays.TrailFailed, tr.State, "no run started; only the failed trail that says why")
	}
}
