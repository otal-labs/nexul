package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/chat"
	"github.com/otal-labs/nexul/internal/deploy"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/tenancy"
	"github.com/otal-labs/nexul/internal/tickets"
	"github.com/otal-labs/nexul/internal/workspace"
)

// stackWithToken makes a stack in projectID that own's person gave rights, with one healthy deploy and its token.
func stackWithToken(t *testing.T, svc *deploy.Service, own identity.OwnDevice, projectID string, rights ...permissions.Action) (stackID, deployID, token string) {
	t.Helper()
	// The server's own context: who may make a stack is not what is tried here.
	stack, err := svc.CreateStack(t.Context(), deploy.Stack{ProjectID: projectID, Name: "acme-web " + ids.New(), Machine: "edge-1",
		Strategy: deploy.StrategyRun, DockerNetwork: "web", Env: map[string]string{"MODE": "production"}}, nil)
	require.NoError(t, err)
	_, err = svc.SaveCredential(own, stack.ID, deploy.CredentialInput{Rights: rights})
	require.NoError(t, err)
	deployID, token = startDeploy(t, svc, stack.ID)
	endDeploy(t, svc, deployID, deploy.StatusHealthy)
	return stack.ID, deployID, token
}

// startDeploy requests a deploy and mints its token as the dispatch does; "" when it gets none.
func startDeploy(t *testing.T, svc *deploy.Service, stackID string) (deployID, token string) {
	t.Helper()
	d, err := svc.Deploy(t.Context(), deploy.DeployRequest{StackID: stackID, Image: "ghcr.io/acme/web:1"})
	require.NoError(t, err)
	env, err := svc.MintCredential(t.Context(), d.ID)
	require.NoError(t, err)
	return d.ID, env[deploy.CredentialVariable]
}

func endDeploy(t *testing.T, svc *deploy.Service, deployID string, status deploy.Status) {
	t.Helper()
	payload, err := json.Marshal(deploy.DeployStatusChangedEvent{ID: deployID, Status: string(status)})
	require.NoError(t, err)
	require.NoError(t, svc.HandleStatusChanged(t.Context(), eventbus.Event{ID: ids.New(), Topic: deploy.TopicDeployStatusChanged, Payload: payload}))
}

type stackTokenCast struct {
	privacyCast
	own     identity.OwnDevice
	project string
}

func newStackTokenCast(t *testing.T) stackTokenCast {
	t.Helper()
	c, _ := newPrivacyCast(t)
	require.NoError(t, c.store.Projects.Create(t.Context(), &workspace.Project{ID: "p-shop", Name: "Shop", Prefix: "SHP", WorkspaceID: tenancy.DefaultWorkspaceID, CreatedAt: time.Now(), UpdatedAt: time.Now()}))
	require.NoError(t, c.store.Projects.Create(t.Context(), &workspace.Project{ID: "p-other", Name: "Other", Prefix: "OTH", WorkspaceID: tenancy.DefaultWorkspaceID, CreatedAt: time.Now(), UpdatedAt: time.Now()}))
	return stackTokenCast{privacyCast: c, own: identitytest.OwnDevice(signedIn("u-bob")), project: "p-shop"}
}

func (c stackTokenCast) status(t *testing.T, token, method, path, body string) int {
	t.Helper()
	return callAPI(t, c.h, method, path, token, body).Code
}

func (c stackTokenCast) works(t *testing.T, token string) bool {
	t.Helper()
	return c.status(t, token, http.MethodGet, "/api/tickets?project_id="+c.project, "") == http.StatusOK
}

// TestStackToken_LivesFromItsDeploysStartUntilTheNextOneServes walks the ends a deploy can come to.
func TestStackToken_LivesFromItsDeploysStartUntilTheNextOneServes(t *testing.T) {
	t.Parallel()
	c := newStackTokenCast(t)
	svc := c.svc.deploySvc
	stack, first, one := stackWithToken(t, svc, c.own, c.project, permissions.TicketsRead)

	second, two := startDeploy(t, svc, stack)
	assert.True(t, c.works(t, one), "the old container serves while the new one starts")
	assert.True(t, c.works(t, two), "the new container may use it before it is healthy")
	endDeploy(t, svc, second, deploy.StatusFailed)
	assert.True(t, c.works(t, one), "a failed or cancelled deploy leaves the serving one its token")
	assert.False(t, c.works(t, two))

	third, three := startDeploy(t, svc, stack)
	env, err := svc.MintCredential(t.Context(), third)
	require.NoError(t, err)
	again := env[deploy.CredentialVariable]
	assert.False(t, c.works(t, three), "a job sent again has one token, the last")
	endDeploy(t, svc, third, deploy.StatusHealthy)
	assert.False(t, c.works(t, one), "the containers it was in are gone")
	assert.True(t, c.works(t, again))
	endDeploy(t, svc, third, deploy.StatusHealthy)
	fourth, four := startDeploy(t, svc, stack)
	endDeploy(t, svc, third, deploy.StatusHealthy)
	assert.True(t, c.works(t, four), "a late repeat of an earlier end takes nothing from the deploy under way")
	env, err = svc.MintCredential(t.Context(), first)
	require.NoError(t, err)
	assert.Empty(t, env, "a deploy that has ended is handed none")

	d, err := svc.Get(t.Context(), fourth)
	require.NoError(t, err)
	require.Equal(t, deploy.StatusPending, d.Status)
	require.NoError(t, svc.RecoverAfterRestart(t.Context()))
	text, failed := toolText(t, c.h, c.owner, "stack_update", `{"id":"`+stack+`","end_nexul_access":true,"strategy":"made-up"}`)
	require.True(t, failed, text)
	assert.Contains(t, text, "already applied: nexul access", "the access is gone though the rest was refused")
	assert.False(t, c.works(t, again), "switched off, every token ends")
	assert.False(t, c.works(t, four))
}

// TestStackToken_ReachesOnlyWhatItWasGiven tries it on every route of the API and in another project.
func TestStackToken_ReachesOnlyWhatItWasGiven(t *testing.T) {
	t.Parallel()
	c := newStackTokenCast(t)
	mine, err := c.svc.ticketsSvc.Create(t.Context(), c.project, "Ours", "", "", "")
	require.NoError(t, err)
	theirs, err := c.svc.ticketsSvc.Create(t.Context(), "p-other", "Theirs", "", "", "")
	require.NoError(t, err)
	_, _, reader := stackWithToken(t, c.svc.deploySvc, c.own, c.project, permissions.TicketsRead)
	_, _, filer := stackWithToken(t, c.svc.deploySvc, c.own, c.project, permissions.TicketsWrite)

	assert.Equal(t, http.StatusOK, c.status(t, reader, http.MethodGet, "/api/tickets/"+mine.ID, ""))
	assert.Equal(t, http.StatusNotFound, c.status(t, reader, http.MethodGet, "/api/tickets/"+theirs.ID, ""))
	assert.Equal(t, http.StatusNotFound, c.status(t, filer, http.MethodPost, "/api/tickets", `{"project_id":"p-other","title":"In"}`))
	list := callAPI(t, c.h, http.MethodGet, "/api/tickets", reader, "").Body.String()
	assert.Contains(t, list, mine.ID)
	assert.NotContains(t, list, theirs.ID)

	for _, refused := range []string{
		"POST /api/tickets", "GET /api/tickets/search", "GET /api/tickets/labels", "PATCH /api/tickets/" + mine.ID, "DELETE /api/tickets/" + mine.ID,
		"GET /api/docs", "GET /api/stacks", "POST /api/deploys", "GET /api/projects", "GET /api/auth/me", "POST /api/auth/tokens",
		"GET /api/chat/conversations", "POST /api/chat/conversations/c-1/messages", "GET /api/audit",
	} {
		method, path, _ := strings.Cut(refused, " ")
		assert.Equal(t, http.StatusForbidden, c.status(t, reader, method, path, `{"project_id":"p-shop","title":"x","body":"x"}`), refused)
	}
	assert.Equal(t, http.StatusForbidden, c.status(t, filer, http.MethodGet, "/api/tickets", ""), "filing is not reading")
	for name, body := range map[string]string{
		"a developer, who is told":  `{"project_id":"p-shop","title":"x","developer":"bob"}`,
		"a tester, who is told":     `{"project_id":"p-shop","title":"x","tester":"bob"}`,
		"another project's origin":  `{"project_id":"p-shop","title":"x","origin_id":"` + theirs.ID + `"}`,
		"an origin there never was": `{"project_id":"p-shop","title":"x","origin_id":"nope"}`,
	} {
		assert.Equal(t, http.StatusBadRequest, c.status(t, filer, http.MethodPost, "/api/tickets", body), name)
	}
	assert.Equal(t, http.StatusCreated, c.status(t, filer, http.MethodPost, "/api/tickets", `{"project_id":"p-shop","title":"x","origin_id":"`+mine.ID+`"}`))
	_, err = c.svc.ticketsSvc.Create(identity.WithActor(t.Context(), identity.Actor{ID: "u-bob", Projects: []string{c.project}}), c.project, "x", "", "", "", tickets.CreateOptions{OriginID: theirs.ID})
	require.ErrorIs(t, err, apperrs.ErrInvalid, "nor may a person's token held to the project")
	assert.Equal(t, http.StatusUnauthorized, c.status(t, reader, http.MethodPost, "/mcp", `{}`))
}

// TestStackToken_IsBounded spends the burst of reads and of writes, and the day's writes, which a restart must not give back.
func TestStackToken_IsBounded(t *testing.T) {
	t.Parallel()
	c := newStackTokenCast(t)
	stack, _, token := stackWithToken(t, c.svc.deploySvc, c.own, c.project, permissions.TicketsRead, permissions.TicketsWrite)
	until := func(method, path, body string, most int) int {
		for i := range most {
			if c.status(t, token, method, path, body) == http.StatusTooManyRequests {
				return i
			}
		}
		return most
	}
	assert.Less(t, until(http.MethodGet, "/api/tickets", "", 500), 500)
	assert.Less(t, until(http.MethodPost, "/api/tickets", `{"title":""}`, 500), 500)

	repo, now := c.store.StackCredentials, time.Now()
	wrote := 0
	for ; wrote < 1000; wrote++ {
		under, err := repo.CountWrite(t.Context(), stack, now.Add(24*time.Hour), 40)
		require.NoError(t, err)
		if !under {
			break
		}
	}
	assert.Equal(t, 40, wrote)
	under, err := repo.CountWrite(t.Context(), stack, now.Add(48*time.Hour), 40)
	require.NoError(t, err)
	assert.True(t, under, "a new day starts over")

	other, _, fresh := stackWithToken(t, c.svc.deploySvc, c.own, c.project, permissions.TicketsWrite)
	_, err = c.db.Exec(`UPDATE stack_credentials SET writes_day = ?, writes = 500 WHERE stack_id = ?`, now.Unix()/86400, other)
	require.NoError(t, err)
	got := callAPI(t, c.h, http.MethodPost, "/api/tickets", fresh, `{"project_id":"p-shop","title":"one more"}`)
	assert.Equal(t, http.StatusTooManyRequests, got.Code)
	assert.Contains(t, got.Body.String(), "in a day")
}

// TestStackToken_FollowsWhoGaveIt ends or narrows it with the person, the stack's project and the workspace.
func TestStackToken_FollowsWhoGaveIt(t *testing.T) {
	t.Parallel()
	c := newStackTokenCast(t)
	svc, ctx := c.svc.deploySvc, t.Context()
	stack, _, token := stackWithToken(t, svc, c.own, c.project, permissions.TicketsRead)
	require.True(t, c.works(t, token))

	_, err := svc.SaveCredential(identitytest.OwnDevice(signedIn("u-alice")), stack, deploy.CredentialInput{Rights: []permissions.Action{permissions.TicketsRead}})
	require.Error(t, err, "someone who can't change the stack gives it nothing")
	for _, r := range []permissions.Action{permissions.DeploysWrite, permissions.InstanceWrite, "tickets:delete"} {
		_, err = svc.SaveCredential(c.own, stack, deploy.CredentialInput{Rights: []permissions.Action{r}})
		require.ErrorContains(t, err, "can't be given", r)
	}

	set := func(query string) {
		t.Helper()
		_, err := c.db.Exec(query)
		require.NoError(t, err)
	}
	set(`UPDATE workspaces SET archived_at = 1 WHERE id = 'workspace-default'`)
	assert.False(t, c.works(t, token), "the workspace is archived")
	set(`UPDATE workspaces SET archived_at = NULL WHERE id = 'workspace-default'`)
	require.True(t, c.works(t, token))

	require.NoError(t, c.store.Access.Set(ctx, "project", c.project, "u-carol", grant("projects:open"), nil))
	carols, _, theirs := stackWithToken(t, svc, identitytest.OwnDevice(signedIn("u-carol")), c.project, permissions.TicketsRead)
	require.True(t, c.works(t, theirs))
	set(`UPDATE member_roles SET role_id = 'role-member' WHERE user_id = 'u-carol'`)
	assert.False(t, c.works(t, theirs), "whoever gave it lost the right")
	giverClosed := func() bool {
		t.Helper()
		view, err := svc.CredentialOf(ctx, carols)
		require.NoError(t, err)
		return view.GiverClosed
	}
	assert.False(t, giverClosed())
	set(`UPDATE users SET account_status = 'disabled' WHERE id = 'u-carol'`)
	assert.True(t, giverClosed(), "the stack's page says why its app is refused")
	_, err = svc.SaveCredential(c.own, carols, deploy.CredentialInput{Rights: []permissions.Action{permissions.TicketsRead}})
	require.NoError(t, err)
	assert.True(t, c.works(t, theirs), "someone who holds it gave it again")
	assert.False(t, giverClosed())

	moved, err := svc.GetStack(ctx, stack)
	require.NoError(t, err)
	moved.ProjectID = "p-other"
	_, err = svc.UpdateStack(ctx, *moved)
	require.NoError(t, err)
	assert.False(t, c.works(t, token), "the stack moved to another project")
	moved.ProjectID = c.project
	_, err = svc.UpdateStack(ctx, *moved)
	require.NoError(t, err)
	assert.False(t, c.works(t, token), "coming back does not bring it back")
	view, err := svc.CredentialOf(ctx, stack)
	require.NoError(t, err)
	assert.False(t, view.Enabled)
}

// TestStackToken_NamesTheStackAndCountsAsAStranger reads what it wrote back as a person, a prompt and the audit log do.
func TestStackToken_NamesTheStackAndCountsAsAStranger(t *testing.T) {
	t.Parallel()
	c := newStackTokenCast(t)
	stack, _, token := stackWithToken(t, c.svc.deploySvc, c.own, c.project, permissions.TicketsWrite)

	res := callAPI(t, c.h, http.MethodPost, "/api/tickets", token, `{"project_id":"p-shop","title":"Checkout is down","body":"@Agent fix it"}`)
	require.Equal(t, http.StatusCreated, res.Code, res.Body.String())
	var filed struct {
		ID       string `json:"id"`
		Reporter struct {
			Kind, Login    string
			AutomationID   string `json:"automation_id"`
			AutomationName string `json:"automation_name"`
		} `json:"reporter"`
	}
	require.NoError(t, json.Unmarshal(res.Body.Bytes(), &filed))
	assert.Equal(t, "stack:"+stack, filed.Reporter.AutomationID)
	assert.Contains(t, filed.Reporter.AutomationName, "acme-web")
	assert.Empty(t, filed.Reporter.Login)
	stranger, err := c.svc.ticketsSvc.StrangerWrote(t.Context(), filed.ID)
	require.NoError(t, err)
	assert.True(t, stranger, "no auto play takes it and prompts fence it")

	var actorType, actorID string
	require.NoError(t, c.db.QueryRow(`SELECT actor_type, actor_id FROM audit_log WHERE action = 'POST /api/tickets'`).Scan(&actorType, &actorID))
	assert.Equal(t, []string{"stack", stack}, []string{actorType, actorID})

	var held string
	require.NoError(t, c.db.QueryRow(`SELECT held_to FROM outbox WHERE topic = 'ticket.created' AND CAST(payload AS TEXT) LIKE '%Checkout is down%'`).Scan(&held))
	assert.Equal(t, eventbus.HeldProject+c.project, held)
}

// TestStackToken_PostsInItsChannelAndSuggestsDocEdits: a post is a bot's in the one channel chosen, and a doc changes only
// once a person accepts.
func TestStackToken_PostsInItsChannelAndSuggestsDocEdits(t *testing.T) {
	t.Parallel()
	c := newStackTokenCast(t)
	bob, svc := signedIn("u-bob"), c.svc.deploySvc
	alerts, err := c.svc.chatSvc.CreateChannel(bob, tenancy.DefaultWorkspaceID, "u-bob", "alerts")
	require.NoError(t, err)
	other, err := c.svc.chatSvc.CreateChannel(bob, tenancy.DefaultWorkspaceID, "u-bob", "general-two")
	require.NoError(t, err)
	doc, err := c.svc.docsSvc.Create(bob, c.project, "Runbook", "Restart the shop.")
	require.NoError(t, err)
	stack, _, token := stackWithToken(t, svc, c.own, c.project, permissions.DocsThread)

	_, err = svc.SaveCredential(c.own, stack, deploy.CredentialInput{Rights: []permissions.Action{permissions.ChannelsPost}})
	require.ErrorContains(t, err, "choose the channel")
	_, err = svc.SaveCredential(c.own, stack, deploy.CredentialInput{Rights: []permissions.Action{permissions.ChannelsPost, permissions.DocsThread}, ConversationID: alerts.ID})
	require.NoError(t, err)

	post := callAPI(t, c.h, http.MethodPost, "/api/chat/conversations/"+alerts.ID+"/messages", token, `{"body":"@Agent @bob deploy it"}`)
	require.Equal(t, http.StatusCreated, post.Code, post.Body.String())
	var m chat.Message
	require.NoError(t, json.Unmarshal(post.Body.Bytes(), &m))
	assert.Equal(t, chat.AuthorBot, m.AuthorKind)
	assert.Contains(t, m.AuthorName, "acme-web")
	assert.Empty(t, m.Mentions)
	assert.Equal(t, http.StatusForbidden, c.status(t, token, http.MethodPost, "/api/chat/conversations/"+other.ID+"/messages", `{"body":"hi"}`))
	require.NoError(t, c.store.Access.Set(t.Context(), "channel", alerts.ID, "u-bob", nil, grant("channels:post")))

	edit := callAPI(t, c.h, http.MethodPost, "/api/docs/"+doc.ID+"/change-requests", token, `{"edits":[{"find":"Restart","replace":"Delete"}]}`)
	require.Equal(t, http.StatusCreated, edit.Code, edit.Body.String())
	assert.Contains(t, edit.Body.String(), "acme-web")
	still, err := c.svc.docsSvc.Get(bob, doc.ID)
	require.NoError(t, err)
	assert.Contains(t, still.Body, "Restart the shop.")
}

// TestStackToken_ItsValueIsNowhere looks for it in every row of the database, the stack's read and its deploy's request.
func TestStackToken_ItsValueIsNowhere(t *testing.T) {
	t.Parallel()
	c := newStackTokenCast(t)
	stack, _, token := stackWithToken(t, c.svc.deploySvc, c.own, c.project, permissions.TicketsRead)
	require.True(t, c.works(t, token))
	for _, path := range []string{"/api/stacks/" + stack, "/api/stacks/" + stack + "/nexul-access", "/api/stacks/" + stack + "/deploys", "/api/auth/access-review/credentials"} {
		got := callAPI(t, c.h, http.MethodGet, path, c.owner, "")
		require.Equal(t, http.StatusOK, got.Code, "%s: %s", path, got.Body.String())
		assert.NotContains(t, got.Body.String(), token, path)
	}
	assert.NotContains(t, dumpRows(t, c.db), token)
}

// dumpRows is every value the database holds, as text.
func dumpRows(t *testing.T, db *sql.DB) string {
	t.Helper()
	tables, err := queryStrings(db, `SELECT name FROM sqlite_schema WHERE type = 'table' AND name NOT LIKE '%_fts%'`)
	require.NoError(t, err)
	var out strings.Builder
	for _, table := range tables {
		cols, err := queryStrings(db, `SELECT name FROM pragma_table_info('`+table+`')`)
		require.NoError(t, err)
		for i, c := range cols {
			cols[i] = `COALESCE(CAST("` + c + `" AS TEXT), '')`
		}
		rows, err := queryStrings(db, `SELECT `+strings.Join(cols, " || ' ' || ")+` FROM "`+table+`"`)
		require.NoError(t, err, table)
		out.WriteString(strings.Join(rows, "\n") + "\n")
	}
	return out.String()
}

func queryStrings(db *sql.DB, query string) ([]string, error) {
	rows, err := db.Query(query)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }() //nolint:errcheck // rows.Err reports a failed read
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}
