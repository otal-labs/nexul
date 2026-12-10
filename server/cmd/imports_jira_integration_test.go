package main

import (
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/imports"
	"github.com/otal-labs/nexul/internal/imports/testutil"
	"github.com/otal-labs/nexul/internal/tickets"
)

func TestImport_AJiraProjectMapsTypesPriorityParentsAndPeople_AndARerunAddsNothing(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	_, err := f.db.ExecContext(t.Context(),
		`INSERT INTO user_identities (user_id, provider, provider_user_id, login, created_at) VALUES (?, 'google', 'g-writer', 'writer@example.com', 0)`, uWriter)
	require.NoError(t, err)
	stub := &testutil.JiraStub{Email: "owner@example.com", Token: "tok", PageSize: 2}
	stub.AddProject("10000", "ABC", "Acme")
	stub.Issues = []testutil.JiraIssue{
		{ID: "1", Key: "ABC-1", Summary: "Accounts", Type: "Epic", StatusCategory: "done"},
		{
			ID: "2", Key: "ABC-2", Summary: "Crash on save", Type: "Bug", Priority: "High", StatusCategory: "indeterminate",
			Parent: "1", AssigneeName: "Writer", AssigneeEmail: "writer@example.com", Labels: []string{"ui"},
		},
		{ID: "3", Key: "ABC-3", Summary: "Login page", Type: "Story", StatusCategory: "new", AssigneeName: "Writer"},
	}
	stub.Comments = []testutil.JiraComment{{ID: "c1", IssueID: "2", Body: "Seen it", AuthorName: "Bob"}}
	srv := httptest.NewServer(stub)
	t.Cleanup(srv.Close)
	svc := newSourceImports(f, imports.SourceJira, imports.NewJiraSource(srv.URL, srv.Client()))
	from := "https://acme.atlassian.net/browse/ABC"

	imp := runSourceImport(t, svc, imports.SourceJira, from, "owner@example.com:tok")
	assert.Equal(t, imports.StateCompleted, imp.State, imp.Report.Error)
	assert.Equal(t, 3, imp.Done)
	_, imported := importedTickets(t, f)
	require.Len(t, imported, 3)
	epic, crash, login := titled(t, imported, "Accounts"), titled(t, imported, "Crash on save"), titled(t, imported, "Login page")
	assert.Equal(t, "ticket-type-bug", crash.TypeID, "a Jira type comes in as the project's type of its name")
	assert.Equal(t, "ticket-type-task", login.TypeID, "a type the project lacks takes its default")
	assert.Equal(t, tickets.PriorityHigh, crash.Priority)
	assert.Equal(t, []string{"ui"}, crash.Labels)
	assert.Equal(t, uWriter, crash.Developer, "the assignee is matched by email")
	assert.Empty(t, login.Developer, "a display name alone matches nobody")
	assert.Contains(t, login.Body, "Assigned in Jira to Writer")
	assert.Equal(t, "Done", columnNames(t, f)[string(epic.Status)])
	links, err := f.svc.ticketsSvc.Links(t.Context(), crash.ID)
	require.NoError(t, err)
	require.NotNil(t, links.Parent, "an issue under an epic comes in as its sub-ticket")
	assert.Equal(t, epic.ID, links.Parent.ID)
	assert.Equal(t, 1, threadMessages(t, f, crash.ID))

	again := runSourceImport(t, svc, imports.SourceJira, from, "owner@example.com:tok")
	assert.Equal(t, imports.StateCompleted, again.State, again.Report.Error)
	assert.Equal(t, 3, again.Report.Skipped)
	_, imported = importedTickets(t, f)
	assert.Len(t, imported, 3, "a re-run creates none")
	assert.Equal(t, 1, threadMessages(t, f, crash.ID))
}
