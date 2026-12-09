package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMigration0194_MachinesStartWithTheDiskRuleOffAndNoSamples upgrades a database that holds a machine: it keeps its
// row with the disk rule off and no open episode, takes one sample a minute, and takes its samples with it when deleted.
func TestMigration0194_MachinesStartWithTheDiskRuleOffAndNoSamples(t *testing.T) {
	db := migrateBefore(t, "0194")
	_, err := db.Exec(`INSERT INTO machines (id, name, stack_root, reported_hostname, first_seen, last_seen) VALUES ('m-acme', 'acme', '/data/nexul', '', 1, 1)`)
	require.NoError(t, err)

	require.NoError(t, Migrate(db))

	var enabled int
	var since *int64
	require.NoError(t, db.QueryRow(`SELECT disk_alert, disk_alert_since FROM machines WHERE id = 'm-acme'`).Scan(&enabled, &since))
	assert.Zero(t, enabled, "no machine starts alerting")
	assert.Nil(t, since)

	insert := `INSERT INTO machine_metrics (machine_id, minute, disk_used, disk_total, memory_used, memory_total) VALUES ('m-acme', ?, 1, 2, 0, 0)`
	_, err = db.Exec(insert, 60)
	require.NoError(t, err)
	_, err = db.Exec(insert, 60)
	assert.Error(t, err, "a machine has one sample a minute")
	_, err = db.Exec(`DELETE FROM machines WHERE id = 'm-acme'`)
	require.NoError(t, err)
	var samples int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM machine_metrics`).Scan(&samples))
	assert.Zero(t, samples, "a deleted machine takes its samples")
}
