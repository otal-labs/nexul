package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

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
		assert.NotContains(t, plan, "(doc_id=?", name+" starts from the links, not from the docs the caller may open")
	}
}

// TestStackCatalog_RunbooksAreReadFromTheLinks: the catalog's own runbook read, which took 13 s at 3,000 of each when it
// walked the project's docs for every stack.
func TestStackCatalog_RunbooksAreReadFromTheLinks(t *testing.T) {
	t.Parallel()
	s, st := newCountedStore(t)
	_, err := s.Stacks.Catalog(t.Context(), []string{"stack-1"})
	require.NoError(t, err)
	query, args := st.Last()
	plan := queryPlan(t, s.db, query, args...)
	assert.Contains(t, plan, "SEARCH r USING PRIMARY KEY (stack_id=?)", plan)
	assert.Contains(t, plan, "SEARCH d USING INDEX sqlite_autoindex_docs_1 (id=?)", plan)
}
