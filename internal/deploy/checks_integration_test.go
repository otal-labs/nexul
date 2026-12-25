package deploy_test

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
)

// checkRoutes routes app.example.com to the seeded stack's one container, as an exposure does, until unexposed.
type checkRoutes struct{ unexposed bool }

func (r *checkRoutes) Routes(context.Context) ([]deploy.RequestRoute, error) {
	if r.unexposed {
		return nil, nil
	}
	return []deploy.RequestRoute{{Router: "nexul-e1", Hostname: "app.example.com", ContainerID: "c-web"}}, nil
}

func (*checkRoutes) TunnelCounts(context.Context, string, []string, time.Time, time.Time) ([]deploy.HostMinute, error) {
	return nil, nil
}

// checkRig is the seeded stack svc-1 with one exposed container, a clock the test moves, and a prober that answers
// whatever the test queued.
type checkRig struct {
	store   *storage.Store
	svc     *deploy.Service
	now     time.Time
	answers []deploy.ProbeResult
	probed  []string
	routes  *checkRoutes
}

func newCheckRig(t *testing.T, store *storage.Store) *checkRig {
	t.Helper()
	rig := &checkRig{store: store, now: time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC), routes: &checkRoutes{}}
	rig.svc = newService(t, store)
	deploy.SetClock(rig.svc, func() time.Time { return rig.now })
	rig.svc.SetRequestCounts(rig.routes, store.RequestMinutes)
	rig.svc.SetChecks(store.StackChecks, func(_ context.Context, url string) deploy.ProbeResult {
		rig.probed = append(rig.probed, url)
		r := rig.answers[0]
		rig.answers = rig.answers[1:]
		return r
	}, func(context.Context) (string, error) { return "https://nexul.example.com", nil })
	return rig
}

func seedExposedStack(t *testing.T, store *storage.Store) {
	t.Helper()
	seedStack(t, store)
	require.NoError(t, store.Services.Create(t.Context(), &deploy.Container{ID: "c-web", StackID: "svc-1", Name: "web"}))
}

// tick answers the next due probe with r, a minute after the last.
func (r *checkRig) tick(t *testing.T, res deploy.ProbeResult) {
	t.Helper()
	r.now = r.now.Add(time.Minute)
	r.answers = append(r.answers, res)
	_, err := r.svc.RunDueChecks(t.Context())
	require.NoError(t, err)
	require.Empty(t, r.answers, "the check was due and probed")
}

func countTopic(t *testing.T, store *storage.Store, topic string) int {
	t.Helper()
	pending, err := store.Outbox.Unpublished(t.Context(), 1000)
	require.NoError(t, err)
	n := 0
	for _, e := range pending {
		if e.Topic == topic {
			n++
		}
	}
	return n
}

func ptr[T any](v T) *T { return &v }

func on() *bool { return ptr(true) }

func TestChecks_RefuseWhatTheyCannotWatch(t *testing.T) {
	store := openStore(t)
	seedExposedStack(t, store)
	rig := newCheckRig(t, store)

	tests := []struct {
		name string
		in   deploy.CheckInput
		want string
	}{
		{"a hostname the stack does not serve", deploy.CheckInput{Kind: deploy.CheckHTTP, Hostname: ptr("10.0.0.5")}, "the stack's own hostnames (app.example.com)"},
		{"probing faster than once a minute", deploy.CheckInput{Kind: deploy.CheckHTTP, Hostname: ptr("app.example.com"), IntervalSeconds: ptr(30)}, "interval_seconds is 60 to 3600"},
		{"a path that names another host", deploy.CheckInput{Kind: deploy.CheckHTTP, Hostname: ptr("app.example.com"), Path: ptr("//169.254.169.254/latest")}, "path starts with /"},
		{"a heartbeat with a hostname", deploy.CheckInput{Kind: deploy.CheckHeartbeat, Hostname: ptr("app.example.com")}, "only an http check"},
		{"no kind", deploy.CheckInput{}, "kind is http or heartbeat"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := rig.svc.CreateCheck(t.Context(), "svc-1", tt.in)
			require.ErrorIs(t, err, apperrs.ErrInvalid)
			assert.Contains(t, err.Error(), tt.want)
		})
	}

	t.Run("a workspace past its cap", func(t *testing.T) {
		for range deploy.MaxWorkspaceChecks {
			_, err := rig.svc.CreateCheck(t.Context(), "svc-1", deploy.CheckInput{Kind: deploy.CheckHeartbeat})
			require.NoError(t, err)
		}
		_, err := rig.svc.CreateCheck(t.Context(), "svc-1", deploy.CheckInput{Kind: deploy.CheckHeartbeat})
		require.ErrorIs(t, err, apperrs.ErrInvalid)
		assert.Contains(t, err.Error(), "at most 50 checks")
	})
}

// TestChecks_AnEpisodeOpensOnceAndClosesOnce walks a flapping check: two failures tell nobody, the third opens one
// episode, more failures and a restart of the server keep it, one pass does not close it, and the second closes it once.
func TestChecks_AnEpisodeOpensOnceAndClosesOnce(t *testing.T) {
	store := openStore(t)
	seedExposedStack(t, store)
	rig := newCheckRig(t, store)
	saved, err := rig.svc.CreateCheck(t.Context(), "svc-1", deploy.CheckInput{Kind: deploy.CheckHTTP, Hostname: ptr("app.example.com"), Path: ptr("/health"), Enabled: on()})
	require.NoError(t, err)
	assert.Empty(t, saved.PingURL, "an http check has no ping URL")
	down := deploy.ProbeResult{Status: deploy.CheckDown, Code: 503}
	up := deploy.ProbeResult{Status: deploy.CheckUp, Code: 200}

	rig.tick(t, up)
	rig.tick(t, down)
	rig.tick(t, deploy.ProbeResult{Status: deploy.CheckUnreachable})
	assert.Zero(t, countTopic(t, store, deploy.TopicCheckFailed), "two failures in a row are a blip")
	rig.tick(t, down)
	assert.Equal(t, 1, countTopic(t, store, deploy.TopicCheckFailed), "the third opens the episode")
	rig.tick(t, down)

	restarted := newCheckRig(t, store)
	restarted.now = rig.now
	restarted.tick(t, down)
	restarted.tick(t, up)
	assert.Equal(t, 1, countTopic(t, store, deploy.TopicCheckFailed), "nobody is told twice, across a restart")
	assert.Zero(t, countTopic(t, store, deploy.TopicCheckRecovered), "one pass does not close it")
	restarted.tick(t, up)
	restarted.tick(t, up)
	assert.Equal(t, 1, countTopic(t, store, deploy.TopicCheckRecovered))
	assert.Equal(t, []string{"https://app.example.com/health"}, restarted.probed[:1], "the probe goes to the stack's own hostname over HTTPS")

	got, err := rig.svc.ListChecks(t.Context(), "svc-1")
	require.NoError(t, err)
	require.Len(t, got.Checks, 1)
	assert.Equal(t, deploy.CheckUp, got.Checks[0].Status)
	assert.Nil(t, got.Checks[0].FailingSince)
	assert.Equal(t, []string{"app.example.com"}, got.Hostnames)
}

// TestChecks_KeepOneRowAndTheirNewestResults probes a check a hundred times and counts what is stored.
func TestChecks_KeepOneRowAndTheirNewestResults(t *testing.T) {
	db := migrated.DB(t)
	store := storage.New(db, []byte("0123456789abcdef0123456789abcdef"))
	seedExposedStack(t, store)
	rig := newCheckRig(t, store)
	_, err := rig.svc.CreateCheck(t.Context(), "svc-1", deploy.CheckInput{Kind: deploy.CheckHTTP, Hostname: ptr("app.example.com"), Enabled: on()})
	require.NoError(t, err)

	for i := range 100 {
		rig.tick(t, deploy.ProbeResult{Status: deploy.CheckUp, Code: 200 + i%2})
	}

	var rows int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM stack_checks`).Scan(&rows))
	assert.Equal(t, 1, rows, "a probe never adds a row")
	got, err := rig.svc.ListChecks(t.Context(), "svc-1")
	require.NoError(t, err)
	assert.Len(t, got.Checks[0].History, 30)
	assert.Equal(t, rig.now, got.Checks[0].History[29].At, "the newest result is kept, the oldest dropped")
}

func TestChecks_WarnOncePerCertificateThreshold(t *testing.T) {
	store := openStore(t)
	seedExposedStack(t, store)
	rig := newCheckRig(t, store)
	_, err := rig.svc.CreateCheck(t.Context(), "svc-1", deploy.CheckInput{Kind: deploy.CheckHTTP, Hostname: ptr("app.example.com"), Enabled: on()})
	require.NoError(t, err)
	served := func(days int) deploy.ProbeResult {
		return deploy.ProbeResult{Status: deploy.CheckUp, Code: 200, CertExpires: rig.now.Add(time.Duration(days)*24*time.Hour + time.Hour)}
	}

	rig.tick(t, served(30))
	rig.tick(t, served(20))
	rig.tick(t, served(19))
	assert.Equal(t, 1, countTopic(t, store, deploy.TopicCertificateExpiring), "inside 21 days, warned once")
	rig.tick(t, served(6))
	rig.tick(t, served(5))
	assert.Equal(t, 2, countTopic(t, store, deploy.TopicCertificateExpiring), "inside 7 days, warned once more")
	rig.tick(t, served(90))
	rig.tick(t, served(20))
	assert.Equal(t, 3, countTopic(t, store, deploy.TopicCertificateExpiring), "a renewed certificate is warned about afresh")
}

// TestHeartbeat_AnswersAlikeAndOnlyALiveTokenCounts pings through the public route: an unknown token, a switched-off
// check's and a live one get the same answer, and only the live one is recorded and closes a missed episode.
// TestChecks_ANewTimingCountsFromTheChange: kept, the deadline of the old one called a job that had just become a daily one
// down within the hour, and let one that became hourly be silent for a week.
func TestChecks_ANewTimingCountsFromTheChange(t *testing.T) {
	const hour, week = 3600, 7 * 24 * 3600
	for name, tt := range map[string]struct {
		in         deploy.CheckInput
		from, to   int
		quiet, due time.Duration
	}{
		"a heartbeat waits longer":       {deploy.CheckInput{Kind: deploy.CheckHeartbeat}, hour, week, 6 * 24 * time.Hour, 8 * 24 * time.Hour},
		"a heartbeat waits shorter":      {deploy.CheckInput{Kind: deploy.CheckHeartbeat}, week, hour, time.Hour, 2 * time.Hour},
		"a hostname is asked more often": {deploy.CheckInput{Kind: deploy.CheckHTTP, Hostname: ptr("app.example.com")}, hour, 60, 30 * time.Second, time.Minute},
	} {
		t.Run(name, func(t *testing.T) {
			store := openStore(t)
			seedExposedStack(t, store)
			rig := newCheckRig(t, store)
			tt.in.Enabled, tt.in.IntervalSeconds = on(), &tt.from
			saved, err := rig.svc.CreateCheck(t.Context(), "svc-1", tt.in)
			require.NoError(t, err)
			if tt.in.Kind == deploy.CheckHTTP {
				rig.tick(t, deploy.ProbeResult{Status: deploy.CheckUp, Code: 200})
			}
			_, err = rig.svc.UpdateCheck(t.Context(), "svc-1", saved.ID, deploy.CheckInput{IntervalSeconds: &tt.to})
			require.NoError(t, err)
			changed, results := rig.now, func() int {
				_, err := rig.svc.RunDueChecks(t.Context())
				require.NoError(t, err)
				got, err := store.StackChecks.GetCheck(t.Context(), saved.ID)
				require.NoError(t, err)
				return len(got.History)
			}
			before := results()
			rig.now = changed.Add(tt.quiet)
			assert.Equal(t, before, results())
			rig.now, rig.answers = changed.Add(tt.due), []deploy.ProbeResult{{Status: deploy.CheckUp, Code: 200}}
			assert.Equal(t, before+1, results())
		})
	}
}

func TestHeartbeat_AnswersAlikeAndOnlyALiveTokenCounts(t *testing.T) {
	store := openStore(t)
	seedExposedStack(t, store)
	rig := newCheckRig(t, store)
	live, err := rig.svc.CreateCheck(t.Context(), "svc-1", deploy.CheckInput{Kind: deploy.CheckHeartbeat, Enabled: on()})
	require.NoError(t, err)
	off, err := rig.svc.CreateCheck(t.Context(), "svc-1", deploy.CheckInput{Kind: deploy.CheckHeartbeat})
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(live.PingURL, "https://nexul.example.com/api/heartbeats/"))
	mux := http.NewServeMux()
	mux.Handle("POST /api/heartbeats/{token}", deploy.NewHeartbeatHandler(rig.svc))
	ping := func(url string) int {
		path := strings.TrimPrefix(url, "https://nexul.example.com")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, path, strings.NewReader(strings.Repeat("x", 4096))))
		return rec.Code
	}

	rig.now = rig.now.Add(time.Hour + 6*time.Minute)
	_, err = rig.svc.RunDueChecks(t.Context())
	require.NoError(t, err)
	assert.Equal(t, 1, countTopic(t, store, deploy.TopicCheckFailed), "a period and its grace with no ping opens the episode")

	for _, url := range []string{"/api/heartbeats/not-a-token", off.PingURL, live.PingURL} {
		assert.Equal(t, http.StatusNoContent, ping(url), url)
	}
	got, err := rig.svc.ListChecks(t.Context(), "svc-1")
	require.NoError(t, err)
	assert.Equal(t, deploy.CheckUp, got.Checks[0].Status, "the live token's ping is recorded")
	assert.Equal(t, deploy.CheckPending, got.Checks[1].Status, "a switched-off check's ping is not")
	assert.Equal(t, 1, countTopic(t, store, deploy.TopicCheckRecovered), "the ping closes the episode")

	rotated, err := rig.svc.UpdateCheck(t.Context(), "svc-1", live.ID, deploy.CheckInput{RotateToken: true})
	require.NoError(t, err)
	assert.NotEqual(t, live.PingURL, rotated.PingURL)
	rig.now = rig.now.Add(time.Minute)
	ping(live.PingURL)
	got, err = rig.svc.ListChecks(t.Context(), "svc-1")
	require.NoError(t, err)
	assert.Equal(t, rig.now.Add(-time.Minute).Truncate(time.Second), got.Checks[0].CheckedAt.UTC(), "the old URL stopped counting")
}

// TestProber_ReachesPublicAddressesOnly aims the real probe at a server on loopback: it is refused at the dial and
// reads only as unreachable, the way a filtered or closed port would.
func TestProber_ReachesPublicAddressesOnly(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { hits.Add(1) }))
	t.Cleanup(srv.Close)

	got := deploy.NewProber()(t.Context(), srv.URL+"/")

	assert.Equal(t, deploy.ProbeResult{Status: deploy.CheckUnreachable}, got)
	assert.Zero(t, hits.Load(), "nothing reached the private address")
}

// allowGate lets every caller through, so a test can act as a particular kind of actor.
type allowGate struct{}

func (allowGate) RequireProject(context.Context, string, permissions.Action) error        { return nil }
func (allowGate) RequireStack(context.Context, string, string, permissions.Action) error  { return nil }
func (allowGate) RequireAnywhere(context.Context, permissions.Action) error               { return nil }
func (allowGate) RequireMachine(context.Context, string, permissions.Action) error        { return nil }
func (allowGate) RequireMachineNamed(context.Context, string, permissions.Action) error   { return nil }
func (allowGate) RequireMachineOfStack(context.Context, string, permissions.Action) error { return nil }
func (allowGate) CallerMachines(context.Context) ([]string, bool, error)                  { return nil, true, nil }
func (allowGate) CallerStacks(context.Context, string, permissions.Action) (permissions.StackReach, bool, error) {
	return permissions.StackReach{}, true, nil
}

func pinger(svc *deploy.Service) func(path, addr string) int {
	mux := http.NewServeMux()
	mux.Handle("POST /api/heartbeats/{token}", deploy.NewHeartbeatHandler(svc))
	return func(path, addr string) int {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, strings.TrimPrefix(path, "https://nexul.example.com"), nil)
		req.RemoteAddr = addr
		mux.ServeHTTP(rec, req)
		return rec.Code
	}
}

// TestHeartbeat_OneFloodingAddressLeavesOthersPings floods the route with junk tokens from one address: that address is
// refused past its own burst, and a real job pinging from another still lands.
func TestHeartbeat_OneFloodingAddressLeavesOthersPings(t *testing.T) {
	store := openStore(t)
	seedExposedStack(t, store)
	rig := newCheckRig(t, store)
	live, err := rig.svc.CreateCheck(t.Context(), "svc-1", deploy.CheckInput{Kind: deploy.CheckHeartbeat, Enabled: on()})
	require.NoError(t, err)
	ping := pinger(rig.svc)

	refused := 0
	for i := range 150 {
		if ping(fmt.Sprintf("/api/heartbeats/junk-%d", i), "203.0.113.9:1234") == http.StatusTooManyRequests {
			refused++
		}
	}

	assert.Equal(t, 130, refused, "the flooding address gets its burst of 20, then 429")
	for range 20 {
		ping("/api/heartbeats/junk-v6", "[2001:db8:1:2::9]:1")
	}
	assert.Equal(t, http.StatusTooManyRequests, ping("/api/heartbeats/junk-v6", "[2001:db8:1:2::a]:1"), "an IPv6 host's whole /64 is one address")
	assert.Equal(t, http.StatusNoContent, ping(live.PingURL, "198.51.100.7:4321"), "another address's job is not refused for it")
	got, err := rig.svc.ListChecks(t.Context(), "svc-1")
	require.NoError(t, err)
	assert.Equal(t, deploy.CheckUp, got.Checks[0].Status)
}

func TestChecks_APathsQueryStaysOutOfEveryAlert(t *testing.T) {
	store := openStore(t)
	seedExposedStack(t, store)
	rig := newCheckRig(t, store)
	saved, err := rig.svc.CreateCheck(t.Context(), "svc-1", deploy.CheckInput{Kind: deploy.CheckHTTP, Hostname: ptr("app.example.com"), Path: ptr("/health?key=s3cr3t"), Enabled: on()})
	require.NoError(t, err)
	assert.Equal(t, "app.example.com/health", saved.Name)

	for range 3 {
		rig.tick(t, deploy.ProbeResult{Status: deploy.CheckDown, Code: 503})
	}

	pending, err := store.Outbox.Unpublished(t.Context(), 1000)
	require.NoError(t, err)
	require.Equal(t, 1, countTopic(t, store, deploy.TopicCheckFailed))
	for _, e := range pending {
		assert.NotContains(t, string(e.Payload), "s3cr3t", e.Topic)
	}
}

// TestHeartbeat_AServerStopIsNotAMissedPing stops the server past a heartbeat's period and grace: its job could not
// ping meanwhile, so the restart gives it a full period again instead of paging everyone.
func TestHeartbeat_AServerStopIsNotAMissedPing(t *testing.T) {
	store := openStore(t)
	seedExposedStack(t, store)
	rig := newCheckRig(t, store)
	live, err := rig.svc.CreateCheck(t.Context(), "svc-1", deploy.CheckInput{Kind: deploy.CheckHeartbeat, Enabled: on()})
	require.NoError(t, err)
	require.Equal(t, http.StatusNoContent, pinger(rig.svc)(live.PingURL, "198.51.100.7:1"))

	restarted := newCheckRig(t, store)
	restarted.now = rig.now.Add(70 * time.Minute)
	require.NoError(t, restarted.svc.ResumeChecks(t.Context()))
	_, err = restarted.svc.RunDueChecks(t.Context())
	require.NoError(t, err)

	assert.Zero(t, countTopic(t, store, deploy.TopicCheckFailed))
	restarted.now = restarted.now.Add(66 * time.Minute)
	_, err = restarted.svc.RunDueChecks(t.Context())
	require.NoError(t, err)
	assert.Equal(t, 1, countTopic(t, store, deploy.TopicCheckFailed), "a job silent a full period after the restart is missed")
}

// TestChecks_ASignedInAppIsNeverHandedAPingURL acts as an app on a sign-in grant and as a personal access token: both
// are refused a heartbeat and a new ping URL, and may still add an uptime check.
func TestChecks_ASignedInAppIsNeverHandedAPingURL(t *testing.T) {
	store := openStore(t)
	seedExposedStack(t, store)
	rig := newCheckRig(t, store)
	rig.svc.SetGate(allowGate{})
	person := identity.WithActor(t.Context(), identity.Actor{ID: "u-alice", Session: true})
	beat, err := rig.svc.CreateCheck(person, "svc-1", deploy.CheckInput{Kind: deploy.CheckHeartbeat})
	require.NoError(t, err)
	require.NotEmpty(t, beat.PingURL, "a person on the web gets the URL")

	for name, actor := range map[string]identity.Actor{
		"grant": {ID: "u-alice", Session: true, Grant: "acme-agent"},
		"token": {ID: "u-alice"},
		"mcp":   {ID: "u-alice", Session: true, MCP: true},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := identity.WithActor(t.Context(), actor)
			_, err := rig.svc.CreateCheck(ctx, "svc-1", deploy.CheckInput{Kind: deploy.CheckHeartbeat})
			require.ErrorIs(t, err, apperrs.ErrForbidden)
			_, err = rig.svc.UpdateCheck(ctx, "svc-1", beat.ID, deploy.CheckInput{RotateToken: true})
			require.ErrorIs(t, err, apperrs.ErrForbidden)
			_, err = rig.svc.CreateCheck(ctx, "svc-1", deploy.CheckInput{Kind: deploy.CheckHTTP, Hostname: ptr("app.example.com")})
			require.NoError(t, err, "an uptime check hands out nothing")
			_, err = rig.svc.UpdateCheck(ctx, "svc-1", beat.ID, deploy.CheckInput{Name: ptr("Nightly " + name)})
			require.NoError(t, err)
		})
	}
}

// TestChecks_AnUnexposedHostnameSwitchesItsCheckOff removes the exposure under a running check: the next pass
// probes nothing, switches it off once and tells the watchers why.
func TestChecks_AnUnexposedHostnameSwitchesItsCheckOff(t *testing.T) {
	store := openStore(t)
	seedExposedStack(t, store)
	rig := newCheckRig(t, store)
	_, err := rig.svc.CreateCheck(t.Context(), "svc-1", deploy.CheckInput{Kind: deploy.CheckHTTP, Hostname: ptr("app.example.com"), Enabled: on()})
	require.NoError(t, err)
	rig.tick(t, deploy.ProbeResult{Status: deploy.CheckUp, Code: 200})

	rig.routes.unexposed = true
	rig.now = rig.now.Add(time.Minute)
	_, err = rig.svc.RunDueChecks(t.Context())
	require.NoError(t, err)
	rig.now = rig.now.Add(time.Minute)
	_, err = rig.svc.RunDueChecks(t.Context())
	require.NoError(t, err)

	assert.Len(t, rig.probed, 1, "nothing probes a hostname that left the stack")
	assert.Equal(t, 1, countTopic(t, store, deploy.TopicCheckSwitchedOff))
	got, err := rig.svc.ListChecks(t.Context(), "svc-1")
	require.NoError(t, err)
	assert.False(t, got.Checks[0].Enabled)
}

// TestChecks_OnlyAChangeWakesTheScheduler counts the scheduler's wakes: its own result writes make none, so a pass
// never reads the due checks twice; a switch flipped by a person makes one.
func TestChecks_OnlyAChangeWakesTheScheduler(t *testing.T) {
	store := openStore(t)
	seedExposedStack(t, store)
	rig := newCheckRig(t, store)
	saved, err := rig.svc.CreateCheck(t.Context(), "svc-1", deploy.CheckInput{Kind: deploy.CheckHTTP, Hostname: ptr("app.example.com"), Enabled: on()})
	require.NoError(t, err)
	require.True(t, deploy.Woken(rig.svc), "adding a check wakes it")

	for _, code := range []int{200, 503, 503, 503} {
		rig.tick(t, deploy.ProbeResult{Status: deploy.CheckDown, Code: code})
	}

	assert.False(t, deploy.Woken(rig.svc), "four probes and an episode wake nothing")
	_, err = rig.svc.UpdateCheck(t.Context(), "svc-1", saved.ID, deploy.CheckInput{Enabled: ptr(false)})
	require.NoError(t, err)
	assert.True(t, deploy.Woken(rig.svc))
}

// TestChecks_InAnArchivedWorkspaceWait: nobody there can be told of an outage, so one that opened would stay untold after
// a restore; and the jobs that ping its heartbeats skip their times.
func TestChecks_InAnArchivedWorkspaceWait(t *testing.T) {
	store := migrated.Store(t)
	seedExposedStack(t, store)
	rig := newCheckRig(t, store)
	_, err := rig.svc.CreateCheck(t.Context(), "svc-1", deploy.CheckInput{Kind: deploy.CheckHTTP, Hostname: ptr("app.example.com"), IntervalSeconds: ptr(60), Enabled: on()})
	require.NoError(t, err)
	beat, err := rig.svc.CreateCheck(t.Context(), "svc-1", deploy.CheckInput{Kind: deploy.CheckHeartbeat, IntervalSeconds: ptr(3600), GraceSeconds: ptr(60), Enabled: on()})
	require.NoError(t, err)
	require.NoError(t, rig.svc.RecordHeartbeat(t.Context(), strings.TrimPrefix(beat.PingURL, "https://nexul.example.com/api/heartbeats/")))
	stack, err := store.Stacks.GetByID(t.Context(), "svc-1")
	require.NoError(t, err)
	project, err := store.Projects.Get(t.Context(), stack.ProjectID)
	require.NoError(t, err)
	down := deploy.ProbeResult{Status: deploy.CheckDown, Code: http.StatusBadGateway}
	rig.tick(t, deploy.ProbeResult{Status: deploy.CheckUp, Code: http.StatusOK})
	probed := len(rig.probed)

	require.NoError(t, store.Workspaces.SetArchived(t.Context(), project.WorkspaceID, &rig.now, rig.now))
	for range 119 {
		rig.now = rig.now.Add(time.Minute)
		rig.answers = []deploy.ProbeResult{down}
		_, err := rig.svc.RunDueChecks(t.Context())
		require.NoError(t, err)
	}
	assert.Len(t, rig.probed, probed, "nothing is probed while the workspace is archived")
	assert.Zero(t, countTopic(t, store, deploy.TopicCheckFailed))

	require.NoError(t, store.Workspaces.SetArchived(t.Context(), project.WorkspaceID, nil, rig.now))
	rig.answers = nil
	for range deploy.FailuresToOpen {
		rig.tick(t, down)
	}
	assert.Equal(t, 1, countTopic(t, store, deploy.TopicCheckFailed), "an outage still going after the restore is told")
}

func TestRunChecks_ACheckPlannedWhileTheClockRanAhead_IsWatchedAgain(t *testing.T) {
	store := openStore(t)
	seedExposedStack(t, store)
	rig := newCheckRig(t, store)
	rightNow := rig.now
	beat, err := rig.svc.CreateCheck(t.Context(), "svc-1", deploy.CheckInput{Kind: deploy.CheckHeartbeat, Enabled: on()})
	require.NoError(t, err)
	rig.now = rightNow.AddDate(3, 0, 0)
	require.Equal(t, http.StatusNoContent, pinger(rig.svc)(beat.PingURL, "198.51.100.7:1"))
	rig.now = rightNow
	next := func() time.Time {
		at, _, err := store.StackChecks.NextCheckDue(t.Context())
		if err != nil {
			return time.Time{}
		}
		return at
	}
	ctx, stop := context.WithCancel(t.Context())
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		rig.svc.RunChecks(ctx, slog.New(slog.DiscardHandler))
	}()
	aPeriod := rightNow.Add(65 * time.Minute)
	assert.Eventually(t, func() bool { return next().Equal(aPeriod) }, 30*time.Second, 5*time.Millisecond)
	stop()
	<-ended

	rig.now = rightNow.Add(time.Minute)
	require.Equal(t, http.StatusNoContent, pinger(rig.svc)(beat.PingURL, "198.51.100.7:1"))
	assert.Equal(t, aPeriod.Add(time.Minute), next(), "a ping counts though the last one was stamped later")
}
