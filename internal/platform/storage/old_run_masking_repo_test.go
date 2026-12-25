package storage

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/connectors"
	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/platform/crypto"
	"github.com/otal-labs/nexul/internal/platform/redact"
	"github.com/otal-labs/nexul/internal/toolservers"
)

// Spliced at run time, so no key-shaped literal sits in the source.
var oldKey = "gh" + "p_" + strings.Repeat("Ac1", 12)

// oldRunRows is an instance from before masking: a run and a reply of each kind, with the text each must end up as. KEY
// stands for a key; "" in want is a row that must not change.
var oldRunRows = []struct{ table, id, column, was, want string }{
	{"play_trails", "t-01-steps", "activity",
		`[{"kind":"command","summary":"cat .env","detail":"API_TOKEN=KEY\nPORT=8080 <b>","at":"2026-10-01T10:00:00Z"},{"kind":"other","summary":"Read 3 files, 120 lines","at":"2026-10-01T10:00:01Z"}]`,
		`[{"kind":"command","summary":"cat .env","detail":"API_TOKEN=[masked secret]\nPORT=8080 \u003cb\u003e","at":"2026-10-01T10:00:00Z"},{"kind":"other","summary":"Read 3 files, 120 lines","at":"2026-10-01T10:00:01Z"}]`},
	{"play_trails", "t-02-json-step", "activity",
		`[{"kind":"tool","tool":"stack_get","summary":"stack_get","detail":"{ \"name\": \"web\", \"password\": \"hunter2hunter2\" }","at":"2026-10-01T10:00:00Z"}]`,
		`[{"kind":"tool","tool":"stack_get","summary":"stack_get","detail":"{ \"name\": \"web\", \"password\": \"[masked secret]\" }","at":"2026-10-01T10:00:00Z"}]`},
	{"play_trails", "t-03-lines", "activity", `["Ran tests","curl -H 'Authorization: Bearer abcdefghijklmnop1234'"]`, `["Ran tests","curl -H 'Authorization: Bearer [masked secret]'"]`},
	{"play_trails", "t-04-error", "last_error", "clone failed: https://alice:KEY@example.com/acme/web.git", "clone failed: https://alice:[masked secret]@example.com/acme/web.git"},
	{"play_trails", "t-05-told", "custom_instructions", "Use KEY to pull.\n\nThen fix the login.", "Use [masked secret] to pull.\n\nThen fix the login."},
	{"play_trails", "t-06-question", "question",
		`{"id":"q-1","questions":[{"question":"Which key?","options":["KEY","none"]}],"asked_at":"2026-10-01T10:00:00Z"}`,
		`{"id":"q-1","questions":[{"question":"Which key?","options":["[masked secret]","none"]}],"asked_at":"2026-10-01T10:00:00Z"}`},
	{"play_trails", "t-07-plain", "activity",
		`[ {"kind":"command","summary":"git checkout sk-fix-login-redirect", "detail":"The password field, a token budget of 200000 and the secret sauce.\nPASSWORD=$DB_PASSWORD token=changeme next_page_token: abc123","at":"2026-10-01T10:00:00Z"} ]`, ""},
	{"play_trails", "t-08-broken", "activity", `[{"kind":"command","summary":"cut off`, ""},
	{"play_trails", "t-09-known-hidden", "activity", `[{"kind":"command","summary":"token=[redacted token] and [masked secret]","at":"2026-10-01T10:00:00Z"}]`, ""},

	{"messages", "m-01-reply", "body", "The key is KEY.\n\n| a | b |\n", "The key is [masked secret].\n\n| a | b |\n"},
	{"messages", "m-02-handoffs", "handoffs", `[{"id":"h-1","prompt":"use KEY","reply":"done"}]`, `[{"id":"h-1","prompt":"use [masked secret]","reply":"done"}]`},
	{"messages", "m-03-plain", "body", "I renamed `userToken` to `sessionToken`; the secret is out: tests pass. Commit 3f2a9c1d4e5b6a7f8091a2b3c4d5e6f708192a3b.", ""},
	{"messages", "m-04-person", "body", "a person typed KEY", ""},
	{"messages", "m-05-system", "body", "a system line with KEY", ""},
	{"messages", "m-06-note", "body", "an agent's note with KEY", ""},
	{"messages", "m-07-person", "body", "Run failed: a person quoted KEY", ""},
	{"messages", "m-08-edited", "body", "a reply rewritten by whom it was for: KEY", ""},

	{"messages", "s-01-run", "body", "Run failed: clone failed: https://alice:KEY@example.com/acme/web.git", "Run failed: clone failed: https://alice:[masked secret]@example.com/acme/web.git"},
	{"messages", "s-02-turn", "body", "Agent turn failed: exit 1\nAPI_TOKEN=KEY\nPORT=8080", "Agent turn failed: exit 1\nAPI_TOKEN=[masked secret]\nPORT=8080"},
	{"messages", "s-03-opening", "body", "Agent turn failed to steer: KEY refused", "Agent turn failed to steer: [masked secret] refused"},
	{"messages", "s-04-start", "body", "@Agent couldn't start: bad key KEY", "@Agent couldn't start: bad key [masked secret]"},
	{"messages", "s-05-ask", "body", "The Agent could not answer the agent's question above: KEY refused. Ask again once that is fixed.",
		"The Agent could not answer the agent's question above: [masked secret] refused. Ask again once that is fixed."},
	{"messages", "s-06-steer", "body", "The steer from alice did not reach the run: KEY refused.", "The steer from alice did not reach the run: [masked secret] refused."},
	{"messages", "s-07-gone", "body", "This run's thread is gone from T3 Code, and the play didn't start again: KEY refused", "This run's thread is gone from T3 Code, and the play didn't start again: [masked secret] refused"},
	{"messages", "s-08-plain", "body", "Run failed: the password field, a token budget of 200000 and password=password", ""},
	{"messages", "s-09-call", "body", "alice named the call KEY", ""},
	{"messages", "s-10-edited", "body", "Run failed: and here is what I did about KEY", ""},
}

func oldRunText(s string) string { return strings.ReplaceAll(s, "KEY", oldKey) }

// oldRunInstance upgrades an instance holding oldRunRows and returns it before any was masked.
func oldRunInstance(t *testing.T) (*Store, *sql.DB) {
	t.Helper()
	db := migrateBefore(t, "0538")
	exec := func(query string, args ...any) {
		_, err := db.Exec(query, args...)
		require.NoError(t, err)
	}
	exec(`INSERT INTO users (id, login, created_at, updated_at) VALUES ('u-alice', 'alice', 1, 1);
INSERT INTO conversations (id, workspace_id, kind, name, created_by, created_at, updated_at) VALUES ('c-1', 'workspace-default', 'channel', 'eng', 'u-alice', 1, 1);
INSERT INTO attachments (id, conversation_id, name, content_type, size, data, created_at) VALUES ('a-1', 'c-1', 'n.md', 'text/markdown', 1, 'x', 1)`)
	kinds := map[string]string{"m-04-person": "user", "m-05-system": "system", "m-07-person": "user"}
	for _, r := range oldRunRows {
		if r.table == "play_trails" {
			exec(`INSERT INTO play_trails (id, workspace_id, play_id, play_label, target_type, target_id, project_id, starter_id, via, state, started_at) VALUES (?, 'workspace-default', 'p', 'P', 'ticket', 't', 'pr', 'u', 'web', 'done', 1)`, r.id)
		}
		if r.table == "messages" {
			kind, note := "agent", sql.NullString{String: "a-1", Valid: r.id == "m-06-note"}
			if strings.HasPrefix(r.id, "s-") {
				kind = "system"
			}
			if kinds[r.id] != "" {
				kind = kinds[r.id]
			}
			exec(`INSERT INTO messages (id, conversation_id, author_id, author_kind, body, attachment_id, created_at, updated_at) VALUES (?, 'c-1', 'u', ?, '', ?, 1, 7)`, r.id, kind, note)
		}
		exec(`UPDATE `+r.table+` SET `+r.column+` = ? WHERE id = ?`, oldRunText(r.was), r.id)
	}
	exec(`UPDATE messages SET edited_at = 7 WHERE id IN ('m-08-edited', 's-10-edited')`)
	require.NoError(t, Migrate(db), "0538 and every later migration apply on top, as an upgrade would")
	return New(db, testEncKey), db
}

// oldRunPassOf is a start's pass, with the secrets s stores.
func oldRunPassOf(t *testing.T, s *Store) *oldRunPass {
	t.Helper()
	held, unopened := s.OldRunMasking.secrets(t.Context())
	require.Zero(t, unopened)
	return &oldRunPass{OldRunMaskingRepo: s.OldRunMasking, held: held, log: slog.New(slog.DiscardHandler)}
}

func finishOldRuns(t *testing.T, pass *oldRunPass) {
	t.Helper()
	for range 20 {
		done, err := pass.batch(t.Context())
		require.NoError(t, err)
		if done {
			return
		}
	}
	t.Fatal("the pass did not end")
}

func assertOldRowsMasked(t *testing.T, db *sql.DB) {
	t.Helper()
	for _, r := range oldRunRows {
		var got string
		require.NoError(t, db.QueryRow(`SELECT `+r.column+` FROM `+r.table+` WHERE id = ?`, r.id).Scan(&got))
		want := r.want
		if want == "" {
			want = oldRunText(r.was)
		}
		if r.id == "t-01-steps" {
			assert.JSONEq(t, want, got, r.id)
			continue
		}
		assert.Equal(t, want, got, r.id)
	}
	assert.Equal(t, 16, count(t, db, `SELECT COUNT(*) FROM messages WHERE updated_at = 7 AND edited_at IS NULL`), "no message reads as edited")
	assert.Equal(t, 8, count(t, db, `SELECT COUNT(*) FROM play_trails WHERE question IS NULL`), "a run that asked nothing still asked nothing")
	assert.Zero(t, count(t, db, `SELECT COUNT(*) FROM outbox`), "nobody is told")
}

// TestOldRunMasking_KilledAnywhere masks old rows on an instance that restarts after every step it can be killed at,
// between a row's write and the saved place included: every row ends as it must, each secret counted once, for good.
func TestOldRunMasking_KilledAnywhere(t *testing.T) {
	s, db := oldRunInstance(t)
	ctx := t.Context()
	was := maskPage
	maskPage = map[string]int64{maskRuns: 2, maskReplies: 2, maskLines: 2}
	t.Cleanup(func() { maskPage = was })

	rows, err := s.OldRunMasking.page(ctx, maskRuns, "")
	require.NoError(t, err)
	saved, err := oldRunPassOf(t, s).mask(ctx, maskRuns, rows[0])
	require.NoError(t, err)
	require.True(t, saved, "killed here, with the row written and the place not moved")

	for batches := 0; ; batches++ {
		require.Less(t, batches, 20, "it ends by itself")
		done, err := oldRunPassOf(t, New(db, testEncKey)).batch(ctx)
		require.NoError(t, err)
		if done {
			break
		}
	}
	assertOldRowsMasked(t, db)
	st, err := s.OldRunMasking.Status(ctx)
	require.NoError(t, err)
	assert.True(t, st.Done)
	assert.NotNil(t, st.FinishedAt)
	assert.Equal(t, []int{20, 15, 15}, []int{st.RowsChecked, st.RowsChanged, st.SecretsMasked})

	_, err = db.Exec(`UPDATE messages SET body = ? WHERE id = 'm-03-plain'`, oldRunText("KEY"))
	require.NoError(t, err)
	New(db, testEncKey).OldRunMasking.Run(ctx, 0, slog.New(slog.DiscardHandler))
	require.NoError(t, Migrate(db), "a second start")
	after, err := s.OldRunMasking.Status(ctx)
	require.NoError(t, err)
	assert.Equal(t, st, after, "a finished pass never starts again")

	_, err = db.Exec(`UPDATE old_run_masking SET stage = 'runs'; UPDATE messages SET body = '' WHERE id = 'm-03-plain'`)
	require.NoError(t, err)
	finishOldRuns(t, oldRunPassOf(t, s))
	again, err := s.OldRunMasking.Status(ctx)
	require.NoError(t, err)
	assert.Equal(t, st.RowsChanged, again.RowsChanged, "a second pass over the same rows changes none")
}

// TestOldRunMasking_AFinishedInstanceDoesItsLinesOnce: a server that had finished before lines were walked takes them up, and
// only them, adds to what it counted, and then is done for good; one that never had a run is started for its lines alone.
func TestOldRunMasking_AFinishedInstanceDoesItsLinesOnce(t *testing.T) {
	for name, had := range map[string]string{
		"finished":   `INSERT INTO old_run_masking (id, stage, rows_checked, rows_changed, secrets_masked, started_at, finished_at) VALUES (1, 'done', 12, 8, 9, 5, 6)`,
		"never made": `DELETE FROM old_run_masking`,
		"on replies": `INSERT INTO old_run_masking (id, stage, after_id, rows_checked, started_at) VALUES (1, 'replies', 'm-02', 10, 5)`,
	} {
		t.Run(name, func(t *testing.T) {
			db := migrateBefore(t, "0576")
			for _, q := range []string{
				`INSERT INTO users (id, login, created_at, updated_at) VALUES ('u-alice', 'alice', 1, 1)`,
				`INSERT INTO conversations (id, workspace_id, kind, name, created_by, created_at, updated_at) VALUES ('c-1', 'workspace-default', 'channel', 'eng', 'u-alice', 1, 1)`, had,
				oldRunText(`INSERT INTO messages (id, conversation_id, author_id, author_kind, body, created_at, updated_at) VALUES
('m-01', 'c-1', 'u', 'agent', 'KEY', 1, 1), ('m-03', 'c-1', 'u', 'system', 'Run failed: KEY', 1, 1), ('m-04', 'c-1', 'u', 'user', 'Run failed: KEY', 1, 1)`),
			} {
				_, err := db.Exec(q)
				require.NoError(t, err)
			}
			body := func(id string) (text string) {
				require.NoError(t, db.QueryRow(`SELECT body FROM messages WHERE id = ?`, id).Scan(&text))
				return text
			}
			require.NoError(t, Migrate(db))
			s := New(db, testEncKey)
			before, err := s.OldRunMasking.Status(t.Context())
			require.NoError(t, err)
			assert.False(t, before.Done)
			assert.Nil(t, before.FinishedAt)
			s.OldRunMasking.Run(t.Context(), 0, slog.New(slog.DiscardHandler))
			assert.Equal(t, "Run failed: [masked secret]", body("m-03"))
			assert.Equal(t, oldRunText("KEY"), body("m-01"), "a row it had passed is not walked again")
			assert.Equal(t, oldRunText("Run failed: KEY"), body("m-04"))
			st, err := s.OldRunMasking.Status(t.Context())
			require.NoError(t, err)
			assert.True(t, st.Done)
			assert.Equal(t, []int{before.RowsChecked + 1, before.RowsChanged + 1, before.SecretsMasked + 1}, []int{st.RowsChecked, st.RowsChanged, st.SecretsMasked})

			_, err = db.Exec(oldRunText(`UPDATE messages SET body = 'Run failed: KEY' WHERE id = 'm-03'`))
			require.NoError(t, err)
			require.NoError(t, Migrate(db), "a second start")
			New(db, testEncKey).OldRunMasking.Run(t.Context(), 0, slog.New(slog.DiscardHandler))
			assert.Equal(t, oldRunText("Run failed: KEY"), body("m-03"), "once")
		})
	}
}

// TestOldRunMasking_ARowSavedMeanwhileKeepsItsNewText: a run still going saves a step between the read and the write.
func TestOldRunMasking_ARowSavedMeanwhileKeepsItsNewText(t *testing.T) {
	s, db := oldRunInstance(t)
	ctx := t.Context()
	for _, c := range []struct{ stage, update, read string }{
		{maskRuns, `UPDATE play_trails SET activity = '["a newer step"]' WHERE id = 't-01-steps'`, `SELECT activity FROM play_trails WHERE id = 't-01-steps'`},
		{maskReplies, `UPDATE messages SET body = '["a newer step"]' WHERE id = 'm-01-reply'`, `SELECT body FROM messages WHERE id = 'm-01-reply'`},
		{maskLines, `UPDATE messages SET body = '["a newer step"]' WHERE id = 's-01-run'`, `SELECT body FROM messages WHERE id = 's-01-run'`},
	} {
		rows, err := s.OldRunMasking.page(ctx, c.stage, "")
		require.NoError(t, err)
		_, err = db.Exec(c.update)
		require.NoError(t, err)
		saved, err := oldRunPassOf(t, s).mask(ctx, c.stage, rows[0])
		require.NoError(t, err)
		assert.False(t, saved, c.stage)
		var got string
		require.NoError(t, db.QueryRow(c.read).Scan(&got))
		assert.Equal(t, `["a newer step"]`, got)
	}
	st, err := s.OldRunMasking.Status(ctx)
	require.NoError(t, err)
	assert.Zero(t, st.RowsChanged)
}

// TestOldRunMasking_ARowThatCannotBeWrittenIsLeft: a row that never matches what was read, as one stored as bytes does,
// holds the pass up for a few tries only, and the rows after it are masked.
func TestOldRunMasking_ARowThatCannotBeWrittenIsLeft(t *testing.T) {
	s, db := oldRunInstance(t)
	_, err := db.Exec(`UPDATE play_trails SET last_error = CAST(last_error AS BLOB) WHERE id = 't-04-error'`)
	require.NoError(t, err)
	finishOldRuns(t, oldRunPassOf(t, s))
	st, err := s.OldRunMasking.Status(t.Context())
	require.NoError(t, err)
	assert.Equal(t, []int{20, 14, 1}, []int{st.RowsChecked, st.RowsChanged, st.RowsSkipped})
}

// storeSecrets stores one value in each column the pass opens, beside one an ordinary text can hold too. A random one is
// spliced from pieces, so no key-shaped literal sits in the source.
func storeSecrets(t *testing.T, db *sql.DB) (random []string) {
	t.Helper()
	made := func(column string) string {
		v := "q7Zk2" + column + "9xW4mP1c8LtR3vB6"
		random = append(random, v)
		return v
	}
	seal := func(v string) string {
		sealed, err := crypto.Seal(testEncKey, []byte(v))
		require.NoError(t, err)
		return sealed
	}
	exec := func(query string, args ...any) {
		_, err := db.Exec(query, args...)
		require.NoError(t, err, query)
	}
	exec(`INSERT INTO mcp_servers (id, workspace_id, name, url, header, secret, added_by, created_at, updated_at) VALUES
('s-1', 'workspace-default', 'docs', ?, 'Authorization', ?, 'u-alice', 1, 1), ('s-2', 'workspace-default', 'shop', ?, 'X-Key', ?, 'u-alice', 1, 1)`,
		seal("https://docs.example.com/api/v1/mcp?project=acme-production-web&token=acme-production"), seal("Bearer "+made("mcpkey")),
		seal("https://mcp.example.com/"+made("mcpurl")+"/mcp"), seal("op://Private/acme-website/api-key"))
	exec(`INSERT INTO notification_destinations (id, workspace_id, name, kind, url, secret, events, owner_id, created_at, updated_at) VALUES
('d-1', 'workspace-default', 'hook', 'webhook', ?, ?, '[]', 'u-alice', 1, 1), ('d-2', 'workspace-default', 'chat', 'discord', ?, '', '[]', 'u-alice', 1, 1)`,
		seal("https://ops.example.com/api/events/production"), seal(made("destination")), seal("https://discord.com/api/webhooks/123456789012345678/"+made("hook")))
	for name, v := range map[string]string{
		"ACCOUNT_ID": "3f2a9c1d4e5b6a7f8091a2b3c4d5e6f7", "BASE_URL": "https://api.example.com/v2/customers", "DEPLOY_TOKEN": made("automation"), "ENV_SECRET": "production-eu-west-1",
	} {
		exec(`INSERT INTO automation_secrets (workspace_id, name, value, created_at, updated_at) VALUES ('workspace-default', ?, ?, 1, 1)`, name, seal(v))
	}
	exec(`INSERT INTO connector_credentials (connector_id, access_token, connected_by, connected_at, manual_fields) VALUES
('email', ?, 'u-alice', 1, ?), ('turnstile', ?, 'u-alice', 1, ?)`, seal(""), seal(`{"host":"smtp.example.com","username":"alice@example.com","password":"Acme-Production-2026"}`),
		seal(""), seal(`{"site_key":"0x4AAAAAAA-site","secret_key":"`+made("manual")+`"}`))
	exec(`INSERT INTO stacks (id, name, slug, machine, strategy, env, created_at, updated_at) VALUES ('st-1', 'web', 'web', 'local', 'run', ?, 1, 1)`,
		sealedPrefix+seal(`{"POSTGRES_PASSWORD":"nexul_production","APP_SECRET":"`+made("stack")+`","GIT_REF":"release/2026-12","NODE_ENV":"production"}`))
	return random
}

// TestOldRunMasking_OrdinaryTextAroundStoredSecretsSurvives: an instance keeps addresses, names and words sealed too, and
// the running server learns whatever it opens. Neither may black out the same words in a text nobody can write again.
func TestOldRunMasking_OrdinaryTextAroundStoredSecretsSurvives(t *testing.T) {
	s, db := oldRunInstance(t)
	random := storeSecrets(t, db)
	const ordinary = `Our own route is https://shop.example.com/api/v1/mcp, see POST /api/v1/mcp in acme-production-web (acme-production).
curl https://api.example.com/v2/customers && psql nexul_production; git checkout release/2026-12
Deploy to production-eu-west-1 posts to /api/events/production; the item is Private/acme-website/api-key, the release Acme-Production-2026.
Account 3f2a9c1d4e5b6a7f8091a2b3c4d5e6f7, ticket WEB-12, run 01a2a02e-03a2-7195-a9ce-01306978c7d3, mail alice@example.com, k8s-cluster-1, v1beta2.
A password, a token and a secret were rotated.`
	learned := []string{"/api/v1/mcp", "nexul_production", "production-eu-west-1", "Acme-Production-2026"}
	redact.Learn(learned...)
	t.Cleanup(func() { redact.Forget(learned...) })
	masked, n := redact.Secrets(ordinary)
	require.NotZero(t, n, "the running server's own set would hide some of it: %s", masked)

	steps, err := json.Marshal([]map[string]string{{"kind": "command", "summary": "said", "detail": ordinary}, {"kind": "command", "summary": "printed", "detail": strings.Join(random, " and ")}})
	require.NoError(t, err)
	_, err = db.Exec(`UPDATE play_trails SET activity = ? WHERE id = 't-07-plain'`, string(steps))
	require.NoError(t, err)
	_, err = db.Exec(`UPDATE messages SET body = ? WHERE id = 'm-03-plain'`, ordinary)
	require.NoError(t, err)
	finishOldRuns(t, oldRunPassOf(t, s))

	var activity, body string
	require.NoError(t, db.QueryRow(`SELECT activity, (SELECT body FROM messages WHERE id = 'm-03-plain') FROM play_trails WHERE id = 't-07-plain'`).Scan(&activity, &body))
	assert.Equal(t, ordinary, body)
	var got []map[string]string
	require.NoError(t, json.Unmarshal([]byte(activity), &got))
	assert.Equal(t, ordinary, got[0]["detail"])
	assert.Equal(t, strings.TrimSuffix(strings.Repeat("[masked secret] and ", len(random)), " and "), got[1]["detail"], "each column's real key is hidden")
}

// TestOldRunMasking_ASecretThatWontOpenIsCounted: one sealed under another key leaves the others known.
func TestOldRunMasking_ASecretThatWontOpenIsCounted(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	require.NoError(t, s.AutomationSecrets.Set(t.Context(), "workspace-default", "KEY", "a-stored-automation-secret", time.Now()))
	require.NoError(t, s.Connectors.SaveCredentials(t.Context(), connectors.Credentials{ConnectorID: "github", AccessToken: "a-stored-access-token"}))
	_, unopened := New(s.db, []byte(strings.Repeat("k", 32))).OldRunMasking.secrets(t.Context())
	assert.Equal(t, 2, unopened, "a credential that reads as never connected is still one of them")
}

// TestMCPServers_AnAddressIsNoSecretAsAWhole: saving and listing a server teaches the live masker only a key inside its
// address, never the path, which stands in ordinary links too.
func TestMCPServers_AnAddressIsNoSecretAsAWhole(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	keys := []string{"k9Xw2LmQ8r" + "Tz5VbN1cYd", "5b1f0c9e-7d2a-4e36" + "-9c48-a1b2c3d4e5f6", "9f86d081884c7d65" + "9a2feaa0c55ad015", "key-4f7a9c2e" + "-81bd3e60"}
	address := "https://docs.example.com/guides/reference/mcp/" + strings.Join(keys, "/")
	require.NoError(t, s.MCPServers.Create(t.Context(), &toolservers.Server{ID: "s-1", WorkspaceID: "workspace-default", Name: "docs", URL: address, AddedBy: "u-alice"}))
	list, err := s.MCPServers.List(t.Context(), "workspace-default")
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, address, list[0].URL)
	got, _ := redact.Secrets("see https://shop.example.com/guides/reference/mcp/ and " + strings.Join(keys, " "))
	assert.Equal(t, "see https://shop.example.com/guides/reference/mcp/ and"+strings.Repeat(" [masked secret]", len(keys)), got)
}

func TestOldRunMasking_AFreshInstanceHasNothingToDo(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	st, err := s.OldRunMasking.Status(t.Context())
	require.NoError(t, err)
	assert.Nil(t, st)
	s.OldRunMasking.Run(t.Context(), 0, slog.New(slog.DiscardHandler))
}

// onWrite is a log that calls then once a line holding text is written to it.
type onWrite struct {
	io.Writer
	text string
	then func()
}

func (w onWrite) Write(line []byte) (int, error) {
	if bytes.Contains(line, []byte(w.text)) {
		w.then()
	}
	return w.Writer.Write(line)
}

// TestOldRunMasking_Run_ABatchThatFailsIsTakenUpWhereItStood: the server stops while the pass waits to try again, and the
// next start ends it, each secret counted once.
func TestOldRunMasking_Run_ABatchThatFailsIsTakenUpWhereItStood(t *testing.T) {
	t.Parallel()
	s := newTrailStore(t)
	tr := newTestTrail("tr-1", boardAt)
	tr.State, tr.CustomInstructions = "done", oldRunText("Use KEY to pull.")
	require.NoError(t, s.PlayTrails.CreateTrail(t.Context(), tr))
	execSQL(t, s, `INSERT INTO old_run_masking (id, stage, started_at) VALUES (1, 'runs', 1);
CREATE TRIGGER broken_write BEFORE UPDATE OF after_id ON old_run_masking BEGIN SELECT RAISE(ABORT, 'refused'); END`)
	told := func() string {
		var text string
		require.NoError(t, s.db.QueryRow(`SELECT custom_instructions FROM play_trails`).Scan(&text))
		return text
	}
	stopped, stop := context.WithCancel(t.Context())
	stop()
	s.OldRunMasking.Run(stopped, time.Hour, slog.New(slog.DiscardHandler))
	assert.Equal(t, oldRunText("Use KEY to pull."), told(), "a server that stops before the pass starts masks nothing")

	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	s.OldRunMasking.Run(ctx, 0, slog.New(slog.NewTextHandler(onWrite{io.Discard, "a batch failed", stop}, nil)))
	require.Error(t, ctx.Err(), "it said so")
	st, err := s.OldRunMasking.Status(t.Context())
	require.NoError(t, err)
	assert.False(t, st.Done)
	assert.Zero(t, st.RowsChecked)

	execSQL(t, s, `DROP TRIGGER broken_write`)
	s.OldRunMasking.Run(t.Context(), 0, slog.New(slog.DiscardHandler))
	st, err = s.OldRunMasking.Status(t.Context())
	require.NoError(t, err)
	assert.True(t, st.Done)
	assert.Equal(t, []int{1, 1, 1}, []int{st.RowsChecked, st.RowsChanged, st.SecretsMasked})
	assert.Equal(t, "Use [masked secret] to pull.", told())
}

// TestOldRunMasking_AStacksSecretsAreKnownUnlessTheyWontOpen: a branch rule's own values count beside the stack's, and a
// stack sealed under another key is counted while the well-known shapes are still masked.
func TestOldRunMasking_AStacksSecretsAreKnownUnlessTheyWontOpen(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	key := "q7Zk2" + "branch" + "9xW4mP1c8LtR3vB6"
	stack := newTestStack("st-1")
	stack.BranchDeployRules = []deploy.BranchDeployRule{{Pattern: "feature/*", Overrides: map[string]string{"API_TOKEN": key, "REGION": "production-eu-west-1"}}}
	require.NoError(t, s.Stacks.Create(t.Context(), stack))
	held, unopened := s.OldRunMasking.secrets(t.Context())
	require.Zero(t, unopened)
	got, _ := held.InPlace("printed " + key + " in production-eu-west-1")
	assert.Equal(t, "printed [masked secret] in production-eu-west-1", got)

	held, unopened = New(s.db, []byte(strings.Repeat("k", 32))).OldRunMasking.secrets(t.Context())
	assert.Equal(t, 1, unopened)
	got, _ = held.InPlace("printed " + oldKey)
	assert.Equal(t, "printed [masked secret]", got)
}
