package storage

import (
	"database/sql"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
)

// TestMigration0553_EveryPictureMovesWhole upgrades people with pictures of every size a page boundary could cut.
func TestMigration0553_EveryPictureMovesWhole(t *testing.T) {
	t.Parallel()
	db := migrateBefore(t, "0553")
	_, err := db.Exec(`
WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 60)
INSERT INTO users (id, login, name, avatar_url, display_name, account_status, timezone, last_signed_in_at, avatar_override_url, created_at, updated_at)
SELECT 'u-' || i, 'person' || i, 'Person', 'https://avatar/' || i, iif(i % 2, 'P', NULL), iif(i % 7, 'active', 'disabled'), 'Europe/London', i,
    CASE i % 4 WHEN 0 THEN NULL WHEN 1 THEN 'data:image/png;base64,' || hex(randomblob(i * i * 40)) WHEN 2 THEN '' ELSE 'data:image/gif;base64,' || i END, i, i FROM n`)
	require.NoError(t, err)
	const people = `SELECT id, login || name || avatar_url || first_login_done || COALESCE(display_name, '-') || account_status || created_at || updated_at || timezone || last_signed_in_at FROM users`
	const objects = `SELECT name, sql FROM sqlite_master WHERE tbl_name = 'users' AND type <> 'table'`
	pictures := sumsOf(t, db, `SELECT id, avatar_override_url FROM users WHERE avatar_override_url IS NOT NULL`)
	persons, indexesAndTriggers := sumsOf(t, db, people), sumsOf(t, db, objects)
	require.Len(t, pictures, 45)

	require.NoError(t, Migrate(db))

	assert.Equal(t, pictures, sumsOf(t, db, `SELECT user_id, picture FROM user_pictures`), "an empty one stays apart from none")
	assert.Equal(t, persons, sumsOf(t, db, people))
	assert.Equal(t, indexesAndTriggers, sumsOf(t, db, objects))
	assert.Equal(t, []string{"ok"}, upgradeColumn(t, db, `PRAGMA integrity_check`))
	_, err = db.Exec(`DELETE FROM users WHERE id = 'u-1'`)
	require.NoError(t, err)
	assert.Len(t, sumsOf(t, db, `SELECT user_id, picture FROM user_pictures`), 44, "a person's picture goes with them")
}

// TestUsersRepo_APersonIsReadWithoutTheirPicture counts what every signed-in request pays: the same few pages whether
// the person uploaded 2 MB or nothing.
func TestUsersRepo_APersonIsReadWithoutTheirPicture(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	for _, id := range []string{"alice", "bob"} {
		_, _, err := s.Users.UpsertUser(t.Context(), newTestUser(id, id, id))
		require.NoError(t, err)
	}
	picture := "data:image/png;base64," + string(make([]byte, 2<<20))
	require.NoError(t, s.Users.SetProfileOverride(t.Context(), "alice", nil, &picture))
	read := func(id string, bytes int) int {
		return pagesRead(t, s.db, func(conn *sql.Conn) error {
			row, err := sqlcgen.New(conn).GetUserByID(t.Context(), id)
			assert.EqualValues(t, bytes, row.PictureBytes, id)
			return err
		})
	}

	assert.LessOrEqual(t, read("bob", -1), 6)
	assert.LessOrEqual(t, read("alice", len(picture)), 6)
}
