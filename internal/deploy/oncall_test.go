package deploy_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
)

// rotaPeople has every login as its own user id; the role r-ops is held by its rota, and closed can't read the stack.
type rotaPeople struct {
	deploy.People
	rota   []string
	closed []string
	// unread is the project whose rota can't be read.
	unread string
	// unreadAccess is why nobody's access to the stack can be read, noted as access notes it.
	unreadAccess error
}

func (p *rotaPeople) Rota(_ context.Context, projectID, roleID string) (string, []string, error) {
	if projectID == p.unread {
		return "", nil, errors.New("database is locked")
	}
	if roleID != "r-ops" {
		return "", nil, nil
	}
	return "Ops", p.rota, nil
}

func (p *rotaPeople) Rotas(ctx context.Context, _ string, rotations []deploy.Rotation) (map[string][]deploy.RotaPerson, error) {
	out := map[string][]deploy.RotaPerson{}
	for _, r := range rotations {
		_, logins, err := p.Rota(ctx, r.ProjectID, r.RoleID)
		if err != nil {
			return nil, err
		}
		for _, login := range logins {
			out[r.ProjectID] = append(out[r.ProjectID], deploy.RotaPerson{Login: login, Reads: p.ReadsStack(ctx, login, r.ProjectID, "")})
		}
	}
	return out, nil
}

func (p *rotaPeople) Member(_ context.Context, _, login string) (string, string, bool, error) {
	return login, login, true, nil
}

func (p *rotaPeople) Logins(_ context.Context, userIDs []string) (map[string]string, error) {
	out := map[string]string{}
	for _, id := range userIDs {
		out[id] = id
	}
	return out, nil
}

func (p *rotaPeople) ReadsStack(ctx context.Context, userID, _, _ string) bool {
	permissions.NoteUnread(ctx, p.unreadAccess)
	return p.unreadAccess == nil && !slices.Contains(p.closed, userID)
}

type onCallFixture struct {
	svc    *deploy.Service
	db     *sql.DB
	store  *storage.Store
	people *rotaPeople
	now    time.Time
}

// newOnCallFixture is the shop stack on the r-ops rotation, turned on a minute ago on a Monday of alice's turn.
func newOnCallFixture(t *testing.T) *onCallFixture {
	t.Helper()
	db := migrated.DB(t)
	store := storage.New(db, []byte("0123456789abcdef0123456789abcdef"))
	f := &onCallFixture{svc: newService(t, store), db: db, store: store, people: &rotaPeople{rota: []string{"alice", "bob"}}, now: time.Date(2026, 12, 21, 3, 0, 0, 0, time.UTC)}
	f.svc.SetGate(episodeGate{})
	f.svc.SetOwnership(store.StackOwnership, f.people, nil)
	f.svc.SetOutageRepo(store.Outages)
	f.svc.SetEpisodes(store.Episodes, runsReadable(true))
	f.svc.SetOnCall(store.OnCall)
	deploy.SetClock(f.svc, func() time.Time { return f.now })
	f.exec(t, `INSERT INTO stacks (id, project_id, name, slug, machine, strategy, created_at, updated_at) VALUES (?, 'project-general', 'shop', 'shop', 'm1', 'compose', 1, 1)`, episodeStack)
	_, err := f.svc.SetOnCallRole(identitytest.OwnDevice(signedIn()), "project-general", "r-ops")
	require.NoError(t, err)
	f.now = f.now.Add(time.Minute)
	return f
}

func (f *onCallFixture) exec(t *testing.T, q string, args ...any) {
	t.Helper()
	_, err := f.db.ExecContext(t.Context(), q, args...)
	require.NoError(t, err)
}

func (f *onCallFixture) down(t *testing.T, id, service string) {
	t.Helper()
	require.NoError(t, f.store.Outages.Open(t.Context(), &deploy.Outage{ID: id, StackID: episodeStack, Service: service, Container: service, StartedAt: f.now, ExitCode: 137}))
}

// pass runs one pass of the loop and returns the pages it sent, taken off the outbox.
func (f *onCallFixture) pass(t *testing.T) ([]deploy.OnCallPagedEvent, time.Duration) {
	t.Helper()
	f.exec(t, `DELETE FROM outbox`)
	wait, err := f.svc.SendPages(t.Context())
	require.NoError(t, err)
	rows, err := f.store.Outbox.Unpublished(t.Context(), 100)
	require.NoError(t, err)
	var pages []deploy.OnCallPagedEvent
	for _, r := range rows {
		var e deploy.OnCallPagedEvent
		require.Equal(t, deploy.TopicOnCallPaged, r.Topic)
		require.NoError(t, json.Unmarshal(r.Payload, &e))
		pages = append(pages, e)
	}
	return pages, wait
}

func TestSendPages_RepeatsEveryFiveMinutesUntilAcknowledgedOrOver(t *testing.T) {
	f := newOnCallFixture(t)
	f.down(t, "o-1", "api")

	pages, wait := f.pass(t)
	require.Len(t, pages, 1, "a crash pages at once")
	assert.Equal(t, "alice", pages[0].UserID)
	assert.Equal(t, []string{"api"}, pages[0].Services)
	assert.Equal(t, "exit 137", pages[0].Reason)
	assert.Equal(t, 5*time.Minute, wait)

	f.now = f.now.Add(4 * time.Minute)
	f.down(t, "o-2", "web")
	pages, wait = f.pass(t)
	assert.Empty(t, pages, "a second service joins the page already going, not one of its own")
	assert.Equal(t, time.Minute, wait)

	f.now = f.now.Add(time.Minute)
	pages, _ = f.pass(t)
	require.Len(t, pages, 1)
	assert.Equal(t, []string{"api", "web"}, pages[0].Services)
	assert.Equal(t, 2, pages[0].Page)

	n, err := f.svc.AcknowledgePage(identitytest.OwnDevice(signedIn()), episodeStack)
	require.NoError(t, err)
	assert.Equal(t, 2, n)
	f.now = f.now.Add(29 * time.Minute)
	pages, wait = f.pass(t)
	assert.Empty(t, pages, "an acknowledged outage is quiet")
	assert.Equal(t, time.Minute, wait)

	require.NoError(t, f.store.Outages.Close(t.Context(), "o-2", f.now))
	f.now = f.now.Add(time.Minute)
	pages, _ = f.pass(t)
	require.Len(t, pages, 1, "still down once the acknowledgement lapses, it pages again")
	assert.Equal(t, []string{"api"}, pages[0].Services)

	require.NoError(t, f.store.Outages.Close(t.Context(), "o-1", f.now))
	f.now = f.now.Add(5 * time.Minute)
	pages, _ = f.pass(t)
	assert.Empty(t, pages, "a service that is back pages nobody")
}

func TestSendPages_AStackThatCannotBePagedForKeepsNoOtherWaiting(t *testing.T) {
	f := newOnCallFixture(t)
	f.exec(t, `INSERT INTO projects (id, workspace_id, name, prefix, position, created_at, updated_at) VALUES ('project-ops', 'workspace-default', 'Ops', 'OPS', 9, 1, 1)`)
	f.exec(t, `INSERT INTO stacks (id, project_id, name, slug, machine, strategy, created_at, updated_at) VALUES ('stack-first', 'project-ops', 'first', 'first', 'm1', 'compose', 1, 1)`)
	_, err := f.svc.SetOnCallRole(identitytest.OwnDevice(signedIn()), "project-ops", "r-ops")
	require.NoError(t, err)
	f.people.unread = "project-ops"
	require.NoError(t, f.store.Outages.Open(t.Context(), &deploy.Outage{ID: "o-0", StackID: "stack-first", Service: "api", Container: "api", StartedAt: f.now}))
	f.down(t, "o-1", "api")
	f.exec(t, `DELETE FROM outbox`)

	_, err = f.svc.SendPages(t.Context())
	require.ErrorContains(t, err, "database is locked", "the pass is tried again soon")
	rows, err := f.store.Outbox.Unpublished(t.Context(), 100)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, deploy.TopicOnCallPaged, rows[0].Topic)
}

func TestSendPages_StopsAfterTwelve(t *testing.T) {
	f := newOnCallFixture(t)
	f.down(t, "o-1", "api")
	for i := 1; i <= 12; i++ {
		pages, _ := f.pass(t)
		require.Len(t, pages, 1)
		assert.Equal(t, i, pages[0].Page)
		assert.Equal(t, i == 12, pages[0].Last)
		f.now = f.now.Add(5 * time.Minute)
	}
	pages, _ := f.pass(t)
	assert.Empty(t, pages)
}

func TestSendPages_PagesOnlyWhoIsOnCallAndCanOpenTheStack(t *testing.T) {
	for name, tc := range map[string]struct {
		set  func(t *testing.T, f *onCallFixture)
		want string
	}{
		"the turn's person can't open it, so the next one": {func(_ *testing.T, f *onCallFixture) { f.people.closed = []string{"alice"} }, "bob"},
		"nobody can open it":     {func(_ *testing.T, f *onCallFixture) { f.people.closed = []string{"alice", "bob"} }, ""},
		"the next week's person": {func(_ *testing.T, f *onCallFixture) { f.now = f.now.Add(7 * 24 * time.Hour) }, "bob"},
		"the rotation was turned off": {func(t *testing.T, f *onCallFixture) {
			_, err := f.svc.SetOnCallRole(identitytest.OwnDevice(signedIn()), "project-general", "")
			require.NoError(t, err)
		}, ""},
		"down since before the rotation was turned on": {func(t *testing.T, f *onCallFixture) {
			f.exec(t, `UPDATE service_outages SET started_at = started_at - 120`)
		}, ""},
		"a branch deployment":   {func(t *testing.T, f *onCallFixture) { f.exec(t, `UPDATE stacks SET derived_from = 'base'`) }, ""},
		"an archived workspace": {func(t *testing.T, f *onCallFixture) { f.exec(t, `UPDATE workspaces SET archived_at = 1`) }, ""},
	} {
		t.Run(name, func(t *testing.T) {
			f := newOnCallFixture(t)
			f.down(t, "o-1", "api")
			tc.set(t, f)
			pages, wait := f.pass(t)
			assert.Positive(t, wait, "a pass that pages nobody doesn't spin")
			if tc.want == "" {
				assert.Empty(t, pages)
				return
			}
			require.Len(t, pages, 1)
			assert.Equal(t, tc.want, pages[0].UserID)
		})
	}
}

// Told as a refusal, a fault pages the wrong person, or nobody for five minutes.
func TestSendPages_WhileAccessCannotBeRead_FailsThePassAndPagesTheTurnsPersonAfter(t *testing.T) {
	f := newOnCallFixture(t)
	f.down(t, "o-1", "api")
	f.people.unreadAccess = errors.New("disk I/O error")
	_, err := f.svc.SendPages(t.Context())
	require.ErrorContains(t, err, "disk I/O error", "the loop tries a failed pass again in seconds")

	f.people.unreadAccess = nil
	pages, _ := f.pass(t)
	require.Len(t, pages, 1)
	assert.Equal(t, "alice", pages[0].UserID)
}

func TestAcknowledgePage_TakesTheOnePagedOrStacksWrite(t *testing.T) {
	for name, tc := range map[string]struct {
		paged   string
		refused []permissions.Action
		want    error
	}{
		"the person paged, without stacks:write": {"alice", []permissions.Action{permissions.StacksWrite}, nil},
		"someone else, without stacks:write":     {"bob", []permissions.Action{permissions.StacksWrite}, apperrs.ErrConflict},
		"someone else who may change the stack":  {"bob", nil, nil},
		"the person paged, who lost stacks:read": {"alice", []permissions.Action{permissions.StacksWrite, permissions.StacksRead}, apperrs.ErrConflict},
	} {
		t.Run(name, func(t *testing.T) {
			f := newOnCallFixture(t)
			f.down(t, "o-1", "api")
			f.people.rota = []string{tc.paged}
			f.pass(t)
			f.down(t, "o-unpaged", "web")
			f.svc.SetGate(episodeGate{refused: tc.refused})
			if tl, err := f.svc.EpisodeTimeline(signedIn(), episodeStack, "o-1", ""); err == nil {
				assert.Equal(t, tc.paged == "alice", tl.PagedYou, "what the outage's page offers Acknowledge by")
			}
			_, err := f.svc.AcknowledgePage(identitytest.OwnDevice(signedIn()), episodeStack)
			require.ErrorIs(t, err, tc.want)
			var acked int
			require.NoError(t, f.db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM service_outages WHERE acknowledged_by = 'alice'`).Scan(&acked))
			assert.Equal(t, tc.want == nil, acked == 1, "never the outage nobody was paged for")
		})
	}
}

func TestSetOnCallRole_Refuses(t *testing.T) {
	f := newOnCallFixture(t)
	_, err := f.svc.SetOnCallRole(identitytest.OwnDevice(signedIn()), "project-general", "r-elsewhere")
	require.ErrorIs(t, err, apperrs.ErrInvalid, "a role of another workspace")
	f.svc.SetGate(episodeGate{refused: []permissions.Action{permissions.StacksWrite}})
	_, err = f.svc.SetOnCallRole(identitytest.OwnDevice(signedIn()), "project-general", "r-ops")
	require.ErrorIs(t, err, apperrs.ErrForbidden, "putting people on call takes stacks:write")
}

func TestOnCallShifts_AreTheWeeksFromThisOneForWhoReadsTheStacks(t *testing.T) {
	f := newOnCallFixture(t)
	monday := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	shifts, err := f.svc.OnCallShifts(signedIn(), "workspace-default", monday.AddDate(0, 0, -20), monday.AddDate(0, 0, 14))
	require.NoError(t, err)
	assert.Equal(t, []deploy.OnCallShift{
		{ProjectID: "project-general", Login: "alice", StartsAt: monday, EndsAt: monday.AddDate(0, 0, 7)},
		{ProjectID: "project-general", Login: "bob", StartsAt: monday.AddDate(0, 0, 7), EndsAt: monday.AddDate(0, 0, 14)},
	}, shifts)

	f.svc.SetGate(episodeGate{refused: []permissions.Action{permissions.StacksRead}})
	shifts, err = f.svc.OnCallShifts(signedIn(), "workspace-default", monday, monday.AddDate(0, 0, 14))
	require.NoError(t, err)
	assert.Empty(t, shifts)
	_, err = f.svc.OnCall(signedIn(), "project-general")
	require.ErrorIs(t, err, apperrs.ErrForbidden)
}

// up closes id, as a service that stayed up a minute does.
func (f *onCallFixture) up(t *testing.T, id string) {
	t.Helper()
	require.NoError(t, f.store.Outages.Close(t.Context(), id, f.now))
}

// TestSendPages_AFlappingServicePagesAsOneOutage goes down and up every two minutes for 80 minutes, each time as a new
// outage: the pages keep their five minutes, their numbers and their hour across them.
func TestSendPages_AFlappingServicePagesAsOneOutage(t *testing.T) {
	f := newOnCallFixture(t)
	var sent []deploy.OnCallPagedEvent
	var at []time.Time
	for i := range 40 {
		id := fmt.Sprintf("o-%d", i)
		f.down(t, id, "api")
		for range 2 {
			pages, _ := f.pass(t)
			for _, p := range pages {
				sent, at = append(sent, p), append(at, f.now)
			}
			f.now = f.now.Add(time.Minute)
		}
		f.up(t, id)
	}
	require.Len(t, sent, 12, "an hour's worth, however often it came back")
	for i := range sent {
		assert.Equal(t, i+1, sent[i].Page)
		if i > 0 {
			assert.GreaterOrEqual(t, at[i].Sub(at[i-1]), 5*time.Minute)
		}
	}
	assert.True(t, sent[11].Last)

	f.now = f.now.Add(31 * time.Minute)
	f.down(t, "o-later", "api")
	pages, _ := f.pass(t)
	require.Len(t, pages, 1, "half an hour up is another outage")
	assert.Equal(t, 1, pages[0].Page)
}

// TestSendPages_AnAcknowledgementHoldsAcrossAFlap: taking a service up quiets its next crash too, never another service's.
func TestSendPages_AnAcknowledgementHoldsAcrossAFlap(t *testing.T) {
	f := newOnCallFixture(t)
	f.down(t, "o-1", "api")
	f.pass(t)
	_, err := f.svc.AcknowledgePage(identitytest.OwnDevice(signedIn()), episodeStack)
	require.NoError(t, err)
	f.now = f.now.Add(2 * time.Minute)
	f.up(t, "o-1")
	f.down(t, "o-2", "api")
	pages, wait := f.pass(t)
	assert.Empty(t, pages)
	assert.Equal(t, 28*time.Minute, wait)

	f.down(t, "o-3", "web")
	pages, _ = f.pass(t)
	require.Len(t, pages, 1, "another service going down is news")
	assert.Equal(t, []string{"web"}, pages[0].Services)
	f.up(t, "o-3")

	f.now = f.now.Add(28 * time.Minute)
	pages, _ = f.pass(t)
	require.Len(t, pages, 1, "and it pages again once the half hour is over")
	assert.Equal(t, 2, pages[0].Page)
}

// TestSendPages_AnotherServiceKeepsTheStacksFiveMinutes: one back up and another down a minute later is one page every
// five minutes, not two.
func TestSendPages_AnotherServiceKeepsTheStacksFiveMinutes(t *testing.T) {
	f := newOnCallFixture(t)
	f.down(t, "o-1", "api")
	f.pass(t)
	f.now = f.now.Add(time.Minute)
	f.up(t, "o-1")
	f.down(t, "o-2", "web")
	pages, wait := f.pass(t)
	assert.Empty(t, pages)
	assert.Equal(t, 4*time.Minute, wait)
}

func TestOnCallShifts_RefusesARangeFarFromNow(t *testing.T) {
	f := newOnCallFixture(t)
	for name, from := range map[string]time.Time{
		"long past": f.now.AddDate(-2, 0, 0), "far ahead": f.now.AddDate(2, 0, 0), "past what a duration holds": time.Date(9000, 1, 1, 0, 0, 0, 0, time.UTC),
	} {
		_, err := f.svc.OnCallShifts(signedIn(), "workspace-default", from, from.AddDate(0, 0, 14))
		require.ErrorIs(t, err, apperrs.ErrInvalid, name)
	}
}

// events runs do on an empty outbox and returns the payloads it left there on topic.
func events[T any](t *testing.T, f *onCallFixture, topic string, do func()) []T {
	t.Helper()
	f.exec(t, `DELETE FROM outbox`)
	do()
	rows, err := f.store.Outbox.Unpublished(t.Context(), 100)
	require.NoError(t, err)
	out := []T{}
	for _, r := range rows {
		if r.Topic != topic {
			continue
		}
		var e T
		require.NoError(t, json.Unmarshal(r.Payload, &e))
		out = append(out, e)
	}
	return out
}

// TestOutageOver_TellsWhoWasPagedOnceNothingThatPagedIsDown drives the runner's own report of what is running.
func TestOutageOver_TellsWhoWasPagedOnceNothingThatPagedIsDown(t *testing.T) {
	f := newOnCallFixture(t)
	running := func(services ...string) func() {
		return func() {
			states := []map[string]any{}
			for _, s := range services {
				states = append(states, map[string]any{"container": s, "project": "shop", "service": s, "state": "running"})
			}
			payload, err := json.Marshal(map[string]any{"machine": "m1", "states": states})
			require.NoError(t, err)
			require.NoError(t, f.svc.HandleContainerStates(t.Context(), eventbus.Event{ID: "ev", Topic: deploy.TopicRunnerContainerStates, Payload: payload}))
		}
	}
	f.down(t, "o-old", "api")
	f.pass(t)
	require.NoError(t, f.store.Outages.Close(t.Context(), "o-old", f.now.Add(time.Minute)))
	f.now = f.now.Add(2 * time.Hour)
	began := f.now
	f.down(t, "o-1", "api")
	f.pass(t)
	f.now = f.now.Add(5 * time.Minute)
	f.down(t, "o-2", "web")
	f.pass(t)
	f.now = f.now.Add(time.Minute)
	f.down(t, "o-unpaged", "worker")

	assert.Empty(t, events[deploy.OnCallOverEvent](t, f, deploy.TopicOnCallOver, running("api")), "web is still down")
	over := events[deploy.OnCallOverEvent](t, f, deploy.TopicOnCallOver, running("web"))
	require.Len(t, over, 1)
	assert.Equal(t, "alice", over[0].UserID)
	assert.Equal(t, "web", over[0].Service)
	assert.True(t, over[0].Since.Equal(began), "api went down first and paged, and web before it was back")
	assert.Empty(t, events[deploy.OnCallOverEvent](t, f, deploy.TopicOnCallOver, running("worker")), "nobody was paged for it")
}

// TestOnCall_TellsPeopleARolePutThemOnCall: everyone in the role when it goes on call, and whoever is given it later.
func TestOnCall_TellsPeopleARolePutThemOnCall(t *testing.T) {
	f := newOnCallFixture(t)
	monday := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	f.people.rota = []string{"alice", "bob", "carol"}
	f.people.closed = []string{"carol"}
	first, err := f.svc.OnCallShifts(signedIn(), "workspace-default", monday, monday.AddDate(0, 0, 21))
	require.NoError(t, err)
	weeks := map[string]time.Time{}
	for _, s := range slices.Backward(first) {
		weeks[s.Login] = s.StartsAt
	}
	deliver := func(handle func(context.Context, eventbus.Event) error, id string, payload any) func() {
		return func() {
			raw, err := json.Marshal(payload)
			require.NoError(t, err)
			require.NoError(t, handle(t.Context(), eventbus.Event{ID: id, Payload: raw}))
		}
	}

	changed := deliver(f.svc.HandleOnCallChanged, "ev-1", deploy.OnCallChangedEvent{ProjectID: "project-general", RoleID: "r-ops", ActorID: "alice"})
	told := events[deploy.OnCallAssignedEvent](t, f, deploy.TopicOnCallAssigned, func() { changed(); changed() })
	require.Len(t, told, 1, "a change delivered twice is told once")
	assert.Equal(t, "alice", told[0].ActorID)
	got := map[string]time.Time{}
	for _, p := range told[0].People {
		got[p.UserID] = p.StartsAt
	}
	assert.Equal(t, weeks, got, "each person's first week is the calendar's, and carol, who can't open the stacks, has none")

	given := func(id string, roles ...string) []deploy.OnCallAssignedEvent {
		return events[deploy.OnCallAssignedEvent](t, f, deploy.TopicOnCallAssigned, deliver(f.svc.HandleRolesGiven, id, map[string]any{"user_id": "bob", "workspace_id": "workspace-default", "actor_id": "alice", "role_ids_added": roles}))
	}
	told = given("ev-2", "r-ops")
	require.Len(t, told, 1)
	assert.Equal(t, []deploy.OnCallFirstWeek{{UserID: "bob", StartsAt: weeks["bob"]}}, told[0].People, "nobody else hears it again")
	assert.Empty(t, given("ev-3", "r-other"))

	saved := events[deploy.OnCallChangedEvent](t, f, deploy.TopicOnCallChanged, func() {
		_, err := f.svc.SetOnCallRole(identitytest.OwnDevice(signedIn()), "project-general", "r-ops")
		require.NoError(t, err)
	})
	assert.Empty(t, saved, "saving the role it has tells nobody again")
	saved = events[deploy.OnCallChangedEvent](t, f, deploy.TopicOnCallChanged, func() {
		_, err := f.svc.SetOnCallRole(identitytest.OwnDevice(signedIn()), "project-general", "")
		require.NoError(t, err)
	})
	require.Len(t, saved, 1)
	assert.Equal(t, "alice", saved[0].ActorID)
}

// TestRunPages_AfterARestartWaitsForTheRunnersToSayWhatIsDown: a service that came back while the server was down is still
// on record as down until its machine's runner has connected, and nobody is woken for it.
func TestRunPages_AfterARestartWaitsForTheRunnersToSayWhatIsDown(t *testing.T) {
	for name, tt := range map[string]struct {
		back  bool
		pages int
	}{
		"back meanwhile": {true, 0},
		"still down":     {false, 1},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := newOnCallFixture(t)
				f.down(t, "o-1", "api")
				paged, _ := f.pass(t)
				require.Len(t, paged, 1)
				f.exec(t, `DELETE FROM outbox`)

				restarted, began := f.now.Add(6*time.Minute), time.Now()
				deploy.SetClock(f.svc, func() time.Time { return restarted.Add(time.Since(began)) })
				ctx, stop := context.WithCancel(t.Context())
				ended := make(chan struct{})
				go func() {
					defer close(ended)
					f.svc.RunPages(ctx, func() <-chan struct{} { return nil }, slog.New(slog.DiscardHandler))
				}()
				time.Sleep(10 * time.Second)
				if tt.back {
					payload := `{"machine":"m1","states":[{"container":"api","project":"shop","service":"api","state":"running"}]}`
					require.NoError(t, f.svc.HandleContainerStates(t.Context(), eventbus.Event{ID: "ev", Topic: deploy.TopicRunnerContainerStates, Payload: []byte(payload)}))
				}
				time.Sleep(2 * time.Minute)
				stop()
				<-ended
				var sent int
				require.NoError(t, f.db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM outbox WHERE topic = ?`, deploy.TopicOnCallPaged).Scan(&sent))
				assert.Equal(t, tt.pages, sent)
			})
		})
	}
}

// TestOnCall_TellsWhoSetItOnceNobodyIsOnIt: the last person can go by a role, a membership, an account or a rule, and the
// events of one change come several at a time.
func TestOnCall_TellsWhoSetItOnceNobodyIsOnIt(t *testing.T) {
	f := newOnCallFixture(t)
	changed := func(payload string) []deploy.OnCallEmptyEvent {
		return events[deploy.OnCallEmptyEvent](t, f, deploy.TopicOnCallEmpty, func() {
			require.NoError(t, f.svc.HandleRotaChanged(t.Context(), eventbus.Event{ID: "ev", Payload: json.RawMessage(payload)}))
		})
	}
	const inWorkspace, account = `{"workspace_id":"workspace-default","role_id":"r-ops"}`, `{"user_id":"bob"}`

	f.people.rota = []string{"bob"}
	assert.Empty(t, changed(inWorkspace), "one is left")
	f.people.closed = []string{"bob"}
	assert.Empty(t, changed(`{"resource_type":"doc","resource_id":"d-1"}`), "a rule on a doc takes nobody off a rotation")
	want := []deploy.OnCallEmptyEvent{{WorkspaceID: "workspace-default", ProjectID: "project-general", Role: "Ops", SetBy: "alice"}}
	assert.Equal(t, want, changed(account))
	assert.Empty(t, changed(inWorkspace), "told once")

	f.people.closed = nil
	assert.Empty(t, changed(inWorkspace), "somebody is on call again")
	f.people.rota = nil
	assert.Equal(t, want, changed(inWorkspace), "and nobody again")

	_, err := f.svc.SetOnCallRole(identitytest.OwnDevice(signedIn()), "project-general", "r-ops")
	require.NoError(t, err)
	f.exec(t, `UPDATE workspaces SET archived_at = 1`)
	f.exec(t, `UPDATE on_call_rotations SET empty_told_at = 0`)
	assert.Empty(t, changed(account), "an archived workspace has nobody anywhere")
	f.exec(t, `UPDATE workspaces SET archived_at = NULL`)
	f.exec(t, `UPDATE on_call_rotations SET role_id = 'r-deleted'`)
	want[0].Role = ""
	assert.Equal(t, want, changed(inWorkspace), "its role was deleted")
}
