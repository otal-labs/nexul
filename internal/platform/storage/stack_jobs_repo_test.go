package storage

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/paging"
)

var jobsAt = time.Date(2026, 12, 1, 2, 0, 0, 0, time.UTC)

// unstorable is an event the outbox cannot take, so the write it is part of must leave nothing behind.
func unstorable() eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: "evt-unstorable", Topic: "acme.unstorable", Payload: make(chan int)}
}

func plainEvent(topic string) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: "evt-" + topic, Topic: topic, Payload: map[string]string{"from": topic}}
}

func newTestJob(id, stackID string, next *time.Time) *deploy.StackJob {
	return &deploy.StackJob{
		ID: id, StackID: stackID, Name: "Nightly " + id, Cron: "0 2 * * *", Timezone: "UTC", Service: "api", Command: "./tidy",
		Enabled: next != nil, NextRunAt: next, CreatedAt: jobsAt, UpdatedAt: jobsAt,
	}
}

// startRun stores a running run of jobID the way a due job starts one.
func startRun(t *testing.T, s *Store, jobID, runID string, at time.Time) *deploy.JobRun {
	t.Helper()
	var run *deploy.JobRun
	_, err := s.StackJobs.UpdateJob(t.Context(), jobID, func(j *deploy.StackJob, _ bool) (*deploy.JobRun, []eventbus.OutboxEvent, error) {
		run = &deploy.JobRun{ID: runID, StackID: j.StackID, JobID: j.ID, JobName: j.Name, Service: j.Service, Status: deploy.JobRunning, StartedAt: at}
		return run, nil, nil
	})
	require.NoError(t, err)
	return run
}

func finishRun(t *testing.T, s *Store, run *deploy.JobRun, output string, keep int, evts ...eventbus.OutboxEvent) {
	t.Helper()
	ended := run.StartedAt.Add(time.Second)
	done := *run
	done.Status, done.ExitCode, done.Output, done.DurationMS, done.EndedAt = deploy.JobSucceeded, new(0), output, 1000, &ended
	require.NoError(t, s.StackJobs.FinishRun(t.Context(), &done, keep, evts...))
}

func TestStackJobsRepo_CreateJob_RoundTripsWithItsEvent(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	seedStackForContainers(t, s, "shop")
	want := newTestJob("job-1", "shop", new(jobsAt.Add(time.Hour)))
	require.NoError(t, s.StackJobs.CreateJob(t.Context(), want, plainEvent("job.added")))

	got, err := s.StackJobs.GetJob(t.Context(), "job-1")
	require.NoError(t, err)
	assert.Equal(t, want, got)
	assert.Equal(t, []string{"job.added"}, outboxTopicsOf(t, s))
}

func TestStackJobsRepo_WritesThatAreRefusedLeaveTheJobAsItWas(t *testing.T) {
	t.Parallel()
	refused := errors.New("the caller said no")
	tests := []struct {
		name  string
		write func(t *testing.T, s *Store) error
		want  error
	}{
		{"a job of a stack that is gone", func(t *testing.T, s *Store) error {
			return s.StackJobs.CreateJob(t.Context(), newTestJob("job-2", "gone", nil))
		}, apperrs.ErrConflict},
		{"an id that is taken", func(t *testing.T, s *Store) error {
			return s.StackJobs.CreateJob(t.Context(), newTestJob("job-1", "shop", nil))
		}, apperrs.ErrConflict},
		{"a new job whose event cannot be kept", func(t *testing.T, s *Store) error {
			return s.StackJobs.CreateJob(t.Context(), newTestJob("job-2", "shop", nil), unstorable())
		}, nil},
		{"a change to a job that is gone", func(t *testing.T, s *Store) error {
			_, err := s.StackJobs.UpdateJob(t.Context(), "gone", func(*deploy.StackJob, bool) (*deploy.JobRun, []eventbus.OutboxEvent, error) {
				t.Error("there is no job to change")
				return nil, nil, nil
			})
			return err
		}, apperrs.ErrNotFound},
		{"a change its caller refuses", func(t *testing.T, s *Store) error {
			_, err := s.StackJobs.UpdateJob(t.Context(), "job-1", func(j *deploy.StackJob, _ bool) (*deploy.JobRun, []eventbus.OutboxEvent, error) {
				j.Name = "renamed"
				return nil, nil, refused
			})
			return err
		}, refused},
		{"a change that starts a run under an id that is taken", func(t *testing.T, s *Store) error {
			_, err := s.StackJobs.UpdateJob(t.Context(), "job-1", func(j *deploy.StackJob, _ bool) (*deploy.JobRun, []eventbus.OutboxEvent, error) {
				j.Name = "renamed"
				return &deploy.JobRun{ID: "run-1", StackID: "shop", JobID: "job-1", Status: deploy.JobRunning, StartedAt: jobsAt}, nil, nil
			})
			return err
		}, apperrs.ErrConflict},
		{"a change whose event cannot be kept", func(t *testing.T, s *Store) error {
			_, err := s.StackJobs.UpdateJob(t.Context(), "job-1", func(j *deploy.StackJob, _ bool) (*deploy.JobRun, []eventbus.OutboxEvent, error) {
				j.Name = "renamed"
				return nil, []eventbus.OutboxEvent{unstorable()}, nil
			})
			return err
		}, nil},
		{"removing a job that is gone", func(t *testing.T, s *Store) error {
			return s.StackJobs.DeleteJob(t.Context(), "gone", plainEvent("job.removed"))
		}, apperrs.ErrNotFound},
		{"removing a job whose event cannot be kept", func(t *testing.T, s *Store) error {
			return s.StackJobs.DeleteJob(t.Context(), "job-1", unstorable())
		}, nil},
		{"ending a run whose event cannot be kept", func(t *testing.T, s *Store) error {
			return s.StackJobs.FinishRun(t.Context(), &deploy.JobRun{ID: "run-1", JobID: "job-1", Status: deploy.JobFailed}, 5, unstorable())
		}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := newTestStore(t)
			seedStackForContainers(t, s, "shop")
			want := newTestJob("job-1", "shop", new(jobsAt))
			require.NoError(t, s.StackJobs.CreateJob(t.Context(), want))
			startRun(t, s, "job-1", "run-1", jobsAt)

			err := tt.write(t, s)

			require.Error(t, err)
			if tt.want != nil {
				require.ErrorIs(t, err, tt.want)
			}
			jobs, err := s.StackJobs.ListJobs(t.Context(), "shop")
			require.NoError(t, err)
			require.Len(t, jobs, 1)
			assert.Equal(t, want.Name, jobs[0].Name)
			require.NotNil(t, jobs[0].LastRun)
			assert.Equal(t, deploy.JobRunning, jobs[0].LastRun.Status)
			assert.Empty(t, outboxTopicsOf(t, s))
		})
	}
}

func TestStackJobsRepo_UpdateJob_SavesTheChangeAndSaysWhetherItRuns(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	seedStackForContainers(t, s, "shop")
	require.NoError(t, s.StackJobs.CreateJob(t.Context(), newTestJob("job-1", "shop", new(jobsAt))))
	var sawRunning []bool
	change := func(run *deploy.JobRun, err error) *deploy.StackJob {
		got, updateErr := s.StackJobs.UpdateJob(t.Context(), "job-1", func(j *deploy.StackJob, running bool) (*deploy.JobRun, []eventbus.OutboxEvent, error) {
			sawRunning = append(sawRunning, running)
			j.Name, j.Command, j.Enabled, j.NextRunAt = "Weekly", "./sweep", false, nil
			return run, nil, err
		})
		require.NoError(t, updateErr)
		return got
	}

	changed := change(&deploy.JobRun{ID: "run-1", StackID: "shop", JobID: "job-1", JobName: "Weekly", Service: "api", Status: deploy.JobRunning, StartedAt: jobsAt}, nil)
	stored, err := s.StackJobs.GetJob(t.Context(), "job-1")
	require.NoError(t, err)
	assert.Equal(t, changed, stored)
	assert.Equal(t, "Weekly", stored.Name)
	assert.False(t, stored.Enabled)
	assert.Nil(t, stored.NextRunAt)

	assert.Nil(t, change(nil, deploy.ErrJobUnchanged), "a change that turns out to be none is no failure")
	assert.Equal(t, []bool{false, true}, sawRunning)
}

func TestStackJobsRepo_ListJobs_CarriesEachJobsNewestRunOfItsOwnStackAlone(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	for _, id := range []string{"shop", "blog"} {
		seedStackForContainers(t, s, id)
	}
	for _, j := range []*deploy.StackJob{newTestJob("b", "shop", nil), newTestJob("a", "shop", nil), newTestJob("c", "blog", nil)} {
		require.NoError(t, s.StackJobs.CreateJob(t.Context(), j))
	}
	finishRun(t, s, startRun(t, s, "a", "old", jobsAt), "", 5)
	startRun(t, s, "a", "new", jobsAt.Add(time.Hour))
	startRun(t, s, "c", "other", jobsAt.Add(2*time.Hour))

	jobs, err := s.StackJobs.ListJobs(t.Context(), "shop")

	require.NoError(t, err)
	require.Len(t, jobs, 2)
	assert.Equal(t, "a", jobs[0].ID)
	require.NotNil(t, jobs[0].LastRun)
	assert.Equal(t, "new", jobs[0].LastRun.ID)
	assert.Equal(t, "b", jobs[1].ID)
	assert.Nil(t, jobs[1].LastRun, "a job that never ran has none")
}

func TestStackJobsRepo_DueJobs_AreTheEnabledOnesPastTheirTime(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	require.NoError(t, s.Workspaces.Create(t.Context(), newTestWorkspace("ws-old", "Old")))
	seedProject(t, s, "p-old", "ws-old", "OLD")
	seedStackForContainers(t, s, "shop")
	archived := newTestStack("attic")
	archived.Name, archived.Slug, archived.ProjectID = "attic", "attic", "p-old"
	require.NoError(t, s.Stacks.Create(t.Context(), archived))
	require.NoError(t, s.Workspaces.SetArchived(t.Context(), "ws-old", &jobsAt, jobsAt))

	_, ok, err := s.StackJobs.NextJobDue(t.Context(), jobsAt)
	require.NoError(t, err)
	assert.False(t, ok, "nothing is planned yet")

	off := newTestJob("off", "shop", new(jobsAt.Add(-time.Hour)))
	off.Enabled = false
	for _, j := range []*deploy.StackJob{
		off, newTestJob("now", "shop", new(jobsAt)), newTestJob("late", "attic", new(jobsAt.Add(-time.Minute))),
		newTestJob("later", "shop", new(jobsAt.Add(2*time.Hour))), newTestJob("soon", "shop", new(jobsAt.Add(time.Hour))),
	} {
		require.NoError(t, s.StackJobs.CreateJob(t.Context(), j))
	}

	due, err := s.StackJobs.DueJobs(t.Context(), jobsAt)
	require.NoError(t, err)
	require.Len(t, due, 2)
	assert.Equal(t, "late", due[0].ID)
	assert.True(t, due[0].WorkspaceArchived)
	assert.Equal(t, "now", due[1].ID)
	assert.False(t, due[1].WorkspaceArchived)
	next, ok, err := s.StackJobs.NextJobDue(t.Context(), jobsAt)
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, jobsAt.Add(time.Hour), next)
}

func TestStackJobsRepo_FinishRun_EndsARunOnceAndKeepsTheNewestOutputs(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	seedStackForContainers(t, s, "shop")
	require.NoError(t, s.StackJobs.CreateJob(t.Context(), newTestJob("job-1", "shop", nil)))
	require.NoError(t, s.StackJobs.CreateJob(t.Context(), newTestJob("job-2", "shop", nil)))
	finishRun(t, s, startRun(t, s, "job-2", "other", jobsAt.Add(-time.Hour)), "another job's", 2)
	for i, id := range []string{"run-1", "run-2", "run-3"} {
		finishRun(t, s, startRun(t, s, "job-1", id, jobsAt.Add(time.Duration(i)*time.Hour)), "output of "+id, 2, plainEvent(id))
	}
	late := &deploy.JobRun{ID: "run-3", JobID: "job-1", Status: deploy.JobFailed, Error: "lost"}
	require.NoError(t, s.StackJobs.FinishRun(t.Context(), late, 2, plainEvent("late")))

	outputs := map[string]string{}
	for _, id := range []string{"run-1", "run-2", "run-3", "other"} {
		run, err := s.StackJobs.GetRun(t.Context(), id)
		require.NoError(t, err)
		assert.Equal(t, deploy.JobSucceeded, run.Status, id)
		outputs[id] = run.Output
	}
	assert.Equal(t, map[string]string{"run-1": "", "run-2": "output of run-2", "run-3": "output of run-3", "other": "another job's"}, outputs)
	run, err := s.StackJobs.GetRun(t.Context(), "run-3")
	require.NoError(t, err)
	assert.Equal(t, new(0), run.ExitCode)
	assert.Equal(t, new(jobsAt.Add(2*time.Hour+time.Second)), run.EndedAt)
	assert.ElementsMatch(t, []string{"run-1", "run-2", "run-3"}, outboxTopicsOf(t, s), "a second end of a run says nothing")
	_, err = s.StackJobs.GetRun(t.Context(), "gone")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
}

func TestStackJobsRepo_ListRuns_PagesAStacksOrOneJobsRunsNewestFirst(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	for _, id := range []string{"shop", "blog"} {
		seedStackForContainers(t, s, id)
		require.NoError(t, s.StackJobs.CreateJob(t.Context(), newTestJob(id+"-a", id, nil)))
		require.NoError(t, s.StackJobs.CreateJob(t.Context(), newTestJob(id+"-b", id, nil)))
	}
	for i, run := range []struct{ job, id string }{{"shop-a", "1"}, {"shop-b", "2"}, {"blog-a", "3"}, {"shop-a", "4"}, {"shop-a", "5"}} {
		startRun(t, s, run.job, run.id, jobsAt.Add(time.Duration(i)*time.Minute))
	}
	tests := []struct {
		name, stack, job string
		w                paging.Window
		want             []string
		total            int
	}{
		{"a stack's", "shop", "", paging.Window{Limit: 10}, []string{"5", "4", "2", "1"}, 4},
		{"a stack's second page", "shop", "", paging.Window{Limit: 2, Offset: 2}, []string{"2", "1"}, 4},
		{"one job's", "shop", "shop-a", paging.Window{Limit: 2}, []string{"5", "4"}, 3},
		{"one job's last page", "shop", "shop-a", paging.Window{Limit: 2, Offset: 2}, []string{"1"}, 3},
		{"another stack's job", "shop", "blog-a", paging.Window{Limit: 10}, []string{}, 0},
	}
	for _, tt := range tests {
		runs, total, err := s.StackJobs.ListRuns(t.Context(), tt.stack, tt.job, tt.w)
		require.NoError(t, err, tt.name)
		got := []string{}
		for _, r := range runs {
			got = append(got, r.ID)
		}
		assert.Equal(t, tt.want, got, tt.name)
		assert.Equal(t, tt.total, total, tt.name)
	}
}

func TestStackJobsRepo_RunningRuns_AndWhatPruningLeaves(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	for _, id := range []string{"shop", "blog"} {
		seedStackForContainers(t, s, id)
		require.NoError(t, s.StackJobs.CreateJob(t.Context(), newTestJob(id, id, nil)))
	}
	finishRun(t, s, startRun(t, s, "shop", "done", jobsAt), "", 5)
	startRun(t, s, "blog", "old", jobsAt.Add(time.Minute))
	startRun(t, s, "shop", "new", jobsAt.Add(time.Hour))

	before, err := s.StackJobs.RunningBefore(t.Context(), jobsAt.Add(time.Hour))
	require.NoError(t, err)
	require.Len(t, before, 1, "one that starts at the moment itself is not before it")
	assert.Equal(t, "old", before[0].ID)
	of, err := s.StackJobs.RunningOf(t.Context(), "shop")
	require.NoError(t, err)
	assert.Equal(t, []string{"new"}, of)

	require.NoError(t, s.StackJobs.PruneRuns(t.Context(), jobsAt.Add(time.Minute)))
	_, err = s.StackJobs.GetRun(t.Context(), "done")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	_, err = s.StackJobs.GetRun(t.Context(), "old")
	require.NoError(t, err)

	require.NoError(t, s.StackJobs.DeleteJob(t.Context(), "shop", plainEvent("job.removed")))
	run, err := s.StackJobs.GetRun(t.Context(), "new")
	require.NoError(t, err)
	assert.Equal(t, "Nightly shop", run.JobName, "a removed job's runs keep its name")
	assert.Equal(t, []string{"job.removed"}, outboxTopicsOf(t, s))
}
