package storage

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/email"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// TestEmailRepo_ReplyTargetHoldsOnlyWhileItsAddressDoes: a reply address answers for its ticket only before it expires
// and while its person's missed-item mail still goes to the address it was mailed to; a mint clears expired rows.
func TestEmailRepo_ReplyTargetHoldsOnlyWhileItsAddressDoes(t *testing.T) {
	db := newTestDB(t)
	_, err := db.Exec(`
INSERT INTO users (id, login, created_at, updated_at) VALUES ('u-alice', 'alice', 1, 1);
INSERT INTO tickets (id, project_id, number, title, status, created_at, updated_at) VALUES ('tkt-1', 'project-general', 1, 'Printer', 'open', 1, 1);
INSERT INTO email_preferences (user_id, address, level, mailed_through, unsubscribe_token, updated_at) VALUES ('u-alice', 'alice@example.com', 'all', 0, 'u1', 0);`)
	require.NoError(t, err)
	repo := New(db, testEncKey).Email
	ctx := t.Context()
	now := time.Unix(1_000_000, 0)
	mint := func(hash string, expires time.Time) {
		require.NoError(t, repo.MintReplyToken(ctx, email.ReplyToken{Hash: hash, UserID: "u-alice", TicketID: "tkt-1", Address: "alice@example.com", ExpiresAt: expires}, now))
	}
	mint("old", now.Add(-time.Second))
	mint("live", now.Add(time.Hour))

	got, err := repo.ReplyTarget(ctx, "live", now)
	require.NoError(t, err)
	assert.Equal(t, email.ReplyTarget{UserID: "u-alice", TicketID: "tkt-1", ProjectID: "project-general", Address: "alice@example.com"}, got)
	_, err = repo.ReplyTarget(ctx, "live", now.Add(time.Hour))
	require.ErrorIs(t, err, apperrs.ErrNotFound, "expired")
	var rows int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM email_reply_tokens WHERE token_hash = 'old'`).Scan(&rows))
	assert.Zero(t, rows, "the next mint cleared the expired one")

	for name, state := range map[string]string{
		"a person no longer active": `UPDATE users SET account_status = 'disabled' WHERE id = 'u-alice'`,
		"missed-item mail off":      `UPDATE email_preferences SET level = 'off' WHERE user_id = 'u-alice'`,
	} {
		_, err = db.Exec(state)
		require.NoError(t, err)
		mint(name, now.Add(time.Hour))
		_, err = repo.ReplyTarget(ctx, name, now)
		require.ErrorIs(t, err, apperrs.ErrNotFound, "a row minted while %s still reads as none", name)
		_, err = db.Exec(`UPDATE users SET account_status = 'active'; UPDATE email_preferences SET level = 'all'`)
		require.NoError(t, err)
	}
	mint("live", now.Add(time.Hour))

	_, err = db.Exec(`INSERT INTO email_unsubscribed (address, at) VALUES ('ALICE@example.com', 1)`)
	require.NoError(t, err)
	_, err = repo.ReplyTarget(ctx, "live", now)
	require.ErrorIs(t, err, apperrs.ErrNotFound, "an unsubscribed address, in any case")
}
