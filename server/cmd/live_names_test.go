package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/docs"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/roles"
	"github.com/otal-labs/nexul/internal/tenancy"
)

// lastFrames is what each of users is sent for the newest event of topic, by user, as the live hub would send it.
func lastFrames(t *testing.T, f permFixture, topic string, users ...string) map[string]string {
	t.Helper()
	var raw json.RawMessage
	require.NoError(t, f.db.QueryRowContext(t.Context(), `SELECT payload FROM outbox WHERE topic = ? ORDER BY rowid DESC LIMIT 1`, topic).Scan(&raw))
	a := liveAudience{access: f.svc.accessSvc, tickets: f.svc.ticketsSvc, chat: f.svc.chatSvc, deploy: f.svc.deploySvc, docs: f.svc.docsSvc}
	out := map[string]string{}
	for _, frame := range liveFrames(topic, raw) {
		check := a.frame(topic, frame)
		sent, err := json.Marshal(frame)
		require.NoError(t, err)
		for _, user := range users {
			if check(as(user)) {
				out[user] += string(sent)
			}
		}
	}
	return out
}

// TestStackDeletedFrame_ReachesWhoeverReadTheStack: the rules go with the stack, so its event names its readers: not
// someone in another workspace, not someone a rule on the stack kept out, and also someone only a rule let in.
func TestStackDeletedFrame_ReachesWhoeverReadTheStack(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	ctx, now := t.Context(), time.Now()
	require.NoError(t, f.store.Workspaces.Create(ctx, &tenancy.Workspace{ID: "ws-beta", Name: "Beta", Slug: "beta", CreatedAt: now, UpdatedAt: now}))
	require.NoError(t, f.store.Roles.Create(ctx, &roles.Role{ID: "role-beta", WorkspaceID: "ws-beta", Name: "Viewer", Permissions: grant("stacks:read"), CreatedAt: now, UpdatedAt: now}))
	require.NoError(t, f.store.WorkspaceMembers.AddMember(ctx, &tenancy.Member{UserID: uOutsider, WorkspaceID: "ws-beta", RoleID: "role-beta", CreatedAt: now}))
	require.NoError(t, f.store.Stacks.Create(ctx, &deploy.Stack{ID: "stack-shop", ProjectID: pGeneral, Name: "shop", Slug: "shop", Machine: "m1", Strategy: deploy.StrategyRun, CreatedAt: now, UpdatedAt: now}))
	require.NoError(t, f.store.Access.Set(ctx, "stack", "stack-shop", uReader, nil, grant("stacks:read")))
	require.NoError(t, f.store.Access.Set(ctx, "stack", "stack-shop", uPlain, grant("stacks:read"), nil))

	require.NoError(t, f.svc.deploySvc.DeleteStack(as(uOwner), "stack-shop"))

	sent := lastFrames(t, f, deploy.TopicStackDeleted, uOwner, uPlain, uOverwrite, uReader, uOutsider)
	for _, user := range []string{uOwner, uPlain, uOverwrite} {
		assert.Contains(t, sent[user], "stack-shop", user)
	}
	assert.Empty(t, sent[uReader], "a rule on the stack kept them out")
	assert.Empty(t, sent[uOutsider], "someone in another workspace")
}

// TestDocFrames_NameNothingToWhoCannotSeeIt: a folder a rule hides, and a doc in it, reach a reader's socket without a
// name at any step, and a folder moved out of their sight still tells their list to drop it.
func TestDocFrames_NameNothingToWhoCannotSeeIt(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	ctx := t.Context()
	board, err := f.svc.docsSvc.CreateFolder(as(uOwner), pGeneral, "", "Board only")
	require.NoError(t, err)
	require.NoError(t, f.store.Access.SetRole(ctx, "folder", board.ID, "role-reader", nil, grant("docs:read")))
	plans, err := f.svc.docsSvc.CreateFolder(as(uOwner), pGeneral, "", "Layoff plans")
	require.NoError(t, err)
	doc, err := f.svc.docsSvc.CreateInFolder(as(uOwner), pGeneral, plans.ID, "Severance", `{"type":"doc","content":[]}`)
	require.NoError(t, err)
	frames := func(topic string) (owner, reader string) {
		t.Helper()
		sent := lastFrames(t, f, topic, uOwner, uReader)
		return sent[uOwner], sent[uReader]
	}

	name := "Layoffs 2027"
	_, err = f.svc.docsSvc.RenameFolder(as(uOwner), plans.ID, name)
	require.NoError(t, err)
	owner, reader := frames(docs.TopicFolderUpdated)
	assert.Contains(t, owner, name)
	assert.Contains(t, reader, name, "they still see the folder")

	_, err = f.svc.docsSvc.MoveFolder(as(uOwner), plans.ID, board.ID)
	require.NoError(t, err)
	owner, reader = frames(docs.TopicFolderUpdated)
	assert.Contains(t, owner, name)
	assert.Contains(t, reader, plans.ID, "their list must drop it")
	assert.NotContains(t, strings.ToLower(reader), "layoff")

	name = "Layoffs, final"
	_, err = f.svc.docsSvc.RenameFolder(as(uOwner), plans.ID, name)
	require.NoError(t, err)
	_, reader = frames(docs.TopicFolderUpdated)
	assert.Empty(t, reader, "a folder they no longer see was renamed")

	require.NoError(t, f.svc.docsSvc.Delete(as(uOwner), doc.ID))
	require.NoError(t, f.svc.docsSvc.Purge(identitytest.OwnDevice(signedIn(uOwner)), doc.ID))
	owner, reader = frames(docs.TopicDeleted)
	assert.Contains(t, owner, doc.ID)
	assert.NotContains(t, reader, "Severance")

	require.NoError(t, f.svc.docsSvc.DeleteFolder(as(uOwner), plans.ID))
	owner, reader = frames(docs.TopicFolderDeleted)
	assert.Contains(t, owner, plans.ID)
	assert.Contains(t, owner, board.ID, "where its docs went")
	assert.NotContains(t, strings.ToLower(reader), "layoff")
}
