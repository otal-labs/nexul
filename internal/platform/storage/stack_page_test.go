package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/otal-labs/nexul/internal/deploy"
)

// TestStackPage_RunbooksAreReadFromTheLinks: read from the project's docs instead, a page of stacks costs every stack
// times every doc, over a second at 3,000 of each.
func TestStackPage_RunbooksAreReadFromTheLinks(t *testing.T) {
	t.Parallel()
	s := newTrailStore(t)
	for name, query := range map[string]string{
		"the runbook rule":                "SELECT s.id FROM stacks s WHERE NOT " + passes[deploy.RuleRunbook],
		"the runbooks of stacks in reach": "SELECT s.project_id FROM " + linkedRunbooks + " WHERE d.project_id = s.project_id AND s.project_id = ?",
	} {
		plan := queryPlan(t, s.db, query, "[]")
		assert.Contains(t, plan, "SEARCH d USING INDEX sqlite_autoindex_docs_1 (id=?)", name)
	}
}
