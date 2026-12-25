package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
	"github.com/otal-labs/nexul/internal/tickets"
)

// TestMigration0537_PriorityLabelsSetTheFieldOnce upgrades tickets carrying priority labels: only one with no priority
// takes its label's, the highest of several; labels and updated_at stay, one history row says why, and no event is
// written. A second start changes nothing, a label added since included.
func TestMigration0537_PriorityLabelsSetTheFieldOnce(t *testing.T) {
	type want struct {
		before int
		labels []string
		after  tickets.Priority
	}
	cases := map[string]want{
		"already-low":  {1, []string{"priority:urgent"}, tickets.PriorityLow},
		"no-label":     {0, nil, tickets.PriorityNone},
		"other-labels": {0, []string{"high-priority", "my-priority:high", "priority", "priority:", "priority:highest", "urgent"}, tickets.PriorityNone},
		"urgent":       {0, []string{"priority:urgent"}, tickets.PriorityUrgent},
		"any-case":     {0, []string{"Priority:HIGH"}, tickets.PriorityHigh},
		"medium":       {0, []string{"priority:medium"}, tickets.PriorityNormal},
		"normal":       {0, []string{"priority:normal"}, tickets.PriorityNormal},
		"low":          {0, []string{"bug", "priority:low"}, tickets.PriorityLow},
		"two":          {0, []string{"priority:high", "priority:low"}, tickets.PriorityHigh},
	}
	db := migrateBefore(t, "0537")
	for id, c := range cases {
		_, err := db.Exec(`INSERT INTO tickets (id, title, body, status, priority, created_at, updated_at) VALUES (?, ?, '', 'open', ?, 1, 7)`, id, "Title "+id, c.before)
		require.NoError(t, err)
		for _, l := range c.labels {
			_, err := db.Exec(`INSERT INTO ticket_labels (ticket_id, label) VALUES (?, ?)`, id, l)
			require.NoError(t, err)
		}
	}
	searchTrigger := func() (sql string) {
		require.NoError(t, db.QueryRow(`SELECT sql FROM sqlite_master WHERE name = 'tickets_fts_au'`).Scan(&sql))
		return sql
	}
	before := searchTrigger()
	migrateUpTo(t, db, "0538")
	assert.Equal(t, before, searchTrigger(), "search still follows an edit, by the trigger as it was")
	require.NoError(t, Migrate(db), "every later migration applies on top, as an upgrade would")

	repo := &TicketsRepo{db: db, q: sqlcgen.New(db)}
	for id, c := range cases {
		got, err := repo.GetByID(t.Context(), id)
		require.NoError(t, err)
		assert.Equal(t, c.after, got.Priority, id)
		assert.ElementsMatch(t, c.labels, got.Labels, "%s keeps its labels", id)
		assert.EqualValues(t, 7, got.UpdatedAt.Unix(), "%s was not worked on", id)

		changes, err := repo.ListChanges(t.Context(), id)
		require.NoError(t, err)
		if c.after.Rank() == c.before {
			assert.Empty(t, changes, id)
			assert.EqualValues(t, 1, got.Revision, id)
			continue
		}
		require.Len(t, changes, 1, id)
		assert.Equal(t, []any{tickets.FieldPriority, "", string(c.after), tickets.Actor{Kind: tickets.ActorKindUpgrade}},
			[]any{changes[0].Field, changes[0].From, changes[0].To, changes[0].Actor}, id)
		assert.EqualValues(t, 2, got.Revision, "%s: a save that read it before is told it changed", id)
	}
	assert.Zero(t, count(t, db, `SELECT COUNT(*) FROM outbox`), "an upgrade tells nobody")

	_, err := db.Exec(`INSERT INTO ticket_labels (ticket_id, label) VALUES ('no-label', 'priority:high')`)
	require.NoError(t, err)
	require.NoError(t, Migrate(db), "a second start")
	late, err := repo.GetByID(t.Context(), "no-label")
	require.NoError(t, err)
	assert.Equal(t, tickets.PriorityNone, late.Priority, "a label added after the upgrade is only a label")
}
