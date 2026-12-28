package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/docs"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/workspace"
)

// paragraphDoc writes a doc of projectID whose body is one paragraph of text.
func paragraphDoc(t *testing.T, f permFixture, id, projectID, title, text string) {
	t.Helper()
	now := time.Now()
	body := fmt.Sprintf(`{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":%q}]}]}`, text)
	require.NoError(t, f.store.Docs.Create(context.Background(), &docs.Doc{ID: id, ProjectID: projectID, Title: title, Body: body, Version: 1, CreatedAt: now, UpdatedAt: now}))
}

// runbookIDs reads a runbook call's answer as its doc ids, failing t on an error.
func runbookIDs(t *testing.T) func([]deploy.Runbook, error) []string {
	return func(runbooks []deploy.Runbook, err error) []string {
		t.Helper()
		require.NoError(t, err)
		out := []string{}
		for _, r := range runbooks {
			out = append(out, r.DocID)
		}
		return out
	}
}

// TestRunbooks_ALinkTakesADocOfTheStacksProjectAndEachReaderSeesOnlyTheOnesTheyCanOpen walks the wired use-cases the
// HTTP gateway and stack_get call: who may link which doc, and that a doc closed to a reader leaves no trace for them.
func TestRunbooks_ALinkTakesADocOfTheStacksProjectAndEachReaderSeesOnlyTheOnesTheyCanOpen(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	ctx := context.Background()
	d := f.svc.deploySvc
	ids := runbookIDs(t)
	now := time.Now()
	require.NoError(t, f.store.Projects.Create(ctx, &workspace.Project{ID: "project-shop", Name: "Shop", Prefix: "SHOP", WorkspaceID: wsDefault, CreatedAt: now, UpdatedAt: now}))
	paragraphDoc(t, f, "doc-elsewhere", "project-shop", "Shop steps", "Not this stack's.")
	paragraphDoc(t, f, "doc-private", "project-general", "Database failover", "Promote the replica.")
	require.NoError(t, f.store.Access.Set(ctx, "doc", "doc-private", uReader, nil, grant("docs:read")))
	require.NoError(t, f.store.Access.Set(ctx, "doc", "doc-private", uEditor, nil, grant("docs:read")))
	require.NoError(t, f.store.Access.Set(ctx, "project", "project-general", uEditor, grant("stacks:read", "stacks:write"), nil))

	cases := []struct {
		name, as, stack, doc, want string
	}{
		{"a reader may not link", uReader, f.stack, f.doc, forbidden},
		{"a doc of another project", uOwner, f.stack, "doc-elsewhere", notFound},
		{"a doc that does not exist", uOwner, f.stack, "doc-nope", notFound},
		{"a doc closed to whoever links it", uEditor, f.stack, "doc-private", notFound},
		{"a stack in no project", uOwner, f.infra, f.doc, invalid},
		{"no doc named", uOwner, f.stack, " ", invalid},
	}
	for _, tc := range cases {
		_, err := d.AddRunbook(as(tc.as), tc.stack, tc.doc)
		assert.Equal(t, tc.want, outcome(err), tc.name)
	}

	assert.Equal(t, []string{f.doc}, ids(d.AddRunbook(as(uOwner), f.stack, f.doc)), "the first link")
	assert.Equal(t, []string{f.doc, "doc-private"}, ids(d.AddRunbook(as(uOwner), f.stack, "doc-private")))
	assert.Equal(t, []string{f.doc, "doc-private"}, ids(d.AddRunbook(as(uOwner), f.stack, f.doc)), "linking twice changes nothing")
	assert.Equal(t, []string{f.doc}, ids(d.Runbooks(as(uReader), f.stack, false)), "a doc the reader can't open is not there for them")
	withBody, err := d.Runbooks(as(uOwner), f.stack, true)
	require.NoError(t, err)
	assert.Contains(t, withBody[1].Body, "Promote the replica.", "an agent reads the body as markdown")

	for i := range 3 {
		paragraphDoc(t, f, fmt.Sprintf("doc-%d", i+10), "project-general", "More steps", "And more.")
		_, err := d.AddRunbook(as(uOwner), f.stack, fmt.Sprintf("doc-%d", i+10))
		require.NoError(t, err)
	}
	paragraphDoc(t, f, "doc-sixth", "project-general", "One too many", "No room.")
	_, err = d.AddRunbook(as(uOwner), f.stack, "doc-sixth")
	assert.Equal(t, invalid, outcome(err), "five is the most a stack holds")
	assert.ErrorContains(t, err, "cannot take another runbook", "the cap counts runbooks the caller may not see, so it names no count")

	_, err = d.RemoveRunbook(as(uReader), f.stack, "doc-private")
	assert.Equal(t, forbidden, outcome(err), "a reader may not unlink either")
	_, err = f.svc.docsSvc.Archive(as(uOwner), f.doc)
	require.NoError(t, err)
	assert.NotContains(t, ids(d.Runbooks(as(uOwner), f.stack, false)), f.doc, "an archived doc is no runbook until it is restored")
	assert.NotContains(t, ids(d.RemoveRunbook(as(uOwner), f.stack, "doc-private")), "doc-private")
	_, err = d.RemoveRunbook(as(uOwner), f.stack, "doc-private")
	assert.NoError(t, err, "unlinking a doc that is not linked changes nothing")
}

// unreadRules stands for a busy database under the doc rules.
type unreadRules struct{ *access.Service }

func (unreadRules) CanDocs(context.Context, string, string, []string, permissions.Action) (map[string]bool, error) {
	return nil, errors.New("database is locked")
}

func TestRunbooks_RulesThatCannotBeReadAreAnErrorNotAStackWithoutRunbooks(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	d := f.svc.deploySvc
	_, err := d.AddRunbook(as(uOwner), f.stack, f.doc)
	require.NoError(t, err)
	d.SetRunbooks(f.store.StackRunbooks, runbookAccess{access: unreadRules{f.svc.accessSvc}, projects: f.store.Projects})

	_, err = d.Runbooks(as(uOwner), f.stack, false)
	require.ErrorContains(t, err, "database is locked")
	_, err = d.AddRunbook(as(uOwner), f.stack, f.doc)
	require.ErrorContains(t, err, "database is locked", "nor a doc that is not there")
	_, err = tool(t, deploy.MCPTools(d), "stack_list").Call(as(uOwner), json.RawMessage(`{"project_id":"project-general","scorecard":true}`))
	require.ErrorContains(t, err, "database is locked", "nor a rule the stack fails")

	notes := releaseDocs{docs: f.svc.docsSvc, stored: f.store.Docs, access: unreadRules{f.svc.accessSvc}, projects: f.store.Projects, members: workspaceMembersStore{members: f.store.WorkspaceMembers}}
	_, err = notes.OpenToReaders(as(uOwner), f.doc, "project-general", []string{"project-general"})
	require.ErrorContains(t, err, "database is locked", "nor release notes nobody else reads, which may then name what they can't open")
}

// A crash ticket is one body for everyone who reads the project's tickets, so it names only the runbooks all of them
// may open: the writer reads tickets but no docs, until a rule opens one doc to them.
func TestCrashTickets_NameOnlyTheRunbooksEveryTicketReaderCanOpen(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	withMachineM1(t, f)
	ctx := context.Background()
	d := f.svc.deploySvc
	switchCrashTickets(t, f, f.stack, true)
	paragraphDoc(t, f, "doc-restart", "project-general", "Restart order", "Restart the worker before web.")
	require.NoError(t, f.store.Access.Set(ctx, "doc", "doc-restart", uWriter, grant("docs:read"), nil))
	for _, id := range []string{f.doc, "doc-restart"} {
		_, err := d.AddRunbook(as(uOwner), f.stack, id)
		require.NoError(t, err)
	}
	before := len(projectTickets(t, f))

	require.NoError(t, d.HandleContainerStopped(ctx, crashEvent(t, deploy.TopicContainerStopped, f.stack, "o1")))

	ts := projectTickets(t, f)
	require.Len(t, ts, before+1)
	body := ts[len(ts)-1].Body
	assert.Contains(t, body, "[Restart order](/docs/doc-restart): Restart the worker before web.")
	assert.NotContains(t, body, "/docs/"+f.doc, "the writer can't open the spec, so the ticket does not name it")
}

// failingChecks fails every project check of one person, as a busy database would, and counts the checks asked.
type failingChecks struct {
	*access.Service
	userID string
	asked  *int
}

func (c failingChecks) InProject(ctx context.Context, userID, projectID string, action permissions.Action) (bool, error) {
	*c.asked++
	if userID == c.userID {
		return false, errors.New("database is locked")
	}
	return c.Service.InProject(ctx, userID, projectID, action)
}

type fixedMembers []string

func (m fixedMembers) ListMemberUserIDs(context.Context, string) ([]string, error) { return m, nil }

// One member whose check fails could be the one a runbook is closed to, so the ticket names none; runbooks are extra to
// the alert, so the ticket is filed all the same.
func TestCrashTickets_AMemberWhoseCheckFailsLeavesTheRunbooksOutAndTheTicketIn(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	withMachineM1(t, f)
	ctx := context.Background()
	d := f.svc.deploySvc
	asked := 0
	d.SetRunbooks(f.store.StackRunbooks, runbookAccess{access: failingChecks{Service: f.svc.accessSvc, userID: uWriter, asked: &asked}, projects: f.store.Projects, members: workspaceMembersStore{members: f.store.WorkspaceMembers}})
	switchCrashTickets(t, f, f.stack, true)
	paragraphDoc(t, f, "doc-restart", "project-general", "Restart order", "Restart the worker before web.")
	for _, id := range []string{f.doc, "doc-restart"} {
		_, err := d.AddRunbook(as(uOwner), f.stack, id)
		require.NoError(t, err)
	}
	before := len(projectTickets(t, f))

	require.NoError(t, d.HandleContainerStopped(ctx, crashEvent(t, deploy.TopicContainerStopped, f.stack, "o1")))

	ts := projectTickets(t, f)
	require.Len(t, ts, before+1, "the ticket is filed")
	assert.NotContains(t, ts[len(ts)-1].Body, "/docs/", "the writer can't open the spec, and their failed check must not read as not reading tickets")
	assert.Positive(t, asked)
}

// The consumer asks per member, so a workspace past the bound names no runbook and asks nobody.
func TestRunbookAccess_AWorkspacePastTheBoundNamesNoneAndAsksNobody(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	members := make(fixedMembers, maxTicketReaderChecks+1)
	for i := range members {
		members[i] = uOwner
	}
	asked := 0
	a := runbookAccess{access: failingChecks{Service: f.svc.accessSvc, asked: &asked}, projects: f.store.Projects, members: members}

	open, err := a.OpenToTicketReaders(context.Background(), "project-general", []string{f.doc})

	require.NoError(t, err)
	assert.False(t, open[f.doc])
	assert.Zero(t, asked)
	a.members = members[:3]
	open, err = a.OpenToTicketReaders(context.Background(), "project-general", []string{f.doc})
	require.NoError(t, err)
	assert.True(t, open[f.doc], "under the bound the owner, who reads it, is asked")
}

// Agents poll stack_get through a deploy, so by default it carries each runbook's title and first lines, never its text.
func TestStackGet_CarriesRunbookTextOnlyWhenAsked(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	ctx := access.WithMemo(identity.WithActor(context.Background(), identity.Actor{ID: uOwner}), f.svc.accessSvc.NewMemo())
	for i := range 5 {
		id := fmt.Sprintf("doc-long-%d", i)
		paragraphDoc(t, f, id, "project-general", "Steps", strings.Repeat("Restart the worker. ", 500))
		_, err := f.svc.deploySvc.AddRunbook(as(uOwner), f.stack, id)
		require.NoError(t, err)
	}
	stackGet := tool(t, deploy.MCPTools(f.svc.deploySvc), "stack_get")
	runbookChars := func(args string) (int, []map[string]any) {
		out, err := stackGet.Call(ctx, json.RawMessage(args))
		require.NoError(t, err)
		raw, err := json.Marshal(out)
		require.NoError(t, err)
		var detail struct {
			Runbooks []map[string]any `json:"runbooks"`
		}
		require.NoError(t, json.Unmarshal(raw, &detail))
		size, err := json.Marshal(detail.Runbooks)
		require.NoError(t, err)
		return len(size), detail.Runbooks
	}

	size, runbooks := runbookChars(`{"id":"` + f.stack + `"}`)
	require.Len(t, runbooks, 5)
	assert.Less(t, size, 1500, "five runbooks' titles and first lines")
	size, runbooks = runbookChars(`{"id":"` + f.stack + `","runbooks":true}`)
	assert.Greater(t, size, 5*6000)
	assert.Equal(t, true, runbooks[0]["cut"], "a 10,000-character doc is cut")
}
