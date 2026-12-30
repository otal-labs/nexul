package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/chat"
	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/workspace"
)

// listAs answers GET path from routes as user, and the raw body for what must not be in it.
func listAs[T any](t *testing.T, routes http.Handler, user, path string) ([]T, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	routes.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil).WithContext(as(user)))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	body := rec.Body.String()
	var rows []T
	require.NoError(t, json.Unmarshal([]byte(body), &rows))
	return rows, body
}

func inboxRoutes(f permFixture, user string) http.Handler {
	return workspace.NewNotificationHandler(f.svc.notifSvc, func(*http.Request) string { return user }).Routes()
}

// spoken puts one message in every conversation, its words naming the conversation, and says every conversation's id.
func spoken(t *testing.T, f permFixture) []string {
	t.Helper()
	_, err := f.db.Exec(`INSERT INTO messages (id, conversation_id, author_id, author_kind, body, mentions, created_at, updated_at)
SELECT 'said-' || id, id, 'u-owner', 'user', 'words of <' || id || '>', '[]', 4000000000, 4000000000 FROM conversations`)
	require.NoError(t, err)
	rows, err := f.db.Query(`SELECT id FROM conversations`)
	require.NoError(t, err)
	defer func() { require.NoError(t, rows.Close()) }()
	var ids []string
	for rows.Next() {
		var id string
		require.NoError(t, rows.Scan(&id))
		ids = append(ids, id)
	}
	require.NoError(t, rows.Err())
	return ids
}

func TestConversationList_PreviewsOnlyWhatTheViewerCouldOpen(t *testing.T) {
	t.Parallel()
	f := listParityFixture(t)
	withConversationRows(t, f)
	ids := spoken(t, f)
	hidden := map[string]int{}
	for _, user := range []string{uOwner, uReader, uWriter, uPlain, uOverwrite, uClient, uUnlisted, uNoRole} {
		whole := string(conversationsRoute(t, f.svc.chatSvc, user, ""))
		paged := string(conversationsRoute(t, f.svc.chatSvc, user, "&limit=100"))
		for _, id := range ids {
			words := fmt.Sprintf(`"last_message":%q`, "words of <"+id+">")
			words = strings.NewReplacer("<", `\u003c`, ">", `\u003e`).Replace(words)
			listed := strings.Contains(whole, fmt.Sprintf(`"id":%q`, id))
			_, _, err := f.svc.chatSvc.PageMessages(as(user), id, user, paging.Window{Limit: 1})
			if err != nil {
				hidden[id]++
				assert.NotContains(t, whole, words, "%s cannot open %s", user, id)
				assert.NotContains(t, paged, words, "%s cannot open %s", user, id)
				continue
			}
			assert.Equal(t, listed, strings.Contains(whole, words), "%s and %s", user, id)
			assert.Equal(t, listed, strings.Contains(paged, words), "%s and %s, a page", user, id)
		}
	}
	thread, err := f.store.Chat.GetTicketThread(t.Context(), f.ticket.ID)
	require.NoError(t, err)
	for _, id := range []string{"conv-secret", "conv-dm", thread.ID} {
		assert.Positive(t, hidden[id], "the fixture hides %s from someone", id)
	}
}

func TestLists_AProjectTakenAwayTakesItsTicketsNamesWithIt(t *testing.T) {
	t.Parallel()
	f := listParityFixture(t)
	withConversationRows(t, f)
	spoken(t, f)
	ticket, err := f.svc.ticketsSvc.Get(context.Background(), f.ticket.ID)
	require.NoError(t, err)
	thread, err := f.store.Chat.GetTicketThread(t.Context(), f.ticket.ID)
	require.NoError(t, err)
	key := fmt.Sprintf(`"ticket_key":"GEN-%d"`, ticket.Number)
	_, err = f.db.Exec(`UPDATE projects SET prefix = 'GEN' WHERE id = ?`, pGeneral)
	require.NoError(t, err)
	answers := func() map[string]string {
		_, inbox := listAs[workspace.Notification](t, inboxRoutes(f, uClient), uClient, "/api/notifications?limit=100")
		return map[string]string{
			"conversations":           string(conversationsRoute(t, f.svc.chatSvc, uClient, "")),
			"a page of conversations": string(conversationsRoute(t, f.svc.chatSvc, uClient, "&limit=100")),
			"the inbox":               inbox,
		}
	}

	listClientInGeneral(t, f, true)
	for name, body := range answers() {
		assert.Contains(t, body, key, name)
		assert.Contains(t, body, fmt.Sprintf(`"ticket_title":%q`, ticket.Title), name)
	}
	listClientInGeneral(t, f, false)
	for name, body := range answers() {
		assert.NotContains(t, body, key, name)
		assert.NotContains(t, body, ticket.Title, name)
		assert.NotContains(t, body, "words of \\u003c"+thread.ID, name)
	}
}

func TestStackList_CarriesTheDeployItsOwnListBeginsWithOrNone(t *testing.T) {
	t.Parallel()
	f := listParityFixture(t)
	now := time.Now()
	for id, at := range map[string]time.Time{"d-old": now.Add(-time.Hour), "d-new": now.Add(time.Hour)} {
		require.NoError(t, f.store.Deploys.Create(t.Context(), &deploy.Deploy{ID: id, StackID: f.stack, Service: "web", Status: deploy.StatusFailed, Ref: id, CreatedAt: at, UpdatedAt: at}))
	}
	routes := deploy.NewHandler(f.svc.deploySvc).Routes()
	shown, withheld := 0, 0
	for _, user := range []string{uOwner, uReader, uPlain, uOverwrite, uClient, uUnlisted, uNoRole} {
		for _, query := range []string{"", "?project_id=" + pGeneral, "?workspace_id=" + wsDefault} {
			if _, err := f.svc.deploySvc.ListScopedStacks(as(user), strings.TrimPrefix(query, "?project_id="), ""); err != nil && strings.HasPrefix(query, "?project_id=") {
				continue
			}
			stacks, _ := listAs[deploy.ListedStack](t, routes, user, "/api/stacks"+query)
			for _, stack := range stacks {
				history, err := f.svc.deploySvc.ListByStackID(as(user), stack.ID)
				if err != nil || len(history) == 0 {
					withheld++
					assert.Nil(t, stack.LatestDeploy, "%s%s and %s", user, query, stack.ID)
					continue
				}
				shown++
				require.NotNil(t, stack.LatestDeploy, "%s%s and %s", user, query, stack.ID)
				assert.Equal(t, history[0].ID, stack.LatestDeploy.ID, "%s%s and %s", user, query, stack.ID)
			}
		}
	}
	assert.Positive(t, shown)
	assert.Positive(t, withheld, "the fixture lets someone read a stack and not its deploys")
}

// carried loads n of each listed thing for uOwner and says what one read of each list cost.
func carried(t *testing.T, n int) (statements, rows map[string]int64) {
	t.Helper()
	f, st, db := newCountedFixtureDB(t)
	for _, stmt := range []string{
		`INSERT INTO tickets (id, title, body, status, project_id, created_at, updated_at, number, position)
			SELECT 't-' || i, 'Login times out ' || i, 'steps', 'open', 'project-general', 1, 1, 100 + i, i FROM n`,
		`INSERT INTO conversations (id, workspace_id, kind, ticket_id, created_by, created_at, updated_at)
			SELECT 'ct-' || i, 'workspace-default', 'ticket_thread', 't-' || i, 'u-owner', i, i FROM n`,
		`INSERT INTO conversation_participants (conversation_id, user_id, created_at) SELECT 'ct-' || i, 'u-owner', 1 FROM n`,
		`INSERT INTO messages (id, conversation_id, author_id, author_kind, body, mentions, created_at, updated_at)
			SELECT 'm-' || i || '-' || j.value, 'ct-' || i, 'u-owner', 'user', 'said ' || j.value, '[]', 10 + j.value, 1 FROM n, json_each('[1,2,3,4,5]') j`,
		`INSERT INTO notifications (id, user_id, workspace_id, kind, subject_type, subject_id, subject_title, read, created_at)
			SELECT 'n-' || i, 'u-owner', 'workspace-default', 'play.run_finished', 'ticket', 't-' || i, 'Implement finished', 0, i FROM n`,
		`INSERT INTO stacks (id, project_id, name, slug, machine, strategy, created_at, updated_at)
			SELECT 's-' || i, 'project-general', 'web ' || i, 'web-' || i, 'm1', 'run', 1, 1 FROM n`,
		`INSERT INTO deploys (id, kind, stack_id, service, target, image, status, strategy, created_at, updated_at)
			SELECT 'd-' || i || '-' || j.value, 'deploy', 's-' || i, 'web', 'm1', '', 'healthy', 'run', 10 + j.value, 1 FROM n, json_each('[1,2,3,4,5]') j`,
	} {
		_, err := db.Exec(fmt.Sprintf(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < %d) `, n) + stmt)
		require.NoError(t, err)
	}
	statements, rows = map[string]int64{}, map[string]int64{}
	count := func(name string, read func() int) {
		st.Reset()
		require.Equal(t, n, read(), name)
		statements[name], rows[name] = st.Count(), st.Rows()
	}
	count("conversations", func() int {
		var cs []chat.Conversation
		require.NoError(t, json.Unmarshal(conversationsRoute(t, f.svc.chatSvc, uOwner, "&kind=ticket_thread"), &cs))
		named := 0
		for _, c := range cs {
			if c.LastMessage == "said 5" && c.LastMessageAt != nil && c.LastAuthorID == uOwner && c.LastAuthorKind == chat.AuthorUser && c.TicketTitle != "" {
				named++
			}
		}
		return named
	})
	count("notifications", func() int {
		ns, _ := listAs[workspace.Notification](t, inboxRoutes(f, uOwner), uOwner, "/api/notifications?limit=100")
		named := 0
		for _, item := range ns {
			if strings.HasPrefix(item.TicketTitle, "Login times out") {
				named++
			}
		}
		return named
	})
	count("stacks", func() int {
		stacks, _ := listAs[deploy.ListedStack](t, deploy.NewHandler(f.svc.deploySvc).Routes(), uOwner, "/api/stacks?project_id="+pGeneral)
		deployed := 0
		for _, s := range stacks {
			if s.LatestDeploy != nil && strings.HasSuffix(s.LatestDeploy.ID, "-5") {
				deployed++
			}
		}
		return deployed
	})
	return statements, rows
}

func TestLists_WhatARowCarriesCostsNoStatementPerRow(t *testing.T) {
	t.Parallel()
	few, fewRows := carried(t, 3)
	many, manyRows := carried(t, 43)
	assert.Equal(t, few, many, "statements for 40 more rows")
	for list, most := range map[string]int64{"conversations": 2, "notifications": 2, "stacks": 2} {
		assert.LessOrEqual(t, manyRows[list]-fewRows[list], 40*most, "rows handed back for 40 more rows of %s, each with five messages or deploys", list)
	}
}
