package codereview

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

func run(id int64, name, sha, status, conclusion string) CheckRun {
	return CheckRun{ID: id, Name: name, HeadSHA: sha, Status: status, Conclusion: conclusion}
}

func TestCheckState(t *testing.T) {
	tests := []struct {
		name string
		runs []CheckRun
		want CheckState
	}{
		{"no runs", nil, ChecksNone},
		{"a failure beats a run still going", []CheckRun{run(1, "a", "x", "in_progress", ""), run(2, "b", "x", "completed", "failure")}, ChecksFailing},
		{"cancelled fails", []CheckRun{run(1, "a", "x", "completed", "cancelled")}, ChecksFailing},
		{"timed out fails", []CheckRun{run(1, "a", "x", "completed", "timed_out")}, ChecksFailing},
		{"needing action fails", []CheckRun{run(1, "a", "x", "completed", "action_required")}, ChecksFailing},
		{"a queued run is pending", []CheckRun{run(1, "a", "x", "completed", "success"), run(2, "b", "x", "queued", "")}, ChecksPending},
		{"success, neutral and skipped pass", []CheckRun{run(1, "a", "x", "completed", "success"), run(2, "b", "x", "completed", "neutral"), run(3, "c", "x", "completed", "skipped")}, ChecksPassing},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, checkState(tt.runs))
		})
	}
}

func TestMergeRun(t *testing.T) {
	tests := []struct {
		name string
		runs []CheckRun
		run  CheckRun
		want []CheckRun
	}{
		{
			"an older run of the same name changes nothing",
			[]CheckRun{run(10, "build", "b", "completed", "success")},
			run(5, "build", "a", "completed", "failure"),
			[]CheckRun{run(10, "build", "b", "completed", "success")},
		},
		{
			"a late created never undoes the completed run",
			[]CheckRun{run(10, "build", "b", "completed", "failure")},
			run(10, "build", "b", "queued", ""),
			[]CheckRun{run(10, "build", "b", "completed", "failure")},
		},
		{
			"another name on an older commit drops out",
			[]CheckRun{run(10, "build", "b", "queued", "")},
			run(5, "lint", "a", "completed", "failure"),
			[]CheckRun{run(10, "build", "b", "queued", "")},
		},
		{
			"a run on a newer commit drops every run on the old one",
			[]CheckRun{run(1, "build", "a", "completed", "failure"), run(2, "lint", "a", "completed", "success")},
			run(3, "build", "b", "queued", ""),
			[]CheckRun{run(3, "build", "b", "queued", "")},
		},
		{
			"the completed run replaces its created one, sorted by name",
			[]CheckRun{run(4, "lint", "b", "queued", ""), run(3, "build", "b", "queued", "")},
			run(4, "lint", "b", "completed", "success"),
			[]CheckRun{run(3, "build", "b", "queued", ""), run(4, "lint", "b", "completed", "success")},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, mergeRun(tt.runs, tt.run))
		})
	}
}

func TestService_ApplyCheckRun(t *testing.T) {
	ctx := context.Background()

	t.Run("refuses a run without an id, name or commit", func(t *testing.T) {
		svc := newTestService(newFakeRepo())
		for _, bad := range []CheckRun{run(0, "build", "a", "queued", ""), run(1, " ", "a", "queued", ""), run(1, "build", "", "queued", "")} {
			_, err := svc.ApplyCheckRun(ctx, "acme/app", 7, bad)
			assert.ErrorIs(t, err, apperrs.ErrInvalid)
		}
		_, err := svc.ApplyCheckRun(ctx, "", 7, run(1, "build", "a", "queued", ""))
		assert.ErrorIs(t, err, apperrs.ErrInvalid)
		_, err = svc.ApplyCheckRun(ctx, "acme/app", 0, run(1, "build", "a", "queued", ""))
		assert.ErrorIs(t, err, apperrs.ErrInvalid)
	})

	t.Run("a failed write reaches the caller", func(t *testing.T) {
		repo := newFakeRepo()
		repo.checksErr = errors.New("disk full")
		_, err := newTestService(repo).ApplyCheckRun(ctx, "acme/app", 7, run(1, "build", "a", "queued", ""))
		assert.ErrorContains(t, err, "disk full")
	})

	t.Run("creates the record and publishes each move of the state or the head", func(t *testing.T) {
		repo := newFakeRepo()
		svc := newTestService(repo)

		got, err := svc.ApplyCheckRun(ctx, "acme/app", 7, run(1, "build", "a", "queued", ""))
		require.NoError(t, err)
		assert.Equal(t, ChecksPending, got.Checks)
		_, err = svc.ApplyCheckRun(ctx, "acme/app", 7, run(2, "lint", "a", "queued", ""))
		require.NoError(t, err)
		assert.Equal(t, 1, repo.count(TopicChecksChanged), "pending to pending on the same commit publishes nothing")
		_, err = svc.ApplyCheckRun(ctx, "acme/app", 7, run(3, "build", "b", "queued", ""))
		require.NoError(t, err)
		require.Equal(t, 2, repo.count(TopicChecksChanged), "pending to pending on a new commit announces the head")
		_, err = svc.ApplyCheckRun(ctx, "acme/app", 7, run(4, "lint", "b", "queued", ""))
		require.NoError(t, err)

		got, err = svc.ApplyCheckRun(ctx, "acme/app", 7, run(3, "build", "b", "completed", "failure"))
		require.NoError(t, err)
		assert.Equal(t, ChecksFailing, got.Checks)
		require.Equal(t, 3, repo.count(TopicChecksChanged))
		var ev ChecksChangedEvent
		raw, _ := json.Marshal(repo.of(TopicChecksChanged).Payload) //nolint:errcheck // marshalling plain test values cannot fail
		require.NoError(t, json.Unmarshal(raw, &ev))
		assert.Equal(t, ChecksChangedEvent{ID: got.ID, Repo: "acme/app", PRNumber: 7, Checks: "failing", HeadSHA: "b"}, ev)
	})

	t.Run("a stale delivery writes nothing", func(t *testing.T) {
		repo := newFakeRepo()
		svc := newTestService(repo)
		_, err := svc.ApplyCheckRun(ctx, "acme/app", 7, run(9, "build", "b", "completed", "success"))
		require.NoError(t, err)
		got, err := svc.ApplyCheckRun(ctx, "acme/app", 7, run(3, "build", "a", "completed", "failure"))
		require.NoError(t, err)
		assert.Equal(t, ChecksPassing, got.Checks)
		assert.Equal(t, 1, repo.checkWrites)
	})
}

func TestHandleCheckRun(t *testing.T) {
	ctx := context.Background()
	event := func(t *testing.T, payload any) eventbus.Event {
		t.Helper()
		raw, err := json.Marshal(payload)
		require.NoError(t, err)
		return eventbus.Event{Topic: "git.check_run", Payload: raw}
	}

	t.Run("a payload missing the run is fatal", func(t *testing.T) {
		svc := newTestService(newFakeRepo())
		err := HandleCheckRun(ctx, svc, event(t, map[string]any{"owner": "acme", "repo": "app", "run": map[string]any{"id": 1}}))
		assert.ErrorIs(t, err, apperrs.ErrFatal)
		err = HandleCheckRun(ctx, svc, eventbus.Event{Payload: []byte("{")})
		assert.ErrorIs(t, err, apperrs.ErrFatal)
	})

	t.Run("applies the run to each matched pull request, and none to none", func(t *testing.T) {
		repo := newFakeRepo()
		svc := newTestService(repo)
		payload := checkRunEvent{Owner: "acme", Repo: "app", Run: run(1, "build", "a", "queued", ""), PRNumbers: []int{7, 8}}
		require.NoError(t, HandleCheckRun(ctx, svc, event(t, payload)))
		payload.PRNumbers = nil
		require.NoError(t, HandleCheckRun(ctx, svc, event(t, payload)))
		assert.Equal(t, 2, repo.checkWrites)
		assert.Len(t, repo.reviews, 2)
	})
}

// A connected host's checks come whole, so a push with none yet clears the old commit's instead of passing on them.
func TestService_SetHeadChecks_AnnouncesAHeadThatHasNoChecksYet(t *testing.T) {
	repo := newFakeRepo()
	svc := newTestService(repo)
	const on = "acme@git.example.com/app"
	require.ErrorIs(t, svc.SetHeadChecks(t.Context(), on, 7, "", time.Now(), nil), apperrs.ErrInvalid)
	require.NoError(t, svc.SetHeadChecks(t.Context(), on, 7, "a", time.Now(), []CheckRun{run(9, "build", "a", "completed", "success")}))
	require.NoError(t, svc.SetHeadChecks(t.Context(), on, 7, "b", time.Now(), nil))
	require.Len(t, repo.outbox, 2)
	got, ok := repo.outbox[1].Payload.(ChecksChangedEvent)
	require.True(t, ok)
	assert.Equal(t, []string{"none", "b"}, []string{got.Checks, got.HeadSHA})
	require.NoError(t, svc.SetHeadChecks(t.Context(), on, 7, "b", time.Now(), nil))
	assert.Len(t, repo.outbox, 2, "the same answer again announces nothing")
}
