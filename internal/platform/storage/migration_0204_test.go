package storage

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMigration0204_ATicketHoldsOneParentAndADeletedParentFreesItsChildren upgrades a database holding links of every
// earlier kind, then checks a second parent is refused and a parent's delete takes only its children's parent links.
func TestMigration0204_ATicketHoldsOneParentAndADeletedParentFreesItsChildren(t *testing.T) {
	db := migrateBefore(t, "0204")
	_, err := db.Exec(`
INSERT INTO tickets (id, title, body, status, created_at, updated_at) VALUES
    ('t-epic', 'Epic', '', 'open', 1, 1), ('t-other', 'Other epic', '', 'open', 1, 1), ('t-child', 'Child', '', 'open', 1, 1);
INSERT INTO ticket_links (ticket_id, kind, target_id, created_at) VALUES ('t-child', 'blocked_by', 't-epic', 1), ('t-child', 'found_in', 't-other', 1);
`)
	require.NoError(t, err)
	script, err := migrationFS.ReadFile("migrations/0204_ticket_parents.sql")
	require.NoError(t, err)
	require.NoError(t, applyMigration(db, "0204_ticket_parents", string(script)))
	require.NoError(t, Migrate(db), "every later migration applies on top, as an upgrade would")

	_, err = db.Exec(`INSERT INTO ticket_links (ticket_id, kind, target_id, created_at) VALUES ('t-child', 'parent', 't-epic', 2)`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO ticket_links (ticket_id, kind, target_id, created_at) VALUES ('t-child', 'parent', 't-other', 2)`)
	require.Error(t, err, "a ticket holds one parent")

	_, err = db.Exec(`DELETE FROM tickets WHERE id = 't-other'`)
	require.NoError(t, err)
	assert.Equal(t, 1, count(t, db, `SELECT COUNT(*) FROM ticket_links WHERE ticket_id = 't-child' AND kind = 'parent'`), "another ticket's delete leaves the parent link")
	_, err = db.Exec(`DELETE FROM tickets WHERE id = 't-epic'`)
	require.NoError(t, err)
	assert.Equal(t, 1, count(t, db, `SELECT COUNT(*) FROM tickets WHERE id = 't-child'`), "the child stays")
	assert.Zero(t, count(t, db, `SELECT COUNT(*) FROM ticket_links WHERE ticket_id = 't-child'`))
}

// TestMigration0204_SubProgressReadsOnlyParentLinks holds the board's counts to the parent index on a database that was
// never analysed, where the planner would otherwise scan every link of every kind.
func TestMigration0204_SubProgressReadsOnlyParentLinks(t *testing.T) {
	db := migrateBefore(t, "0204")
	require.NoError(t, Migrate(db))
	src, err := os.ReadFile("queries/ticket_links.sql")
	require.NoError(t, err)
	_, query, _ := strings.Cut(string(src), "-- name: ListTicketSubProgress :many\n")
	query, _, _ = strings.Cut(query, ";")
	query = regexp.MustCompile(`sqlc\.arg\(\w+\)`).ReplaceAllString(query, "?")
	plan := queryPlan(t, db, query, true, "[]")
	assert.Contains(t, plan, "USING INDEX idx_ticket_links_parent", plan)
	assert.NotContains(t, plan, "idx_ticket_links_to", plan)
}
