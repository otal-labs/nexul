package workspace

import (
	"context"
	"errors"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

type fakeStackUnwatchers struct {
	byStack map[string][]string
	err     error
}

func (f *fakeStackUnwatchers) ListUnwatcherIDs(_ context.Context, stackID string) ([]string, error) {
	return f.byStack[stackID], f.err
}

func stackOutagePayload(overrides map[string]any) map[string]any {
	payload := map[string]any{
		"workspace_id": "ws-1", "project_id": "p-1", "stack_id": "st-1", "stack_name": "acme-web",
		"service": "api", "exit_code": 137, "oom": true,
	}
	for k, v := range overrides {
		payload[k] = v
	}
	return payload
}

func newStackNotifService(repo *fakeNotifRepo, access *fakeAccessChecker, unwatchers *fakeStackUnwatchers) *NotificationService {
	members := &fakeMemberStore{byWorkspace: map[string][]string{"ws-1": {"alice", "bob", "carol"}}}
	return newTestNotifServiceWith(repo, newFakeNotifUsers(), members, access).WithStackUnwatchers(unwatchers)
}

func TestHandleServiceStopped(t *testing.T) {
	t.Run("tells every member who reads the stack and has not opted out", func(t *testing.T) {
		repo := newFakeNotifRepo()
		s := newStackNotifService(repo, &fakeAccessChecker{}, &fakeStackUnwatchers{byStack: map[string][]string{"st-1": {"bob"}}})

		require.NoError(t, HandleServiceStopped(t.Context(), s, notifEvFor(t, "service.container_stopped", stackOutagePayload(nil))))

		assert.Empty(t, repo.notifsFor("bob"), "an opt-out is not told")
		for _, user := range []string{"alice", "carol"} {
			require.Len(t, repo.notifsFor(user), 1)
			n := repo.notifsFor(user)[0]
			assert.Equal(t, KindServiceStopped, n.Kind)
			assert.Equal(t, SubjectStack, n.SubjectType)
			assert.Equal(t, "st-1", n.SubjectID)
			assert.Equal(t, "ws-1", n.WorkspaceID)
			assert.Equal(t, "api crashed on acme-web: exit 137, out of memory", n.SubjectTitle)
		}
	})

	t.Run("skips someone who cannot read the stack when the event fires", func(t *testing.T) {
		repo := newFakeNotifRepo()
		access := &fakeAccessChecker{denyStack: map[string]bool{"carol:st-1": true}}
		s := newStackNotifService(repo, access, &fakeStackUnwatchers{})

		require.NoError(t, HandleServiceStopped(t.Context(), s, notifEvFor(t, "service.container_stopped", stackOutagePayload(nil))))

		assert.Empty(t, repo.notifsFor("carol"))
		assert.Len(t, repo.notifsFor("alice"), 1)
	})

	t.Run("words the exit by what the container did", func(t *testing.T) {
		cases := []struct {
			name      string
			overrides map[string]any
			want      string
		}{
			{"plain exit", map[string]any{"oom": false, "exit_code": 1}, "api crashed on acme-web: exit 1"},
			{"only an out-of-memory kill seen", map[string]any{"oom": true, "exit_code": 0}, "api crashed on acme-web: out of memory"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				repo := newFakeNotifRepo()
				s := newStackNotifService(repo, &fakeAccessChecker{}, &fakeStackUnwatchers{})

				require.NoError(t, HandleServiceStopped(t.Context(), s, notifEvFor(t, "service.container_stopped", stackOutagePayload(tc.overrides))))

				assert.Equal(t, tc.want, repo.notifsFor("alice")[0].SubjectTitle)
			})
		}
	})

	t.Run("tells nobody about a stack outside every project", func(t *testing.T) {
		repo := newFakeNotifRepo()
		s := newStackNotifService(repo, &fakeAccessChecker{}, &fakeStackUnwatchers{})
		payload := stackOutagePayload(map[string]any{"workspace_id": "", "project_id": ""})

		require.NoError(t, HandleServiceStopped(t.Context(), s, notifEvFor(t, "service.container_stopped", payload)))

		assert.Empty(t, repo.topics())
	})

	t.Run("a redelivered event adds nothing", func(t *testing.T) {
		repo := newFakeNotifRepo()
		s := newStackNotifService(repo, &fakeAccessChecker{}, &fakeStackUnwatchers{})
		ev := notifEvFor(t, "service.container_stopped", stackOutagePayload(nil))

		require.NoError(t, HandleServiceStopped(t.Context(), s, ev))
		require.NoError(t, HandleServiceStopped(t.Context(), s, ev))

		assert.Len(t, repo.notifsFor("alice"), 1)
	})

	t.Run("a malformed or stackless payload is fatal", func(t *testing.T) {
		s := newStackNotifService(newFakeNotifRepo(), &fakeAccessChecker{}, &fakeStackUnwatchers{})

		assert.ErrorIs(t, HandleServiceStopped(t.Context(), s, eventbus.Event{ID: "e1", Payload: []byte(`{`)}), apperrs.ErrFatal)
		assert.ErrorIs(t, HandleServiceStopped(t.Context(), s, notifEvFor(t, "service.container_stopped", map[string]any{})), apperrs.ErrFatal)
	})

	t.Run("a failed opt-out read fails the delivery so it retries", func(t *testing.T) {
		boom := errors.New("db down")
		s := newStackNotifService(newFakeNotifRepo(), &fakeAccessChecker{}, &fakeStackUnwatchers{err: boom})

		err := HandleServiceStopped(t.Context(), s, notifEvFor(t, "service.container_stopped", stackOutagePayload(nil)))

		assert.ErrorIs(t, err, boom)
	})
}

func TestHandleServiceRecovered(t *testing.T) {
	t.Run("tells the stack's watchers the service came back", func(t *testing.T) {
		repo := newFakeNotifRepo()
		s := newStackNotifService(repo, &fakeAccessChecker{}, &fakeStackUnwatchers{byStack: map[string][]string{"st-1": {"bob"}}})

		require.NoError(t, HandleServiceRecovered(t.Context(), s, notifEvFor(t, "service.container_recovered", stackOutagePayload(nil))))

		assert.Empty(t, repo.notifsFor("bob"))
		require.Len(t, repo.notifsFor("alice"), 1)
		n := repo.notifsFor("alice")[0]
		assert.Equal(t, KindServiceRecovered, n.Kind)
		assert.Equal(t, "api came back on acme-web", n.SubjectTitle)

		repo = newFakeNotifRepo()
		s = newStackNotifService(repo, &fakeAccessChecker{}, &fakeStackUnwatchers{})
		require.NoError(t, HandleServiceRecovered(t.Context(), s, notifEvFor(t, "service.container_recovered", stackOutagePayload(map[string]any{"finished": true}))))
		assert.Equal(t, "api ran to its end on acme-web", repo.notifsFor("alice")[0].SubjectTitle, "a job that is done")
	})

	t.Run("a stackless payload is fatal", func(t *testing.T) {
		s := newStackNotifService(newFakeNotifRepo(), &fakeAccessChecker{}, &fakeStackUnwatchers{})

		err := HandleServiceRecovered(t.Context(), s, notifEvFor(t, "service.container_recovered", map[string]any{}))

		assert.ErrorIs(t, err, apperrs.ErrFatal)
	})
}

func errorRatePayload(overrides map[string]any) map[string]any {
	payload := map[string]any{
		"workspace_id": "ws-1", "project_id": "p-1", "stack_id": "st-1", "stack_name": "acme-web",
		"peak_percent": 12.34, "limit_percent": 5, "window_minutes": 5,
	}
	for k, v := range overrides {
		payload[k] = v
	}
	return payload
}

// TestHandleDegraded_OneNoticeAtEachEnd: the watchers hear that it started and how it ended, except of a crash, which the
// service's outage tells them itself.
func TestHandleDegraded_OneNoticeAtEachEnd(t *testing.T) {
	for _, tt := range []struct{ topic, endedBy, want string }{
		{"service.degraded_started", "", "api is unhealthy on acme-web: it runs, but its health check fails"},
		{"service.degraded_ended", "healthy", "api is healthy again on acme-web"},
		{"service.degraded_ended", "stopped", "api was stopped on acme-web while unhealthy"},
		{"service.degraded_ended", "replaced", "api was unhealthy on acme-web and has been replaced"},
		{"service.degraded_ended", "crashed", ""},
	} {
		repo := newFakeNotifRepo()
		s := newStackNotifService(repo, &fakeAccessChecker{}, &fakeStackUnwatchers{byStack: map[string][]string{"st-1": {"bob"}}})
		handle := HandleDegradedStarted
		if tt.endedBy != "" {
			handle = HandleDegradedEnded
		}
		require.NoError(t, handle(t.Context(), s, notifEvFor(t, tt.topic, stackOutagePayload(map[string]any{"ended_by": tt.endedBy}))))
		assert.Empty(t, repo.notifsFor("bob"), "an opt-out is not told")
		got := repo.notifsFor("alice")
		if tt.want == "" {
			assert.Empty(t, got, tt.endedBy)
			continue
		}
		require.Len(t, got, 1, tt.want)
		assert.Equal(t, Kind(tt.topic), got[0].Kind)
		assert.Equal(t, tt.want, got[0].SubjectTitle)
	}
}

func TestHandleErrorRateCrossed(t *testing.T) {
	t.Run("tells every member who reads the stack and has not opted out", func(t *testing.T) {
		repo := newFakeNotifRepo()
		access := &fakeAccessChecker{denyStack: map[string]bool{"carol:st-1": true}}
		s := newStackNotifService(repo, access, &fakeStackUnwatchers{byStack: map[string][]string{"st-1": {"bob"}}})

		require.NoError(t, HandleErrorRateCrossed(t.Context(), s, notifEvFor(t, "stack.error_rate_crossed", errorRatePayload(nil))))

		assert.Empty(t, repo.notifsFor("bob"), "an opt-out is not told")
		assert.Empty(t, repo.notifsFor("carol"), "someone who cannot read the stack is not told")
		require.Len(t, repo.notifsFor("alice"), 1)
		n := repo.notifsFor("alice")[0]
		assert.Equal(t, KindErrorRateCrossed, n.Kind)
		assert.Equal(t, SubjectStack, n.SubjectType)
		assert.Equal(t, "st-1", n.SubjectID)
		assert.Equal(t, "5xx at 12.3% on acme-web over the last 5 minutes, above 5%", n.SubjectTitle)
	})

	t.Run("tells nobody about a stack outside every project", func(t *testing.T) {
		repo := newFakeNotifRepo()
		s := newStackNotifService(repo, &fakeAccessChecker{}, &fakeStackUnwatchers{})

		require.NoError(t, HandleErrorRateCrossed(t.Context(), s, notifEvFor(t, "stack.error_rate_crossed", errorRatePayload(map[string]any{"workspace_id": "", "project_id": ""}))))

		assert.Empty(t, repo.topics())
	})

	t.Run("a redelivered event adds nothing", func(t *testing.T) {
		repo := newFakeNotifRepo()
		s := newStackNotifService(repo, &fakeAccessChecker{}, &fakeStackUnwatchers{})
		ev := notifEvFor(t, "stack.error_rate_crossed", errorRatePayload(nil))

		require.NoError(t, HandleErrorRateCrossed(t.Context(), s, ev))
		require.NoError(t, HandleErrorRateCrossed(t.Context(), s, ev))

		assert.Len(t, repo.notifsFor("alice"), 1)
	})

	t.Run("a malformed or stackless payload is fatal", func(t *testing.T) {
		s := newStackNotifService(newFakeNotifRepo(), &fakeAccessChecker{}, &fakeStackUnwatchers{})

		assert.ErrorIs(t, HandleErrorRateCrossed(t.Context(), s, eventbus.Event{ID: "e1", Payload: []byte(`{`)}), apperrs.ErrFatal)
		assert.ErrorIs(t, HandleErrorRateCrossed(t.Context(), s, notifEvFor(t, "stack.error_rate_crossed", map[string]any{})), apperrs.ErrFatal)
	})

	t.Run("a failed opt-out read fails the delivery so it retries", func(t *testing.T) {
		boom := errors.New("db down")
		s := newStackNotifService(newFakeNotifRepo(), &fakeAccessChecker{}, &fakeStackUnwatchers{err: boom})

		err := HandleErrorRateCrossed(t.Context(), s, notifEvFor(t, "stack.error_rate_crossed", errorRatePayload(nil)))

		assert.ErrorIs(t, err, boom)
	})
}

func TestHandleErrorRateRecovered(t *testing.T) {
	t.Run("tells the stack's watchers the share is back under the limit", func(t *testing.T) {
		repo := newFakeNotifRepo()
		s := newStackNotifService(repo, &fakeAccessChecker{}, &fakeStackUnwatchers{byStack: map[string][]string{"st-1": {"bob"}}})

		require.NoError(t, HandleErrorRateRecovered(t.Context(), s, notifEvFor(t, "stack.error_rate_recovered", errorRatePayload(nil))))

		assert.Empty(t, repo.notifsFor("bob"))
		require.Len(t, repo.notifsFor("alice"), 1)
		n := repo.notifsFor("alice")[0]
		assert.Equal(t, KindErrorRateRecovered, n.Kind)
		assert.Equal(t, "5xx on acme-web is back under 5%", n.SubjectTitle)
	})

	t.Run("a stackless payload is fatal", func(t *testing.T) {
		s := newStackNotifService(newFakeNotifRepo(), &fakeAccessChecker{}, &fakeStackUnwatchers{})

		err := HandleErrorRateRecovered(t.Context(), s, notifEvFor(t, "stack.error_rate_recovered", map[string]any{}))

		assert.ErrorIs(t, err, apperrs.ErrFatal)
	})
}

func TestHandleOnCallPaged(t *testing.T) {
	page := func(overrides map[string]any) map[string]any {
		payload := map[string]any{
			"workspace_id": "ws-1", "project_id": "p-1", "stack_id": "st-1", "stack_name": "acme-web",
			"user_id": "bob", "services": []string{"api"}, "reason": "exit 137", "page": 1,
		}
		maps.Copy(payload, overrides)
		return payload
	}

	for want, overrides := range map[string]map[string]any{
		"You're on call: api is down on acme-web, exit 137":                                  nil,
		"You're on call: api is down on acme-web, exit 137 (page 3)":                         {"page": 3},
		"You're on call: 4 services are down on acme-web: api, web, db and more (last page)": {"services": []string{"api", "web", "db", "mq"}, "reason": "", "page": 12, "last": true},
	} {
		t.Run(want, func(t *testing.T) {
			repo := newFakeNotifRepo()
			s := newStackNotifService(repo, &fakeAccessChecker{}, &fakeStackUnwatchers{byStack: map[string][]string{"st-1": {"bob"}}})
			require.NoError(t, HandleOnCallPaged(t.Context(), s, notifEvFor(t, "stack.on_call_paged", page(overrides))))
			require.Len(t, repo.notifsFor("bob"), 1, "a page reaches someone who turned the stack's notices off")
			assert.Equal(t, want, repo.notifsFor("bob")[0].SubjectTitle)
			assert.Empty(t, repo.notifsFor("alice"), "and nobody else")
		})
	}

	t.Run("not someone who lost the stack since", func(t *testing.T) {
		repo := newFakeNotifRepo()
		s := newStackNotifService(repo, &fakeAccessChecker{denyStack: map[string]bool{"bob:st-1": true}}, &fakeStackUnwatchers{})
		require.NoError(t, HandleOnCallPaged(t.Context(), s, notifEvFor(t, "stack.on_call_paged", page(nil))))
		assert.Empty(t, repo.notifsFor("bob"))
	})
}

// TestHandleOnCallOver_TellsEveryoneTheOutagePaged: the week changed hands while the stack was down, and the first person's
// notice would go on saying it is. A page of an earlier outage is no news now.
func TestHandleOnCallOver_TellsEveryoneTheOutagePaged(t *testing.T) {
	repo := newFakeNotifRepo()
	s := newStackNotifService(repo, &fakeAccessChecker{}, &fakeStackUnwatchers{})
	for i, user := range []string{"alice", "bob"} {
		page := map[string]any{"workspace_id": "ws-1", "project_id": "p-1", "stack_id": "st-1", "stack_name": "acme-web", "user_id": user, "services": []string{"api"}, "page": i + 1}
		require.NoError(t, HandleOnCallPaged(t.Context(), s, notifEvFor(t, "stack.on_call_paged", page)))
	}
	began := repo.notifsFor("alice")[0].CreatedAt
	repo.create(t, &Notification{ID: "old", UserID: "carol", WorkspaceID: "ws-1", Kind: KindOnCallPaged, SubjectType: SubjectStack, SubjectID: "st-1", CreatedAt: began.AddDate(0, 0, -7)})
	over := map[string]any{"workspace_id": "ws-1", "project_id": "p-1", "stack_id": "st-1", "stack_name": "acme-web", "user_id": "bob", "service": "api", "since": began}
	require.NoError(t, HandleOnCallOver(t.Context(), s, notifEvFor(t, "stack.on_call_over", over)))
	for user, kind := range map[string]Kind{"alice": KindOnCallOver, "bob": KindOnCallOver, "carol": KindOnCallPaged} {
		require.Len(t, repo.notifsFor(user), 1, user)
		assert.Equal(t, kind, repo.notifsFor(user)[0].Kind, user)
	}
}

func TestHandleOnCallOver_ClosesThePageInPlaceOnce(t *testing.T) {
	repo := newFakeNotifRepo()
	s := newStackNotifService(repo, &fakeAccessChecker{}, &fakeStackUnwatchers{})
	page := map[string]any{"workspace_id": "ws-1", "project_id": "p-1", "stack_id": "st-1", "stack_name": "acme-web", "user_id": "bob", "services": []string{"api"}, "page": 1}
	over := map[string]any{"workspace_id": "ws-1", "project_id": "p-1", "stack_id": "st-1", "stack_name": "acme-web", "user_id": "bob", "service": "api"}
	require.NoError(t, HandleOnCallPaged(t.Context(), s, notifEvFor(t, "stack.on_call_paged", page)))

	require.NoError(t, HandleOnCallOver(t.Context(), s, notifEvFor(t, "stack.on_call_over", over)))
	require.Len(t, repo.notifsFor("bob"), 1, "the same notice, not one beside it")
	n := repo.notifsFor("bob")[0]
	assert.Equal(t, KindOnCallOver, n.Kind)
	assert.Equal(t, "It's over: api is back on acme-web", n.SubjectTitle)
	last := repo.outbox[len(repo.outbox)-1].Payload.(NotificationPushRequestedEvent)
	assert.False(t, last.Notifications[0].Page, "good news doesn't ring like a page")

	sent := len(repo.outbox)
	require.NoError(t, HandleOnCallOver(t.Context(), s, notifEvFor(t, "stack.on_call_over", over)))
	assert.Len(t, repo.outbox, sent)

	repo = newFakeNotifRepo()
	s = newStackNotifService(repo, &fakeAccessChecker{}, &fakeStackUnwatchers{})
	over["removed"] = true
	require.NoError(t, HandleOnCallPaged(t.Context(), s, notifEvFor(t, "stack.on_call_paged", page)))
	require.NoError(t, HandleOnCallOver(t.Context(), s, notifEvFor(t, "stack.on_call_over", over)))
	assert.Equal(t, "It's over: api was taken out of acme-web", repo.notifsFor("bob")[0].SubjectTitle, "nothing came back")
}

// TestHandleOnCallHandover_TellsWhoItConcernsAndNeverWhoActed: alice's week, bob asked, carol set the rotation.
func TestHandleOnCallHandover_TellsWhoItConcernsAndNeverWhoActed(t *testing.T) {
	for what, tt := range map[string]struct {
		heldBy, setBy string
		over          bool
		want          []string
	}{
		"asked":                         {want: []string{"bob"}},
		"accepted":                      {heldBy: "bob", setBy: "carol", want: []string{"alice", "carol"}},
		"accepted by who set it":        {heldBy: "bob", setBy: "bob", want: []string{"alice"}},
		"refused":                       {want: []string{"alice"}},
		"withdrawn":                     {want: []string{"bob"}},
		"unanswered":                    {want: []string{"alice"}},
		"unanswered in a week now over": {over: true},
		"void":                          {want: []string{"alice", "bob"}},
		"returned":                      {heldBy: "dave", setBy: "carol", want: []string{"carol", "dave"}},
		"returned to nobody":            {setBy: "carol"},
	} {
		t.Run(what, func(t *testing.T) {
			repo := newFakeNotifRepo()
			s := newStackNotifService(repo, &fakeAccessChecker{}, &fakeStackUnwatchers{})
			starts := notifFixedNow.AddDate(0, 0, 7)
			if tt.over {
				starts = starts.AddDate(0, 0, -21)
			}
			kind, _, _ := strings.Cut(what, " ")
			require.NoError(t, HandleOnCallHandover(t.Context(), s, notifEvFor(t, "stack.on_call_handover", map[string]any{
				"project_id": "p-1", "what": kind, "from_id": "alice", "to_id": "bob", "held_by": tt.heldBy, "set_by": tt.setBy, "starts_at": starts, "ends_at": starts.AddDate(0, 0, 7),
			})))
			var got []string
			for _, user := range []string{"alice", "bob", "carol", "dave"} {
				for _, n := range repo.notifsFor(user) {
					assert.Equal(t, KindOnCallHandover, n.Kind)
					assert.Equal(t, "p-1:"+starts.Format(time.DateOnly), n.SubjectID, "news of one week never replaces what is unread about another")
					got = append(got, user)
				}
			}
			assert.ElementsMatch(t, tt.want, got)
		})
	}
}

// TestHandleScanCompleted_OneNoticeForEveryNewCriticalFinding: a scan with nothing new says nothing, whatever it found.
func TestHandleScanCompleted_OneNoticeForEveryNewCriticalFinding(t *testing.T) {
	payload := func(n int, ids ...string) map[string]any {
		return map[string]any{"workspace_id": "ws-1", "project_id": "p-1", "stack_id": "st-1", "stack_name": "api", "status": "succeeded",
			"open": 400, "critical": 12, "new_critical": n, "new_critical_ids": ids}
	}
	for _, tt := range []struct {
		name    string
		payload map[string]any
		want    string
	}{
		{"none new", payload(0), ""},
		{"one", payload(1, "CVE-2026-1"), "api runs a critical vulnerability that has a fix: CVE-2026-1"},
		{"several", payload(7, "CVE-2026-1", "CVE-2026-2"), "api runs 7 critical vulnerabilities that have a fix, CVE-2026-1 among them"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			repo := newFakeNotifRepo()
			s := newStackNotifService(repo, &fakeAccessChecker{denyStack: map[string]bool{"carol:st-1": true}}, &fakeStackUnwatchers{})
			require.NoError(t, HandleScanCompleted(t.Context(), s, notifEvFor(t, "stack.scan_completed", tt.payload)))
			assert.Empty(t, repo.notifsFor("carol"), "someone who cannot read the stack is not told")
			if tt.want == "" {
				assert.Empty(t, repo.notifsFor("alice"))
				return
			}
			require.Len(t, repo.notifsFor("alice"), 1)
			assert.Equal(t, tt.want, repo.notifsFor("alice")[0].SubjectTitle)
		})
	}
}
