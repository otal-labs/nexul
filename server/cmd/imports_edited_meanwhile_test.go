package main

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/docs/richtext"
	"github.com/otal-labs/nexul/internal/imports"
)

func TestImport_ADocWrittenInWhileItsFilesCopy_KeepsWhatWasWritten(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	ctx, written := as(uOwner), ""
	body := func(docID string) string {
		d, err := f.svc.docsSvc.Get(ctx, docID)
		require.NoError(t, err)
		md, err := richtext.ToMarkdown(d.Body)
		require.NoError(t, err)
		return md
	}
	shelf := &renamingShelf{importShelf: importShelf{docs: f.svc.docsSvc, attachments: f.svc.attachmentsSvc}, meanwhile: func(docID string) {
		md := body(docID) + "\n\nBring your badge."
		_, err := f.svc.docsSvc.UpdateEdited(ctx, docID, nil, &md, 0)
		require.NoError(t, err)
		written = docID
	}}
	runNotionImport(t, newNotionImportService(f, notionStub(t), shelf))

	assert.Contains(t, body(written), "Bring your badge.")
	assert.Contains(t, body(written), "/api/attachments/")
}

// slowDownloads has something happen while a file is fetched.
type slowDownloads struct{ meanwhile func() }

func (d slowDownloads) Fetch(context.Context, string, []string, http.Header) (string, []byte, error) {
	d.meanwhile()
	return "shot.png", []byte("\x89PNG shot"), nil
}

func TestImport_ATicketWrittenInWhileItsFilesCopy_KeepsWhatWasWritten(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	issues := newFakeRepoIssues(1)
	issues.issues[0].Body = "It looks like ![this](https://github.com/user-attachments/assets/abc-1)"
	svc := imports.NewService(imports.Deps{
		Repo: f.store.Imports, Owners: f.svc.accessSvc, Projects: importProjects{projects: f.store.Projects},
		Board:   importBoard{svc: f.svc.workspaceSvc},
		People:  importPeople{store: f.store.Imports, projects: f.store.Projects, access: f.svc.accessSvc},
		Desk:    newImportDesk(f),
		Sources: map[string]imports.Source{imports.SourceGitHub: imports.NewGitHubSource(issues, oneRepo("acme/app"), importIssueSyncs{repo: f.store.IssueSync})},
		Files: slowDownloads{func() {
			_, imported := importedTickets(t, f)
			_, err := f.svc.ticketsSvc.UpdateTicket(as(uOwner), imported[0].ID, imported[0].Title, "Only on Sundays. "+imported[0].Body)
			require.NoError(t, err)
		}},
	})
	imp := runImport(t, svc)
	require.Equal(t, imports.StateCompleted, imp.State, imp.Report.Error)

	_, imported := importedTickets(t, f)
	assert.Contains(t, imported[0].Body, "Only on Sundays. It looks like ![this](/api/attachments/")
}
