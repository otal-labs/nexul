package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMigration0197_MailStaysOnOnlyWhereBookingAlreadySentIt upgrades two instances: one whose email connector booking
// pages already send through keeps sending, one without stays off, and running the script again changes nothing.
func TestMigration0197_MailStaysOnOnlyWhereBookingAlreadySentIt(t *testing.T) {
	for _, tt := range []struct {
		name      string
		connector bool
		want      []int
	}{
		{"an instance already mailing booking invites", true, []int{1}},
		{"an instance with no SMTP server", false, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			db := migrateBefore(t, "0197")
			if tt.connector {
				_, err := db.Exec(`INSERT INTO connector_credentials (connector_id, access_token, connected_by, connected_at, manual_fields) VALUES ('email', '', 'alice', 1, 'sealed')`)
				require.NoError(t, err)
			}

			migrateUpTo(t, db, "0197")
			script, err := migrationFS.ReadFile("migrations/0197_email.sql")
			require.NoError(t, err)
			_, err = db.Exec(string(script))
			require.NoError(t, err, "a second run is a no-op")

			rows, err := db.Query(`SELECT enabled FROM email_settings`)
			require.NoError(t, err)
			var got []int
			for rows.Next() {
				var on int
				require.NoError(t, rows.Scan(&on))
				got = append(got, on)
			}
			require.NoError(t, rows.Err())
			require.NoError(t, rows.Close())
			assert.Equal(t, tt.want, got)
		})
	}
}
