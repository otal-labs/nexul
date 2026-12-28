package workspace

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

type eventHandler func(context.Context, *NotificationService, eventbus.Event) error

// notifWorld is alice, bob and carol, members of ws-1, whose Owner is carol; bob muted stack s-1 and alice manages project p-1.
func notifWorld(access *fakeAccessChecker) (*NotificationService, *fakeNotifRepo) {
	repo := newFakeNotifRepo()
	users := newFakeNotifUsers(notifUser("alice", "alice"), notifUser("bob", "bob"), notifUser("carol", "carol"))
	s := newTestNotifServiceWith(repo, users, &fakeMemberStore{byWorkspace: map[string][]string{"ws-1": {"alice", "bob", "carol"}}}, access)
	return s.WithStackUnwatchers(&fakeStackUnwatchers{byStack: map[string][]string{"s-1": {"bob"}}}).
		WithTokenAudience(fakeTokenAudience{owners: []string{"carol"}, projects: map[string][]string{"p-1": {"alice"}}}), repo
}

func (f *fakeNotifRepo) told() map[string]string {
	out := map[string]string{}
	for _, user := range []string{"alice", "bob", "carol", "dave"} {
		for _, n := range f.notifsFor(user) {
			out[user] += n.SubjectTitle
		}
	}
	return out
}

// TestHandleEvents_WhoIsToldWhat: each event reaches the people it concerns with its own line, once however often it is
// delivered.
func TestHandleEvents_WhoIsToldWhat(t *testing.T) {
	t.Parallel()
	stack := func(more map[string]any) map[string]any {
		out := map[string]any{"workspace_id": "ws-1", "project_id": "p-1", "stack_id": "s-1", "stack_name": "shop", "check_name": "home", "hostname": "shop.example.com"}
		for k, v := range more {
			out[k] = v
		}
		return out
	}
	watchers := func(line string) map[string]string { return map[string]string{"alice": line, "carol": line} }
	starts := notifFixedNow.AddDate(0, 0, 1)
	for name, tt := range map[string]struct {
		topic   string
		handle  eventHandler
		payload map[string]any
		access  fakeAccessChecker
		kind    Kind
		want    map[string]string
	}{
		"a certificate about to expire": {topic: string(KindCertificateExpiring), handle: HandleCheckAlert, payload: stack(map[string]any{"days_left": 7}), kind: KindCertificateExpiring,
			want: watchers("The certificate of shop.example.com on shop expires in 7 days")},
		"a check nothing routes to": {topic: string(KindCheckSwitchedOff), handle: HandleCheckAlert, payload: stack(nil), kind: KindCheckSwitchedOff,
			want: watchers("home on shop was switched off: shop.example.com no longer routes to the stack")},
		"crash notices whose channel is gone, to who may change the stack": {topic: string(KindCrashNoticesLost), handle: HandleCrashNoticesLost, payload: stack(map[string]any{"conversation_id": "c-1"}),
			access: fakeAccessChecker{denyAction: map[string]bool{"carol:stacks:write": true}}, kind: KindCrashNoticesLost, want: map[string]string{"alice": "Crash notices of shop reach nobody: their channel was deleted"}},
		"crash notices whose bot can't post": {topic: string(KindCrashNoticesLost), handle: HandleCrashNoticesLost, payload: stack(map[string]any{"conversation_id": "c-1", "bot_id": "b-1"}), kind: KindCrashNoticesLost,
			want: watchers("Crash notices of shop reach nobody: their channel or bot was deleted, or the bot may no longer post there")},
		"a check that passes again": {topic: string(KindCheckRecovered), handle: HandleCheckAlert, payload: stack(nil), kind: KindCheckRecovered, want: watchers("home on shop passes again")},
		"a check that got an error": {topic: string(KindCheckFailed), handle: HandleCheckAlert, payload: stack(map[string]any{"status": "down", "status_code": 503}), kind: KindCheckFailed,
			want: watchers("home on shop failed: down (503)")},
		"a check that got nothing": {topic: string(KindCheckFailed), handle: HandleCheckAlert, payload: stack(map[string]any{"status": "unreachable"}), kind: KindCheckFailed,
			want: watchers("home on shop failed: could not be reached")},
		"a heartbeat that stopped": {topic: string(KindCheckFailed), handle: HandleCheckAlert, payload: stack(map[string]any{"kind": "heartbeat", "status": "down"}), kind: KindCheckFailed,
			want: watchers("home on shop failed: no ping came in time")},
		"a watcher who can't open the stack": {topic: string(KindCheckRecovered), handle: HandleCheckAlert, payload: stack(nil), kind: KindCheckRecovered,
			access: fakeAccessChecker{denyStack: map[string]bool{"carol:s-1": true}}, want: map[string]string{"alice": "home on shop passes again"}},
		"a backup that failed": {topic: string(KindDatabaseBackupFailed), handle: HandleStackDatabase, payload: stack(map[string]any{"error": "disk full"}), kind: KindDatabaseBackupFailed,
			want: watchers("The backup of shop failed: disk full")},
		"a backup that was not copied out": {topic: string(KindDatabaseBackupFailed), handle: HandleStackDatabase, payload: stack(map[string]any{"error": "no bucket", "only_on_machine": true}),
			kind: KindDatabaseBackupFailed, want: watchers("The backup of shop is only on its own machine: no bucket")},
		"a restore": {topic: string(KindDatabaseRestored), handle: HandleStackDatabase, payload: stack(map[string]any{"succeeded": true, "backup_at": notifFixedNow}), kind: KindDatabaseRestored,
			want: watchers("shop was restored to its backup of 2 August 2026, 12:00 UTC")},
		"a restore that failed": {topic: string(KindDatabaseRestored), handle: HandleStackDatabase, payload: stack(map[string]any{"error": "it was cut"}), kind: KindDatabaseRestored,
			want: watchers("The restore of shop failed: it was cut")},
		"a service a deploy took out": {handle: HandleServiceRecovered, payload: stack(map[string]any{"service": "api", "removed": true}), kind: KindServiceRecovered,
			want: watchers("api was taken out of shop by a deploy")},

		"an edit that mentions people, its editor among them": {handle: HandleTicketUpdated, kind: KindTicketMentioned, want: map[string]string{"bob": "alice mentioned you in Crash"},
			payload: map[string]any{"ticket": map[string]any{"id": "t-1", "title": "Crash", "project_id": "p-1"}, "actor_id": "alice", "mentioned_user_ids": []string{"alice", "bob"}}},
		"an edit that mentions nobody": {handle: HandleTicketUpdated, payload: map[string]any{"ticket": map[string]any{"id": "t-1"}, "actor_id": "alice"}, want: map[string]string{}},

		"a gate": {handle: HandlePipelineWaiting, topic: "pipeline.gate_waiting", kind: KindPipelineGate, want: map[string]string{"bob": "Release waits for approval at QA: Crash"},
			payload: map[string]any{"ticket_id": "t-1", "project_id": "p-1", "workspace_id": "ws-1", "name": "Release", "step_name": "QA", "ticket": "Crash", "user_ids": []string{"bob"}}},
		"a gate that sent it back": {handle: HandlePipelineWaiting, topic: string(KindPipelineSentBack), kind: KindPipelineSentBack,
			want:    map[string]string{"bob": "carol sent Release back at QA; start it again when you agree: Crash"},
			payload: map[string]any{"ticket_id": "t-1", "project_id": "p-1", "workspace_id": "ws-1", "name": "Release", "step_name": "QA", "ticket": "Crash", "by": "carol", "user_ids": []string{"bob"}}},

		"a cap that is near": {handle: HandleCapCrossed, kind: KindAutoRunCapCrossed, want: map[string]string{"bob": "Automatic runs this month: 80 of 100, 80% of the cap"},
			payload: map[string]any{"workspace_id": "ws-1", "monthly_runs": 100, "used": 80, "percent": 80, "people": []string{"bob"}}},
		"a cap nobody set": {handle: HandleCapCrossed, kind: KindAutoRunCapCrossed,
			want:    map[string]string{"carol": "Automatic runs reached this month's cap of 100; no more start until it is raised or the month ends"},
			payload: map[string]any{"workspace_id": "ws-1", "monthly_runs": 100, "used": 100, "percent": 100}},
		"an access review": {handle: HandleAccessReviewDue, kind: KindAccessReviewDue, payload: map[string]any{"month": "2026-08"}, want: map[string]string{"carol": "This month's access review is due"}},
		"a token's first ask": {handle: HandleApprovalRequested, kind: KindApprovalRequested, want: map[string]string{"alice": "build bot asks to run stack_deploy."},
			payload: map[string]any{"approval_id": "a-1", "user_id": "alice", "token_id": "tok-1", "token_name": "build bot", "tool": "stack_deploy", "first": true}},
		"a token that asks again": {handle: HandleApprovalRequested, payload: map[string]any{"approval_id": "a-2", "user_id": "alice", "token_id": "tok-1"}, want: map[string]string{}},
		"an automation that skipped an event": {handle: HandleAutomationSkipped, kind: KindAutomationSkipped, access: fakeAccessChecker{denyUserIDs: map[string]bool{"bob": true}},
			want:    map[string]string{"alice": "Digest skipped an event it couldn't read: ticket.created", "carol": "Digest skipped an event it couldn't read: ticket.created"},
			payload: map[string]any{"workspace_id": "ws-1", "automation_id": "au-1", "name": "Digest", "event_topic": "ticket.created"}},

		"people put on call": {handle: HandleOnCallAssigned, kind: KindOnCallAssigned,
			want: map[string]string{
				"bob":   "alice put you on call for , as Ops: this week is yours, until Sun 9 Aug",
				"carol": "alice put you on call for , as Ops: your first week starts Mon 3 Aug",
			},
			payload: map[string]any{"project_id": "p-1", "role": "Ops", "actor_id": "alice", "people": []map[string]any{{"user_id": "bob", "starts_at": notifFixedNow}, {"user_id": "carol", "starts_at": starts}}}},
		"people put on call by nobody known": {handle: HandleOnCallAssigned, kind: KindOnCallAssigned, want: map[string]string{"bob": "Someone put you on call for , as Ops: your first week starts Mon 3 Aug"},
			payload: map[string]any{"project_id": "p-1", "role": "Ops", "actor_id": "gone", "people": []map[string]any{{"user_id": "bob", "starts_at": starts}}}},
		"a rotation nobody is on": {handle: HandleOnCallEmpty, kind: KindOnCallAssigned, want: map[string]string{"alice": "Nobody is on call for  any more: no one with the role Ops can open its stacks"},
			payload: map[string]any{"project_id": "p-1", "role": "Ops", "set_by": "alice"}},
		"a rotation whose role and setter are gone": {handle: HandleOnCallEmpty, kind: KindOnCallAssigned, access: fakeAccessChecker{denyInProject: map[string]bool{"alice:p-1": true}},
			want: map[string]string{"carol": "Nobody is on call for  any more: the role was deleted"}, payload: map[string]any{"project_id": "p-1", "set_by": "alice"}},
		"a rotation of a deleted project": {handle: HandleOnCallEmpty, payload: map[string]any{"project_id": "p-9", "set_by": "alice"}, want: map[string]string{}},
		"weeks of a deleted project":      {handle: HandleOnCallAssigned, payload: map[string]any{"project_id": "p-9", "people": []map[string]any{{"user_id": "bob", "starts_at": starts}}}, want: map[string]string{}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, repo := notifWorld(&tt.access)
			ev := notifEvFor(t, tt.topic, tt.payload)
			require.NoError(t, tt.handle(t.Context(), s, ev))
			require.NoError(t, tt.handle(t.Context(), s, ev))
			assert.Equal(t, tt.want, repo.told())
			for user := range tt.want {
				assert.Equal(t, tt.kind, repo.notifsFor(user)[0].Kind)
			}
		})
	}
}

// TestHandleEvents_OneNobodyCanReadIsFatal: an event without what its notice needs never succeeds, so it is not tried again.
func TestHandleEvents_OneNobodyCanReadIsFatal(t *testing.T) {
	t.Parallel()
	s, repo := notifWorld(&fakeAccessChecker{})
	for name, handle := range map[string]eventHandler{
		"check": HandleCheckAlert, "database": HandleStackDatabase, "ticket": HandleTicketUpdated, "pipeline": HandlePipelineWaiting, "cap": HandleCapCrossed,
		"review": HandleAccessReviewDue, "approval": HandleApprovalRequested, "automation": HandleAutomationSkipped, "on call": HandleOnCallAssigned, "nobody on call": HandleOnCallEmpty,
		"crash notices": HandleCrashNoticesLost, "stack": HandleStackChanged,
	} {
		require.ErrorIs(t, handle(t.Context(), s, eventbus.Event{ID: "e", Payload: []byte(`{}`)}), apperrs.ErrFatal, name)
		require.ErrorIs(t, handle(t.Context(), s, eventbus.Event{ID: "e", Payload: []byte(`{`)}), apperrs.ErrFatal, name)
	}
	require.ErrorIs(t, HandleCheckAlert(t.Context(), s, eventbus.Event{Topic: string(KindCertificateExpiring), Payload: []byte(`{}`)}), apperrs.ErrFatal)
	assert.Empty(t, repo.told())
}

// brokenAudience fails to say who manages anything.
type brokenAudience struct{ err error }

func (b brokenAudience) ProjectManagers(context.Context, string) ([]string, error) { return nil, b.err }
func (b brokenAudience) MachineManagers(context.Context, string) ([]string, error) { return nil, b.err }
func (b brokenAudience) MachineManagersByID(context.Context, string) ([]string, error) {
	return nil, b.err
}
func (b brokenAudience) InstanceOwners(context.Context) ([]string, error) { return nil, b.err }

// TestHandleEvents_AReadThatFailsIsTriedAgain: whoever can't be found now is not nobody, so the event keeps its error for
// the bus to retry, and nothing is half told.
func TestHandleEvents_AReadThatFailsIsTriedAgain(t *testing.T) {
	t.Parallel()
	down := errors.New("disk I/O error")
	type breaks func(*NotificationService, *fakeNotifRepo)
	projects := func(s *NotificationService, _ *fakeNotifRepo) { s.projects = &fakeProjects{err: down} }
	members := func(s *NotificationService, _ *fakeNotifRepo) { s.members = &fakeMemberStore{err: down} }
	watchers := func(s *NotificationService, _ *fakeNotifRepo) { s.watchers = &fakeDocWatchers{err: down} }
	audience := func(s *NotificationService, _ *fakeNotifRepo) { s.managers = brokenAudience{down} }
	reach := func(s *NotificationService, _ *fakeNotifRepo) { s.access = &failingAccess{} }
	store := func(_ *NotificationService, r *fakeNotifRepo) { r.createErr = down }
	users := func(s *NotificationService, _ *fakeNotifRepo) { s.users = &fakeNotifUsers{err: down} }
	ticket := map[string]any{"ticket": map[string]any{"id": "t-1", "project_id": "p-1", "developer": "bob", "reporter": map[string]any{"login": "alice"}}, "mentioned_user_ids": []string{"bob"}}
	doc := map[string]any{"doc": map[string]any{"id": "d-1", "project_id": "p-1"}, "started_by": "alice", "question_count": 2, "state": "open", "proposed_by": "bob", "mentioned_user_ids": []string{"bob"}}
	project := map[string]any{"project_id": "p-1", "role": "Ops", "set_by": "alice", "what": "asked", "to_id": "bob", "people": []map[string]any{{"user_id": "bob"}}, "reason": "no such address", "found": 1, "repository": "acme/docs", "error": "refused", "updated_by": "alice"}
	workspace := map[string]any{"workspace_id": "ws-1", "automation_id": "au-1", "stack_id": "s-1", "memory": map[string]any{"id": "m-1", "workspace_id": "ws-1", "project_id": "p-1"}}
	for name, tt := range map[string]struct {
		handle  eventHandler
		payload map[string]any
		broken  []breaks
	}{
		"ticket created":       {HandleTicketCreated, ticket, []breaks{projects, users, store}},
		"ticket updated":       {HandleTicketUpdated, ticket, []breaks{projects, store}},
		"ticket moved":         {HandleTicketStatusChanged, ticket, []breaks{projects, users}},
		"doc created":          {HandleDocCreated, doc, []breaks{projects, members, watchers}},
		"questions posted":     {HandleDocQuestionsPosted, doc, []breaks{func(s *NotificationService, r *fakeNotifRepo) { s.watchers = &fakeDocWatchers{}; projects(s, r) }, watchers}},
		"questions answered":   {HandleDocRoundAnswered, doc, []breaks{projects}},
		"put on call":          {HandleOnCallAssigned, project, []breaks{projects, store}},
		"week handed over":     {HandleOnCallHandover, project, []breaks{projects}},
		"nobody on call":       {HandleOnCallEmpty, project, []breaks{projects}},
		"automation skipped":   {HandleAutomationSkipped, workspace, []breaks{members}},
		"crash notices lost":   {HandleCrashNoticesLost, workspace, []breaks{members, store}},
		"service stopped":      {HandleServiceStopped, workspace, []breaks{members, store}},
		"access review":        {HandleAccessReviewDue, map[string]any{"month": "2026-08"}, []breaks{audience, reach}},
		"cap":                  {HandleCapCrossed, workspace, []breaks{audience}},
		"disk":                 {HandleMachineThreshold, map[string]any{"machine_id": "m-1", "machine_name": "box", "limit_percent": 85}, []breaks{audience}},
		"approval":             {HandleApprovalRequested, map[string]any{"approval_id": "a", "user_id": "alice", "token_id": "t", "first": true}, []breaks{reach}},
		"computer to be moved": {HandleComputerMoveRequested, map[string]any{"user_id": "alice", "computer_id": "c-1"}, []breaks{reach}},
	} {
		for i, breakIt := range tt.broken {
			s, repo := notifWorld(&fakeAccessChecker{})
			breakIt(s, repo)
			err := tt.handle(t.Context(), s, notifEvFor(t, "", tt.payload))
			require.Error(t, err, "%s %d", name, i)
			require.NotErrorIs(t, err, apperrs.ErrFatal, "%s %d", name, i)
			assert.Empty(t, repo.told(), "%s %d", name, i)
		}
	}
}

// projectOfTickets answers the project of the one ticket it knows.
type projectOfTickets struct{}

func (projectOfTickets) ProjectOfTicket(_ context.Context, id string) (string, error) {
	if id != "t-1" {
		return "", apperrs.ErrNotFound
	}
	return "p-1", nil
}

// TestHandlePlayRunFinished_ATicketsNoticeIsCheckedInItsProject: the event names no project, so the ticket is asked for it.
func TestHandlePlayRunFinished_ATicketsNoticeIsCheckedInItsProject(t *testing.T) {
	t.Parallel()
	s, repo := notifWorld(&fakeAccessChecker{denyInProject: map[string]bool{"bob:p-1": true}})
	s.SetTicketProjects(projectOfTickets{})
	for i, ticket := range []string{"t-1", "t-gone"} {
		ev := notifEvFor(t, "play.run_finished", map[string]any{"trail_id": "tr", "workspace_id": "ws-1", "play_label": "Fix", "target_type": "ticket", "target_id": ticket, "starter_id": "bob"})
		ev.ID = notifID(i)
		require.NoError(t, HandlePlayRunFinished(t.Context(), s, ev))
	}
	assert.Equal(t, map[string]string{"bob": "Fix finished on t-gone"}, repo.told(), "one that can't be asked for falls back to the workspace's own right")
}

func TestNotifPage_AWorkspaceTheyLeftReadsAsNotFound(t *testing.T) {
	t.Parallel()
	s, repo := notifWorld(&fakeAccessChecker{})
	repo.create(t, &Notification{ID: "n-1", UserID: "alice", WorkspaceID: "ws-1"})
	page := func(user string) error {
		_, _, err := s.Page(t.Context(), user, InboxFilter{WorkspaceID: " ws-1 "}, paging.Window{Limit: 5})
		return err
	}
	require.NoError(t, page("alice"))
	require.ErrorIs(t, page("dave"), apperrs.ErrNotFound)
	s.members = &fakeMemberStore{err: errors.New("disk I/O error")}
	require.ErrorContains(t, page("alice"), "disk I/O error")
}

func TestNotifMarkUnread_NeedsAPersonAndANotice(t *testing.T) {
	t.Parallel()
	s, repo := notifWorld(&fakeAccessChecker{})
	repo.create(t, &Notification{ID: "n-1", UserID: "alice", WorkspaceID: "ws-1", Read: true})
	require.ErrorIs(t, s.MarkUnread(t.Context(), " ", "n-1"), apperrs.ErrInvalid)
	require.ErrorIs(t, s.MarkUnread(t.Context(), "alice", " "), apperrs.ErrInvalid)
	require.ErrorIs(t, s.MarkUnread(t.Context(), "bob", "n-1"), apperrs.ErrNotFound)
	assert.True(t, repo.notifsFor("alice")[0].Read)
}

func TestUnreadByWorkspace_AReadThatFailsIsNoZero(t *testing.T) {
	t.Parallel()
	s, repo := notifWorld(&fakeAccessChecker{})
	repo.countErr = errors.New("disk I/O error")
	_, err := s.UnreadByWorkspace(t.Context(), "alice", "")
	require.ErrorIs(t, err, repo.countErr)
	repo.countErr = nil
	s.access = &failingAccess{}
	_, err = s.UnreadByWorkspace(t.Context(), "alice", "")
	require.Error(t, err)
}

// fakeMail keeps whose mail was changed.
type fakeMail struct{ who string }

func (f *fakeMail) SetMailPreference(_ context.Context, userID string, _, level *string) (MailPreference, error) {
	f.who = userID
	return MailPreference{Level: *level, MailOn: true}, nil
}

func TestSetMailPreference_RefusedWhereTheServerSendsNone(t *testing.T) {
	t.Parallel()
	s, _ := notifWorld(&fakeAccessChecker{})
	level := "mentions"
	_, err := s.SetMailPreference(t.Context(), "alice", nil, &level)
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	mail := &fakeMail{}
	got, err := s.WithMailPreferences(mail).SetMailPreference(t.Context(), "alice", nil, &level)
	require.NoError(t, err)
	assert.Equal(t, "mentions", got.Level)
	assert.Equal(t, "alice", mail.who)
}

// fakeDigests keeps each reader's last week filed; counts are what shipped by project.
type fakeDigests struct {
	readers []ShippedReader
	counts  map[string]ShippedCount
	windows []ShippedWindow
	err     error
	events  []eventbus.OutboxEvent
}

func (f *fakeDigests) ShippedCounts(_ context.Context, _, _ []string, _ permissions.StackReach, w ShippedWindow) (map[string]ShippedCount, error) {
	f.windows = append(f.windows, w)
	return f.counts, f.err
}

func (f *fakeDigests) ShippedDigestOn(_ context.Context, userID string) (bool, error) {
	for _, r := range f.readers {
		if r.UserID == userID {
			return true, nil
		}
	}
	return false, nil
}

func (f *fakeDigests) SetShippedDigest(_ context.Context, userID string, on bool, ev eventbus.OutboxEvent) error {
	if on {
		f.readers = append(f.readers, ShippedReader{UserID: userID})
	}
	f.events = append(f.events, ev)
	return nil
}

func (f *fakeDigests) ShippedDigestReaders(context.Context) ([]ShippedReader, error) {
	return f.readers, nil
}

func (f *fakeDigests) MarkShippedDigest(_ context.Context, userID string, through time.Time) error {
	for i := range f.readers {
		if f.readers[i].UserID == userID {
			f.readers[i].SentThrough = through
		}
	}
	return nil
}

type everyStack struct{}

func (everyStack) CallerStacks(context.Context, string, permissions.Action) (permissions.StackReach, bool, error) {
	return permissions.StackReach{}, true, nil
}

func TestFileShippedDigests_FilesEachReadersWeekOnce(t *testing.T) {
	t.Parallel()
	s, repo := notifWorld(&fakeAccessChecker{denyInProject: map[string]bool{"bob:p-1": true}})
	now := notifFixedNow // a Sunday
	s.now = func() time.Time { return now }
	require.ErrorIs(t, s.SetShippedDigest(t.Context(), "alice", true), apperrs.ErrInvalid, "a server that keeps none")
	wait, err := s.FileShippedDigests(t.Context())
	require.NoError(t, err)
	assert.Equal(t, shippedIdle, wait)

	digests := &fakeDigests{counts: map[string]ShippedCount{"p-1": {Tickets: 1, Deploys: 3}, "p-2": {}, "p-gone": {Tickets: 2}}}
	s.WithShippedDigest(digests, everyStack{})
	require.NoError(t, s.SetShippedDigest(t.Context(), "alice", true))
	require.NoError(t, s.SetShippedDigest(t.Context(), "bob", true))
	on, err := s.ShippedDigestOn(t.Context(), "carol")
	require.NoError(t, err)
	assert.False(t, on)
	assert.Equal(t, ShippedDigestChangedEvent{UserID: "alice", On: true}, digests.events[0].Payload)

	wait, err = s.FileShippedDigests(t.Context())
	require.NoError(t, err)
	assert.Equal(t, 12*time.Hour, wait, "until the week ends on Monday at midnight")
	_, err = s.FileShippedDigests(t.Context())
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"alice": "Shipped in  last week: 1 ticket, 3 deploys"}, repo.told(), "nothing for an empty project, a deleted one or one bob can't open")

	now = now.Add(wait)
	digests.err = errors.New("disk I/O error")
	_, err = s.FileShippedDigests(t.Context())
	require.ErrorIs(t, err, digests.err)
	digests.err = nil
	_, err = s.FileShippedDigests(t.Context())
	require.NoError(t, err)
	assert.Len(t, repo.notifsFor("alice"), 2, "a week that failed is filed by the next pass")
	last := digests.windows[len(digests.windows)-1]
	assert.Equal(t, 7*24*time.Hour, last.Until.Sub(last.Since))
}
