package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// TestDocCreate_ItsAuthorsRightsComeWithItOrNothingDoes: a role that only writes docs leaves its holder unable to delete or
// share a doc of their own whose rule was never written.
func TestDocCreate_ItsAuthorsRightsComeWithItOrNothingDoes(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	_, err := f.db.Exec(`CREATE TRIGGER stop BEFORE INSERT ON permission_overwrites WHEN NEW.resource_type = 'doc' BEGIN SELECT RAISE(ABORT, 'stopped'); END`)
	require.NoError(t, err)
	_, err = f.svc.docsSvc.Create(as(uEditor), pGeneral, "Runbook", "")
	require.Error(t, err)
	var left int
	require.NoError(t, f.db.QueryRow(`SELECT COUNT(*) FROM docs WHERE title = 'Runbook'`).Scan(&left))
	assert.Zero(t, left, "a doc its author can neither delete nor share")

	_, err = f.db.Exec(`DROP TRIGGER stop`)
	require.NoError(t, err)
	d, err := f.svc.docsSvc.Create(as(uEditor), pGeneral, "Runbook", "")
	require.NoError(t, err)
	for _, action := range permissions.CreatorGrant {
		ok, err := f.svc.accessSvc.Can(t.Context(), uEditor, d.ID, action)
		require.NoError(t, err)
		assert.True(t, ok, action)
	}
}
