package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/tickets"
)

// TestMigration0216_ExistingTicketsKeepNoPriorityAndTheirLabels upgrades a database whose ticket carries an imported
// priority label: the ticket reads as no priority, the label stays, and a rank past urgent is refused.
func TestMigration0216_ExistingTicketsKeepNoPriorityAndTheirLabels(t *testing.T) {
	db := migrateBefore(t, "0216")
	_, err := db.Exec(`
INSERT INTO tickets (id, title, body, status, created_at, updated_at) VALUES ('t-old', 'Old', '', 'open', 1, 1);
INSERT INTO ticket_labels (ticket_id, label) VALUES ('t-old', 'priority:high');`)
	require.NoError(t, err)
	migrateUpTo(t, db, "0537") // which converts the label (ADR 0572)

	assert.Equal(t, 1, count(t, db, `SELECT COUNT(*) FROM tickets JOIN ticket_labels ON ticket_id = id WHERE id = 't-old' AND priority = 0 AND label = 'priority:high'`), "nothing is converted")

	_, err = db.Exec(`UPDATE tickets SET priority = 5 WHERE id = 't-old'`)
	require.Error(t, err, "a rank is 0 to 4")
}

// TestMigration0216_APriorityListReadsThePriorityIndex holds ticket_list's priority filter to its index on a database
// that was never analysed, where the planner would otherwise read the project by creation and sort it.
func TestMigration0216_APriorityListReadsThePriorityIndex(t *testing.T) {
	db := migrateBefore(t, "0216")
	require.NoError(t, Migrate(db))
	for name, scope := range map[string]tickets.TicketScope{"every project": {All: true}, "readable projects": {ProjectIDs: []string{"p-web"}}} {
		f := tickets.TicketFilter{ProjectID: "p-web", Priorities: []tickets.Priority{tickets.PriorityUrgent, tickets.PriorityHigh}}
		q := ticketsQuery(f, scope)
		stmt, args := q.window(paging.Window{Limit: 50})
		plan := queryPlan(t, db, stmt, args...)
		assert.Contains(t, plan, "idx_tickets_project_priority", "%s: %s", name, plan)
		assert.NotContains(t, plan, "TEMP B-TREE FOR ORDER BY", "%s: %s", name, plan)
	}
}
