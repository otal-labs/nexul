package automations

import (
	"context"
	"testing"
	"testing/synctest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

func waitingDryRun(id, hostID string) *dryRunJob {
	return &dryRunJob{spec: DryRunJob{ID: id, AutomationID: "a1"}, tokenHash: "hash-" + id, hostID: hostID, taken: make(chan struct{}), done: make(chan dryRunEnd, 1)}
}

type shownAs string

func (s shownAs) Shown(context.Context, string, []string, LogEvent) ([]byte, bool, error) {
	return []byte(s), true, nil
}

// TestDryRun_AnEventTheCallerIsShownLessOfIsNotForThem: the code can print what it is handed, so an event whose creator is
// shown a quote the caller is not is neither offered nor taken.
func TestDryRun_AnEventTheCallerIsShownLessOfIsNotForThem(t *testing.T) {
	a := &Automation{ID: "a1", WorkspaceID: "ws-1", CreatedBy: "alice"}
	for shown, want := range map[string]bool{
		`{"message":{"id":"m1","body":"Agreed"}}`:                      false,
		`{"message":{"anchor":"the quote","body":"Agreed","id":"m1"}}`: true,
	} {
		s := &DryRunService{DryRunDeps: DryRunDeps{
			Audience:    shownAs(`{"message":{"id":"m1","body":"Agreed","anchor":"the quote"}}`),
			CallerShown: func(context.Context, LogEvent) ([]byte, bool, error) { return []byte(shown), true, nil },
		}}
		got, err := s.showsBoth(t.Context(), a, &LogEvent{Topic: "chat.message_created", Payload: []byte(`{}`)})
		require.NoError(t, err)
		assert.Equal(t, want, got, shown)
	}
}

func newDryRunJobs() *dryRunJobs { return &dryRunJobs{live: map[string]*dryRunJob{}} }

func TestDryRunJobs_AHostTakesTwoAtOnceAndEachOnce(t *testing.T) {
	jobs, host := newDryRunJobs(), &Host{ID: "h1", Name: "jobs"}
	require.NoError(t, jobs.add(waitingDryRun("d1", "h1")))
	require.NoError(t, jobs.add(waitingDryRun("d2", "h1")))
	require.ErrorIs(t, jobs.add(waitingDryRun("d3", "h1")), apperrs.ErrConflict)
	require.NoError(t, jobs.add(waitingDryRun("d4", "h2")), "another host has its own two")

	assert.Empty(t, jobs.automationOf("hash-d1"), "its token works only once a host has it")
	assert.Len(t, jobs.take(host, true), 2)
	assert.Empty(t, jobs.take(host, true))
	assert.Equal(t, "a1", jobs.automationOf("hash-d1"))
	assert.False(t, jobs.finish("h2", "d1", DryRunReport{}), "another host reports nothing for this one")

	jobs.remove("d1")
	assert.Empty(t, jobs.automationOf("hash-d1"))
	assert.NoError(t, jobs.add(waitingDryRun("d3", "h1")))
}

func TestDryRunJob_WaitEndsWithoutAReport(t *testing.T) {
	ends := func(during func(jobs *dryRunJobs)) string {
		var got error
		synctest.Test(t, func(t *testing.T) {
			jobs, job := newDryRunJobs(), waitingDryRun("d1", "h1")
			require.NoError(t, jobs.add(job))
			during(jobs)
			_, got = job.wait(context.Background(), "jobs")
		})
		require.ErrorIs(t, got, apperrs.ErrConflict)
		return got.Error()
	}
	host := &Host{ID: "h1", Name: "jobs", Machine: "edge-box"}
	assert.Contains(t, ends(func(*dryRunJobs) {}), "did not fetch the dry run")
	assert.Contains(t, ends(func(j *dryRunJobs) { j.take(host, true) }), "did not answer the dry run")
	assert.Contains(t, ends(func(j *dryRunJobs) { j.take(host, false) }), "older than dry runs; update Nexul on edge-box")
}
