package main

import (
	"context"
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

	"github.com/otal-labs/nexul/ee/sso"
	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/calendar"
	"github.com/otal-labs/nexul/internal/chat"
	"github.com/otal-labs/nexul/internal/crashintake"
	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/docs"
	"github.com/otal-labs/nexul/internal/mcp"
	"github.com/otal-labs/nexul/internal/mcp/composite"
	"github.com/otal-labs/nexul/internal/memories"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
	"github.com/otal-labs/nexul/internal/runner"
	"github.com/otal-labs/nexul/internal/tickets"
	"github.com/otal-labs/nexul/internal/transcripts"
	"github.com/otal-labs/nexul/internal/workspace"
)

// tool finds name among tools, failing the test when it is missing.
func tool(t *testing.T, tools []mcptool.Tool, name string) mcptool.Tool {
	t.Helper()
	for _, tl := range tools {
		if tl.Name == name {
			return tl
		}
	}
	t.Fatalf("no tool %s", name)
	return mcptool.Tool{}
}

// callPage calls a list tool as user on a fresh request memo and decodes its page, ids and all.
func callPage(t *testing.T, a *access.Service, tl mcptool.Tool, user, args string) (ids []string, page mcptool.Page[json.RawMessage]) {
	t.Helper()
	ctx := access.WithMemo(identity.WithActor(context.Background(), identity.Actor{ID: user}), a.NewMemo())
	out, err := tl.Call(ctx, json.RawMessage(args))
	require.NoError(t, err, "%s as %s", tl.Name, user)
	raw, err := json.Marshal(out)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(raw, &page))
	for _, item := range page.Items {
		var withID struct {
			ID string `json:"id"`
		}
		require.NoError(t, json.Unmarshal(item, &withID))
		ids = append(ids, withID.ID)
	}
	return ids, page
}

// TestRows_MessageListReadsOnlyItsPage: a page of 50 from a 20,000-message conversation hands back about 50 rows, where
// paging in memory read the whole history, and the page query walks the live-message index without sorting.
func TestRows_MessageListReadsOnlyItsPage(t *testing.T) {
	t.Parallel()
	f, st, db := newCountedFixtureDB(t)
	_, err := db.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 20000)
		INSERT INTO messages (id, conversation_id, author_id, body, created_at, updated_at, deleted_at)
		SELECT printf('m-%05d', i), ?, ?, 'status update ' || i, 1700000000 + i / 3, 1700000000 + i / 3, CASE WHEN i % 10 = 0 THEN 1700000000 END FROM n`,
		f.channel.ID, uOwner)
	require.NoError(t, err)
	messageList := tool(t, chat.MCPTools(f.svc.chatSvc), "message_list")

	st.Reset()
	ids, page := callPage(t, f.svc.accessSvc, messageList, uOwner, fmt.Sprintf(`{"conversation_id":%q,"limit":50,"offset":100}`, f.channel.ID))

	assert.Len(t, ids, 50)
	assert.Equal(t, 18000, page.Total, "every tenth message is deleted")
	assert.Equal(t, 150, page.NextOffset)
	assert.Less(t, st.Rows(), int64(100), "rows handed back for one page")

	plan := explain(t, db, `SELECT * FROM messages WHERE conversation_id = ? AND deleted_at IS NULL ORDER BY created_at DESC, id DESC LIMIT 50 OFFSET 100`, f.channel.ID)
	assert.Contains(t, plan, "idx_messages_live")
	assert.NotContains(t, plan, "TEMP B-TREE")
}

// TestRows_TranscriptListReadsOnlyItsPage: a page of a long call's lines, or of a channel's calls, hands back about its own rows.
func TestRows_TranscriptListReadsOnlyItsPage(t *testing.T) {
	t.Parallel()
	f, st, db := newCountedFixtureDB(t)
	for _, stmt := range []string{
		`INSERT INTO call_transcripts (id, conversation_id, room_sid, sent_to, started_by, started_at) SELECT printf('tr-%05d', i), ?, 'RM', 'speech.example.com', 'u-owner', 1700000000 + i FROM n`,
		`INSERT INTO call_transcript_lines (id, transcript_id, user_id, ts, body) SELECT printf('l-%05d', i), 'tr-00001', 'u-owner', 1700000000000 + i, 'words from ' || ? FROM n`,
	} {
		_, err := db.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 3000) `+stmt, f.channel.ID)
		require.NoError(t, err)
	}
	transcriptList := tool(t, transcripts.MCPTools(f.svc.transcriptsSvc), "transcript_list")
	for _, args := range []string{`{"conversation_id":"` + f.channel.ID + `","limit":50,"offset":100}`, `{"id":"tr-00001","limit":50,"offset":100}`} {
		st.Reset()
		_, page := callPage(t, f.svc.accessSvc, transcriptList, uOwner, args)
		assert.Equal(t, 3000, page.Total, args)
		assert.Equal(t, 150, page.NextOffset, args)
		assert.Less(t, st.Rows(), int64(100), args)
	}
}

// TestRows_ListToolsReadOnlyTheirPage: over 3,000 tickets, docs, their threads, deploys, notifications, and memories, a
// page of 50 hands back about its own rows and a count, where paging in memory read every row or the first thousand; a
// reader's doc_list filters by their access in the same query.
func TestRows_ListToolsReadOnlyTheirPage(t *testing.T) {
	t.Parallel()
	f, st, db := newCountedFixtureDB(t)
	for _, stmt := range []string{
		`INSERT INTO tickets (id, title, body, status, project_id, created_at, updated_at, number, position, due_on)
			SELECT printf('t-%05d', i), 'Login times out ' || i, '', 'open', 'project-general', 1700000000 + i, 1700000000 + i, 100 + i, i, printf('2026-10-%02d', 1 + i % 28) FROM n`,
		`INSERT INTO docs (id, title, body, body_md, version, created_at, updated_at, project_id, folder_id)
			SELECT printf('d-%05d', i), 'Runbook ' || i, '{"type":"doc","content":[]}', 'rollback step ' || i, 1, 1700000000 + i, 1700000000 + i, 'project-general', 'folder-general-main' FROM n`,
		`INSERT INTO conversations (id, workspace_id, kind, doc_id, created_by, created_at, updated_at)
			SELECT printf('cd-%05d', i), 'workspace-default', 'doc_thread', printf('d-%05d', i), 'u-owner', 1700000000 + i, 1700000000 + i FROM n`,
		`INSERT INTO conversations (id, workspace_id, kind, ticket_id, created_by, created_at, updated_at)
			SELECT printf('ct-%05d', i), 'workspace-default', 'ticket_thread', printf('t-%05d', i), 'u-owner', 1700000000 + i, 1700000000 + i FROM n`,
		`INSERT INTO conversation_participants (conversation_id, user_id, created_at) SELECT printf('ct-%05d', i), 'u-owner', 1 FROM n`,
		`INSERT INTO deploys (id, service, target, image, status, strategy, created_at, updated_at, stack_id)
			SELECT printf('dep-%05d', i), 'web', 'm1', 'web:' || i, 'healthy', 'run', 1700000000 + i, 1700000000 + i, 'stack-1' FROM n`,
		`INSERT INTO stacks (id, project_id, name, slug, machine, strategy, created_at, updated_at)
			SELECT printf('st-%05d', i), 'project-general', printf('svc %05d', i), printf('svc-%05d', i), 'm1', 'run', 1, 1 FROM n`,
		`INSERT INTO notifications (id, user_id, workspace_id, kind, subject_type, subject_id, subject_title, read, created_at)
			SELECT printf('n-%05d', i), 'u-owner', 'workspace-default', 'ticket_assigned', 'ticket', printf('t-%05d', i), 'Ticket', 0, 1700000000 + i FROM n`,
		`INSERT INTO memories (id, workspace_id, project_id, title, when_to_use, body, created_at, updated_at, published_version, published_title)
			SELECT printf('mem-%05d', i), 'workspace-default', 'project-general', 'Note ' || i, 'when ' || i, 'body', 1700000000 + i, 1700000000 + i, 1, 'Note ' || i FROM n`,
		`INSERT INTO memory_versions (id, memory_id, version, title, when_to_use, body, always_included, author_id, author_via, created_at)
			SELECT 'v-' || id, id, version, title, when_to_use, body, always_included, '', '', created_at FROM memories WHERE id LIKE 'mem-%'`,
		`INSERT INTO meetings (id, workspace_id, organiser_id, title, starts_at, ends_at, created_at, updated_at)
			SELECT printf('meet-%05d', i), 'workspace-default', 'u-owner', 'Sync ' || i, 1700000000 + i * 3600, 1700001800 + i * 3600, 1, 1 FROM n`,
		fmt.Sprintf(`INSERT INTO scheduled_messages (id, conversation_id, author_id, body, starts_at, send_at, created_at, updated_at)
			SELECT printf('sm-%%05d', i), %q, 'u-owner', 'Reminder ' || i, 1900000000 + i, 1900000000 + i, 1, 1 FROM n`, f.channel.ID),
	} {
		_, err := db.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 3000) ` + stmt)
		require.NoError(t, err)
	}
	s := f.svc
	var tools []mcptool.Tool
	tools = append(tools, composite.TicketTools(s.ticketsSvc, s.workspaceSvc, s.reviewSvc)...)
	tools = append(tools, docs.MCPTools(s.docsSvc)...)
	tools = append(tools, deploy.MCPTools(s.deploySvc)...)
	tools = append(tools, workspace.NotificationMCPTools(s.notifSvc)...)
	tools = append(tools, memories.MCPTools(s.memoriesSvc)...)
	tools = append(tools, calendar.MCPTools(s.calendarSvc)...)
	tools = append(tools, chat.MCPTools(s.chatSvc)...)
	for _, tc := range []struct{ tool, args, viewer string }{
		{"ticket_list", `{}`, uOwner},
		{"ticket_list", `{"query":"login"}`, uOwner},
		{"ticket_list", `{"due_from":"2026-10-01","due_to":"2026-10-31"}`, uOwner},
		{"doc_list", `{}`, uOwner},
		{"doc_list", `{}`, uReader},
		{"doc_list", `{"query":"rollback"}`, uOwner},
		{"deploy_list", `{}`, uOwner},
		{"stack_list", `{}`, uOwner},
		{"stack_list", `{"failing":"runbook"}`, uReader},
		{"conversation_list", `{"workspace_id":"workspace-default"}`, uOwner},
		{"notification_list", `{"offset":1500}`, uOwner},
		{"memory_list", `{"project_id":"project-general"}`, uOwner},
		{"meeting_list", `{"workspace_id":"workspace-default"}`, uOwner},
		{"message_list", fmt.Sprintf(`{"conversation_id":%q,"scheduled":true}`, f.channel.ID), uOwner},
	} {
		t.Run(tc.tool+" "+tc.args+" as "+tc.viewer, func(t *testing.T) {
			st.Reset()
			ids, page := callPage(t, s.accessSvc, tool(t, tools, tc.tool), tc.viewer, tc.args)

			assert.Len(t, ids, 50)
			assert.GreaterOrEqual(t, page.Total, 3000)
			assert.Less(t, st.Rows(), int64(250), "rows handed back for one page")
		})
	}
}

// TestRows_PermissionOverwriteListReadsOnlyItsRulesPeople: on an instance of 1,000 accounts, a project's rules read
// the accounts they name, and each target's name once.
func TestRows_PermissionOverwriteListReadsOnlyItsRulesPeople(t *testing.T) {
	t.Parallel()
	f, st, db := newCountedFixtureDB(t)
	_, err := db.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 1000)
INSERT INTO users (id, login, created_at, updated_at) SELECT 'u-load-' || i, 'load' || i, 1, 1 FROM n`)
	require.NoError(t, err)

	st.Reset()
	out, err := tool(t, access.MCPTools(f.svc.accessSvc), "permission_overwrite_list").Call(
		access.WithMemo(identity.WithActor(context.Background(), identity.Actor{ID: uOwner}), f.svc.accessSvc.NewMemo()),
		json.RawMessage(`{"resource_type":"project","resource_id":"project-general"}`))
	require.NoError(t, err)
	raw, err := json.Marshal(out)
	require.NoError(t, err)

	assert.Contains(t, string(raw), `"user_id":"u-overwrite","login":"u-overwrite"`)
	assert.Contains(t, string(raw), `"role_id":"role-reader","role_name":"Reader"`)
	assert.Less(t, st.Rows(), int64(100), "rows handed back for one project's rules, where reading every account took 1,043")
	assert.LessOrEqual(t, st.Count(), int64(16), "statements, where naming each role a second time took 25")
}

// TestRows_DeploysRouteReadsOnlyItsPageWhenAsked: over 3,000 deploys, GET /api/deploys with a window and a workspace
// hands back about its own rows and a count, the same page deploy_list reads; without one it still answers every deploy.
func TestRows_DeploysRouteReadsOnlyItsPageWhenAsked(t *testing.T) {
	t.Parallel()
	f, st, db := newCountedFixtureDB(t)
	_, err := db.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 3000)
		INSERT INTO deploys (id, service, target, image, status, strategy, created_at, updated_at, stack_id)
		SELECT printf('dep-%05d', i), 'web', 'm1', 'web:' || i, 'healthy', 'run', 1700000000 + i, 1700000000 + i, ? FROM n`, f.stack)
	require.NoError(t, err)
	routes := deploy.NewHandler(f.svc.deploySvc).Routes()
	get := func(query string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		routes.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/deploys"+query, nil).WithContext(as(uOwner)))
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		return rec
	}

	st.Reset()
	var page struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
		Total int `json:"total"`
	}
	require.NoError(t, json.Unmarshal(get("?workspace_id="+wsDefault+"&limit=50&offset=100").Body.Bytes(), &page))
	assert.Len(t, page.Items, 50)
	assert.GreaterOrEqual(t, page.Total, 3000)
	assert.Less(t, st.Rows(), int64(250), "rows handed back for one page")

	var whole []json.RawMessage
	require.NoError(t, json.Unmarshal(get("").Body.Bytes(), &whole))
	assert.Equal(t, page.Total, len(whole), "the call without paging parameters keeps answering every deploy")
	_, listed := wholeRoutes["GET /api/deploys"]
	assert.True(t, listed, "the whole answer is listed in wholeRoutes")
}

// conversationsRoute answers GET /api/chat/conversations?query as user, from the real handler.
func conversationsRoute(t *testing.T, svc *chat.Service, user, query string) []byte {
	t.Helper()
	rec := httptest.NewRecorder()
	chat.NewHandler(svc, nil).Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/chat/conversations?workspace_id="+wsDefault+query, nil).WithContext(identity.WithUserID(as(user), user)))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	return rec.Body.Bytes()
}

type conversationRow struct {
	ID   string    `json:"id"`
	Kind chat.Kind `json:"kind"`
}

func routeRowIDs(rows []conversationRow) []string {
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.ID)
	}
	return out
}

// TestRows_ConversationsRouteReadsOnlyWhatIsAsked: for someone in 3,000 ticket threads, the sidebar's request reads the
// kinds it shows and a window reads its page; without either the route still answers every conversation.
func TestRows_ConversationsRouteReadsOnlyWhatIsAsked(t *testing.T) {
	t.Parallel()
	f, st, db := newCountedFixtureDB(t)
	for _, stmt := range []string{
		`INSERT INTO tickets (id, title, body, status, project_id, created_at, updated_at, number, position)
			SELECT printf('t-%05d', i), 'Login times out ' || i, '', 'open', 'project-general', 1, 1, 100 + i, i FROM n`,
		`INSERT INTO conversations (id, workspace_id, kind, ticket_id, created_by, created_at, updated_at)
			SELECT printf('ct-%05d', i), 'workspace-default', 'ticket_thread', printf('t-%05d', i), 'u-owner', 1700000000 + i, 1700000000 + i FROM n`,
		`INSERT INTO conversation_participants (conversation_id, user_id, created_at) SELECT printf('ct-%05d', i), 'u-owner', 1 FROM n`,
	} {
		_, err := db.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 3000) ` + stmt)
		require.NoError(t, err)
	}

	st.Reset()
	var sidebar []conversationRow
	require.NoError(t, json.Unmarshal(conversationsRoute(t, f.svc.chatSvc, uOwner, "&kind=channel,voice_channel,dm,doc_thread"), &sidebar))
	assert.Contains(t, routeRowIDs(sidebar), f.channel.ID)
	assert.Less(t, st.Rows(), int64(100), "rows handed back for the sidebar")

	st.Reset()
	var page struct {
		Items []conversationRow `json:"items"`
		Total int               `json:"total"`
	}
	require.NoError(t, json.Unmarshal(conversationsRoute(t, f.svc.chatSvc, uOwner, "&limit=50&offset=100"), &page))
	assert.Len(t, page.Items, 50)
	assert.GreaterOrEqual(t, page.Total, 3000)
	assert.Less(t, st.Rows(), int64(250), "rows handed back for one page")

	var whole []conversationRow
	require.NoError(t, json.Unmarshal(conversationsRoute(t, f.svc.chatSvc, uOwner, ""), &whole))
	assert.Equal(t, page.Total, len(whole), "the call without parameters keeps answering every conversation")
	_, listed := wholeRoutes["GET /api/chat/conversations"]
	assert.True(t, listed, "the whole answer is listed in wholeRoutes")
}

// TestConversationsRoute_PagesHoldOnlyWhatTheViewerReads: over HTTP and MCP, every page and total holds exactly the
// conversations the row-by-row list shows that viewer, of every kind and of named ones.
func TestConversationsRoute_PagesHoldOnlyWhatTheViewerReads(t *testing.T) {
	t.Parallel()
	f := listParityFixture(t)
	withConversationRows(t, f)
	list := tool(t, chat.MCPTools(f.svc.chatSvc), "conversation_list")
	var ownerSees int
	for _, user := range []string{uOwner, uReader, uWriter, uPlain, uOverwrite, uClient, uUnlisted, uNoRole} {
		var shown []conversationRow
		require.NoError(t, json.Unmarshal(conversationsRoute(t, f.svc.chatSvc, user, ""), &shown))
		require.ElementsMatch(t, rowByRowConversations(t, f, user), routeRowIDs(shown))
		if user == uOwner {
			ownerSees = len(shown)
		}
		if user == uNoRole {
			require.Less(t, len(shown), ownerSees, "the fixture hides conversations from someone")
		}
		for _, kinds := range [][]chat.Kind{nil, {chat.KindTicketThread, chat.KindDocThread}, {chat.KindChannel, chat.KindDM}} {
			want, query, args := []string{}, "", `"workspace_id":"`+wsDefault+`",`
			for _, c := range shown {
				if kinds == nil || slices.Contains(kinds, c.Kind) {
					want = append(want, c.ID)
				}
			}
			if kinds != nil {
				query = fmt.Sprintf("&kind=%s,%s", kinds[0], kinds[1])
				args += fmt.Sprintf(`"kinds":[%q,%q],`, kinds[0], kinds[1])
			}
			t.Run(user+query, func(t *testing.T) {
				var got []string
				for {
					var page struct {
						Items []conversationRow `json:"items"`
						Total int               `json:"total"`
					}
					require.NoError(t, json.Unmarshal(conversationsRoute(t, f.svc.chatSvc, user, fmt.Sprintf("%s&limit=2&offset=%d", query, len(got))), &page))
					require.Equal(t, len(want), page.Total, "a total counts only what the viewer reads")
					if len(page.Items) == 0 {
						break
					}
					got = append(got, routeRowIDs(page.Items)...)
				}
				assert.ElementsMatch(t, want, got, "HTTP pages")
				assert.ElementsMatch(t, want, pageThrough(t, f.svc.accessSvc, list, user, args), "MCP pages")

				var filtered []conversationRow
				require.NoError(t, json.Unmarshal(conversationsRoute(t, f.svc.chatSvc, user, query), &filtered))
				assert.ElementsMatch(t, want, routeRowIDs(filtered), "the list without a window")
			})
		}
	}
}

// TestRows_ErrorAndDeadLetterListsReadOnlyTheirPage: over 3,000 error groups on a stack and 3,000 dead letters, a page
// of 50 of either hands back about its own rows and a count of all of them.
func TestRows_ErrorAndDeadLetterListsReadOnlyTheirPage(t *testing.T) {
	t.Parallel()
	f, st, db := newCountedFixtureDB(t)
	for _, stmt := range []string{
		fmt.Sprintf(`INSERT INTO error_groups (id, stack_id, fingerprint, title, first_seen, last_seen, noted_at)
			SELECT printf('eg-%%05d', i), %q, printf('fp-%%05d', i), 'TypeError ' || i, unixepoch('now'), unixepoch('now') - i, 0 FROM n`, f.stack),
		`INSERT INTO dead_letters (id, topic, payload, error, attempts, created_at)
			SELECT printf('dl-%05d', i), 'tickets.changed', '{}', 'consumer failed', 5, 1700000000 + i FROM n`,
	} {
		_, err := db.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 3000) ` + stmt)
		require.NoError(t, err)
	}

	st.Reset()
	ids, page := callPage(t, f.svc.accessSvc, tool(t, crashintake.MCPTools(f.svc.crashIntakeSvc), "error_group_list"), uOwner, fmt.Sprintf(`{"stack_id":%q}`, f.stack))
	assert.Len(t, ids, 50)
	assert.Equal(t, 3000, page.Total)
	assert.Less(t, st.Rows(), int64(250), "rows handed back for error_group_list")

	registry := mcp.New(mcp.RegistryOptions{DeadLetter: f.store.DeadLetters, Access: f.svc.accessSvc})
	asOwner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		registry.ServeHTTP(w, r.WithContext(identity.WithActor(r.Context(), identity.Actor{ID: uOwner})))
	})
	st.Reset()
	letters := toolJSON(t, asOwner, "", "dead_letter_list", `{}`)
	assert.Len(t, letters["items"], 50)
	assert.InDelta(t, 3000, letters["total"], 0)
	assert.Less(t, st.Rows(), int64(250), "rows handed back for dead_letter_list")
}

// TestRows_HomeTicketsReadOnlyTheirPage: a project of 3,000 tickets, a third of them waiting on the viewer, hands the
// home's list back its eight rows and a count, where filtering the board's list read every ticket of the project.
func TestRows_HomeTicketsReadOnlyTheirPage(t *testing.T) {
	t.Parallel()
	f, st, db := newCountedFixtureDB(t)
	_, err := db.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 3000)
		INSERT INTO tickets (id, title, body, status, project_id, developer, created_at, updated_at, number, position)
		SELECT printf('t-%05d', i), 'Login times out ' || i, 'steps to reproduce', CASE i % 2 WHEN 0 THEN 'open' ELSE 'in_progress' END,
		'project-general', CASE i % 3 WHEN 0 THEN ? ELSE 'u-reader' END, 1700000000 + i, 1700000000 + i, 100 + i, i FROM n`, uOwner)
	require.NoError(t, err)
	ctx := access.WithMemo(identity.WithActor(context.Background(), identity.Actor{ID: uOwner}), f.svc.accessSvc.NewMemo())

	st.Reset()
	ts, total, err := f.svc.ticketsSvc.PageTickets(ctx, tickets.TicketFilter{ProjectID: pGeneral, WaitingOn: tickets.Me}, paging.Window{Limit: 8})
	require.NoError(t, err)

	assert.Len(t, ts, 8)
	assert.Equal(t, 1000, total)
	assert.Equal(t, "t-02997", ts[0].ID, "work in progress first, the newest first")
	assert.Less(t, st.Rows(), int64(60), "rows handed back for the home's list")
}

// TestRows_DocListReadsNoneOfTheReadersDocRules: a reader's doc rules, thousands in the listed project and thousands
// in another, cost doc_list no statement and no row handed back, since the page decides them in SQL.
func TestRows_DocListReadsNoneOfTheReadersDocRules(t *testing.T) {
	t.Parallel()
	f, st, db := newCountedFixtureDB(t)
	now := time.Now()
	require.NoError(t, f.store.Projects.Create(t.Context(), &workspace.Project{ID: "p-far", Name: "Far", Prefix: "FAR", WorkspaceID: wsDefault, CreatedAt: now, UpdatedAt: now}))
	listRolesIn(t, db, "p-far")
	_, err := db.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 2000)
		INSERT INTO docs (id, title, body, body_md, version, created_at, updated_at, project_id, folder_id)
		SELECT printf('d-%s-%05d', p.id, i), 'Runbook ' || i, '{"type":"doc","content":[]}', '', 1, 1700000000 + i, 1700000000 + i, p.id,
			(SELECT id FROM doc_folders WHERE project_id = p.id LIMIT 1)
		FROM n, projects p WHERE p.id IN ('project-general', 'p-far')`)
	require.NoError(t, err)
	docList := tool(t, docs.MCPTools(f.svc.docsSvc), "doc_list")
	cost := func(args string) [2]int64 {
		st.Reset()
		ids, _ := callPage(t, f.svc.accessSvc, docList, uReader, args)
		require.Len(t, ids, 20)
		return [2]int64{st.Count(), st.Rows()}
	}
	listed, everywhere := `{"project_id":"project-general","limit":20}`, `{"limit":20}`
	before := [2][2]int64{cost(listed), cost(everywhere)}

	_, err = db.Exec(`INSERT INTO permission_overwrites (resource_type, resource_id, target, user_id, role_id, allow, deny, created_at, updated_at)
		SELECT 'doc', d.id, 'person', ?, NULL, '["docs:read","docs:thread"]', '[]', 1, 1 FROM docs d WHERE d.id LIKE 'd-%'
		UNION ALL SELECT 'doc', d.id, 'role', NULL, 'role-reader', '["docs:read"]', '[]', 1, 1 FROM docs d WHERE d.id LIKE 'd-p-far-%'`, uReader)
	require.NoError(t, err)

	assert.Equal(t, before, [2][2]int64{cost(listed), cost(everywhere)}, "statements and rows, with no rule and with 6,000")
}

// TestRows_MachineListsReadOnlyTheMachinesTheCallerSees: over 3,000 machines with a runner each, a person on five of
// them gets the machine list, the runner list and machine_list back with about those rows, where listing every machine
// and dropping the unseen ones in Go read all 3,000.
func TestRows_MachineListsReadOnlyTheMachinesTheCallerSees(t *testing.T) {
	t.Parallel()
	f, st, db := newCountedFixtureDB(t)
	for _, insert := range []string{
		`INSERT INTO machines (id, name, stack_root, reported_hostname, first_seen, last_seen) SELECT printf('mach-%05d', i), printf('box-%05d', i), '/data/nexul', '', 1, 1 FROM n`,
		`INSERT INTO runners (id, name, last_seen, connected, created_at, version, machine_id) SELECT printf('r-%05d', i), printf('runner-%05d', i), 1, 0, 1, 'v1', printf('mach-%05d', i) FROM n`,
		`INSERT INTO permission_overwrites (resource_type, resource_id, target, user_id, role_id, allow, deny, created_at, updated_at)
			SELECT 'machine', printf('mach-%05d', i), 'person', 'u-writer', NULL, '["machines:see"]', '[]', 1, 1 FROM n WHERE i <= 5`,
	} {
		_, err := db.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 3000) ` + insert)
		require.NoError(t, err)
	}
	svc := runner.NewService(f.store.Runners, fakeUpgradeDispatch{}).WithMachines(f.store.Machines).WithGate(f.svc.accessSvc)
	machineList := tool(t, runner.MCPTools(svc), "machine_list")

	st.Reset()
	ids, page := callPage(t, f.svc.accessSvc, machineList, uWriter, `{}`)
	assert.Len(t, ids, 5)
	assert.Equal(t, 5, page.Total)
	assert.Less(t, st.Rows(), int64(100), "rows handed back for machine_list")

	st.Reset()
	runners, err := svc.ListRunners(as(uWriter))
	require.NoError(t, err)
	assert.Len(t, runners, 5)
	assert.Less(t, st.Rows(), int64(100), "rows handed back for the runner list")
}

// TestRows_OldSignInsReadOnlyTheirPage: over 5,000 accounts still on the old single sign-on protocol, half with an
// account the new one made under the same email, a page of account_list old_sign_in hands back about its own rows and
// matches each exactly as the moves page's whole list does.
func TestRows_OldSignInsReadOnlyTheirPage(t *testing.T) {
	t.Parallel()
	f, st, db := newCountedFixtureDB(t)
	require.NoError(t, f.store.SSO.Set(t.Context(), sso.Settings{IssuerURL: "https://login.example.com", ClientID: "client-1", ClientSecret: "s", DisplayName: "Acme SSO", JoinRoleID: "role-member", UpdatedAt: time.Now()}))
	_, err := db.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 5000)
INSERT INTO users (id, login, name, created_at, updated_at)
SELECT printf('u-old-%05d', i), printf('old%05d', i), '', 1, 1 FROM n UNION ALL
SELECT printf('u-new-%05d', i), printf('new%05d', i), '', 1, 1 FROM n WHERE i % 2 = 0;
WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 5000)
INSERT INTO user_identities (user_id, provider, provider_user_id, login, created_at)
SELECT printf('u-old-%05d', i), 'saml', printf('old#%05d', i), printf('person%05d@example.com', i / 2), 1 FROM n UNION ALL
SELECT printf('u-new-%05d', i), 'oidc', printf('new#%05d', i), printf('Person%05d@example.com', i / 2), 1 FROM n WHERE i % 2 = 0`)
	require.NoError(t, err)
	accountList := tool(t, composite.AccountTools(f.svc.authSvc, f.svc.tenancySvc, f.svc.ssoSvc, f.svc.notifSvc), "account_list")

	st.Reset()
	ids, page := callPage(t, f.svc.accessSvc, accountList, uOwner, `{"old_sign_in":true,"offset":100}`)
	assert.Len(t, ids, 50)
	assert.Equal(t, 5000, page.Total)
	assert.Less(t, st.Rows(), int64(250), "rows handed back for one page")

	moves, err := f.svc.ssoSvc.SignInMoves(as(uOwner))
	require.NoError(t, err)
	for i, item := range page.Items {
		var got struct {
			ID    string `json:"id"`
			Match *struct {
				ID string `json:"id"`
			} `json:"match"`
		}
		require.NoError(t, json.Unmarshal(item, &got))
		want := moves.People[100+i]
		assert.Equal(t, want.ID, got.ID)
		assert.Equal(t, want.Match == nil, got.Match == nil, want.ID)
		if want.Match != nil && got.Match != nil {
			assert.Equal(t, want.Match.ID, got.Match.ID, want.ID)
		}
	}
}

// explain is SQLite's query plan for query, its detail lines joined.
func explain(t *testing.T, db interface {
	Query(string, ...any) (*sql.Rows, error)
}, query string, args ...any) string {
	t.Helper()
	rows, err := db.Query("EXPLAIN QUERY PLAN "+query, args...)
	require.NoError(t, err)
	defer func() { require.NoError(t, rows.Close()) }()
	var lines []string
	for rows.Next() {
		var id, parent, notused int
		var detail string
		require.NoError(t, rows.Scan(&id, &parent, &notused, &detail))
		lines = append(lines, detail)
	}
	require.NoError(t, rows.Err())
	return strings.Join(lines, "\n")
}

// pageThrough calls a list tool page by page as user, two items at a time, and returns every id it gave, failing on a
// repeat or on a total that does not match what the pages held.
func pageThrough(t *testing.T, a *access.Service, tl mcptool.Tool, user, filter string) []string {
	t.Helper()
	var all []string
	seen := map[string]bool{}
	for offset := 0; ; {
		args := fmt.Sprintf(`{%s"limit":2,"offset":%d}`, filter, offset)
		ids, page := callPage(t, a, tl, user, args)
		for _, id := range ids {
			require.False(t, seen[id], "%s gave %s twice as %s", tl.Name, id, user)
			seen[id] = true
		}
		all = append(all, ids...)
		if !page.HasMore {
			require.Equal(t, len(all), page.Total, "%s %s as %s", tl.Name, filter, user)
			return all
		}
		offset = page.NextOffset
	}
}

// listParityFixture is the permission fixture with uClient listed in p-client only, uUnlisted in no project and uNoRole
// holding no role, a ticket, stack, and deploy in each project, blockers across them, a doc each in a private and a
// shared state, rules for roles on the docs, a folder whose rules reach two of them, rules on the stacks and a branch
// deployment following them, an instance stack and a deleted stack's deploy, and notices in every state an inbox filters.
func listParityFixture(t *testing.T) permFixture {
	t.Helper()
	db := migrated.DB(t)
	svc, store := wiredOver(t, db)
	f := withListParityRows(t, seedPermFixture(t, db, svc, store))
	withMachineM1(t, f, "role-reader")
	withRoleRulesOnDocs(t, db)
	withFolderRules(t, f)
	withStackRules(t, f)
	withMachineRules(t, db)
	return f
}

// withMachineRules gives the fixture five machines, each with a runner, and rules of every shape: a role seeing one, a
// person seeing another though their role is denied it, a person denied one their role sees, a machine with no rule,
// and one a role sees that its holder's own rule hides.
func withMachineRules(t *testing.T, db *sql.DB) {
	t.Helper()
	_, err := db.Exec(`INSERT INTO machines (id, name, stack_root, reported_hostname, first_seen, last_seen) VALUES
    ('mach-a', 'box-a', '/data/nexul', '', 1, 1), ('mach-b', 'box-b', '/data/nexul', '', 1, 1), ('mach-c', 'box-c', '/data/nexul', '', 1, 1),
    ('mach-d', 'box-d', '/data/nexul', '', 1, 1), ('mach-e', 'box-e', '/data/nexul', '', 1, 1);
INSERT INTO runners (id, name, last_seen, connected, created_at, version, machine_id)
SELECT 'r-' || substr(id, 6), 'runner-' || substr(id, 6), 1, 0, 1, 'v1', id FROM machines;
INSERT INTO permission_overwrites (resource_type, resource_id, target, user_id, role_id, allow, deny, created_at, updated_at) VALUES
    ('machine', 'mach-a', 'role', NULL, 'role-reader', '["machines:see"]', '[]', 1, 1),
    ('machine', 'mach-a', 'role', NULL, 'role-plain', '["machines:see"]', '[]', 1, 1),
    ('machine', 'mach-b', 'role', NULL, 'role-writer', '[]', '["machines:see"]', 1, 1),
    ('machine', 'mach-b', 'person', 'u-writer', NULL, '["machines:see"]', '[]', 1, 1),
    ('machine', 'mach-c', 'role', NULL, 'role-plain', '["machines:see"]', '[]', 1, 1),
    ('machine', 'mach-c', 'person', 'u-plain', NULL, '[]', '["machines:see"]', 1, 1),
    ('machine', 'mach-e', 'role', NULL, 'role-reader', '["machines:see"]', '[]', 1, 1),
    ('machine', 'mach-e', 'person', 'u-reader', NULL, '[]', '["machines:see"]', 1, 1)`)
	require.NoError(t, err)
}

// rowByRowMachines is every machine a single See check opens for user, in name order.
func rowByRowMachines(t *testing.T, f permFixture, user string) []string {
	t.Helper()
	ms, err := f.store.Machines.List(context.Background())
	require.NoError(t, err)
	var out []string
	for _, m := range ms {
		if f.svc.accessSvc.RequireMachine(as(user), m.ID, permissions.MachinesSee) == nil {
			out = append(out, m.ID)
		}
	}
	return out
}

// withStackRules gives the fixture's stacks rules of every shape and stack-1 a branch deployment that follows them: a
// role denied one stack's deploys, a person denied its read though their role and project rule allow its deploys, a
// person allowed what their role lacks, and a client denied their project's stack's deploys.
func withStackRules(t *testing.T, f permFixture) {
	t.Helper()
	ctx := context.Background()
	now := time.Now()
	require.NoError(t, f.store.Stacks.Create(ctx, &deploy.Stack{ID: "stack-1-feat", ProjectID: pGeneral, Name: "web-feat", Slug: "web-feat", Machine: "m1",
		Strategy: deploy.StrategyRun, DerivedFrom: f.stack, Branch: "feat", CreatedAt: now, UpdatedAt: now}))
	require.NoError(t, f.store.Deploys.Create(ctx, &deploy.Deploy{ID: "deploy-stack-1-feat", StackID: "stack-1-feat", Service: "web-feat", Status: deploy.StatusHealthy,
		CreatedAt: now.Add(10 * time.Second), UpdatedAt: now}))
	require.NoError(t, f.store.Access.SetRole(ctx, "stack", f.stack, "role-reader", nil, grant("deploys:read")))
	require.NoError(t, f.store.Access.SetRole(ctx, "stack", f.stack, "role-plain", grant("deploys:read"), nil))
	require.NoError(t, f.store.Access.Set(ctx, "stack", f.stack, uOverwrite, nil, grant("stacks:read")))
	require.NoError(t, f.store.Access.Set(ctx, "stack", f.stack, uPlain, grant("stacks:read", "deploys:read"), nil))
	require.NoError(t, f.store.Access.Set(ctx, "stack", "stack-client", uClient, nil, grant("deploys:read")))
	require.NoError(t, f.store.Access.SetRole(ctx, "stack", "stack-client", "role-client", grant("stacks:write"), nil))
}

// rowByRowStacks is every base stack a single read check opens for user, in name order.
func rowByRowStacks(t *testing.T, f permFixture, user string) []string {
	t.Helper()
	all, err := f.store.Stacks.ListByProject(context.Background(), "")
	require.NoError(t, err)
	var out []string
	for _, st := range all {
		if _, err := f.svc.deploySvc.GetStack(as(user), st.ID); err == nil && st.DerivedFrom == "" {
			out = append(out, st.ID)
		}
	}
	return out
}

// parityFolder is the folder in project-general holding doc-shared and doc-folder, with rules of every shape.
const parityFolder = "folder-sales"

// withFolderRules puts doc-shared and doc-folder in parityFolder, its rules of every shape, one beaten by doc-folder's own.
func withFolderRules(t *testing.T, f permFixture) {
	t.Helper()
	ctx := context.Background()
	now := time.Now()
	require.NoError(t, f.store.Docs.CreateFolder(ctx, &docs.Folder{ID: parityFolder, ProjectID: pGeneral, Name: "Sales", CreatedAt: now, UpdatedAt: now}))
	require.NoError(t, f.store.Docs.Create(ctx, &docs.Doc{ID: "doc-folder", ProjectID: pGeneral, FolderID: parityFolder, Title: "Spec doc-folder",
		Body: `{"type":"doc","content":[]}`, Version: 1, CreatedAt: now, UpdatedAt: now}))
	require.NoError(t, f.store.Docs.SetDocFolder(ctx, "doc-shared", parityFolder))
	read := grant("docs:read")
	require.NoError(t, f.store.Access.SetRole(ctx, "folder", parityFolder, "role-reader", nil, read))
	require.NoError(t, f.store.Access.SetRole(ctx, "folder", parityFolder, "role-plain", read, nil))
	require.NoError(t, f.store.Access.Set(ctx, "folder", parityFolder, uWriter, read, nil))
	require.NoError(t, f.store.Access.Set(ctx, "folder", parityFolder, uOverwrite, nil, read))
	require.NoError(t, f.store.Access.Set(ctx, "folder", parityFolder, uClient, read, nil))
	require.NoError(t, f.store.Access.SetRole(ctx, "doc", "doc-folder", "role-reader", read, nil))
}

// withRoleRulesOnDocs gives the docs rules for roles: one opening a doc to a role outside its project's answer, one
// closing a shared doc to a role, and one a person's own rule beats.
func withRoleRulesOnDocs(t *testing.T, db *sql.DB) {
	t.Helper()
	_, err := db.Exec(`INSERT INTO permission_overwrites (resource_type, resource_id, target, role_id, allow, deny, created_at, updated_at) VALUES
    ('doc', 'doc-1', 'role', 'role-plain', '["docs:read","docs:thread"]', '[]', 1, 1),
    ('doc', 'doc-client', 'role', 'role-writer', '["docs:read"]', '[]', 1, 1),
    ('doc', 'doc-client', 'role', 'role-client', '[]', '["docs:write"]', 1, 1),
    ('doc', 'doc-shared', 'role', 'role-reader', '[]', '["docs:read"]', 1, 1),
    ('doc', 'doc-private', 'role', 'role-reader', '["docs:read"]', '[]', 1, 1)`)
	require.NoError(t, err)
}

// withListParityRows adds listParityFixture's rows to a permission fixture.
func withListParityRows(t *testing.T, f permFixture) permFixture {
	t.Helper()
	listedClient(t, f)
	unlistedMembers(t, f)
	ctx := context.Background()
	now := time.Now()
	clientTicket, err := f.svc.ticketsSvc.Create(ctx, pClient, "Login page for the portal", "", "", "")
	require.NoError(t, err)
	blocker, err := f.svc.ticketsSvc.Create(ctx, pGeneral, "Login rate limit", "", "", "")
	require.NoError(t, err)
	require.NoError(t, f.store.Tickets.PutLink(ctx, tickets.TicketLink{TicketID: f.ticket.ID, Kind: tickets.LinkBlockedBy, TargetID: clientTicket.ID, CreatedAt: now}, nil))
	require.NoError(t, f.store.Tickets.PutLink(ctx, tickets.TicketLink{TicketID: clientTicket.ID, Kind: tickets.LinkBlockedBy, TargetID: blocker.ID, CreatedAt: now}, nil))
	for id, due := range map[string]string{f.ticket.ID: "2026-10-05", clientTicket.ID: "2026-10-05", blocker.ID: "2026-11-03"} {
		_, err := f.svc.ticketsSvc.SetDueOn(ctx, id, due)
		require.NoError(t, err)
	}

	for id, project := range map[string]string{"doc-private": pGeneral, "doc-shared": pGeneral, "doc-client": pClient} {
		require.NoError(t, f.store.Docs.Create(ctx, &docs.Doc{ID: id, ProjectID: project, Title: "Spec " + id, Body: `{"type":"doc","content":[]}`, Version: 1, CreatedAt: now, UpdatedAt: now}))
	}
	require.NoError(t, f.store.Access.Set(ctx, "doc", "doc-private", uReader, nil, grant("docs:read")))
	require.NoError(t, f.store.Access.Set(ctx, "doc", "doc-shared", uPlain, grant("docs:read"), nil))
	require.NoError(t, f.store.Access.Set(ctx, "doc", "doc-shared", uClient, grant("docs:read"), nil))

	require.NoError(t, f.store.Stacks.Create(ctx, &deploy.Stack{ID: "stack-client", ProjectID: pClient, Name: "portal", Slug: "portal", Machine: "m1", Strategy: deploy.StrategyRun, CreatedAt: now, UpdatedAt: now}))
	require.NoError(t, f.store.Stacks.Create(ctx, &deploy.Stack{ID: "stack-gone", ProjectID: pGeneral, Name: "old", Slug: "old", Machine: "m1", Strategy: deploy.StrategyRun, CreatedAt: now, UpdatedAt: now}))
	for i, stack := range []string{f.infra, "stack-client", "stack-gone", f.stack} {
		at := now.Add(time.Duration(i+1) * time.Second)
		require.NoError(t, f.store.Deploys.Create(ctx, &deploy.Deploy{ID: "deploy-" + stack, StackID: stack, Service: stack, Status: deploy.StatusHealthy, CreatedAt: at, UpdatedAt: at}))
	}
	require.NoError(t, f.store.Stacks.Delete(ctx, "stack-gone"))

	var notices []*workspace.Notification
	for i, user := range []string{uOwner, uReader, uPlain, uClient, uUnlisted, uNoRole, uOutsider} {
		for j, n := range []struct{ kind, subject, workspace string }{
			{string(workspace.SubjectTicket), f.ticket.ID, wsDefault}, {string(workspace.SubjectTicket), clientTicket.ID, wsDefault},
			{string(workspace.SubjectDoc), "doc-client", wsDefault}, {string(workspace.SubjectDoc), "doc-deleted", wsDefault},
			{string(workspace.SubjectTicket), f.ticket.ID, "workspace-left"}, {string(workspace.SubjectDoc), "doc-shared", ""},
			{string(workspace.SubjectDoc), "doc-private", wsDefault}, {string(workspace.SubjectStack), f.stack, wsDefault}, {string(workspace.SubjectStack), "stack-gone", wsDefault},
		} {
			at := now.Add(time.Duration(i*10+j) * time.Second)
			notices = append(notices, &workspace.Notification{ID: fmt.Sprintf("n-%s-%d", user, j), UserID: user, WorkspaceID: n.workspace,
				Kind: workspace.Kind(fmt.Sprintf("kind-%d", j)), SubjectType: workspace.SubjectType(n.kind), SubjectID: n.subject, CreatedAt: at})
		}
	}
	require.NoError(t, f.store.Notifications.CreateMany(ctx, notices))

	for i, m := range []struct{ id, organiser, workspace string }{
		{"meet-owner", uOwner, wsDefault}, {"meet-client", uClient, wsDefault}, {"meet-plain", uPlain, wsDefault}, {"meet-reader", uReader, wsDefault},
	} {
		at := now.Add(time.Duration(i) * time.Hour).Truncate(time.Second)
		require.NoError(t, f.store.Meetings.Save(ctx, []*calendar.Meeting{{ID: m.id, WorkspaceID: m.workspace, OrganiserID: m.organiser,
			Title: "Sync", Timezone: "UTC", StartsAt: at, EndsAt: at.Add(time.Hour), Repeats: calendar.RepeatNone,
			Invitees:  []calendar.Invitee{{UserID: uReader, Reply: calendar.ReplyPending}, {UserID: uOutsider, Reply: calendar.ReplyPending}},
			CreatedAt: now, UpdatedAt: now}}))
	}
	return f
}

// withConversationRows gives every doc a thread and every ticket a thread that all but uPlain joined, and adds a private
// channel uReader is in and a DM between uReader and uPlain.
func withConversationRows(t *testing.T, f permFixture) {
	t.Helper()
	_, err := f.db.Exec(`INSERT INTO conversations (id, workspace_id, kind, doc_id, created_by, created_at, updated_at)
SELECT 'cd-' || id, 'workspace-default', 'doc_thread', id, 'u-owner', 100 + rowid, 100 + rowid FROM docs
WHERE id NOT IN (SELECT doc_id FROM conversations WHERE doc_id IS NOT NULL);
INSERT INTO conversations (id, workspace_id, kind, ticket_id, created_by, created_at, updated_at)
SELECT 'ct-' || id, 'workspace-default', 'ticket_thread', id, 'u-owner', 200 + rowid, 200 + rowid FROM tickets
WHERE id NOT IN (SELECT ticket_id FROM conversations WHERE ticket_id IS NOT NULL);
INSERT OR IGNORE INTO conversation_participants (conversation_id, user_id, created_at)
SELECT c.id, u.id, 1 FROM conversations c, users u WHERE c.kind = 'ticket_thread' AND u.id != 'u-plain';
INSERT INTO conversations (id, workspace_id, kind, name, private, created_by, created_at, updated_at) VALUES
    ('conv-secret', 'workspace-default', 'channel', 'secret', 1, 'u-owner', 300, 300);
INSERT INTO conversations (id, workspace_id, kind, created_by, created_at, updated_at) VALUES
    ('conv-dm', 'workspace-default', 'dm', 'u-reader', 301, 301);
INSERT INTO conversation_participants (conversation_id, user_id, created_at) VALUES
    ('conv-secret', 'u-owner', 1), ('conv-secret', 'u-reader', 1), ('conv-dm', 'u-reader', 1), ('conv-dm', 'u-plain', 1)`)
	require.NoError(t, err)
}

// rowByRowConversations is every conversation the sidebar's list, which checks each row, shows user.
func rowByRowConversations(t *testing.T, f permFixture, user string) []string {
	t.Helper()
	cs, err := f.svc.chatSvc.ListConversations(as(user), wsDefault, user)
	require.NoError(t, err)
	out := make([]string, 0, len(cs))
	for _, c := range cs {
		out = append(out, c.ID)
	}
	return out
}

// rowByRowMeetings is every parity meeting user may open one by one, in the calendar's order.
func rowByRowMeetings(t *testing.T, f permFixture, user string) []string {
	t.Helper()
	var out []string
	for _, id := range []string{"meet-owner", "meet-client", "meet-plain", "meet-reader"} {
		if _, err := f.svc.calendarSvc.Get(as(user), id); err == nil {
			out = append(out, id)
		}
	}
	return out
}

// TestListTools_ShowWhatTheRowByRowCheckShowed holds each list tool, now filtered in SQL, to what the path it replaced
// showed each viewer: the use-cases that still check row by row, or the per-row rule the adapter applied.
func TestListTools_ShowWhatTheRowByRowCheckShowed(t *testing.T) {
	t.Parallel()
	f := listParityFixture(t)
	s := f.svc
	ticketList := tool(t, composite.TicketTools(s.ticketsSvc, s.workspaceSvc, s.reviewSvc), "ticket_list")
	docList := tool(t, docs.MCPTools(s.docsSvc), "doc_list")
	deployList := tool(t, deploy.MCPTools(s.deploySvc), "deploy_list")
	stackList := tool(t, deploy.MCPTools(s.deploySvc), "stack_list")
	notificationList := tool(t, workspace.NotificationMCPTools(s.notifSvc), "notification_list")
	runners := runner.NewService(f.store.Runners, fakeUpgradeDispatch{}).WithMachines(f.store.Machines).WithGate(s.accessSvc)
	machineList := tool(t, runner.MCPTools(runners), "machine_list")
	meetingList := tool(t, calendar.MCPTools(s.calendarSvc), "meeting_list")
	conversationList := tool(t, chat.MCPTools(s.chatSvc), "conversation_list")
	withConversationRows(t, f)

	for _, user := range []string{uOwner, uReader, uWriter, uPlain, uOverwrite, uOutsider, uClient, uUnlisted, uNoRole} {
		t.Run(user, func(t *testing.T) {
			listed, searched, blocked, due := rowByRowTickets(t, f, user)
			assert.Equal(t, listed, pageThrough(t, s.accessSvc, ticketList, user, ""), "ticket_list")
			assert.Equal(t, searched, pageThrough(t, s.accessSvc, ticketList, user, `"query":"login",`), "ticket_list query")
			assert.Equal(t, blocked, pageThrough(t, s.accessSvc, ticketList, user, `"blocked_only":true,`), "ticket_list blocked_only")
			assert.Equal(t, due, pageThrough(t, s.accessSvc, ticketList, user, `"due_from":"2026-10-01","due_to":"2026-10-31",`), "ticket_list due range")

			docIDs, openable, ranked := rowByRowDocs(t, f, user)
			assert.Equal(t, openable, docIDs, "listed equals openable")
			assert.Equal(t, docIDs, pageThrough(t, s.accessSvc, docList, user, ""), "doc_list")
			// Docs that rank alike come in insertion order from Search and by id from the page; the storage test pins order.
			assert.ElementsMatch(t, ranked, pageThrough(t, s.accessSvc, docList, user, `"query":"spec",`), "doc_list query")

			ds, err := s.deploySvc.List(as(user))
			require.NoError(t, err)
			var deployIDs []string
			for _, d := range slices.Backward(ds) {
				deployIDs = append(deployIDs, d.ID)
			}
			assert.Equal(t, deployIDs, pageThrough(t, s.accessSvc, deployList, user, ""), "deploy_list")
			assert.Equal(t, rowByRowStacks(t, f, user), pageThrough(t, s.accessSvc, stackList, user, ""), "stack_list")

			assert.Equal(t, rowByRowInbox(t, f, user), pageThrough(t, s.accessSvc, notificationList, user, ""), "notification_list")

			if user != uOutsider {
				assert.Equal(t, rowByRowMeetings(t, f, user), pageThrough(t, s.accessSvc, meetingList, user, `"workspace_id":"`+wsDefault+`",`), "meeting_list")
			}

			if user != uOutsider {
				assert.ElementsMatch(t, rowByRowConversations(t, f, user), pageThrough(t, s.accessSvc, conversationList, user, `"workspace_id":"`+wsDefault+`",`), "conversation_list")
			}

			assert.Equal(t, rowByRowMachines(t, f, user), pageThrough(t, s.accessSvc, machineList, user, ""), "machine_list")
			rs, err := runners.ListRunners(as(user))
			require.NoError(t, err)
			var seenRunners []string
			for _, r := range rs {
				seenRunners = append(seenRunners, "r-"+r.Name[len("runner-"):])
			}
			wantRunners := make([]string, 0)
			for _, id := range rowByRowMachines(t, f, user) {
				wantRunners = append(wantRunners, "r-"+id[len("mach-"):])
			}
			assert.ElementsMatch(t, wantRunners, seenRunners, "the runners on the machines seen")
		})
	}
}

// TestTicketRows_ShowWhatTheRowByRowCheckShowed holds the home's lists, filtered in SQL, to what each viewer may read
// ticket by ticket: those waiting on a person across projects and in one, a person's lane, and those named by id;
// ticket_list's next_move and lane too.
func TestTicketRows_ShowWhatTheRowByRowCheckShowed(t *testing.T) {
	t.Parallel()
	f := listParityFixture(t)
	_, err := f.db.Exec(`INSERT INTO tickets (id, title, body, status, project_id, developer, tester, created_at, updated_at, number, position) VALUES
    ('t-alice-general', 'Checkout', '', 'in_progress', 'project-general', 'alice', '', 1, 30, 900, 10),
    ('t-alice-client', 'Portal', '', (SELECT id FROM statuses WHERE project_id = 'p-client' AND kind = 'progress' ORDER BY position LIMIT 1), 'p-client', 'alice', '', 2, 20, 901, 11),
    ('t-alice-backlog', 'Invoices', '', (SELECT id FROM statuses WHERE project_id = 'p-client' AND kind = 'backlog' ORDER BY position LIMIT 1), 'p-client', 'alice', '', 3, 40, 902, 12),
    ('t-alice-done', 'Shipped', '', 'done', 'project-general', 'alice', '', 4, 50, 903, 13),
    ('t-client-own', 'Portal copy', '', (SELECT id FROM statuses WHERE project_id = 'p-client' AND kind = 'backlog' ORDER BY position LIMIT 1), 'p-client', 'u-client', '', 5, 10, 904, 14);
INSERT INTO ticket_pr_links (ticket_id, pr_owner, pr_repo, pr_number, linked_at, pr_state)
SELECT id, 'acme', 'lanes', number, 1, 'open' FROM tickets WHERE id IN ('t-alice-general', 't-alice-client', 't-alice-done');
INSERT INTO code_reviews (id, pr_number, repo, status, created_at)
SELECT 'cr-lane-' || number, number, 'acme/lanes', 'pending', 1 FROM tickets WHERE id IN ('t-alice-general', 't-alice-client', 't-alice-done');
INSERT INTO code_review_checks (review_id, name, run_id, head_sha, status, conclusion)
SELECT 'cr-lane-' || number, 'test', number, 'h', 'completed', 'failure' FROM tickets WHERE id IN ('t-alice-general', 't-alice-client', 't-alice-done')`)
	require.NoError(t, err)
	waiting := []string{"t-alice-general", "t-alice-client", "t-alice-backlog"}
	failing := []string{"t-alice-general", "t-alice-client"}
	ticketList := tool(t, composite.TicketTools(f.svc.ticketsSvc, f.svc.workspaceSvc, f.svc.reviewSvc), "ticket_list")
	named := []string{"t-alice-general", "t-alice-client", "t-alice-backlog", "t-alice-done", "t-client-own"}
	page := func(user string, filter tickets.TicketFilter) ([]string, error) {
		var ids []string
		for offset := 0; ; offset += 2 {
			ctx := access.WithMemo(identity.WithActor(context.Background(), identity.Actor{ID: user}), f.svc.accessSvc.NewMemo())
			ts, total, err := f.svc.ticketsSvc.PageTickets(ctx, filter, paging.Window{Offset: offset, Limit: 2})
			if err != nil {
				return nil, err
			}
			ids = append(ids, ticketIDs(ts)...)
			if offset+2 >= total {
				return ids, nil
			}
		}
	}
	lane := func(user string, filter tickets.TicketFilter) ([]string, error) {
		var ids []string
		for offset := 0; ; offset += 2 {
			ctx := access.WithMemo(identity.WithActor(context.Background(), identity.Actor{ID: user}), f.svc.accessSvc.NewMemo())
			page, err := f.svc.ticketsSvc.PageLane(ctx, filter, paging.Window{Offset: offset, Limit: 2})
			if err != nil {
				return nil, err
			}
			for _, it := range page.Items {
				ids = append(ids, it.Ticket.ID)
			}
			if offset+2 >= page.Total {
				return ids, nil
			}
		}
	}

	for _, user := range []string{uOwner, uReader, uWriter, uPlain, uOverwrite, uOutsider, uClient, uUnlisted, uNoRole} {
		t.Run(user, func(t *testing.T) {
			ts, err := f.svc.ticketsSvc.List(as(user))
			require.NoError(t, err)
			readable := ticketIDs(ts)
			readableOf := func(ids []string, project string) []string {
				var out []string
				for _, id := range ids {
					tk, err := f.store.Tickets.GetByID(context.Background(), id)
					require.NoError(t, err)
					if slices.Contains(readable, id) && (project == "" || tk.ProjectID == project) {
						out = append(out, id)
					}
				}
				return out
			}

			got, err := page(user, tickets.TicketFilter{WaitingOn: "alice"})
			require.NoError(t, err)
			assert.Equal(t, readableOf(waiting, ""), got, "waiting on alice anywhere")
			assert.Equal(t, readableOf(waiting, ""), pageThrough(t, f.svc.accessSvc, ticketList, user, `"next_move":"alice",`), "ticket_list next_move")

			got, err = page(user, tickets.TicketFilter{ProjectID: pClient, WaitingOn: "alice"})
			if err != nil {
				assert.Empty(t, readableOf(waiting, pClient), "refused only a viewer who reads none of the project")
			}
			assert.Equal(t, readableOf(waiting, pClient), got, "waiting on alice in one project")

			got, err = lane(user, tickets.TicketFilter{WaitingOn: "alice", Lane: tickets.LaneNeedsYou})
			require.NoError(t, err)
			assert.Equal(t, readableOf(failing, ""), got, "alice's needs-you lane")
			assert.Equal(t, readableOf(failing, ""), pageThrough(t, f.svc.accessSvc, ticketList, user, `"next_move":"alice","lane":"needs_you",`), "ticket_list lane")

			got, err = page(user, tickets.TicketFilter{IDs: named})
			require.NoError(t, err)
			assert.Equal(t, readableOf(named, ""), got, "named by id")
		})
	}

	got, err := page(uClient, tickets.TicketFilter{WaitingOn: tickets.Me})
	require.NoError(t, err)
	assert.Equal(t, []string{"t-client-own"}, got, "me is the viewer")
	assert.Equal(t, got, pageThrough(t, f.svc.accessSvc, ticketList, uClient, `"next_move":"me",`), "ticket_list next_move me")
}

// rowByRowTickets is what the tickets use-cases that check each row show user: every ticket, a search, the blocked, and
// those due in October by due date then id.
func rowByRowTickets(t *testing.T, f permFixture, user string) (listed, searched, blocked, due []string) {
	t.Helper()
	ts, err := f.svc.ticketsSvc.List(as(user))
	require.NoError(t, err)
	hits, err := f.svc.ticketsSvc.Search(as(user), "login", 1000)
	require.NoError(t, err)
	for _, h := range hits {
		searched = append(searched, h.ID)
	}
	blockers, err := f.svc.ticketsSvc.UnclearedBlockers(as(user))
	require.NoError(t, err)
	for _, tk := range ts {
		if len(blockers[tk.ID]) > 0 {
			blocked = append(blocked, tk.ID)
		}
	}
	inOctober := slices.DeleteFunc(slices.Clone(ts), func(tk *tickets.Ticket) bool { return tk.DueOn < "2026-10-01" || tk.DueOn > "2026-10-31" })
	slices.SortFunc(inOctober, func(a, b *tickets.Ticket) int { return strings.Compare(a.DueOn+" "+a.ID, b.DueOn+" "+b.ID) })
	return ticketIDs(ts), searched, blocked, ticketIDs(inOctober)
}

// rowByRowDocs is what the docs use-cases that check each row show user: every doc listed, every doc a single read
// check opens, and a search.
func rowByRowDocs(t *testing.T, f permFixture, user string) (listed, openable, searched []string) {
	t.Helper()
	items, err := f.svc.docsSvc.List(as(user))
	require.NoError(t, err)
	for _, d := range items {
		listed = append(listed, d.ID)
	}
	all, err := f.store.Docs.List(context.Background())
	require.NoError(t, err)
	for _, d := range all {
		if can, err := f.svc.accessSvc.Can(context.Background(), user, d.ID, permissions.DocsRead); err == nil && can {
			openable = append(openable, d.ID)
		}
	}
	hits, err := f.svc.docsSvc.Search(as(user), "spec", 1000)
	require.NoError(t, err)
	for _, h := range hits {
		if slices.Contains(listed, h.ID) {
			searched = append(searched, h.ID)
		}
	}
	return listed, openable, searched
}

// rowByRowInbox is user's inbox checked notice by notice: from a workspace they belong to, about a project they may open,
// and naming a ticket, a doc or a stack only while they may read it.
func rowByRowInbox(t *testing.T, f permFixture, user string) []string {
	t.Helper()
	ctx := context.Background()
	all, _, err := f.store.Notifications.Page(ctx, user, workspace.InboxFilter{}, nil, paging.Window{Limit: 100})
	require.NoError(t, err)
	memberOf, _, err := f.svc.accessSvc.ProjectsAnywhere(ctx, user, permissions.Member)
	require.NoError(t, err)
	var inbox []string
	for _, n := range all {
		shown := n.WorkspaceID == "" || slices.Contains(memberOf, n.WorkspaceID)
		if n.SubjectType == workspace.SubjectTicket {
			shown = shown && f.svc.accessSvc.CanInProject(ctx, user, n.ProjectID, permissions.TicketsRead)
		}
		if n.SubjectType == workspace.SubjectDoc {
			reads, err := f.svc.accessSvc.Can(ctx, user, n.SubjectID, permissions.DocsRead)
			require.NoError(t, err)
			shown = shown && reads
		}
		if n.SubjectType == workspace.SubjectStack {
			shown = shown && f.svc.accessSvc.CanStack(ctx, user, n.SubjectID, permissions.StacksRead)
		}
		if shown && (n.ProjectID == "" || f.svc.accessSvc.CanInProject(ctx, user, n.ProjectID, permissions.Member)) {
			inbox = append(inbox, n.ID)
		}
	}
	return inbox
}

func ticketIDs(ts []*tickets.Ticket) []string {
	var out []string
	for _, tk := range ts {
		out = append(out, tk.ID)
	}
	return out
}

// An input named like a field the fixture's rows carry reads as a filter on that field, so an agent sends the field's value.
// These are the overlaps that do filter on their field; a new one means picking a name the rows don't use, or adding
// it here once it filters on that field (ticket_list's next_move was nearly waiting_on, the rows' blocker keys).
var inputsThatFilterOnTheirField = map[string][]string{
	"ticket_list":       {"priority", "project_id", "status_id"},
	"doc_list":          {"folder_id", "project_id"},
	"deploy_list":       {"id", "stack_id", "status"},
	"stack_list":        {"project_id"},
	"notification_list": {"workspace_id"},
	"machine_list":      {"id"},
	"meeting_list":      {"workspace_id"},
}

func TestListTools_AnInputNamedLikeARowFieldFiltersOnThatField(t *testing.T) {
	t.Parallel()
	f := listParityFixture(t)
	s := f.svc
	runners := runner.NewService(f.store.Runners, fakeUpgradeDispatch{}).WithMachines(f.store.Machines).WithGate(s.accessSvc)
	cases := []struct {
		tool mcptool.Tool
		args string
	}{
		{tool(t, composite.TicketTools(s.ticketsSvc, s.workspaceSvc, s.reviewSvc), "ticket_list"), `{}`},
		{tool(t, docs.MCPTools(s.docsSvc), "doc_list"), `{}`},
		{tool(t, deploy.MCPTools(s.deploySvc), "deploy_list"), `{}`},
		{tool(t, deploy.MCPTools(s.deploySvc), "stack_list"), `{}`},
		{tool(t, workspace.NotificationMCPTools(s.notifSvc), "notification_list"), `{}`},
		{tool(t, runner.MCPTools(runners), "machine_list"), `{}`},
		{tool(t, calendar.MCPTools(s.calendarSvc), "meeting_list"), `{"workspace_id":"` + wsDefault + `"}`},
	}
	for _, c := range cases {
		_, page := callPage(t, s.accessSvc, c.tool, uOwner, c.args)
		require.NotEmpty(t, page.Items, "%s needs a row in the fixture to read its fields", c.tool.Name)
		fields := map[string]bool{}
		for _, item := range page.Items {
			var row map[string]json.RawMessage
			require.NoError(t, json.Unmarshal(item, &row))
			for k := range row {
				fields[k] = true
			}
		}
		var overlap []string
		for name := range c.tool.InputSchema.Properties {
			if fields[name] {
				overlap = append(overlap, name)
			}
		}
		slices.Sort(overlap)
		assert.ElementsMatch(t, inputsThatFilterOnTheirField[c.tool.Name], overlap, "%s: inputs named like a row field", c.tool.Name)
	}
}

// TestRows_StackDeploysRouteReadsOnlyItsPageWhenAsked: over 3,000 deploys of one stack, the stack page's window hands
// back about its own rows, a count, and the last healthy deploy from far down the history; without one it still
// answers every deploy.
func TestRows_StackDeploysRouteReadsOnlyItsPageWhenAsked(t *testing.T) {
	t.Parallel()
	f, st, db := newCountedFixtureDB(t)
	_, err := db.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 3000)
		INSERT INTO deploys (id, service, target, image, status, strategy, created_at, updated_at, stack_id)
		SELECT printf('dep-%05d', i), 'web', 'm1', 'web:' || i, IIF(i = 1, 'healthy', 'failed'), 'run', 2000000000 + i, 2000000000 + i, ? FROM n`, f.stack)
	require.NoError(t, err)
	routes := deploy.NewHandler(f.svc.deploySvc).Routes()
	get := func(query string) []byte {
		rec := httptest.NewRecorder()
		routes.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/stacks/"+f.stack+"/deploys"+query, nil).WithContext(as(uOwner)))
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		return rec.Body.Bytes()
	}

	st.Reset()
	var page struct {
		Items       []struct{ ID string } `json:"items"`
		Total       int                   `json:"total"`
		LastHealthy struct{ ID string }   `json:"last_healthy"`
	}
	require.NoError(t, json.Unmarshal(get("?limit=25&offset=100"), &page))
	assert.Len(t, page.Items, 25)
	assert.GreaterOrEqual(t, page.Total, 3000)
	assert.Equal(t, "dep-00001", page.LastHealthy.ID, "the healthy deploy 2,999 rows down, after the fixture's own")
	assert.Less(t, st.Rows(), int64(200), "rows handed back for one page")

	var whole []json.RawMessage
	require.NoError(t, json.Unmarshal(get(""), &whole))
	assert.Len(t, whole, page.Total, "the call without paging parameters keeps answering every deploy")
}
