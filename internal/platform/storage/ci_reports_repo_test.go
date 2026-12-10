package storage

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestTicketsOnRepository_FindsTheTicketsWhoseHeadTheReportRanOn: past 200 other pull requests on the repository, a
// report still tells exactly the tickets whose pull request's head is its commit, the mirrored checks' commit first.
func TestTicketsOnRepository_FindsTheTicketsWhoseHeadTheReportRanOn(t *testing.T) {
	s := newTestStore(t)
	sha := func(i int) string { return fmt.Sprintf("%040d", i) }
	var q strings.Builder
	q.WriteString(`INSERT INTO projects (id, name, prefix, position, workspace_id, created_at, updated_at) VALUES ('p-web', 'Web', 'WEB', 0, 'workspace-default', 1, 1);`)
	link := func(id string, n int, linkedSHA, state string) {
		fmt.Fprintf(&q, `INSERT INTO tickets (id, project_id, number, title, body, status, position, created_at, updated_at) VALUES ('%s', 'p-web', %d, 't', '', 'open', %d, 1, 1);
INSERT INTO ticket_pr_links (ticket_id, pr_owner, pr_repo, pr_number, pr_sha, linked_at, pr_state) VALUES ('%s', 'Acme', 'App', %d, '%s', %d, '%s');`, id, n, n, id, n, linkedSHA, n, state)
	}
	for i := range 250 {
		link(fmt.Sprintf("t-merged-%03d", i), i+1, sha(i), "merged")
	}
	link("t-open-at-head", 301, sha(999), "open")
	link("t-closed-at-head", 302, sha(999), "closed")
	link("t-pushed-past", 303, sha(999), "open")
	link("t-pushed-to", 304, sha(1), "open")
	q.WriteString(`INSERT INTO code_reviews (id, pr_number, repo, status, created_at) VALUES ('rv-past', 303, 'Acme/App', 'pending', 1), ('rv-to', 304, 'Acme/App', 'pending', 1);
INSERT INTO code_review_checks (review_id, name, run_id, head_sha, status) VALUES ('rv-past', 'ci', 1, '` + sha(5) + `', 'completed'), ('rv-to', 'ci', 2, '` + sha(999) + `', 'completed');
INSERT INTO ticket_branch_links (ticket_id, branch_owner, branch_repo, branch_name, linked_at) VALUES ('t-merged-000', 'ACME', 'app', 'feat/x', 1);`)
	_, err := s.db.Exec(q.String())
	require.NoError(t, err)

	byHead, byBranch, err := s.Tickets.TicketsOnRepository(t.Context(), "p-web", "acme/app", sha(999), "feat/x")
	require.NoError(t, err)

	assert.ElementsMatch(t, []string{"t-open-at-head", "t-pushed-to"}, byHead, "a closed pull request, and one whose checks moved past the commit, hear nothing")
	assert.Equal(t, []string{"t-merged-000"}, byBranch)
}
