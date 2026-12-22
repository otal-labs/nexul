package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/chat"
	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/docs"
	"github.com/otal-labs/nexul/internal/email"
	"github.com/otal-labs/nexul/internal/gitprovider"
	"github.com/otal-labs/nexul/internal/platform/eventbus/deadletter"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/tickets"
	"github.com/otal-labs/nexul/internal/workspace"
)

// TestDeadLetterList_ShowsOfAnEventWhatTheCallerMayRead: instance:read lets carol diagnose every failure, and she reads
// of each event only what she could open, a deleted doc's title included, which no frame carries.
func TestDeadLetterList_ShowsOfAnEventWhatTheCallerMayRead(t *testing.T) {
	t.Parallel()
	c, _ := newPrivacyCast(t)
	ctx := t.Context()
	require.NoError(t, c.svc.accessSvc.SetRules(as("u-bob"), "u-bob", "instance_area", []string{"instance"}, access.Targets{UserIDs: []string{"u-carol"}}, []permissions.Action{permissions.InstanceRead}, "allow"))
	dm, err := c.svc.chatSvc.CreateDM(as("u-bob"), wsDefault, "u-bob", []string{"u-alice"})
	require.NoError(t, err)
	open := toolJSON(t, c.h, c.owner, "project_create", `{"workspace_id":"workspace-default","name":"Storefront","prefix":"STO"}`)["id"].(string)
	shut := toolJSON(t, c.h, c.owner, "project_create", `{"workspace_id":"workspace-default","name":"Payroll","prefix":"PAY"}`)["id"].(string)
	callTool(t, c.h, c.owner, "permission_overwrite_update", `{"resource_type":"project","resource_ids":["`+open+`"],"role_ids":["role-everything"],"actions":["projects:open"],"state":"allow"}`)
	seen, err := c.svc.ticketsSvc.Create(as("u-bob"), open, "Checkout is slow", "", "", "")
	require.NoError(t, err)
	hidden, err := c.svc.ticketsSvc.Create(as("u-bob"), shut, "PRIVATE raise", "", "", "")
	require.NoError(t, err)
	now := time.Now()
	for project, name := range map[string]string{open: "shop", shut: "payroll"} {
		_, err := c.db.Exec(`INSERT INTO project_repos (project_id, owner, name, added_at) VALUES (?, 'acme', ?, 1)`, project, name)
		require.NoError(t, err)
		require.NoError(t, c.store.Stacks.Create(ctx, &deploy.Stack{ID: "stack-" + name, ProjectID: project, Name: name, Slug: name, Machine: "m1", Strategy: deploy.StrategyRun, CreatedAt: now, UpdatedAt: now}))
		require.NoError(t, c.store.Deploys.Create(ctx, &deploy.Deploy{ID: "deploy-" + name, StackID: "stack-" + name, Service: name, Status: deploy.StatusFailed, CreatedAt: now, UpdatedAt: now}))
	}
	letters := map[string]struct {
		topic   string
		payload any
		shows   string
	}{
		"a message in a DM":              {chat.TopicMessageCreated, chat.MessageCreatedEvent{Message: chat.Message{ID: "m-1", ConversationID: dm.ID, Body: "PRIVATE salary"}, MembersOnly: true}, ""},
		"a ticket in a closed project":   {tickets.TopicCreated, tickets.CreatedEvent{Ticket: *hidden}, ""},
		"a deploy of a closed project":   {deploy.TopicDeployRequested, deploy.DeployRequestedEvent{ID: "deploy-payroll", Image: "PRIVATE/payroll"}, ""},
		"a push to a closed repository":  {gitprovider.TopicPush, gitprovider.PushEvent{Owner: "acme", Repo: "payroll", Branch: "PRIVATE-raise"}, ""},
		"a topic no rule names":          {"made.up", map[string]string{"to": "PRIVATE@example.com"}, ""},
		"a doc's title after its delete": {docs.TopicDeleted, docs.DeletedEvent{ID: "doc-gone", Title: "PRIVATE severance", ProjectID: open}, "doc-gone"},
		"a folder after its delete":      {docs.TopicFolderDeleted, docs.FolderDeletedEvent{Folder: docs.Folder{ID: "folder-gone", ProjectID: open, Name: "PRIVATE payroll"}}, "folder-gone"},
		"a project after its delete":     {workspace.TopicProjectDeleted, workspace.ProjectDeletedEvent{ProjectID: "project-gone", WorkspaceID: wsDefault}, "project-gone"},
		"a ticket she reads":             {tickets.TopicCreated, tickets.CreatedEvent{Ticket: *seen}, "Checkout is slow"},
		"a deploy she reads":             {deploy.TopicDeployRequested, deploy.DeployRequestedEvent{ID: "deploy-shop", Image: "acme/shop"}, "acme/shop"},
		"a push she reads":               {gitprovider.TopicPush, gitprovider.PushEvent{Owner: "acme", Repo: "shop", Branch: "fix-cart"}, "fix-cart"},
		"a mail that went out":           {email.TopicMailSent, map[string]string{"to": "alice@example.com"}, "alice@example.com"},
	}
	for id, letter := range letters {
		payload, err := json.Marshal(letter.payload)
		require.NoError(t, err)
		require.NoError(t, c.store.DeadLetters.Put(ctx, deadletter.DeadLetter{ID: id, Topic: letter.topic, Payload: payload, Error: "boom", Attempts: 5, CreatedAt: now}))
	}

	list := func(token string) map[string]listedLetter {
		var page struct{ Items []listedLetter }
		raw, err := json.Marshal(toolJSON(t, c.h, token, "dead_letter_list", `{}`))
		require.NoError(t, err)
		require.NoError(t, json.Unmarshal(raw, &page))
		out := map[string]listedLetter{}
		for _, dl := range page.Items {
			out[dl.ID] = dl
		}
		require.Len(t, out, len(letters))
		return out
	}
	for id, dl := range list(c.everyBits) {
		assert.Equal(t, letters[id].topic, dl.Topic, id)
		assert.Equal(t, "boom", dl.Error, id)
		assert.NotContains(t, string(dl.Payload), "PRIVATE", id)
		assert.Contains(t, string(dl.Payload), letters[id].shows, id)
		assert.Equal(t, letters[id].shows == "" || strings.HasSuffix(id, "after its delete"), dl.Withheld != "", "%s: says so when it is cut", id)
	}
	owners := list(c.owner)
	for _, id := range []string{"a ticket in a closed project", "a deploy of a closed project", "a push to a closed repository"} {
		assert.Contains(t, string(owners[id].Payload), "PRIVATE", "the Owner reads the whole of %s", id)
	}
	assert.NotContains(t, string(owners["a message in a DM"].Payload), "PRIVATE")

	// A failed read is not a no: the Owner is told so, only of the events that rest on it, and reads them once it works.
	_, err = c.db.Exec(`ALTER TABLE project_repos RENAME TO project_repos_gone`)
	require.NoError(t, err)
	unread := list(c.owner)
	assert.NotContains(t, string(unread["a push she reads"].Payload), "fix-cart")
	assert.Contains(t, unread["a push she reads"].Withheld, "could not be read just now")
	assert.Contains(t, unread["a topic no rule names"].Withheld, "or not yours to read")
	assert.Empty(t, unread["a mail that went out"].Withheld)
	_, err = c.db.Exec(`ALTER TABLE project_repos_gone RENAME TO project_repos`)
	require.NoError(t, err)
	assert.Contains(t, string(list(c.owner)["a push she reads"].Payload), "fix-cart")
}

type listedLetter struct {
	ID, Topic, Error, Withheld string
	Payload                    json.RawMessage
}
