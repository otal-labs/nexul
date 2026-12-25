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

// headsAt answers every pull request with one commit, or fails.
type headsAt struct {
	sha string
	err error
}

func (h headsAt) Head(context.Context, string, int) (string, error) { return h.sha, h.err }

// GitHub tells of a commit's run when it ends, which may be after the push that left it behind, and may tell of the new
// head's first run before the push itself.
func TestService_ApplyCheckRun_OnAnotherCommitThanTheHead_AsksTheHostWhichIsNow(t *testing.T) {
	for name, tc := range map[string]struct {
		host    headsAt
		head    string
		refused bool
	}{
		"a run of a commit pushed over changes nothing":  {host: headsAt{sha: "b"}, head: "b"},
		"a run of the newest commit moves the head":      {host: headsAt{sha: "c"}, head: "c"},
		"a host that is down is asked again":             {host: headsAt{err: errors.New("502")}, head: "b", refused: true},
		"a host that shows nothing leaves it to the run": {host: headsAt{err: apperrs.ErrNotFound}, head: "c"},
	} {
		t.Run(name, func(t *testing.T) {
			repo := newFakeRepo()
			svc := newTestService(repo)
			svc.SetHeads(tc.host)
			require.NoError(t, svc.ApplyPRPushed(t.Context(), "acme/app", 7, HeadMove{SHA: "b", Before: "a", At: time.Unix(10, 0)}))
			got, err := svc.ApplyCheckRun(t.Context(), "acme/app", 7, run(9, "build", "c", "completed", "success"))
			assert.Equal(t, tc.refused, err != nil)
			assert.Equal(t, tc.head, repo.heads[got.ID])
			assert.Equal(t, tc.head == "c", got.Checks == ChecksPassing)
		})
	}
}

// A check run moves the head and says no time, so a push from before it that is told again looks newer than what is kept.
func TestService_ApplyPRPushed_FromAnotherCommitThanTheHead_AsksTheHostWhichIsNow(t *testing.T) {
	for name, tc := range map[string]struct {
		host headsAt
		head string
	}{
		"told again after the head moved on": {headsAt{sha: "h3"}, "h3"},
		"a newer push still missing":         {headsAt{sha: "h4"}, "h4"},
		"the push is the newest":             {headsAt{sha: "h2"}, "h2"},
		"a host that has not caught up":      {headsAt{sha: "h1"}, "h2"},
		"a host that does not answer":        {headsAt{err: errors.New("502")}, "h2"},
	} {
		t.Run(name, func(t *testing.T) {
			repo := newFakeRepo()
			svc := newTestService(repo)
			require.NoError(t, svc.ApplyPRPushed(t.Context(), "acme/app", 7, HeadMove{SHA: "h1", Before: "h0", At: time.Unix(10, 0)}))
			got, err := svc.ApplyCheckRun(t.Context(), "acme/app", 7, run(9, "build", "h3", "completed", "failure"))
			require.NoError(t, err)
			svc.SetHeads(tc.host)
			require.NoError(t, svc.ApplyPRPushed(t.Context(), "acme/app", 7, HeadMove{SHA: "h2", Before: "h1", At: time.Unix(20, 0)}))
			assert.Equal(t, tc.head, repo.heads[got.ID])
			assert.Equal(t, tc.head == "h3", checkState(repo.reviews[got.ID].CheckRuns) == ChecksFailing, "the failure stays with its commit alone")
		})
	}
}
