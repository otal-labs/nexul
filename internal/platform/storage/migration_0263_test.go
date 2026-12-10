package storage

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/tickets"
)

// TestMigration0263_AFormIsFoundByItsAddressOnlyWhileOnAndItsTicketsAreAStrangers upgrades a database holding a
// project, then saves and reads its form the way the use-case does.
func TestMigration0263_AFormIsFoundByItsAddressOnlyWhileOnAndItsTicketsAreAStrangers(t *testing.T) {
	db := migrateBefore(t, "0263")
	_, err := db.Exec(`
INSERT INTO projects (id, name, prefix, position, workspace_id, created_at, updated_at) VALUES ('p-web', 'Web', 'WEB', 0, 'workspace-default', 1, 1);
INSERT INTO tickets (id, project_id, number, title, body, status, position, created_at, updated_at, reporter_kind) VALUES
    ('t-form', 'p-web', 1, 'a', '', 'open', 0, 1, 1, 'form'), ('t-person', 'p-web', 2, 'b', '', 'open', 1, 1, 1, 'user');`)
	require.NoError(t, err)
	require.NoError(t, Migrate(db))
	repo := New(db, []byte("0123456789abcdef0123456789abcdef")).Tickets
	ctx := t.Context()

	_, err = repo.IntakeForm(ctx, "p-web")
	require.ErrorIs(t, err, apperrs.ErrNotFound, "a project starts with no form")
	at := time.Unix(1_800_000_000, 0).UTC()
	require.NoError(t, repo.SaveIntakeForm(ctx, &tickets.IntakeForm{ProjectID: "p-web", Site: "site-a", Title: "Report a bug", UpdatedBy: "u-1", UpdatedAt: at}))
	got, err := repo.IntakeFormBySite(ctx, "site-a")
	require.NoError(t, err)
	assert.Equal(t, tickets.IntakeForm{ProjectID: "p-web", Site: "site-a", Title: "Report a bug", UpdatedBy: "u-1", UpdatedAt: at}, *got)

	_, err = db.Exec(`UPDATE workspaces SET archived_at = 1 WHERE id = 'workspace-default'`)
	require.NoError(t, err)
	_, err = repo.IntakeFormBySite(ctx, "site-a")
	require.ErrorIs(t, err, apperrs.ErrNotFound, "an archived workspace's form answers as an address that never existed")
	_, err = db.Exec(`UPDATE workspaces SET archived_at = NULL WHERE id = 'workspace-default'`)
	require.NoError(t, err)

	require.NoError(t, repo.SaveIntakeForm(ctx, &tickets.IntakeForm{ProjectID: "p-web", Title: "Report a bug", UpdatedBy: "u-1", UpdatedAt: at}))
	_, err = repo.IntakeFormBySite(ctx, "")
	require.ErrorIs(t, err, apperrs.ErrNotFound, "an off form has no address")
	_, err = repo.IntakeFormBySite(ctx, "site-a")
	require.ErrorIs(t, err, apperrs.ErrNotFound)

	_, err = db.Exec(`INSERT INTO attachments (id, ticket_id, name, content_type, size, data, created_at) VALUES ('f-1', 't-form', 'shot.png', 'image/png', 3, x'000000', 1)`)
	require.NoError(t, err)
	reports, stored, err := repo.IntakeFiledSince(ctx, "p-web", time.Unix(1, 0))
	require.NoError(t, err)
	assert.Equal(t, []int64{1, 3}, []int64{int64(reports), stored}, "a day's cap counts the form's reports and their images, not a person's")
	reports, _, err = repo.IntakeFiledSince(ctx, "p-web", time.Unix(2, 0))
	require.NoError(t, err)
	assert.Zero(t, reports, "only since then")

	stranger, err := repo.StrangerWritten(ctx, []string{"t-form", "t-person"})
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{"t-form": true}, stranger, "a form's ticket is fenced in prompts and skipped by auto plays")

	_, err = db.Exec(`DELETE FROM tickets; DELETE FROM projects WHERE id = 'p-web'`)
	require.NoError(t, err)
	_, err = repo.IntakeForm(ctx, "p-web")
	require.ErrorIs(t, err, apperrs.ErrNotFound, "the form goes with its project")
}
