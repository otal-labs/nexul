package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMigration0605_AddsDegradedEpisodesBesideOldOutages upgrades a database with outages of every age: they stay as they were,
// a container holds at most one open degraded episode, and a deleted stack takes its episodes with it.
func TestMigration0605_AddsDegradedEpisodesBesideOldOutages(t *testing.T) {
	t.Parallel()
	db := migrateBefore(t, "0605")
	_, err := db.Exec(`
INSERT INTO stacks (id, name, slug, machine, strategy, created_at, updated_at) VALUES ('s-acme', 'acme', 'acme', '', 'compose', 1, 1);
INSERT INTO service_outages (id, stack_id, service, container, started_at, ended_at) VALUES ('o-old', 's-acme', 'web', '', 1, 2), ('o-open', 's-acme', 'web', 'acme-web-1', 0, NULL);`)
	require.NoError(t, err)

	require.NoError(t, Migrate(db))

	assert.Equal(t, []string{"o-old web 1", "o-open web 0"}, upgradeColumn(t, db, `SELECT id || ' ' || service || ' ' || started_at FROM service_outages ORDER BY 1`))
	insert := `INSERT INTO degraded_episodes (id, stack_id, service, container, started_at, ended_at) VALUES (?, 's-acme', 'web', 'acme-web-1', 10, ?)`
	for _, row := range []struct {
		id    string
		ended any
	}{{"over-1", 20}, {"over-2", 30}, {"open-1", nil}} {
		_, err = db.Exec(insert, row.id, row.ended)
		require.NoError(t, err, row.id)
	}
	_, err = db.Exec(insert, "open-2", nil)
	require.Error(t, err, "a container never has two open episodes")
	_, err = db.Exec(`DELETE FROM stacks WHERE id = 's-acme'`)
	require.NoError(t, err)
	assert.Empty(t, upgradeColumn(t, db, `SELECT id FROM degraded_episodes`))
}
