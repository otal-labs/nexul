package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMigration0603_MarksOnlyTheRecordsProvenToBeSomebodysOwn: a record nothing proves was there before counts as Nexul's,
// which goes on deleting it.
func TestMigration0603_MarksOnlyTheRecordsProvenToBeSomebodysOwn(t *testing.T) {
	t.Parallel()
	db := migrateBefore(t, "0603")
	_, err := db.Exec(`
INSERT INTO stacks (id, name, slug, machine, strategy, managed, created_at, updated_at) VALUES
    ('s-made', 'edge', 'edge', 'm', 'run', 1, 1, 1), ('s-found', 'cloudflared', 'cloudflared', 'm', 'run', 0, 1, 1);
INSERT INTO services (id, stack_id, name) VALUES ('c-made', 's-made', 'edge'), ('c-found', 's-found', 'cloudflared');
INSERT INTO dns_gateways (id, kind, docker_network, service_id, created_at, updated_at) VALUES
    ('g-made', 'tunnel', 'a', 's-made', 1000, 1000), ('g-found', 'tunnel', 'b', 'c-found', 1000, 1000), ('g-gone', 'proxy', 'c', 'gone', 1000, 1000);
INSERT INTO dns_exposures (id, gateway_id, hostname, service, port, record_id, created_at, updated_at) VALUES
    ('imported', 'g-found', 'a.example.com', 'web', 80, 'r1', 1004, 1004),
    ('imported without a record', 'g-found', 'b.example.com', 'web', 80, '', 1004, 1004),
    ('added to the imported gateway later', 'g-found', 'c.example.com', 'web', 80, 'r3', 5000, 5000),
    ('from the first release', 'g-gone', 'd.example.com', '', 0, 'r4', 0, 0),
    ('made with its gateway', 'g-made', 'e.example.com', 'web', 80, 'r5', 1000, 1000),
    ('tried on a record of its own', 'g-made', 'f.example.com', 'web', 80, 'r6', 1001, 1001),
    ('tried and kept', 'g-made', 'g.example.com', 'web', 80, 'r7', 1001, 1001),
    ('on trial during the upgrade', 'g-made', 'h.example.com', 'web', 80, 'r8', 1001, 1001);
INSERT INTO dns_trials (id, exposure_id, state, keep_record, deadline, created_at) VALUES
    ('t6', 'tried on a record of its own', 'confirmed', 0, 1, 1), ('t7', 'tried and kept', 'confirmed', 1, 1, 1),
    ('t8', 'on trial during the upgrade', 'pending', 1, 1, 1), ('t9', 'long gone', 'reverted', 1, 1, 1), ('t10', '', 'confirmed', 1, 1, 1);
INSERT INTO dns_service_hostnames (service, hostname, zone_id, zone, record_id, type, content, created_at) VALUES ('api', 'i.example.com', 'z1', 'example.com', 'r10', 'A', '192.0.2.7', 1);
INSERT INTO dns_tunnels (id, name, record_id, created_at, updated_at) VALUES ('t1', 'home', 'r9', 1, 1), ('t2', 'spare', '', 1, 1);`)
	require.NoError(t, err)

	require.NoError(t, Migrate(db))

	marked := upgradeColumn(t, db, `SELECT id FROM dns_exposures WHERE record_adopted = 1 ORDER BY 1`)
	assert.Equal(t, []string{"imported", "on trial during the upgrade", "tried and kept"}, marked)
	assert.Equal(t, []string{"home 0 ", "spare 0 "}, upgradeColumn(t, db, `SELECT name || ' ' || record_adopted || ' ' || record_before || left_records FROM dns_tunnels ORDER BY 1`))
	assert.Equal(t, []string{"api 0 "}, upgradeColumn(t, db, `SELECT service || ' ' || record_adopted || ' ' || record_before || left_records FROM dns_service_hostnames`), "one Nexul has deleted with its service so far")
}
