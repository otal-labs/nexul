package storage_test

import (
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"

	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
	"github.com/otal-labs/nexul/internal/tickets"
)

const waiters = 6

// waitGraph is who waits on whom, as the store holds it, and which tickets are merged into which; tickets are named by place.
type waitGraph struct {
	waits [waiters][waiters]bool
	// into is one more than the ticket this one is merged into, 0 for none.
	into [waiters]int
}

// reaches reports whether from waits on to, directly or through others.
func (g waitGraph) reaches(from, to int) bool {
	seen, next := map[int]bool{}, []int{from}
	for len(next) > 0 {
		at := next[0]
		next = next[1:]
		for blocker, waits := range g.waits[at] {
			if !waits || seen[blocker] {
				continue
			}
			if blocker == to {
				return true
			}
			seen[blocker] = true
			next = append(next, blocker)
		}
	}
	return false
}

func (g waitGraph) String() (out string) {
	for a := range g.waits {
		for b, waits := range g.waits[a] {
			if waits {
				out += fmt.Sprintf("%d waits on %d. ", a, b)
			}
		}
		if g.into[a] > 0 {
			out += fmt.Sprintf("%d is merged into %d. ", a, g.into[a]-1)
		}
	}
	return out
}

// blockers is six tickets whose links and merges a case starts without.
type blockers struct {
	db    *sql.DB
	store *storage.Store
	svc   *tickets.Service
	ids   []string
}

func newBlockers(t *testing.T) blockers {
	b := blockers{db: migrated.DB(t)}
	_, err := b.db.ExecContext(t.Context(), `INSERT INTO users (id, login, created_at, updated_at) VALUES ('alice', 'alice', 1, 1)`)
	require.NoError(t, err)
	b.store = storage.New(b.db, []byte("0123456789abcdef0123456789abcdef"))
	b.svc = tickets.NewService(b.store.Tickets, b.store.Statuses, nil)
	b.svc.SetGate(allowAll{})
	b.svc.SetMerges(b.store.Tickets)
	for i := range waiters {
		tk, err := b.svc.Create(person(), "project-general", fmt.Sprint("ticket ", i), "", "", "")
		require.NoError(t, err)
		b.ids = append(b.ids, tk.ID)
	}
	return b
}

func (b blockers) graph(t *rapid.T) (g waitGraph) {
	rows, err := b.db.QueryContext(person(), `SELECT ticket_id, target_id, 0 FROM ticket_links WHERE kind = 'blocked_by' UNION ALL SELECT ticket_id, into_id, 1 FROM ticket_merges`)
	require.NoError(t, err)
	for rows.Next() {
		var from, to string
		var merged bool
		require.NoError(t, rows.Scan(&from, &to, &merged))
		i, j := slices.Index(b.ids, from), slices.Index(b.ids, to)
		if merged {
			g.into[i] = j + 1
			continue
		}
		g.waits[i][j] = true
	}
	require.NoError(t, errors.Join(rows.Err(), rows.Close()))
	return g
}

// step takes one step between tickets a and c and reports whether it was refused, and whether it should have been.
func (b blockers) step(t *rapid.T, step string, before waitGraph, a, c int) (refused, want bool) {
	ctx, from, to := person(), b.ids[a], b.ids[c]
	switch step {
	case "waits on":
		_, err := b.svc.AddBlocker(ctx, from, to)
		return err != nil, before.reaches(c, a) || before.into[a] > 0 || before.into[c] > 0
	case "waits on, checked before another landed":
		err := b.store.Tickets.PutLink(ctx, tickets.TicketLink{TicketID: from, Kind: tickets.LinkBlockedBy, TargetID: to, CreatedAt: time.Unix(1, 0)}, nil)
		return err != nil, before.reaches(c, a) || before.into[a] > 0 || before.into[c] > 0
	case "stops waiting on":
		_, err := b.svc.RemoveBlocker(ctx, from, to)
		return err != nil, before.into[a] > 0
	case "is merged into":
		_, err := b.svc.Merge(ctx, from, to)
		return err != nil, before.into[a] > 0 || before.into[c] > 0
	case "is un-merged beside":
		err := b.svc.Unmerge(identitytest.OwnDevice(ctx), from)
		return err != nil, before.into[a] == 0 || before.into[before.into[a]-1] > 0
	}
	t.Fatalf("no such step: %s", step)
	return false, false
}

// Merging 4 into 1 moved "4 waits on 2" to 1 while 2 was merged away, and un-merging 2 put back that it waits on 1.
func TestUnmerge_ABlockerThatWouldCloseACircleStaysAway(t *testing.T) {
	b := newBlockers(t)
	link := func(a, c int) {
		t.Helper()
		_, err := b.svc.AddBlocker(person(), b.ids[a], b.ids[c])
		require.NoError(t, err)
	}
	merge := func(a, c int) {
		t.Helper()
		_, err := b.svc.Merge(person(), b.ids[a], b.ids[c])
		require.NoError(t, err)
	}
	waitsOn := func(a int) (out []string) {
		t.Helper()
		set, err := b.svc.Links(person(), b.ids[a])
		require.NoError(t, err)
		for _, l := range set.BlockedBy {
			out = append(out, l.Title)
		}
		return out
	}
	link(4, 2)
	link(2, 1)
	link(2, 0)
	link(4, 3)
	merge(2, 3)
	merge(4, 1)
	require.Equal(t, []string{"ticket 2"}, waitsOn(1))

	require.NoError(t, b.svc.Unmerge(identitytest.OwnDevice(person()), b.ids[2]))

	assert.Equal(t, []string{"ticket 0"}, waitsOn(2), "its other blocker is back")
	assert.Equal(t, []string{"ticket 2"}, waitsOn(1))
	assert.Empty(t, waitsOn(3), "the ticket it was merged into never waited on either itself")
	history, err := b.svc.History(person(), b.ids[2])
	require.NoError(t, err)
	assert.True(t, slices.ContainsFunc(history.Changes, func(c tickets.Change) bool {
		return c.Field == tickets.FieldBlockedBy && c.From == b.ids[1] && c.To == "" && c.Actor.UserID == "alice"
	}), "its history says which one stayed away: %v", history.Changes)
}

// Whatever order people link, unlink, merge and un-merge tickets in, and even when a link was checked before another landed,
// no ticket comes to wait on itself, a link is refused exactly when it would make one, and the board shows as blocked the
// tickets whose own page says so.
func TestBlockers_AnyOrder_NoTicketWaitsOnItself(t *testing.T) {
	b := newBlockers(t)
	rapid.Check(t, func(rt *rapid.T) {
		for _, stmt := range []string{`DELETE FROM ticket_links`, `DELETE FROM ticket_merges`, `UPDATE tickets SET status = (SELECT id FROM statuses WHERE project_id = 'project-general' AND kind = 'backlog' LIMIT 1), position = rowid`} {
			_, err := b.db.ExecContext(t.Context(), stmt)
			require.NoError(rt, err)
		}
		var g waitGraph
		var done []string
		for range rapid.IntRange(1, 14).Draw(rt, "steps") {
			pair := rapid.SliceOfNDistinct(rapid.IntRange(0, waiters-1), 2, 2, rapid.ID[int]).Draw(rt, "pair")
			a, c := pair[0], pair[1]
			step := rapid.SampledFrom([]string{"waits on", "waits on, checked before another landed", "waits on", "waits on, checked before another landed", "stops waiting on", "is merged into", "is merged into", "is un-merged beside"}).Draw(rt, "step")
			if g.waits[a][c] && strings.HasPrefix(step, "waits on") {
				continue
			}
			done = append(done, fmt.Sprint(a, " ", step, " ", c))
			refused, want := b.step(rt, step, g, a, c)
			if refused != want {
				rt.Fatalf("%q: refused %v, want %v, where %v", done, refused, want, g)
			}
			g = b.graph(rt)
			for i := range waiters {
				if g.reaches(i, i) {
					rt.Fatalf("%q: ticket %d waits on itself, where %v", done, i, g)
				}
			}
		}
		board, err := b.svc.UnclearedBlockers(person())
		require.NoError(rt, err)
		for i, id := range b.ids {
			set, err := b.svc.Links(person(), id)
			require.NoError(rt, err)
			if _, blocked := board[id]; blocked != set.Blocked {
				rt.Fatalf("%q: ticket %d is blocked on the board %v, on its page %v", done, i, blocked, set.Blocked)
			}
		}
	})
}
