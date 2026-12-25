package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
)

// gatedCast is alice, the default workspace's Owner, with a session, a token that asks before project_create, and an
// ungated token of her own; the router runs over db, so a second router over it stands for a restarted server.
type gatedCast struct {
	h       http.Handler
	db      *sql.DB
	store   *storage.Store
	svc     *coreServices
	session string
	gated   string
	plain   string
}

func newGatedCast(t *testing.T) gatedCast {
	t.Helper()
	db := migrated.DB(t)
	h, store, svc := routerOver(t, db)
	svc.authSvc.SetApprovalHold(50 * time.Millisecond)
	userID, plain := signedInOwner(t, store, svc)
	session, err := svc.authSvc.CreateSession(t.Context(), userID)
	require.NoError(t, err)
	gated, pat, err := svc.authSvc.MintPAT(t.Context(), userID, "Laptop agent")
	require.NoError(t, err)
	rec := callAPI(t, h, http.MethodPatch, "/api/auth/tokens/"+pat.ID, session, `{"ask_tools":["project_create"]}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	return gatedCast{h: h, db: db, store: store, svc: svc, session: session, gated: gated, plain: plain}
}

// call makes one tools/call and returns its text and whether it failed.
func (c gatedCast) call(t *testing.T, h http.Handler, token, tool, args string) (string, bool) {
	t.Helper()
	ctx := t.Context()
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"` + tool + `","arguments":` + args + `,"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28",` +
		`"io.modelcontextprotocol/clientInfo":{"name":"test","version":"1"},"io.modelcontextprotocol/clientCapabilities":{}}}}`
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/mcp", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("MCP-Protocol-Version", "2026-07-28")
	req.Header.Set("Mcp-Method", "tools/call")
	req.Header.Set("Mcp-Name", tool)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var out struct {
		Result struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
			IsError bool `json:"isError"`
		} `json:"result"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out), rec.Body.String())
	require.NotEmpty(t, out.Result.Content, rec.Body.String())
	return out.Result.Content[0].Text, out.Result.IsError
}

// projects counts the projects named name: the one effect project_create has.
func (c gatedCast) projects(t *testing.T, name string) int {
	t.Helper()
	var n int
	require.NoError(t, c.db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM projects WHERE name = ?`, name).Scan(&n))
	return n
}

// waitingApproval is the id of the one approval still waiting, from the owner's list.
func (c gatedCast) waitingApproval(t *testing.T, h http.Handler) string {
	t.Helper()
	rec := callAPI(t, h, http.MethodGet, "/api/auth/approvals?waiting=true", c.session, "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	page := decodeBody[struct {
		Items []auth.Approval `json:"items"`
	}](t, rec)
	require.Len(t, page.Items, 1)
	return page.Items[0].ID
}

const acme = `{"workspace_id":"workspace-default","name":"Acme","prefix":"ACM"}`

// TestApprovalGate_AnUnansweredDeniedOrExpiredCallNeverRuns walks every way a gated call can end without an approval,
// across a retry and a restart, and checks the project it would create never appears.
func TestApprovalGate_AnUnansweredDeniedOrExpiredCallNeverRuns(t *testing.T) {
	t.Parallel()
	c := newGatedCast(t)

	text, failed := c.call(t, c.h, c.gated, "project_create", acme)
	assert.True(t, failed)
	assert.Contains(t, text, "did not run; it waits for approval")
	first := c.waitingApproval(t, c.h)

	text, _ = c.call(t, c.h, c.gated, "project_create", `{"prefix":"ACM", "name":"Acme","workspace_id":"workspace-default"}`)
	assert.Contains(t, text, first, "a retry, however its arguments are spelled, waits on the same approval")

	restarted, _, again := routerOver(t, c.db)
	again.authSvc.SetApprovalHold(50 * time.Millisecond)
	text, _ = c.call(t, restarted, c.gated, "project_create", acme)
	assert.Contains(t, text, first, "a restarted server still holds the call on its approval")

	rec := callAPI(t, restarted, http.MethodPost, "/api/auth/approvals/"+first+"/deny", c.session, `{"reason":"not on Fridays"}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	text, failed = c.call(t, restarted, c.gated, "project_create", acme)
	assert.True(t, failed)
	assert.Contains(t, text, "not on Fridays", "a denied call is told why")
	assert.Equal(t, http.StatusConflict, callAPI(t, restarted, http.MethodPost, "/api/auth/approvals/"+first+"/approve", c.session, "").Code,
		"a denial is final")

	c.call(t, restarted, c.gated, "project_create", acme)
	second := c.waitingApproval(t, restarted)
	_, err := c.db.ExecContext(t.Context(), `UPDATE tool_approvals SET expires_at = ? WHERE id = ?`, time.Now().Add(-time.Second).Unix(), second)
	require.NoError(t, err)
	assert.Equal(t, http.StatusConflict, callAPI(t, restarted, http.MethodPost, "/api/auth/approvals/"+second+"/approve", c.session, "").Code,
		"an expired approval can no longer be given")
	text, failed = c.call(t, restarted, c.gated, "project_create", acme)
	assert.True(t, failed)
	assert.Contains(t, text, "was not approved within")

	assert.Zero(t, c.projects(t, "Acme"))
}

// TestApprovalGate_AnApprovalRunsExactlyItsCallOnce approves one call and checks other arguments still ask, the
// approved call runs once, and the same call made again asks anew; a token without ask-first tools never waits.
func TestApprovalGate_AnApprovalRunsExactlyItsCallOnce(t *testing.T) {
	t.Parallel()
	c := newGatedCast(t)

	_, failed := c.call(t, c.h, c.plain, "project_create", `{"workspace_id":"workspace-default","name":"Initech","prefix":"INI"}`)
	assert.False(t, failed, "a token that asks before nothing runs as it always did")

	c.call(t, c.h, c.gated, "project_create", acme)
	id := c.waitingApproval(t, c.h)
	rec := callAPI(t, c.h, http.MethodPost, "/api/auth/approvals/"+id+"/approve", c.session, "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	_, failed = c.call(t, c.h, c.gated, "project_create", `{"workspace_id":"workspace-default","name":"Globex","prefix":"GLX"}`)
	assert.True(t, failed, "an approval is bound to its arguments")
	_, failed = c.call(t, c.h, c.gated, "project_create", acme)
	assert.False(t, failed, "the approved call runs")
	text, failed := c.call(t, c.h, c.gated, "project_create", acme)
	assert.True(t, failed, "the approval was used once")
	assert.Contains(t, text, "waits for approval")

	assert.Equal(t, 1, c.projects(t, "Acme"))
	assert.Zero(t, c.projects(t, "Globex"))
}

// TestApprovalGate_AnImportAsksButItsProgressDoesNot: an import can fill a published folder, so it asks on a token that
// ticks any tool; following one, or stopping it, does not.
func TestApprovalGate_AnImportAsksButItsProgressDoesNot(t *testing.T) {
	t.Parallel()
	c := newGatedCast(t)
	scan := `{"source":"notion","project_id":"project-general","credential":"acme-key"}`
	imports := func() int {
		var n int
		require.NoError(t, c.db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM imports`).Scan(&n))
		return n
	}

	text, failed := c.call(t, c.h, c.gated, "import_run", scan)
	assert.True(t, failed)
	assert.Contains(t, text, "waits for approval")
	assert.Zero(t, imports())
	id := c.waitingApproval(t, c.h)
	require.Equal(t, http.StatusOK, callAPI(t, c.h, http.MethodPost, "/api/auth/approvals/"+id+"/approve", c.session, "").Code)
	text, failed = c.call(t, c.h, c.gated, "import_run", scan)
	require.False(t, failed, text)
	assert.Equal(t, 1, imports())
	var started struct {
		ID string `json:"id"`
	}
	require.NoError(t, json.Unmarshal([]byte(text), &started))

	text, failed = c.call(t, c.h, c.gated, "import_run", `{"id":"`+started.ID+`"}`)
	assert.False(t, failed, text)
	text, _ = c.call(t, c.h, c.gated, "import_run", `{"id":"`+started.ID+`","confirm":true}`)
	assert.Contains(t, text, "waits for approval", "writing what was scanned asks again")
	text, failed = c.call(t, c.h, c.gated, "import_run", `{"id":"`+started.ID+`","cancel":true}`)
	// Its made-up credential fails the scan by itself, sometimes before the cancel gets there.
	assert.True(t, !failed || strings.Contains(text, "has already ended"), text)
}

// TestApprovalGate_AHeldCallRunsTheMomentItIsApproved holds a call open and approves it meanwhile: the call answers
// with its result instead of a pending one.
func TestApprovalGate_AHeldCallRunsTheMomentItIsApproved(t *testing.T) {
	t.Parallel()
	c := newGatedCast(t)
	c.svc.authSvc.SetApprovalHold(time.Minute)
	type answer struct {
		text   string
		failed bool
	}
	done := make(chan answer, 1)
	go func() {
		text, failed := c.call(t, c.h, c.gated, "project_create", acme)
		done <- answer{text, failed}
	}()
	var id string
	require.Eventually(t, func() bool {
		rec := callAPI(t, c.h, http.MethodGet, "/api/auth/approvals?waiting=true", c.session, "")
		page := decodeBody[struct {
			Items []auth.Approval `json:"items"`
		}](t, rec)
		if len(page.Items) == 1 {
			id = page.Items[0].ID
		}
		return id != ""
	}, loopWait, 10*time.Millisecond)
	require.Equal(t, http.StatusOK, callAPI(t, c.h, http.MethodPost, "/api/auth/approvals/"+id+"/approve", c.session, "").Code)

	got := <-done
	assert.False(t, got.failed, got.text)
	assert.Equal(t, 1, c.projects(t, "Acme"))
}

// TestApprovalGate_RevokingTheTokenEndsItsWaitingCalls: revoking cuts access at once, for the call already held on an
// approval too: it is told so, its card is gone, and a yes given to it before is worth nothing.
func TestApprovalGate_RevokingTheTokenEndsItsWaitingCalls(t *testing.T) {
	t.Parallel()
	c := newGatedCast(t)
	c.svc.authSvc.SetApprovalHold(30 * time.Second)
	tokens, err := c.svc.authSvc.ListPATs(t.Context(), "u-alice")
	require.NoError(t, err)
	gated := tokens[slices.IndexFunc(tokens, func(p auth.PersonalAccessToken) bool { return p.Name == "Laptop agent" })].ID

	type answer struct {
		text   string
		failed bool
	}
	held := make(chan answer, 1)
	go func() {
		text, failed := c.call(t, c.h, c.gated, "project_create", acme)
		held <- answer{text, failed}
	}()
	var id string
	require.Eventually(t, func() bool {
		return c.db.QueryRowContext(t.Context(), `SELECT id FROM tool_approvals WHERE status = 'pending'`).Scan(&id) == nil
	}, 30*time.Second, 5*time.Millisecond)

	rec := callAPI(t, c.h, http.MethodDelete, "/api/auth/tokens/"+gated, c.session, "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, http.StatusConflict, callAPI(t, c.h, http.MethodPost, "/api/auth/approvals/"+id+"/approve", c.session, "").Code)
	got := <-held
	assert.True(t, got.failed, got.text)
	assert.Contains(t, got.text, "its token was revoked")
	assert.Zero(t, c.projects(t, "Acme"))

	_, err = c.db.ExecContext(t.Context(), `UPDATE tool_approvals SET status = 'approved', expires_at = ?, used_at = NULL WHERE id = ?`, time.Now().Add(time.Hour).Unix(), id)
	require.NoError(t, err)
	var tool, hash string
	require.NoError(t, c.db.QueryRowContext(t.Context(), `SELECT tool, arguments_hash FROM tool_approvals WHERE id = ?`, id).Scan(&tool, &hash))
	used, err := c.store.ToolApprovals.Use(t.Context(), gated, tool, hash, time.Now())
	require.NoError(t, err)
	assert.False(t, used, "an approval given in the moment before the revoke")
}

// TestApprovalGate_OnlyItsOwnerSignedInToADeviceDecides tries every other credential on a waiting approval, and checks
// the gated token cannot step around its gate on the HTTP API or by minting a credential.
func TestApprovalGate_OnlyItsOwnerSignedInToADeviceDecides(t *testing.T) {
	t.Parallel()
	c := newGatedCast(t)
	c.call(t, c.h, c.gated, "project_create", acme)
	id := c.waitingApproval(t, c.h)
	_, _, err := c.store.Users.UpsertUser(t.Context(), &auth.Identity{UserID: "u-bob", Provider: auth.ProviderGitHub, ProviderUserID: "bob", Login: "bob"})
	require.NoError(t, err)
	bob, err := c.svc.authSvc.CreateSession(t.Context(), "u-bob")
	require.NoError(t, err)

	approve := "/api/auth/approvals/" + id + "/approve"
	assert.Equal(t, http.StatusUnauthorized, callAPI(t, c.h, http.MethodPost, approve, c.gated, "").Code, "the run's own token works only on MCP")
	assert.Equal(t, http.StatusForbidden, callAPI(t, c.h, http.MethodPost, approve, c.plain, "").Code, "no token decides")
	assert.Equal(t, http.StatusNotFound, callAPI(t, c.h, http.MethodPost, approve, bob, "").Code, "nobody else sees it")
	assert.Equal(t, http.StatusUnauthorized, callAPI(t, c.h, http.MethodPatch, "/api/auth/tokens/x", c.gated, `{"ask_tools":[]}`).Code,
		"the gated token cannot lift its own gate")
	for tool, why := range map[string]string{"computer_mcp_token_create": "only the computer's person mints its MCP token", "computer_setup_run": "cannot create credentials"} {
		text, failed := c.call(t, c.h, c.gated, tool, `{"computer_id":"comp-1"}`)
		assert.True(t, failed, tool)
		assert.Contains(t, text, why, tool)
	}
	var tokenID string
	require.NoError(t, c.db.QueryRowContext(t.Context(), `SELECT token_id FROM tool_approvals WHERE id = ?`, id).Scan(&tokenID))
	rec := callAPI(t, c.h, http.MethodPatch, "/api/auth/tokens/"+tokenID, c.session, `{"ask_tools":["project_create","memory_delete"]}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	text, failed := c.call(t, c.h, c.gated, "memory_delete", `{"id":"m-1"}`)
	assert.True(t, failed)
	assert.Contains(t, text, "only a person deletes a memory", "ticking it asks nobody to approve what no agent may do")
	assert.Zero(t, c.projects(t, "Acme"))

	assert.Equal(t, http.StatusOK, callAPI(t, c.h, http.MethodPost, approve, c.session, "").Code)
}

// TestApprovalGate_ATokenMintedInItsPlaceKeepsTheGate: setting a computer up again, after its token was revoked too, and
// a run on someone else's computer all mint a new token, which must ask before what the old ones asked before.
func TestApprovalGate_ATokenMintedInItsPlaceKeepsTheGate(t *testing.T) {
	t.Parallel()
	c := newGatedCast(t)
	ctx := t.Context()
	_, first, err := c.svc.authSvc.MintComputerPAT(ctx, "u-alice", "comp-1", "Build box")
	require.NoError(t, err)
	rec := callAPI(t, c.h, http.MethodPatch, "/api/auth/tokens/"+first.ID, c.session, `{"ask_tools":["stack_deploy"]}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	_, second, err := c.svc.authSvc.MintComputerPAT(ctx, "u-alice", "comp-1", "Build box")
	require.NoError(t, err)
	assert.Equal(t, []string{"stack_deploy"}, second.AskTools)

	require.NoError(t, c.svc.authSvc.RevokeComputerPAT(ctx, "u-alice", "comp-1"))
	_, third, err := c.svc.authSvc.MintComputerPAT(ctx, "u-alice", "comp-1", "Build box")
	require.NoError(t, err)
	assert.Equal(t, []string{"stack_deploy"}, third.AskTools, "revoking the token first does not lift the computer's gate")

	require.NoError(t, c.svc.authSvc.RevokeComputerPAT(ctx, "u-alice", "comp-1"))
	_, run, err := c.svc.authSvc.MintRunPAT(ctx, "u-alice", "Run on Bob's box", "", time.Now().Add(time.Hour), "")
	require.NoError(t, err)
	assert.Equal(t, []string{"project_create", "stack_deploy"}, run.AskTools, "a revoked computer token's list still counts")

	rec = callAPI(t, c.h, http.MethodPatch, "/api/auth/tokens/"+third.ID, c.session, `{"ask_tools":["stack_deploi"]}`)
	assert.Equal(t, http.StatusBadRequest, rec.Code, "a misspelt tool would gate nothing")
}

// TestApprovalGate_AFloodOfAsksStopsAtTheCapAndNotifiesOnce makes 50 distinct gated calls: five wait, the rest are
// refused with a reason the agent can read, and the owner gets one notice, so one push, for the lot.
func TestApprovalGate_AFloodOfAsksStopsAtTheCapAndNotifiesOnce(t *testing.T) {
	t.Parallel()
	c := newGatedCast(t)
	c.svc.authSvc.SetApprovalHold(time.Millisecond)
	refused := 0
	for i := range 50 {
		text, failed := c.call(t, c.h, c.gated, "project_create", fmt.Sprintf(`{"workspace_id":"workspace-default","name":"Acme %d","prefix":"A%d"}`, i, i))
		require.True(t, failed)
		if strings.Contains(text, "already has 5 calls waiting") {
			refused++
		}
	}
	assert.Positive(t, refused, "past the cap a call is refused with a reason the agent can read")

	count := func(query string) int {
		var n int
		require.NoError(t, c.db.QueryRowContext(t.Context(), query).Scan(&n))
		return n
	}
	assert.Equal(t, 5, count(`SELECT COUNT(*) FROM tool_approvals`))
	require.Eventually(t, func() bool {
		return count(`SELECT COUNT(*) FROM outbox o JOIN processed_events p ON p.event_id = 'notifications:' || o.id WHERE o.topic = 'approval.requested'`) == 5
	}, loopWait, 10*time.Millisecond, "the notifier has handled every ask")
	assert.Equal(t, 1, count(`SELECT COUNT(*) FROM notifications WHERE kind = 'approval.requested'`))
	assert.Equal(t, 1, count(`SELECT COUNT(*) FROM outbox WHERE topic = 'notification.push_requested'`))
}

// TestApprovalGate_OnlyASignedInPersonChangesATokensList: an ungated token of the same person cannot lift another
// token's gate.
func TestApprovalGate_OnlyASignedInPersonChangesATokensList(t *testing.T) {
	t.Parallel()
	c := newGatedCast(t)
	rec := callAPI(t, c.h, http.MethodGet, "/api/auth/tokens", c.session, "")
	var list struct {
		Tokens []auth.PersonalAccessToken `json:"tokens"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &list))
	for _, tok := range list.Tokens {
		if len(tok.AskTools) == 0 {
			continue
		}
		assert.Equal(t, http.StatusForbidden, callAPI(t, c.h, http.MethodPatch, "/api/auth/tokens/"+tok.ID, c.plain, `{"ask_tools":[]}`).Code)
	}
	text, _ := c.call(t, c.h, c.gated, "project_create", acme)
	assert.Contains(t, text, "waits for approval", "the gate still holds")
}

// TestApprovalGate_DenyAllWaitingClearsAFloodForItsOwnerOnly fills a token's waiting calls, as a taken-over run would,
// and denies them in one go: only the owner's session may, and each call then hears the reason.
func TestApprovalGate_DenyAllWaitingClearsAFloodForItsOwnerOnly(t *testing.T) {
	t.Parallel()
	c := newGatedCast(t)
	for i := range 3 {
		c.call(t, c.h, c.gated, "project_create", fmt.Sprintf(`{"workspace_id":"workspace-default","name":"Flood %d","prefix":"F%d"}`, i, i))
	}
	var tokenID string
	require.NoError(t, c.db.QueryRowContext(t.Context(), `SELECT token_id FROM tool_approvals LIMIT 1`).Scan(&tokenID))
	deny := "/api/auth/tokens/" + tokenID + "/deny-waiting"

	assert.Equal(t, http.StatusForbidden, callAPI(t, c.h, http.MethodPost, deny, c.plain, `{"reason":"x"}`).Code, "no token denies")
	reason := strings.Repeat("é", 500) // 500 characters, 1,000 bytes: the most the web and the phone let a person type
	rec := callAPI(t, c.h, http.MethodPost, deny, c.session, `{"reason":"`+reason+`"}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, 3, decodeBody[map[string]int](t, rec)["denied"])

	text, failed := c.call(t, c.h, c.gated, "project_create", `{"workspace_id":"workspace-default","name":"Flood 0","prefix":"F0"}`)
	assert.True(t, failed)
	assert.Contains(t, text, reason)
	assert.Zero(t, c.projects(t, "Flood 0"))
}

// TestApprovalGate_AGatedTokenReadsFreely: a token that asks before project_create still lists and reads at once, while a
// read that hands out a credential is refused it.
func TestApprovalGate_AGatedTokenReadsFreely(t *testing.T) {
	t.Parallel()
	c := newGatedCast(t)

	for tool, args := range map[string]string{"project_list": `{"workspace_id":"workspace-default"}`, "workspace_list": `{}`} {
		text, failed := c.call(t, c.h, c.gated, tool, args)
		assert.False(t, failed, "%s: %s", tool, text)
	}
	text, failed := c.call(t, c.h, c.gated, "botwebhook_list", `{"conversation_id":"c-1"}`)
	assert.True(t, failed)
	assert.Contains(t, text, "cannot create credentials")
}
