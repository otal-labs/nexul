package deploy_test

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

const rotationProject = "project-general"

// The fixture's Monday is alice's week, the next bob's, then carol's.
var thisWeek = time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)

func newHandoverFixture(t *testing.T) *onCallFixture {
	t.Helper()
	f := newOnCallFixture(t)
	f.people.rota = []string{"alice", "bob", "carol"}
	for _, login := range f.people.rota {
		f.exec(t, `INSERT INTO users (id, login, created_at, updated_at) VALUES (?, ?, 1, 1)`, login, login)
	}
	// The rota's order is the fixture's own, so the week the clock is in is made alice's.
	for range f.people.rota {
		if who(t, f, thisWeek) == "alice" {
			return f
		}
		f.people.rota = append(f.people.rota[1:], f.people.rota[0])
	}
	t.Fatal("no order makes this week alice's")
	return nil
}

func person(login string) identity.OwnDevice {
	return identitytest.OwnDevice(identity.WithActor(context.Background(), identity.Actor{ID: login, Session: true}))
}

// who has the week as the calendar shows it.
func who(t *testing.T, f *onCallFixture, week time.Time) string {
	t.Helper()
	shifts, err := f.svc.OnCallShifts(signedIn(), "workspace-default", week, week.Add(time.Hour))
	require.NoError(t, err)
	require.Len(t, shifts, 1)
	return shifts[0].Login
}

func (f *onCallFixture) offer(t *testing.T, from string, week time.Time, to string) {
	t.Helper()
	_, err := f.svc.OfferWeek(person(from), rotationProject, week, to)
	require.NoError(t, err)
}

func (f *onCallFixture) accept(t *testing.T, who string, week time.Time) {
	t.Helper()
	_, err := f.svc.AnswerWeek(person(who), rotationProject, week, true)
	require.NoError(t, err)
}

// join puts login on the rota where the week becomes theirs, as a new holder can move everyone's turns.
func (f *onCallFixture) join(t *testing.T, login string, week time.Time) {
	t.Helper()
	rota := f.people.rota
	for i := range len(rota) + 1 {
		f.people.rota = slices.Insert(slices.Clone(rota), i, login)
		if who(t, f, week) == login {
			return
		}
	}
	t.Fatalf("no place on the rota makes the week %s's", login)
}

// rotaChanged delivers the event of a role losing or gaining a holder.
func (f *onCallFixture) rotaChanged(t *testing.T) []string {
	t.Helper()
	return whats(events[deploy.OnCallHandoverEvent](t, f, deploy.TopicOnCallHandover, func() {
		require.NoError(t, f.svc.HandleRotaChanged(t.Context(), eventbus.Event{ID: "ev", Payload: json.RawMessage(`{}`)}))
	}))
}

func whats(evts []deploy.OnCallHandoverEvent) []string {
	out := []string{}
	for _, e := range evts {
		out = append(out, e.What+" "+e.FromID+">"+e.ToID+" "+e.HeldBy)
	}
	return out
}

func TestOfferWeek_Refuses(t *testing.T) {
	next := thisWeek.AddDate(0, 0, 7)
	for name, tc := range map[string]struct {
		set  func(t *testing.T, f *onCallFixture)
		from string
		week time.Time
		to   string
		want error
	}{
		"a week that is someone else's":                 {nil, "alice", next, "carol", apperrs.ErrForbidden},
		"someone outside the role":                      {nil, "alice", thisWeek, "mallory", apperrs.ErrInvalid},
		"themselves":                                    {nil, "alice", thisWeek, "alice", apperrs.ErrInvalid},
		"someone in the role who can't open the stacks": {func(_ *testing.T, f *onCallFixture) { f.people.closed = []string{"bob"} }, "alice", thisWeek, "bob", apperrs.ErrInvalid},
		"a week that is over":                           {nil, "alice", thisWeek.AddDate(0, 0, -21), "bob", apperrs.ErrInvalid},
		"a day that starts no week":                     {nil, "alice", thisWeek.AddDate(0, 0, 1), "bob", apperrs.ErrInvalid},
		"a second person while the first is asked":      {func(t *testing.T, f *onCallFixture) { f.offer(t, "alice", thisWeek, "bob") }, "alice", thisWeek, "carol", apperrs.ErrConflict},
		"a project with no rotation": {func(t *testing.T, f *onCallFixture) {
			_, err := f.svc.SetOnCallRole(identitytest.OwnDevice(signedIn()), rotationProject, "")
			require.NoError(t, err)
		}, "alice", thisWeek, "bob", apperrs.ErrNotFound},
		"someone who can't read the stacks": {func(_ *testing.T, f *onCallFixture) {
			f.svc.SetGate(episodeGate{refused: []permissions.Action{permissions.StacksRead}})
		}, "alice", thisWeek, "bob", apperrs.ErrForbidden},
	} {
		t.Run(name, func(t *testing.T) {
			f := newHandoverFixture(t)
			if tc.set != nil {
				tc.set(t, f)
			}
			_, err := f.svc.OfferWeek(person(tc.from), rotationProject, tc.week, tc.to)
			require.ErrorIs(t, err, tc.want)
		})
	}
}

// TestHandover_PagesFollowOnlyAnAcceptedWeek: a running week offered leaves its first person paged until the other accepts.
func TestHandover_PagesFollowOnlyAnAcceptedWeek(t *testing.T) {
	f := newHandoverFixture(t)
	f.down(t, "o-1", "api")
	f.offer(t, "alice", thisWeek, "bob")
	pages, _ := f.pass(t)
	require.Len(t, pages, 1)
	assert.Equal(t, "alice", pages[0].UserID, "asked is not accepted")

	f.accept(t, "bob", thisWeek)
	f.now = f.now.Add(5 * time.Minute)
	pages, _ = f.pass(t)
	require.Len(t, pages, 1)
	assert.Equal(t, "bob", pages[0].UserID)

	got, err := f.svc.OnCall(signedIn(), rotationProject)
	require.NoError(t, err)
	assert.Equal(t, "bob", got.OnNow)
	assert.Equal(t, "alice", got.Weeks[0].For, "and why")

	f.people.closed = []string{"bob"}
	f.now = f.now.Add(5 * time.Minute)
	pages, _ = f.pass(t)
	require.Len(t, pages, 1)
	assert.Equal(t, "alice", pages[0].UserID, "someone who can't open the stack any more is never waited for")
}

func TestAnswerWeek_Refuses(t *testing.T) {
	next := thisWeek.AddDate(0, 0, 7)
	for name, tc := range map[string]struct {
		set  func(t *testing.T, f *onCallFixture)
		who  string
		want error
	}{
		"someone who wasn't asked": {nil, "alice", apperrs.ErrConflict},
		"after it was withdrawn": {func(t *testing.T, f *onCallFixture) {
			_, err := f.svc.WithdrawWeek(person("bob"), rotationProject, next)
			require.NoError(t, err)
		}, "carol", apperrs.ErrConflict},
		"once the week has begun":             {func(_ *testing.T, f *onCallFixture) { f.now = next }, "carol", apperrs.ErrConflict},
		"after leaving the role":              {func(_ *testing.T, f *onCallFixture) { f.people.rota = []string{"alice", "bob"} }, "carol", apperrs.ErrForbidden},
		"after the turns moved off the asker": {func(t *testing.T, f *onCallFixture) { f.join(t, "dave", next) }, "carol", apperrs.ErrConflict},
		"after another role was put on call": {func(t *testing.T, f *onCallFixture) {
			f.exec(t, `UPDATE on_call_rotations SET role_id = 'r-before'`)
			_, err := f.svc.SetOnCallRole(identitytest.OwnDevice(signedIn()), rotationProject, "r-ops")
			require.NoError(t, err)
		}, "carol", apperrs.ErrConflict},
	} {
		t.Run(name, func(t *testing.T) {
			f := newHandoverFixture(t)
			f.offer(t, "bob", next, "carol")
			if tc.set != nil {
				tc.set(t, f)
			}
			_, err := f.svc.AnswerWeek(person(tc.who), rotationProject, next, true)
			require.ErrorIs(t, err, tc.want)
			var taken int
			require.NoError(t, f.db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM on_call_handovers WHERE holder_id <> ''`).Scan(&taken))
			assert.Zero(t, taken)
		})
	}
}

func TestAnswerWeek_ANoLeavesTheWeekAndLetsSomeoneElseBeAsked(t *testing.T) {
	f := newHandoverFixture(t)
	f.offer(t, "alice", thisWeek, "bob")
	_, err := f.svc.AnswerWeek(person("bob"), rotationProject, thisWeek, false)
	require.NoError(t, err)
	assert.Equal(t, "alice", who(t, f, thisWeek))
	f.offer(t, "alice", thisWeek, "carol")
	f.accept(t, "carol", thisWeek)
	assert.Equal(t, "carol", who(t, f, thisWeek))

	f.offer(t, "carol", thisWeek, "alice")
	f.accept(t, "alice", thisWeek)
	got, err := f.svc.OnCall(signedIn(), rotationProject)
	require.NoError(t, err)
	assert.Equal(t, "alice", got.OnNow, "whoever took a week hands it on like one of their own")
	assert.Empty(t, got.Weeks[0].For, "back with who first had it, it is nobody's favour")
}

// TestSendPages_EndsARequestNobodyAnsweredWhenItsWeekBegins, and forgets a week once it is over.
func TestSendPages_EndsARequestNobodyAnsweredWhenItsWeekBegins(t *testing.T) {
	f := newHandoverFixture(t)
	next := thisWeek.AddDate(0, 0, 7)
	f.offer(t, "bob", next, "carol")
	f.offer(t, "alice", thisWeek, "carol")
	f.accept(t, "carol", thisWeek)
	f.exec(t, `DELETE FROM outbox`)
	wait, err := f.svc.SendPages(t.Context())
	require.NoError(t, err)
	assert.Equal(t, 24*time.Hour, wait, "it looks again at least daily")
	f.now = next.Add(-time.Hour)
	wait, err = f.svc.SendPages(t.Context())
	require.NoError(t, err)
	assert.Equal(t, time.Hour, wait)

	f.now = next
	ended := events[deploy.OnCallHandoverEvent](t, f, deploy.TopicOnCallHandover, func() {
		for range 2 {
			_, err := f.svc.SendPages(t.Context())
			require.NoError(t, err)
		}
	})
	assert.Equal(t, []string{"unanswered bob>carol "}, whats(ended), "told once")
	assert.Equal(t, "bob", who(t, f, next))
	var rows int
	require.NoError(t, f.db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM on_call_handovers`).Scan(&rows))
	assert.Zero(t, rows)
}

func TestSendPages_ARequestThatCannotBeEndedHoldsBackNoPage(t *testing.T) {
	f := newHandoverFixture(t)
	next := thisWeek.AddDate(0, 0, 7)
	f.offer(t, "bob", next, "carol")
	f.now = next
	f.down(t, "o-1", "api")
	f.exec(t, `CREATE TRIGGER stuck BEFORE UPDATE ON on_call_handovers BEGIN SELECT RAISE(ABORT, 'stuck'); END`)
	pages := events[deploy.OnCallPagedEvent](t, f, deploy.TopicOnCallPaged, func() {
		_, err := f.svc.SendPages(t.Context())
		require.ErrorIs(t, err, apperrs.ErrConflict, "the loop still logs it and tries again")
	})
	require.Len(t, pages, 1)
	assert.Equal(t, "bob", pages[0].UserID)
}

func TestHandleRotaChanged_SettlesWeeksOfWhoIsOffTheRotation(t *testing.T) {
	next := thisWeek.AddDate(0, 0, 7)
	t.Run("whoever took a week left", func(t *testing.T) {
		f := newHandoverFixture(t)
		f.offer(t, "alice", thisWeek, "carol")
		f.accept(t, "carol", thisWeek)
		assert.Empty(t, f.rotaChanged(t), "a change that touches neither leaves it")
		f.people.closed = []string{"carol"}
		assert.Equal(t, []string{"returned carol>alice alice"}, f.rotaChanged(t))
		f.people.closed = nil
		assert.Empty(t, f.rotaChanged(t))
		assert.Equal(t, "alice", who(t, f, thisWeek), "coming back doesn't take the week again")
	})
	t.Run("whoever was asked left", func(t *testing.T) {
		f := newHandoverFixture(t)
		f.offer(t, "bob", next, "carol")
		f.people.closed = []string{"carol"}
		assert.Equal(t, []string{"void bob>carol "}, f.rotaChanged(t))
	})
	t.Run("someone joined and the turns moved", func(t *testing.T) {
		f := newHandoverFixture(t)
		f.offer(t, "bob", next, "carol")
		f.offer(t, "alice", thisWeek, "carol")
		f.accept(t, "carol", thisWeek)
		f.join(t, "dave", next)
		assert.Equal(t, []string{"void bob>carol "}, f.rotaChanged(t))
		assert.Equal(t, "carol", who(t, f, thisWeek), "a week someone accepted stays theirs")
	})
}
