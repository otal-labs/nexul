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
	require.ErrorIs(t, err, apperrs.ErrNotFound, "someone outside the workspace still finds nothing")
}

// TestDocFolderRules_RefuseCreateAndCopyWhereTheyDeny: the folder check that lets a folder's Allow through still refuses
// where the rules say no: a folder's Deny beats the project's role, a project's Deny holds with no folder rule to
// lift it, someone outside the project finds nothing, and a copy needs reading its source.
func TestDocFolderRules_RefuseCreateAndCopyWhereTheyDeny(t *testing.T) {
	parallel(t)
	f := newPermFixture(t)
	s := f.svc.docsSvc
	rule := func(resourceType, id, user string, action permissions.Action, state string) {
		t.Helper()
		require.NoError(t, f.svc.accessSvc.SetRules(as(uOwner), uOwner, resourceType, []string{id}, access.Targets{UserIDs: []string{user}},
			[]permissions.Action{action}, state))
	}
	folder := func(name string) string {
		t.Helper()
		got, err := s.CreateFolder(as(uOwner), pGeneral, "", name)
		require.NoError(t, err)
		return got.ID
	}

	// uCopier's role writes and copies docs in the project; a Deny on one folder takes both there.
	locked := folder("Locked")
	inLocked, err := s.CreateInFolder(as(uOwner), pGeneral, locked, "Pricing", "Secret.")
	require.NoError(t, err)
	rule("folder", locked, uCopier, permissions.DocsWrite, access.StateDeny)
	_, err = s.CreateInFolder(as(uCopier), pGeneral, locked, "Pricing", "Mine.")
	require.ErrorIs(t, err, apperrs.ErrForbidden, "a folder's Deny beats the project's role")
	_, err = s.Clone(as(uCopier), inLocked.ID, "")
	require.ErrorIs(t, err, apperrs.ErrForbidden, "a copy beside its original needs writing in that folder")
	_, err = s.CreateInFolder(as(uCopier), pGeneral, "", "Pricing", "Mine.")
	require.NoError(t, err, "the Deny reaches that folder alone")

	// uWriter's role writes docs; a Deny on the project holds where no folder rule lifts it.
	rule("project", pGeneral, uWriter, permissions.DocsWrite, access.StateDeny)
	_, err = s.CreateInFolder(as(uWriter), pGeneral, "", "Roadmap", "Draft.")
	require.ErrorIs(t, err, apperrs.ErrForbidden, "a project's Deny with no folder Allow")

	// A project no role is listed in holds nobody but the Owner, whatever the folders say.
	project, err := f.svc.workspaceSvc.Create(as(uOwner), wsDefault, "Mobile", "MOB", "")
	require.NoError(t, err)
	_, err = s.Create(as(uCopier), project.ID, "Roadmap", "Draft.")
	require.ErrorIs(t, err, apperrs.ErrNotFound, "someone outside the project finds nothing")

	// A copy reads its source: a folder uCopier cannot read hides its docs from the copy too.
	hidden := folder("Hidden")
	inHidden, err := s.CreateInFolder(as(uOwner), pGeneral, hidden, "Payroll", "Secret.")
	require.NoError(t, err)
	rule("folder", hidden, uCopier, permissions.DocsRead, access.StateDeny)
	_, err = s.Clone(as(uCopier), inHidden.ID, "")
	require.ErrorIs(t, err, apperrs.ErrNotFound, "a copy needs reading its source")
}
