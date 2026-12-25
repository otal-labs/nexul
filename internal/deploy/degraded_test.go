package deploy

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

// fakeDegradedRepo is an in-memory DegradedRepo of one machine's stacks that keeps the outbox rows it was handed.
type fakeDegradedRepo struct {
	mu      sync.Mutex
	rows    []*Degraded
	outbox  []eventbus.OutboxEvent
	openErr error
}

func (f *fakeDegradedRepo) Open(_ context.Context, d *Degraded, evts ...eventbus.OutboxEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.openErr != nil {
		return f.openErr
	}
	for _, r := range f.rows {
		if r.StackID == d.StackID && r.Container == d.Container && r.EndedAt == nil {
			return apperrs.ErrConflict
		}
	}
	cp := *d
	f.rows, f.outbox = append(f.rows, &cp), append(f.outbox, evts...)
	return nil
}

func (f *fakeDegradedRepo) SetOutput(_ context.Context, id, output string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.rows {
		if r.ID == id {
			r.Output = output
		}
	}
	return nil
}

func (f *fakeDegradedRepo) Close(_ context.Context, id string, endedAt time.Time, by string, evts ...eventbus.OutboxEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.rows {
		if r.ID == id && r.EndedAt == nil {
			r.EndedAt, r.EndedBy = &endedAt, by
			f.outbox = append(f.outbox, evts...)
			return nil
		}
	}
	return apperrs.ErrNotFound
}

func (f *fakeDegradedRepo) ListOpenByStack(context.Context, string) ([]*Degraded, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []*Degraded
	for _, r := range f.rows {
		if r.EndedAt == nil {
			cp := *r
			out = append(out, &cp)
		}
	}
	return out, nil
}

func (f *fakeDegradedRepo) ListOpenByMachine(ctx context.Context, _ string) ([]*Degraded, error) {
	return f.ListOpenByStack(ctx, "")
}

func (f *fakeDegradedRepo) open() *Degraded {
	open, _ := f.ListOpenByStack(context.Background(), "") //nolint:errcheck // the in-memory fake never fails
	if len(open) == 0 {
		return nil
	}
	return open[0]
}

func (f *fakeDegradedRepo) events(t *testing.T, topic string) []DegradedEvent {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []DegradedEvent
	for _, e := range f.outbox {
		if e.Topic == topic {
			out = append(out, e.Payload.(DegradedEvent))
		}
	}
	return out
}

type degradedEnv struct {
	*outageEnv
	degradedRepo *fakeDegradedRepo
	started      time.Time
}

// newDegradedEnv is the outage env on the test's clock with degraded episodes wired; its container started a while ago.
func newDegradedEnv(t *testing.T) *degradedEnv {
	t.Helper()
	env := &degradedEnv{outageEnv: newOutageEnv(t), degradedRepo: &fakeDegradedRepo{}, started: time.Now().Add(-time.Hour)}
	env.svc.now = time.Now
	env.svc.SetDegradedRepo(env.degradedRepo)
	return env
}

// report is what the runner says of the running container at this moment.
func (e *degradedEnv) report(health string, lasted time.Duration) containerState {
	st := webState(snapshotRunning, 0, 0)
	st.UpMS, st.Health, st.HealthMS = time.Since(e.started).Milliseconds(), health, lasted.Milliseconds()
	return st
}

func (e *degradedEnv) says(t *testing.T, st containerState) {
	t.Helper()
	require.NoError(t, e.settle(t, st))
}

// whole is a report of everything the machine has, in the frames given.
func (e *degradedEnv) whole(t *testing.T, frames ...[]containerState) {
	t.Helper()
	for i, states := range frames {
		require.NoError(t, e.svc.HandleContainerStates(t.Context(), busEvent(t, TopicRunnerContainerStates,
			containerStates{Machine: outageMachine, States: states, Step: i + 1, Total: len(frames)})))
	}
}

// degradedStory is a container as the story leaves it: its health and since when, whether it should read degraded, and how many
// episodes that made.
type degradedStory struct {
	*degradedEnv
	health   string
	since    time.Time
	degraded bool
	episodes int
}

func (d *degradedStory) happens(t *testing.T, what string) {
	t.Helper()
	switch what {
	case "turns unhealthy", "turns healthy":
		if next := strings.TrimPrefix(what, "turns "); next != d.health {
			d.health, d.since = next, time.Now()
			d.says(t, d.report(next, 0))
		}
		return
	case "is reported again":
		d.whole(t, []containerState{d.report(d.health, time.Since(d.since))})
		return
	case "crashes":
		d.handle(t, dockerEvent(containerDie, 1))
	case "is stopped":
		d.handle(t, dockerEvent(containerKill, 0))
		d.handle(t, dockerEvent(containerDie, 137))
	case "starts":
		d.handle(t, dockerEvent(containerStart, 0))
		d.started = time.Now()
	}
	d.health, d.since, d.degraded = "starting", time.Now(), false
}

// wrong lets wait pass and says how what the server holds differs from what the container has been, "" when it does not.
func (d *degradedStory) wrong(wait time.Duration) string {
	time.Sleep(wait)
	synctest.Wait()
	if lasted := time.Since(d.since); d.health == healthUnhealthy && !d.degraded && lasted >= degradedAfter {
		d.degraded, d.episodes = true, d.episodes+1
	}
	if d.health == healthHealthy && time.Since(d.since) >= outageSteady {
		d.degraded = false
	}
	open := d.degradedRepo.open() != nil
	if open != d.degraded {
		return fmt.Sprintf("it reads degraded=%v, and is %v", open, d.degraded)
	}
	if open && d.repo.openCount(outageStack) > 0 {
		return "it reads both down and degraded"
	}
	return ""
}

// A container reads degraded from two minutes unhealthy until it has been healthy for a minute or its process is gone, never
// beside its outage, and each episode is told once at each end, however often its health changes and however often it is reported.
func TestDegraded_IsOpenExactlyWhileTheContainerRunsUnhealthy(t *testing.T) {
	type step struct {
		what string
		wait time.Duration
	}
	rapid.Check(t, func(rt *rapid.T) {
		var steps []step
		up := true
		for range rapid.IntRange(1, 14).Draw(rt, "steps") {
			can := []string{"starts"}
			if up {
				can = []string{"turns unhealthy", "turns unhealthy", "turns healthy", "is reported again", "crashes", "is stopped"}
			}
			what := rapid.SampledFrom(can).Draw(rt, "what")
			up = what != "crashes" && what != "is stopped"
			steps = append(steps, step{what, time.Duration(rapid.SampledFrom([]int{1, 20, 59, 61, 119, 121, 300}).Draw(rt, "seconds after")) * time.Second})
		}
		wrong := ""
		synctest.Test(t, func(t *testing.T) {
			story := &degradedStory{degradedEnv: newDegradedEnv(t), health: healthHealthy, since: time.Now()}
			for i, s := range steps {
				story.happens(t, s.what)
				if wrong = story.wrong(s.wait); wrong != "" {
					wrong = fmt.Sprintf("after step %d (%s, then %s) %s", i+1, s.what, s.wait, wrong)
					return
				}
			}
			if told := len(story.degradedRepo.events(t, TopicDegradedStarted)); told != story.episodes {
				wrong = fmt.Sprintf("%d episodes were told as %d", story.episodes, told)
			}
		})
		if wrong != "" {
			rt.Fatal(wrong)
		}
	})
}

func TestDegraded_TheEpisodeSaysSinceWhenWhyAndHowItEnded(t *testing.T) {
	ends := map[string]func(t *testing.T, env *degradedEnv){
		DegradedHealthy: func(t *testing.T, env *degradedEnv) {
			env.says(t, env.report(healthHealthy, 0))
			time.Sleep(outageSteady)
			synctest.Wait()
		},
		DegradedCrashed: func(t *testing.T, env *degradedEnv) { env.handle(t, dockerEvent(containerDie, 1)) },
		DegradedStopped: func(t *testing.T, env *degradedEnv) {
			env.handle(t, dockerEvent(containerStop, 0))
			env.handle(t, dockerEvent(containerDie, 143))
		},
		DegradedReplaced: func(t *testing.T, env *degradedEnv) {
			seedDeploy(t, env.deploys, &Deploy{ID: "d1", StackID: outageStack, Status: StatusRunning})
			env.handle(t, dockerEvent(containerDie, 143))
		},
	}
	for by, end := range ends {
		t.Run(by, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				env := newDegradedEnv(t)
				turned := time.Now().UTC().Truncate(time.Second)
				st := env.report(healthUnhealthy, 0)
				st.HealthOutput = "curl: (7) Failed to connect to localhost"
				env.says(t, st)
				time.Sleep(degradedAfter)
				synctest.Wait()
				open := env.degradedRepo.open()
				require.NotNil(t, open)
				assert.Equal(t, "curl: (7) Failed to connect to localhost", open.Output)

				end(t, env)

				require.Nil(t, env.degradedRepo.open())
				started, ended := env.degradedRepo.events(t, TopicDegradedStarted), env.degradedRepo.events(t, TopicDegradedEnded)
				require.Len(t, started, 1)
				require.Len(t, ended, 1)
				assert.Equal(t, DegradedEvent{
					WorkspaceID: "ws-1", ProjectID: "proj-1", StackID: outageStack, StackName: "api", Service: "web", Container: "api-web-1",
					Machine: outageMachine, EpisodeID: open.ID, StartedAt: turned,
				}, started[0])
				assert.Equal(t, by, ended[0].EndedBy)
				assert.Equal(t, open.ID, ended[0].EpisodeID)
			})
		})
	}
}

// TestDegraded_WhatADeployLeavesRunningIsReadFromTheReportAfterIt: Docker tells of a change of health once, and a swap ends by
// renaming, so neither the deploy's result nor an event says which container of a name is unhealthy now.
func TestDegraded_WhatADeployLeavesRunningIsReadFromTheReportAfterIt(t *testing.T) {
	deploys := func(t *testing.T, env *degradedEnv, id string) (ends func(status string)) {
		t.Helper()
		seedDeploy(t, env.deploys, &Deploy{ID: id, StackID: outageStack, Status: StatusRunning, CreatedAt: at(0), UpdatedAt: at(0)})
		return func(status string) {
			require.NoError(t, env.svc.HandleStatusChanged(t.Context(), busEvent(t, TopicDeployStatusChanged, DeployStatusChangedEvent{ID: id, Status: status})))
		}
	}
	t.Run("one that turned unhealthy just before the deploy came up is told of", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			env := newDegradedEnv(t)
			end := deploys(t, env, "d1")
			env.says(t, env.report(healthUnhealthy, 0))
			time.Sleep(30 * time.Second)
			synctest.Wait()
			end("healthy")
			env.whole(t, []containerState{env.report(healthUnhealthy, 30*time.Second)})
			time.Sleep(degradedAfter)
			synctest.Wait()
			assert.NotNil(t, env.degradedRepo.open())
		})
	})
	t.Run("nothing opens while the deploy runs, and a failed one that left it unhealthy is told of", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			env := newDegradedEnv(t)
			end := deploys(t, env, "d1")
			env.says(t, env.report(healthUnhealthy, 0))
			time.Sleep(2 * degradedAfter)
			synctest.Wait()
			assert.Nil(t, env.degradedRepo.open())
			end("failed")
			time.Sleep(degradedAfter)
			synctest.Wait()
			assert.NotNil(t, env.degradedRepo.open())
		})
	})
	unhealthy := func(t *testing.T) *degradedEnv {
		env := newDegradedEnv(t)
		env.says(t, env.report(healthUnhealthy, 0))
		time.Sleep(degradedAfter + time.Hour)
		synctest.Wait()
		require.NotNil(t, env.degradedRepo.open())
		return env
	}
	t.Run("an open episode of a container the deploy left alone stays open", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			env := unhealthy(t)
			deploys(t, env, "d1")("healthy")
			env.whole(t, []containerState{env.report(healthUnhealthy, 5*time.Second)})
			assert.NotNil(t, env.degradedRepo.open())
			assert.Empty(t, env.degradedRepo.events(t, TopicDegradedEnded))
		})
	})
	t.Run("one the deploy swapped is replaced at once, and the new one starts from its own health", func(t *testing.T) {
		for _, health := range []string{healthHealthy, healthUnhealthy} {
			synctest.Test(t, func(t *testing.T) {
				env := unhealthy(t)
				deploys(t, env, "d1")("healthy")
				env.started = time.Now().Add(-10 * time.Second)
				env.whole(t, []containerState{env.report(health, 0)})
				ended := env.degradedRepo.events(t, TopicDegradedEnded)
				require.Len(t, ended, 1, health)
				assert.Equal(t, DegradedReplaced, ended[0].EndedBy)
				time.Sleep(degradedAfter)
				synctest.Wait()
				assert.Equal(t, health == healthUnhealthy, env.degradedRepo.open() != nil, health)
			})
		}
	})
	t.Run("a wait for the container that was swapped away ends with it", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			env := newDegradedEnv(t)
			end := deploys(t, env, "d1")
			env.says(t, env.report(healthUnhealthy, 0))
			end("healthy")
			env.started = time.Now()
			env.whole(t, []containerState{env.report(healthHealthy, 0)})
			time.Sleep(2 * degradedAfter)
			synctest.Wait()
			assert.Empty(t, env.degradedRepo.rows)
		})
	})
}

// TestDegraded_AfterAGapTheMachinesReportSettlesIt: a restarted server lost its waits, and a runner that was away missed events.
func TestDegraded_AfterAGapTheMachinesReportSettlesIt(t *testing.T) {
	other := containerState{Container: "redis", State: snapshotRunning}
	unhealthy := func(t *testing.T) *degradedEnv {
		env := newDegradedEnv(t)
		env.says(t, env.report(healthUnhealthy, 0))
		time.Sleep(degradedAfter)
		synctest.Wait()
		require.NotNil(t, env.degradedRepo.open())
		return env
	}
	t.Run("one unhealthy for longer than the wait opens at once, from when it turned", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			env := newDegradedEnv(t)
			turned := time.Now().Add(-10 * time.Minute).UTC()
			env.whole(t, []containerState{env.report(healthUnhealthy, 10*time.Minute)})
			synctest.Wait()
			require.NotNil(t, env.degradedRepo.open())
			assert.Equal(t, turned, env.degradedRepo.open().StartedAt)
		})
	})
	t.Run("a runner that is away opens nothing, and its next report does", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			env, online := newDegradedEnv(t), false
			env.svc.SetMachineOnline(func(string) bool { return online })
			env.says(t, env.report(healthUnhealthy, 0))
			time.Sleep(degradedAfter)
			synctest.Wait()
			assert.Nil(t, env.degradedRepo.open(), "it may be healthy by now")
			online = true
			env.whole(t, []containerState{env.report(healthUnhealthy, 3*time.Minute)})
			synctest.Wait()
			assert.NotNil(t, env.degradedRepo.open())
		})
	})
	t.Run("a container the whole report leaves out is gone, one missing from a frame is not", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			env := unhealthy(t)
			env.whole(t, []containerState{env.report(healthUnhealthy, time.Hour)}, []containerState{other})
			env.says(t, other)
			assert.NotNil(t, env.degradedRepo.open())
			env.whole(t, []containerState{other}, []containerState{other})
			assert.Nil(t, env.degradedRepo.open())
			assert.Equal(t, DegradedStopped, env.degradedRepo.events(t, TopicDegradedEnded)[0].EndedBy)
		})
	})
	t.Run("a container gone before its episode opened never opens one", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			env := newDegradedEnv(t)
			env.says(t, env.report(healthUnhealthy, 0))
			env.whole(t, []containerState{other})
			time.Sleep(2 * degradedAfter)
			synctest.Wait()
			assert.Empty(t, env.degradedRepo.rows)
		})
	})
	t.Run("a report read before the container's death opens nothing after it", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			env := newDegradedEnv(t)
			late := env.report(healthUnhealthy, 0)
			env.handle(t, dockerEvent(containerStop, 0))
			env.handle(t, dockerEvent(containerDie, 143))
			time.Sleep(time.Second)
			synctest.Wait()
			env.says(t, late)
			time.Sleep(2 * degradedAfter)
			synctest.Wait()
			assert.Empty(t, env.degradedRepo.rows)
		})
	})
	t.Run("a failed write is tried again", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			env := newDegradedEnv(t)
			env.degradedRepo.openErr = fmt.Errorf("disk full")
			env.says(t, env.report(healthUnhealthy, 0))
			time.Sleep(degradedAfter)
			synctest.Wait()
			env.degradedRepo.mu.Lock()
			env.degradedRepo.openErr = nil
			env.degradedRepo.mu.Unlock()
			time.Sleep(degradedAfter)
			synctest.Wait()
			assert.NotNil(t, env.degradedRepo.open())
		})
	})
}

// TestMaskHealthOutput_KeepsNothingOfAContainerItKnowsNoStackFor: an event that can't be handled is stored as it came, so what
// could not be masked is dropped before it is one.
func TestMaskHealthOutput_KeepsNothingOfAContainerItKnowsNoStackFor(t *testing.T) {
	env := newOutageEnv(t)
	env.stacks.stored[outageStack].Env = map[string]string{"KEY": "s3cr3t-value-of-acme"}
	assert.Equal(t, "key •••• refused", env.svc.MaskHealthOutput(t.Context(), outageMachine, "api", "api-web-1", "key s3cr3t-value-of-acme\nrefused"))
	assert.Empty(t, env.svc.MaskHealthOutput(t.Context(), outageMachine, "unrelated", "unrelated-db-1", "password hunter2"))
	env.svc.stacks = failingSlug{env.stacks}
	assert.Empty(t, env.svc.MaskHealthOutput(t.Context(), outageMachine, "api", "api-web-1", "key s3cr3t-value-of-acme"))
}

func TestHealthOutput_HidesTheStacksValuesEvenOneCutShort(t *testing.T) {
	stack := &Stack{Env: map[string]string{"KEY": "s3cr3t-value-of-acme", "PEM": "-----BEGIN-----\nabcdefghij\nklmnopqrst\n-----END-----"}}
	for _, tt := range []struct{ name, text, want string }{
		{"a value", "GET /?key=s3cr3t-value-of-acme failed\n", "GET /?key=•••• failed"},
		{"a value the runner cut", "GET /?key=s3cr3t-val", "GET /?key="},
		{"a value of several lines, cut", "bad key -----BEGIN-----\nabcdefghij\nklmn", "bad key"},
		{"a long text", strings.Repeat("a", healthOutputRunes+1), strings.Repeat("a", healthOutputRunes) + "…"},
	} {
		assert.Equal(t, tt.want, healthOutput(stack, tt.text), tt.name)
	}
	assert.Empty(t, healthOutput(&Stack{EnvLost: true}, "s3cr3t"), "values that can't be read can't be hidden")
}
