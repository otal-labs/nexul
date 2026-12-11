package main

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/access"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// TestDocFolderAllow_LetsItsPersonCreateAndCopyDocsThere: a reader's role holds docs:read and not docs:write, and a rule
// on one folder allows them docs:write and docs:clone. A folder's rule beats the project's, so they create and copy docs
// in that folder as they already edit and move them there, and nowhere else.
func TestDocFolderAllow_LetsItsPersonCreateAndCopyDocsThere(t *testing.T) {
	parallel(t)
	f := newPermFixture(t)
	s := f.svc.docsSvc
	const allowed = "folder-general-main"
	other, err := s.CreateFolder(as(uOwner), pGeneral, "", "Elsewhere")
	require.NoError(t, err)
	require.NoError(t, f.svc.accessSvc.SetRules(as(uOwner), uOwner, "folder", []string{allowed}, access.Targets{UserIDs: []string{uReader}},
		[]permissions.Action{permissions.DocsWrite, permissions.DocsClone}, access.StateAllow))

	mine, err := s.CreateInFolder(as(uReader), pGeneral, allowed, "Release notes", "Draft.")
	require.NoError(t, err, "the folder's Allow beats the project's role")
	_, err = s.Update(as(uReader), mine.ID, "Release notes", "Ready.")
	require.NoError(t, err)
	_, err = s.Clone(as(uReader), mine.ID, "")
	require.NoError(t, err, "a copy beside the original lands in the folder that allows it")

	_, err = s.CreateInFolder(as(uReader), pGeneral, other.ID, "Release notes", "Draft.")
	require.ErrorIs(t, err, apperrs.ErrForbidden, "no rule allows it in another folder")
	_, err = s.CreateInFolder(as(uOutsider), pGeneral, allowed, "Release notes", "Draft.")
	require.ErrorIs(t, err, apperrs.ErrNotFound, "someone outside the project still finds nothing")
}
