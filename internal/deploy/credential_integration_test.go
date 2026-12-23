package deploy_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/platform/crypto"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
)

// oneChannel is a notice desk where only c-alerts of the default workspace may be posted in.
type oneChannel struct{ deploy.NoticeDesk }

func (oneChannel) Check(_ context.Context, workspaceID, conversationID, _ string) error {
	if workspaceID != "workspace-default" || conversationID != "c-alerts" {
		return fmt.Errorf("%w: conversation %s", apperrs.ErrNotFound, conversationID)
	}
	return nil
}

type credentialRig struct {
	svc *deploy.Service
	db  *sql.DB
	now time.Time
}

// newCredentialRig is alice's stack api in the general project, with a channel to post in and one deploy under way, d-1.
func newCredentialRig(t *testing.T) *credentialRig {
	t.Helper()
	db := migrated.DB(t)
	store := storage.New(db, []byte("0123456789abcdef0123456789abcdef"))
	r := &credentialRig{svc: newService(t, store), db: db, now: time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)}
	deploy.SetClock(r.svc, func() time.Time { return r.now })
	r.svc.SetGate(allowGate{})
	r.svc.SetCredentials(store.StackCredentials)
	r.svc.SetCrashNotices(oneChannel{})
	r.exec(t, `INSERT INTO users (id, login, created_at, updated_at) VALUES ('alice', 'alice', 1, 1)`)
	r.exec(t, `INSERT INTO stacks (id, project_id, name, slug, machine, strategy, created_at, updated_at) VALUES ('s-1', 'project-general', 'api', 'api', 'm1', 'compose', 1, 1)`)
	r.exec(t, `INSERT INTO conversations (id, workspace_id, kind, name, created_by, created_at, updated_at) VALUES ('c-alerts', 'workspace-default', 'channel', 'alerts', 'alice', 1, 1)`)
	r.deploy(t, "d-1")
	return r
}

func (r *credentialRig) exec(t *testing.T, q string, args ...any) {
	t.Helper()
	_, err := r.db.ExecContext(t.Context(), q, args...)
	require.NoError(t, err, q)
}

func (r *credentialRig) deploy(t *testing.T, id string) {
	t.Helper()
	r.exec(t, `INSERT INTO deploys (id, stack_id, service, target, image, status, strategy, created_at, updated_at) VALUES (?, 's-1', 'api', '', '', 'running', 'compose', 1, 1)`, id)
}

func (r *credentialRig) give(t *testing.T, rights ...permissions.Action) *deploy.CredentialView {
	t.Helper()
	v, err := r.svc.SaveCredential(identitytest.OwnDevice(signedIn()), "s-1", deploy.CredentialInput{Rights: rights, ConversationID: " c-alerts "})
	require.NoError(t, err)
	return v
}

func (r *credentialRig) mint(t *testing.T, deployID string) string {
	t.Helper()
	env, err := r.svc.MintCredential(t.Context(), deployID)
	require.NoError(t, err)
	require.Len(t, env, 1)
	return env[deploy.CredentialVariable]
}

// ask sends a request with token through the gateway: the status, and whether the API behind it answered and as whom.
func (r *credentialRig) ask(t *testing.T, token, method, path string) (status int, as *identity.Actor) {
	t.Helper()
	return ask(t, r.gateway(t, &as), token, method, path), as
}

func ask(t *testing.T, h http.Handler, token, method, path string) int {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader("{}"))
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code
}

func (r *credentialRig) gateway(t *testing.T, as **identity.Actor) http.Handler {
	t.Helper()
	routes := []httpx.Route{
		{Method: "GET", Path: "/api/tickets"}, {Method: "GET", Path: "/api/tickets/{id}"}, {Method: "GET", Path: "/api/tickets/search"},
		{Method: "POST", Path: "/api/tickets"}, {Method: "DELETE", Path: "/api/tickets/{id}"},
		{Method: "GET", Path: "/api/docs/{id}"}, {Method: "POST", Path: "/api/docs/{id}/change-requests"},
		{Method: "POST", Path: "/api/chat/conversations/{id}/messages"}, {Method: "GET", Path: "/api/chat/conversations/{id}/messages"},
		{Method: "GET", Path: "/api/stacks"},
	}
	others := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) })
	return r.svc.CredentialGateway(routes, others, http.HandlerFunc(func(_ http.ResponseWriter, req *http.Request) {
		actor, ok := identity.ActorFromCtx(req.Context())
		require.True(t, ok)
		if as != nil {
			*as = &actor
		}
	}))
}

func TestSaveCredential_Refuses(t *testing.T) {
	t.Parallel()
	read := deploy.CredentialInput{Rights: []permissions.Action{permissions.TicketsRead}}
	post := func(channel string) deploy.CredentialInput {
		return deploy.CredentialInput{Rights: []permissions.Action{permissions.ChannelsPost}, ConversationID: channel}
	}
	for name, tc := range map[string]struct {
		stack string // a change to the stack's row
		gate  deploy.Gate
		wire  func(*deploy.Service)
		in    deploy.CredentialInput
		want  error
		says  string
	}{
		"someone who may not change the stack": {gate: episodeGate{refused: []permissions.Action{permissions.StacksWrite}}, in: read, want: apperrs.ErrForbidden},
		"a right the giver lacks": {gate: episodeGate{refused: []permissions.Action{permissions.DocsRead}},
			in: deploy.CredentialInput{Rights: []permissions.Action{permissions.TicketsRead, permissions.DocsRead}}, want: apperrs.ErrForbidden, says: "docs:read, which you don't have"},
		"a right no stack can have":         {in: deploy.CredentialInput{Rights: []permissions.Action{permissions.TicketsRead, permissions.StacksWrite}}, want: apperrs.ErrInvalid, says: "stacks:write"},
		"no right at all":                   {want: apperrs.ErrInvalid, says: "at least one"},
		"no channel to post in":             {in: post("  "), want: apperrs.ErrInvalid, says: "choose the channel"},
		"a channel the giver can't post in": {in: post("c-private"), want: apperrs.ErrNotFound},
		"a server with no chat":             {wire: func(s *deploy.Service) { s.SetCrashNotices(nil) }, in: post("c-alerts"), want: apperrs.ErrInvalid},
		"a server without tokens":           {wire: func(s *deploy.Service) { s.SetCredentials(nil) }, in: read, want: apperrs.ErrInvalid, says: "not available"},
		"a stack outside every project":     {stack: `project_id = NULL`, in: read, want: apperrs.ErrInvalid, says: "only a stack in a project"},
		"a branch copy":                     {stack: `derived_from = 's-base'`, in: read, want: apperrs.ErrInvalid, says: "branch copy"},
		"a template's stack":                {stack: `compose_file = 'services: {}'`, in: read, want: apperrs.ErrInvalid, says: "template"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newCredentialRig(t)
			if tc.stack != "" {
				r.exec(t, `UPDATE stacks SET `+tc.stack)
			}
			if tc.gate != nil {
				r.svc.SetGate(tc.gate)
			}
			if tc.wire != nil {
				tc.wire(r.svc)
			}
			_, err := r.svc.SaveCredential(identitytest.OwnDevice(signedIn()), "s-1", tc.in)
			require.ErrorIs(t, err, tc.want)
			assert.Contains(t, err.Error(), tc.says)
			var n int
			require.NoError(t, r.db.QueryRow(`SELECT COUNT(*) FROM stack_credentials`).Scan(&n))
			assert.Zero(t, n, "a refusal gives nothing")
		})
	}

	r := newCredentialRig(t)
	_, err := r.svc.SaveCredential(identitytest.OwnDevice(signedIn()), "s-gone", read)
	require.ErrorIs(t, err, apperrs.ErrNotFound)
}

func TestSaveCredential_AStackThatSetsTheVariableItselfIsAConflictBothWays(t *testing.T) {
	t.Parallel()
	r := newCredentialRig(t)
	withOwn := func() error {
		stack, err := r.svc.GetStack(signedIn(), "s-1")
		require.NoError(t, err)
		stack.Env = map[string]string{deploy.CredentialVariable: "mine"}
		_, err = r.svc.UpdateStack(signedIn(), *stack)
		return err
	}
	r.give(t, permissions.TicketsRead)
	require.ErrorIs(t, withOwn(), apperrs.ErrConflict, "the name holds the token Nexul gives it")

	require.NoError(t, r.svc.DropCredential(signedIn(), "s-1"))
	require.NoError(t, withOwn())
	_, err := r.svc.SaveCredential(identitytest.OwnDevice(signedIn()), "s-1", deploy.CredentialInput{Rights: []permissions.Action{permissions.TicketsRead}})
	require.ErrorIs(t, err, apperrs.ErrConflict)
	env, err := r.svc.MintCredential(t.Context(), "d-1")
	require.NoError(t, err)
	assert.Nil(t, env, "its own value is never written over")
}

func TestCredentialOf_ShowsWhatWasGivenAndEachTokensDeployOnlyToWhoReadsDeploys(t *testing.T) {
	t.Parallel()
	r := newCredentialRig(t)
	off, err := r.svc.CredentialOf(signedIn(), "s-1")
	require.NoError(t, err)
	assert.False(t, off.Enabled)
	assert.Equal(t, deploy.CredentialVariable, off.Variable)

	v := r.give(t, permissions.ChannelsPost, permissions.DocsRead, permissions.TicketsRead)
	assert.Equal(t, []permissions.Action{permissions.TicketsRead, permissions.DocsRead, permissions.ChannelsPost}, v.Rights)
	assert.Equal(t, "c-alerts", v.ConversationID)
	assert.Equal(t, "alice", v.GrantedBy)
	assert.Empty(t, v.Tokens, "none before a deploy")

	v = r.give(t, permissions.TicketsRead)
	assert.Empty(t, v.ConversationID, "without the right to post no channel is kept")

	r.mint(t, "d-1")
	v, err = r.svc.CredentialOf(signedIn(), "s-1")
	require.NoError(t, err)
	require.Len(t, v.Tokens, 1)
	assert.Equal(t, "d-1", v.Tokens[0].DeployID)

	r.svc.SetGate(episodeGate{refused: []permissions.Action{permissions.DeploysRead}})
	v, err = r.svc.CredentialOf(signedIn(), "s-1")
	require.NoError(t, err)
	assert.True(t, v.DeploysHidden)
	assert.Empty(t, v.Tokens[0].DeployID)

	r.svc.SetGate(episodeGate{refused: []permissions.Action{permissions.StacksRead}})
	_, err = r.svc.CredentialOf(signedIn(), "s-1")
	require.ErrorIs(t, err, apperrs.ErrForbidden)

	r.svc.SetGate(allowGate{})
	r.svc.SetCredentials(nil)
	v, err = r.svc.CredentialOf(signedIn(), "s-1")
	require.NoError(t, err)
	assert.False(t, v.Enabled)
}

func TestMintCredential_OnlyForADeployOfAStackWithAccessAndOnlyAsAHash(t *testing.T) {
	t.Parallel()
	r := newCredentialRig(t)
	env, err := r.svc.MintCredential(t.Context(), "d-1")
	require.NoError(t, err)
	assert.Nil(t, env, "a stack nobody gave access gets no token")
	_, err = r.svc.MintCredential(t.Context(), "d-gone")
	require.ErrorIs(t, err, apperrs.ErrNotFound)

	r.give(t, permissions.TicketsRead)
	first := r.mint(t, "d-1")
	var stored string
	require.NoError(t, r.db.QueryRow(`SELECT token_hash FROM stack_tokens`).Scan(&stored))
	assert.Equal(t, crypto.Digest(first), stored)

	second := r.mint(t, "d-1")
	status, _ := r.ask(t, first, "GET", "/api/tickets")
	assert.Equal(t, http.StatusUnauthorized, status, "a deploy sent again replaces its own token")
	status, _ = r.ask(t, second, "GET", "/api/tickets")
	assert.Equal(t, http.StatusOK, status)

	r.exec(t, `UPDATE deploys SET status = 'failed'`)
	env, err = r.svc.MintCredential(t.Context(), "d-1")
	require.NoError(t, err)
	assert.Nil(t, env, "a deploy that ended gets none")

	r.svc.SetCredentials(nil)
	env, err = r.svc.MintCredential(t.Context(), "d-1")
	require.NoError(t, err)
	assert.Nil(t, env)
}

func TestCredentialGateway_OpensOnlyTheRoutesOfItsRights(t *testing.T) {
	t.Parallel()
	r := newCredentialRig(t)
	r.give(t, permissions.TicketsRead, permissions.ChannelsPost)
	token := r.mint(t, "d-1")
	for _, tc := range []struct {
		method, path string
		want         int
	}{
		{"GET", "/api/tickets", http.StatusOK},
		{"GET", "/api/tickets/REF-1", http.StatusOK},
		{"POST", "/api/chat/conversations/c-alerts/messages", http.StatusOK},
		{"POST", "/api/chat/conversations/c-other/messages", http.StatusForbidden},
		{"GET", "/api/chat/conversations/c-alerts/messages", http.StatusForbidden},
		{"GET", "/api/tickets/search", http.StatusForbidden},
		{"POST", "/api/tickets", http.StatusForbidden},
		{"DELETE", "/api/tickets/REF-1", http.StatusForbidden},
		{"GET", "/api/docs/doc-1", http.StatusForbidden},
		{"GET", "/api/stacks", http.StatusForbidden},
		{"POST", "/mcp", http.StatusForbidden},
	} {
		status, as := r.ask(t, token, tc.method, tc.path)
		assert.Equal(t, tc.want, status, "%s %s", tc.method, tc.path)
		assert.Equal(t, tc.want == http.StatusOK, as != nil, "%s %s reached the API", tc.method, tc.path)
	}

	_, as := r.ask(t, token, "GET", "/api/tickets")
	require.NotNil(t, as)
	assert.Equal(t, "alice", as.ID, "every check asks about whoever gave the access")
	assert.False(t, as.Session)
	assert.Equal(t, []string{"project-general"}, as.Projects)
	assert.Equal(t, []string{"tickets:read", "channels:post"}, as.Scopes)
	require.NotNil(t, as.Automation)
	assert.Equal(t, identity.StackAutomation+"s-1", as.Automation.ID)
	assert.Equal(t, "workspace-default", as.Automation.WorkspaceID)

	status, _ := r.ask(t, "someone-elses", "GET", "/api/tickets")
	assert.Equal(t, http.StatusTeapot, status, "any other credential is the next handler's")
	status, _ = r.ask(t, "nxst_made-up", "GET", "/api/tickets")
	assert.Equal(t, http.StatusUnauthorized, status)
}

func TestCredentialGateway_ATokenEndsWithWhatItStoodOn(t *testing.T) {
	t.Parallel()
	for name, end := range map[string]func(*testing.T, *credentialRig){
		"the access is switched off": func(t *testing.T, r *credentialRig) { require.NoError(t, r.svc.DropCredential(withToken(), "s-1")) },
		"the giver's account is closed": func(t *testing.T, r *credentialRig) {
			r.exec(t, `UPDATE users SET account_status = 'disabled' WHERE id = 'alice'`)
		},
		"the workspace is archived": func(t *testing.T, r *credentialRig) { r.exec(t, `UPDATE workspaces SET archived_at = 5`) },
		"its deploy failed": func(t *testing.T, r *credentialRig) {
			require.NoError(t, r.svc.HandleStatusChanged(t.Context(), statusEvent("d-1", "failed")))
		},
		"a later deploy took over": func(t *testing.T, r *credentialRig) {
			require.NoError(t, r.svc.HandleStatusChanged(t.Context(), statusEvent("d-1", "healthy")))
			r.deploy(t, "d-2")
			next := r.mint(t, "d-2")
			status, _ := r.ask(t, next, "GET", "/api/tickets")
			require.Equal(t, http.StatusOK, status, "both work while the containers swap")
			require.NoError(t, r.svc.HandleStatusChanged(t.Context(), statusEvent("d-2", "healthy")))
			status, _ = r.ask(t, next, "GET", "/api/tickets")
			require.Equal(t, http.StatusOK, status)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newCredentialRig(t)
			r.give(t, permissions.TicketsRead)
			token := r.mint(t, "d-1")
			status, _ := r.ask(t, token, "GET", "/api/tickets")
			require.Equal(t, http.StatusOK, status)
			end(t, r)
			status, as := r.ask(t, token, "GET", "/api/tickets")
			assert.Equal(t, http.StatusUnauthorized, status)
			assert.Nil(t, as)
		})
	}
}

func TestCredentialGateway_ARightTakenAwayEndsAtOnce(t *testing.T) {
	t.Parallel()
	r := newCredentialRig(t)
	r.give(t, permissions.TicketsRead, permissions.TicketsWrite)
	token := r.mint(t, "d-1")
	r.give(t, permissions.TicketsRead)
	status, _ := r.ask(t, token, "POST", "/api/tickets")
	assert.Equal(t, http.StatusForbidden, status)
}

func TestCredentialGateway_CapsWhatAStackAsks(t *testing.T) {
	t.Parallel()
	r := newCredentialRig(t)
	r.give(t, permissions.TicketsRead, permissions.TicketsWrite)
	token := r.mint(t, "d-1")

	r.exec(t, `UPDATE stack_credentials SET writes = 499, writes_day = ?`, r.now.Unix()/86400)
	h := r.gateway(t, nil)
	assert.Equal(t, http.StatusOK, ask(t, h, token, "POST", "/api/tickets"), "the day's last write")
	assert.Equal(t, http.StatusTooManyRequests, ask(t, h, token, "POST", "/api/tickets"))
	assert.Equal(t, http.StatusOK, ask(t, h, token, "GET", "/api/tickets"), "reading is counted apart")
	r.now = r.now.Add(24 * time.Hour)
	assert.Equal(t, http.StatusOK, ask(t, h, token, "POST", "/api/tickets"), "a new day")

	h, refused := r.gateway(t, nil), 0
	for range 200 {
		if ask(t, h, token, "GET", "/api/tickets") == http.StatusTooManyRequests {
			refused++
		}
	}
	assert.Positive(t, refused, "a loop of reads is held back")
}

func TestCredentialGateway_StampsATokensUseEveryFiveMinutesAtMost(t *testing.T) {
	t.Parallel()
	r := newCredentialRig(t)
	r.give(t, permissions.TicketsRead)
	token := r.mint(t, "d-1")
	used := func() time.Time {
		status, _ := r.ask(t, token, "GET", "/api/tickets")
		require.Equal(t, http.StatusOK, status)
		v, err := r.svc.CredentialOf(signedIn(), "s-1")
		require.NoError(t, err)
		require.NotNil(t, v.Tokens[0].LastUsedAt)
		return *v.Tokens[0].LastUsedAt
	}
	first := r.now
	assert.Equal(t, first, used())
	r.now = first.Add(4 * time.Minute)
	assert.Equal(t, first, used())
	r.now = first.Add(5 * time.Minute)
	assert.Equal(t, r.now, used())
}

func TestDropCredential_TakesTheRightToChangeTheStack(t *testing.T) {
	t.Parallel()
	r := newCredentialRig(t)
	r.give(t, permissions.TicketsRead)
	r.svc.SetGate(episodeGate{refused: []permissions.Action{permissions.StacksWrite}})
	require.ErrorIs(t, r.svc.DropCredential(signedIn(), "s-1"), apperrs.ErrForbidden)
	v, err := r.svc.CredentialOf(signedIn(), "s-1")
	require.NoError(t, err)
	assert.True(t, v.Enabled)

	r.svc.SetGate(allowGate{})
	r.svc.SetCredentials(nil)
	require.NoError(t, r.svc.DropCredential(signedIn(), "s-1"), "nothing to end")
}

// brokenCredentials fails each read a request or a page needs.
type brokenCredentials struct {
	deploy.CredentialRepo
	get, tokens, hash, count error
}

func (b brokenCredentials) Get(ctx context.Context, id string) (*deploy.Credential, error) {
	if b.get != nil {
		return nil, b.get
	}
	return b.CredentialRepo.Get(ctx, id)
}

func (b brokenCredentials) Tokens(ctx context.Context, id string) ([]deploy.CredentialToken, error) {
	if b.tokens != nil {
		return nil, b.tokens
	}
	return b.CredentialRepo.Tokens(ctx, id)
}

func (b brokenCredentials) ByHash(ctx context.Context, hash string) (*deploy.CredentialUse, error) {
	if b.hash != nil {
		return nil, b.hash
	}
	return b.CredentialRepo.ByHash(ctx, hash)
}

func (b brokenCredentials) CountWrite(ctx context.Context, id string, at time.Time, most int) (bool, error) {
	if b.count != nil {
		return false, b.count
	}
	return b.CredentialRepo.CountWrite(ctx, id, at, most)
}

// TestCredentials_AStoreThatFailsLetsNothingThrough: what can't be read is an error, never "no access" or "allowed".
func TestCredentials_AStoreThatFailsLetsNothingThrough(t *testing.T) {
	t.Parallel()
	r := newCredentialRig(t)
	r.give(t, permissions.TicketsWrite)
	token := r.mint(t, "d-1")
	repo := storage.New(r.db, []byte("0123456789abcdef0123456789abcdef")).StackCredentials
	down := errors.New("disk I/O error")

	r.svc.SetCredentials(brokenCredentials{CredentialRepo: repo, hash: down})
	status, as := r.ask(t, token, "POST", "/api/tickets")
	assert.Equal(t, http.StatusInternalServerError, status)
	assert.Nil(t, as)
	r.svc.SetCredentials(brokenCredentials{CredentialRepo: repo, count: down})
	status, as = r.ask(t, token, "POST", "/api/tickets")
	assert.Equal(t, http.StatusInternalServerError, status, "a write that can't be counted is not made")
	assert.Nil(t, as)

	for _, broken := range []brokenCredentials{{CredentialRepo: repo, get: down}, {CredentialRepo: repo, tokens: down}} {
		r.svc.SetCredentials(broken)
		_, err := r.svc.CredentialOf(signedIn(), "s-1")
		require.ErrorIs(t, err, down)
	}
	r.svc.SetCredentials(brokenCredentials{CredentialRepo: repo, get: down})
	stack, err := r.svc.GetStack(signedIn(), "s-1")
	require.NoError(t, err)
	stack.Env = map[string]string{deploy.CredentialVariable: "mine"}
	_, err = r.svc.UpdateStack(signedIn(), *stack)
	require.ErrorIs(t, err, down)

	r.svc.SetCredentials(nil)
	status, _ = r.ask(t, token, "GET", "/api/tickets")
	assert.Equal(t, http.StatusUnauthorized, status)
}

func TestCredentialRoutes(t *testing.T) {
	t.Parallel()
	r := newCredentialRig(t)
	h := deploy.NewHandler(r.svc).Routes()
	send := func(ctx context.Context, method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, method, path, strings.NewReader(body)))
		return rec
	}
	const path = "/api/stacks/s-1/nexul-access"
	assert.Equal(t, http.StatusForbidden, send(withToken(), "PUT", path, `{"rights":["tickets:read"]}`).Code, "a token gives a stack nothing")
	assert.Equal(t, http.StatusBadRequest, send(signedIn(), "PUT", path, `{`).Code)
	assert.Contains(t, send(signedIn(), "GET", path, "").Body.String(), `"enabled":false`)

	rec := send(signedIn(), "PUT", path, `{"rights":["tickets:read"]}`)
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `"rights":["tickets:read"]`)
	assert.Equal(t, http.StatusNoContent, send(withToken(), "DELETE", path, "").Code, "an agent may take it away")
	assert.Contains(t, send(signedIn(), "GET", path, "").Body.String(), `"enabled":false`)
	assert.Equal(t, http.StatusNotFound, send(signedIn(), "DELETE", "/api/stacks/s-gone/nexul-access", "").Code)
}

func statusEvent(deployID, status string) eventbus.Event {
	return eventbus.Event{Payload: json.RawMessage(fmt.Sprintf(`{"id":%q,"status":%q}`, deployID, status))}
}
