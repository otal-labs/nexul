package storage

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/tickets"
)

// TestMigration0245_CIReportsReplaceByCommitAndSuitePruneAndLeaveWithTheProject upgrades a database holding tickets with
// pull requests and branches, then stores reports the way the ingest route does.
func TestMigration0245_CIReportsReplaceByCommitAndSuitePruneAndLeaveWithTheProject(t *testing.T) {
	db := migrateBefore(t, "0245")
	_, err := db.Exec(`
INSERT INTO projects (id, name, prefix, position, workspace_id, created_at, updated_at) VALUES
    ('p-web', 'Web', 'WEB', 0, 'workspace-default', 1, 1), ('p-api', 'API', 'API', 1, 'workspace-default', 1, 1);
INSERT INTO tickets (id, project_id, number, title, body, status, position, created_at, updated_at) VALUES
    ('t-open', 'p-web', 1, 'a', '', 'open', 0, 1, 1), ('t-closed', 'p-web', 2, 'b', '', 'open', 1, 1, 1),
    ('t-branch', 'p-web', 3, 'c', '', 'open', 2, 1, 1), ('t-api', 'p-api', 1, 'd', '', 'open', 0, 1, 1);
INSERT INTO ticket_pr_links (ticket_id, pr_owner, pr_repo, pr_number, linked_at, pr_state) VALUES
    ('t-open', 'Acme', 'App', 7, 1, 'open'), ('t-closed', 'acme', 'app', 8, 1, 'closed'), ('t-api', 'acme', 'app', 9, 1, 'open');
INSERT INTO ticket_branch_links (ticket_id, branch_owner, branch_repo, branch_name, linked_at) VALUES
    ('t-branch', 'ACME', 'app', 'feat/x', 1);`)
	require.NoError(t, err)
	require.NoError(t, Migrate(db))
	repo := New(db, []byte("0123456789abcdef0123456789abcdef")).Tickets
	ctx := t.Context()

	_, err = repo.CIReportsSince(ctx, "p-web")
	require.ErrorIs(t, err, apperrs.ErrNotFound, "a project starts with reports off")
	at := time.Unix(1_800_000_000, 0).UTC()
	require.NoError(t, repo.SetCIReportToken(ctx, "p-web", "hash-1", "u-1", at))
	project, err := repo.ProjectOfCIReportToken(ctx, "hash-1")
	require.NoError(t, err)
	assert.Equal(t, "p-web", project)

	sha := func(c string) string { return strings.Repeat(c, 40) }
	report := func(id, commit, suite string, failed int, created int64) tickets.CIReport {
		return tickets.CIReport{ID: id, ProjectID: "p-web", Repository: "acme/app", Commit: commit, Branch: "feat/x", Suite: suite,
			Tests: 3, Passed: 3 - failed, Failed: failed, FailedTests: []tickets.CIFailedTest{{Name: "login", Message: "boom"}}, CreatedAt: time.Unix(created, 0)}
	}
	evt := eventbus.OutboxEvent{ID: "evt-1", Topic: tickets.TopicEvidenceChanged, Payload: tickets.EvidenceChangedEvent{TicketID: "t-open"}}
	require.NoError(t, repo.SaveCIReport(ctx, report("r-1", sha("a"), "unit", 1, 10), 3, nil, evt))
	require.NoError(t, repo.SaveCIReport(ctx, report("r-2", sha("a"), "unit", 0, 20), 3, nil), "a rerun of the same suite on the same commit")
	require.NoError(t, repo.SaveCIReport(ctx, report("r-3", sha("a"), "e2e", 0, 30), 3, nil))
	require.NoError(t, repo.SaveCIReport(ctx, report("r-4", sha("b"), "unit", 0, 40), 3, nil))
	require.NoError(t, repo.SaveCIReport(ctx, report("r-5", sha("c"), "unit", 0, 50), 3, nil), "the fourth row prunes the oldest")

	got, err := repo.CIReportsOn(ctx, "p-web", []string{"acme/app"}, []string{sha("a"), sha("b"), sha("c")}, nil)
	require.NoError(t, err)
	var gotIDs []string
	for _, r := range got {
		gotIDs = append(gotIDs, r.ID)
	}
	assert.Equal(t, []string{"r-5", "r-4", "r-3"}, gotIDs, "newest first; r-2 replaced r-1 and was pruned as the oldest")
	assert.Equal(t, []tickets.CIFailedTest{{Name: "login", Message: "boom"}}, got[0].FailedTests)
	onBranch, err := repo.CIReportsOn(ctx, "p-web", []string{"acme/app"}, nil, []string{"feat/x"})
	require.NoError(t, err)
	assert.Len(t, onBranch, 3)
	other, err := repo.CIReportsOn(ctx, "p-api", []string{"acme/app"}, []string{sha("c")}, []string{"feat/x"})
	require.NoError(t, err)
	assert.Empty(t, other, "a report stays in its token's project")
	var outbox int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM outbox WHERE id = 'evt-1'`).Scan(&outbox))
	assert.Equal(t, 1, outbox, "the evidence event is written with the report")

	require.NoError(t, repo.SetCIReportToken(ctx, "p-web", "", "", time.Time{}))
	_, err = repo.ProjectOfCIReportToken(ctx, "hash-1")
	require.ErrorIs(t, err, apperrs.ErrNotFound, "turning reports off revokes the token")

	_, err = db.Exec(`DELETE FROM tickets WHERE project_id = 'p-web'; DELETE FROM projects WHERE id = 'p-web'`)
	require.NoError(t, err)
	var left int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM ci_reports`).Scan(&left))
	assert.Zero(t, left, "a project's reports leave with it")
}
