package pairing

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/harness"
)

func weekly(used float64, resets time.Duration, model string) []harness.UsageWindow {
	at := placementNow.Add(resets)
	return []harness.UsageWindow{{ID: "w", Label: "Weekly", UsedPercent: used, ResetsAt: &at, Model: model}}
}

func TestResolveRun_PassesOverAComputerWithNoUsageLeft(t *testing.T) {
	t.Parallel()
	spent := weekly(100, time.Hour, "")
	const line = "a has no Claude usage left (Weekly) until 2026-10-22 13:00 UTC"
	tests := []struct {
		name string
		// facts and live are what each computer's facts last had and what its T3 Code answers now.
		facts, live map[string][]harness.UsageWindow
		off         bool
		running     map[string]int
		req         RunRequest
		want        string
		passed      []string
	}{
		{name: "switched off it lands there as before", facts: map[string][]harness.UsageWindow{"a": spent}, live: map[string][]harness.UsageWindow{"a": spent}, off: true, want: "a"},
		{name: "the next computer takes it", facts: map[string][]harness.UsageWindow{"a": spent}, live: map[string][]harness.UsageWindow{"a": spent}, want: "b", passed: []string{line}},
		{name: "a limit that ran out since the facts were read is seen", live: map[string][]harness.UsageWindow{"a": spent}, req: RunRequest{Room: RoomRequired}, want: "b", passed: []string{line}},
		{name: "a limit that has reset leaves it free", facts: map[string][]harness.UsageWindow{"a": weekly(100, -time.Minute, "")}, want: "a"},
		{name: "a limit with room leaves it free", facts: map[string][]harness.UsageWindow{"a": weekly(99.4, time.Hour, "")}, want: "a"},
		{name: "a limit with no reset time leaves it free", facts: map[string][]harness.UsageWindow{"a": {{ID: "w", Label: "Weekly", UsedPercent: 100}}}, want: "a"},
		{name: "another model's limit leaves it free", facts: map[string][]harness.UsageWindow{"a": weekly(100, time.Hour, "Opus")}, req: RunRequest{Model: "sonnet"}, want: "a"},
		{name: "its own model's limit counts", facts: map[string][]harness.UsageWindow{"a": weekly(100, time.Hour, "Opus")}, live: map[string][]harness.UsageWindow{"a": weekly(100, time.Hour, "Opus")},
			req: RunRequest{Model: "opus"}, want: "b", passed: []string{line}},
		{name: "a queued run waits while every computer is spent", facts: map[string][]harness.UsageWindow{"a": spent, "b": spent}, live: map[string][]harness.UsageWindow{"a": spent, "b": spent},
			req: RunRequest{Room: RoomRequired}, passed: []string{line, "b has no Claude usage left (Weekly) until 2026-10-22 13:00 UTC"}},
		{name: "a pressed run with every computer spent starts on the first", facts: map[string][]harness.UsageWindow{"a": spent, "b": spent}, live: map[string][]harness.UsageWindow{"a": spent, "b": spent},
			req: RunRequest{Room: RoomPreferred}, want: "a", passed: []string{"b has no Claude usage left (Weekly) until 2026-10-22 13:00 UTC"}},
		{name: "a pressed run prefers a full computer to a spent one", facts: map[string][]harness.UsageWindow{"a": spent}, live: map[string][]harness.UsageWindow{"a": spent}, running: map[string]int{"b": 1},
			req: RunRequest{Room: RoomPreferred}, want: "b", passed: []string{line}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newPlacementFixture(t)
			for _, id := range []string{"a", "b"} {
				f.add(t, id, func(c *Computer) {
					c.SkipWhenSpent = !tt.off
					c.Facts.Providers[0].Usage = tt.facts[id]
				})
			}
			f.repo.running = tt.running
			f.exch.ListProvidersFn = func(_ context.Context, s harness.Session) ([]harness.Provider, error) {
				return []harness.Provider{{ID: "claude", Driver: "claude", Name: "Claude", Usage: tt.live[s.ComputerID]}}, nil
			}
			req := tt.req
			req.UserID, req.ProjectID = "u1", "proj-1"

			target, err := f.svc.ResolveRun(t.Context(), req)

			var got []PassOver
			if tt.want == "" {
				var nc *NotConfiguredError
				require.ErrorAs(t, err, &nc)
				assert.Equal(t, ReasonNoComputerReady, nc.Reason)
				got = nc.PassedOver
			}
			if tt.want != "" {
				require.NoError(t, err)
				assert.Equal(t, tt.want, target.Computer.ID)
				got = target.PassedOver
			}
			var passed []string
			for _, p := range got {
				passed = append(passed, p.Text)
			}
			assert.Equal(t, tt.passed, passed)
		})
	}
}

func TestSpent_OnASharedComputerNamesNeitherTheLimitNorItsReset(t *testing.T) {
	t.Parallel()
	f := newPlacementFixture(t)
	f.add(t, "a", func(c *Computer) { c.SkipWhenSpent, c.Facts.Providers[0].Usage = true, weekly(100, time.Hour, "") })
	c := f.repo.computers["a"]

	m := f.svc.spent(&plan{req: RunRequest{UserID: "u2"}}, c, c.Facts.Providers[0])

	require.NotNil(t, m)
	assert.Equal(t, "a has no Claude usage left", m.pass.Text)
}

func TestResolveRun_ALimitThatRanOutIsStoredOnce(t *testing.T) {
	t.Parallel()
	f := newPlacementFixture(t)
	f.add(t, "a", func(c *Computer) { c.SkipWhenSpent = true })
	f.exch.ListProvidersFn = func(context.Context, harness.Session) ([]harness.Provider, error) {
		return []harness.Provider{{ID: "claude", Driver: "claude", Name: "Claude", Usage: weekly(100, time.Hour, "")}}, nil
	}
	f.exch.ListProjectsFn = func(context.Context, harness.Session) ([]harness.Project, error) {
		return []harness.Project{{ID: "t3-app-a", Repository: "github.com/acme/app"}}, nil
	}

	for range 3 {
		_, err := f.svc.ResolveRun(t.Context(), RunRequest{UserID: "u1", ProjectID: "proj-1", Room: RoomRequired})
		require.Error(t, err)
	}

	assert.Equal(t, weekly(100, time.Hour, ""), f.repo.computers["a"].Facts.Providers[0].Usage)
	assert.Equal(t, 1, f.repo.factWrites, "a write tells the queue to look again, so one that changes nothing would never let it rest")
}

func TestResolveRun_AQueuedRunAsksASpentComputerAgainEveryQuarterHour(t *testing.T) {
	t.Parallel()
	f := newPlacementFixture(t)
	now := placementNow
	f.svc.now = func() time.Time { return now }
	f.add(t, "a", func(c *Computer) { c.SkipWhenSpent = true })
	left, asked := 100.0, 0
	f.exch.ListProvidersFn = func(context.Context, harness.Session) ([]harness.Provider, error) {
		asked++
		return []harness.Provider{{ID: "claude", Driver: "claude", Name: "Claude", Usage: weekly(left, 48*time.Hour, "")}}, nil
	}
	f.exch.ListProjectsFn = func(context.Context, harness.Session) ([]harness.Project, error) {
		return []harness.Project{{ID: "t3-app-a", Repository: "github.com/acme/app"}}, nil
	}
	resolve := func() error {
		_, err := f.svc.ResolveRun(t.Context(), RunRequest{UserID: "u1", ProjectID: "proj-1", Room: RoomRequired})
		return err
	}
	require.Error(t, resolve())
	first := asked

	for range 14 {
		now = now.Add(time.Minute)
		require.Error(t, resolve())
	}
	assert.Equal(t, first, asked, "a retry every minute asks nothing")
	left = 3
	now = now.Add(time.Minute)

	require.NoError(t, resolve(), "a limit that lifted before its time is seen")
}

func TestListProviders_StoresALimitThatLiftedSoWaitingRunsLookAgain(t *testing.T) {
	t.Parallel()
	f := newPlacementFixture(t)
	f.add(t, "a", func(c *Computer) { c.Facts.Providers[0].Usage = weekly(100, time.Hour, "") })
	f.exch.ListProvidersFn = func(context.Context, harness.Session) ([]harness.Provider, error) {
		return []harness.Provider{{ID: "claude", Driver: "claude", Name: "Claude", Usage: weekly(2, time.Hour, "")}}, nil
	}
	f.exch.ListProjectsFn = func(context.Context, harness.Session) ([]harness.Project, error) { return nil, nil }

	for range 2 {
		_, err := f.svc.ListProviders(t.Context(), "u1", "a")
		require.NoError(t, err)
	}

	assert.Equal(t, weekly(2, time.Hour, ""), f.repo.computers["a"].Facts.Providers[0].Usage)
	assert.Equal(t, 1, f.repo.factWrites)
}

func TestSkipWhenSpent_OnlyOnYourOwnComputerAndWakesTheQueue(t *testing.T) {
	t.Parallel()
	bus := &fakeBus{}
	f := newPlacementFixture(t)
	f.svc.bus = bus
	f.add(t, "a", nil)

	_, err := f.svc.UpdateComputer(t.Context(), "u2", "a", ComputerPatch{SkipWhenSpent: new(true)})
	require.Error(t, err)
	c, err := f.svc.UpdateComputer(t.Context(), "u1", "a", ComputerPatch{SkipWhenSpent: new(true)})
	require.NoError(t, err)

	assert.True(t, c.SkipWhenSpent)
	assert.True(t, f.repo.computers["a"].SkipWhenSpent)
	assert.Equal(t, []PlacementChangedEvent{{UserID: "u1", MembersOnly: true}}, bus.placements)
}
