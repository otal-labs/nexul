package storage

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/calendar"
	"github.com/otal-labs/nexul/internal/chat"
	"github.com/otal-labs/nexul/internal/docs"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/tickets"
)

func TestFtsQuery(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"single term", "sqlite", `"sqlite"*`},
		{"multiple terms", "go event bus", `"go"* AND "event"* AND "bus"*`},
		{"punctuation stripped", "build,deploy!", `"build"* AND "deploy"*`},
		{"quotes treated as separators", `say "hi"`, `"say"* AND "hi"*`},
		{"empty string", "", `""`},
		{"only punctuation", "?!?!", `""`},
		{"a repeated word is asked for once", "Retry the retry", `"Retry"* AND "the"*`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, ftsQuery(tt.in))
		})
	}
}

// The index walks every item once per word, so 400 pasted words took a quarter of a minute of a database connection.
func TestFtsQuery_APastedPage_AsksForItsFirstDistinctWords(t *testing.T) {
	t.Parallel()
	page := make([]string, 5000)
	for i := range page {
		page[i] = fmt.Sprintf("frame%d", i%2500)
	}
	words := strings.Split(ftsQuery(strings.Join(page, " ")), " AND ")
	assert.Len(t, words, maxSearchWords)
	assert.Equal(t, `"frame0"*`, words[0])

	var run strings.Builder
	for i := range 5000 {
		run.WriteRune(rune(0x4e00 + i))
	}
	assert.Len(t, strings.Fields(searchMatch(run.String()+" "+run.String()[6:]).first), maxSearchWords, "each character is a word to the index")
}

func TestSearchDocs_MatchesWhatTheDocHolds(t *testing.T) {
	t.Parallel()
	richText := `{"type":"doc","content":[{"type":"heading","attrs":{"level":1},"content":[{"type":"text","text":"Storage"}]},{"type":"paragraph","content":[{"type":"text","text":"SQLite is the spine"}]}]}`
	tests := []struct {
		name, title, body, query string
		found                    bool
	}{
		{"a word of the title", "migration runner", "nothing about migrations here", "runner", true},
		{"a word of a plain markdown body", "Storage Spine", "legacy markdown body about migrations", "migrations", true},
		{"a word the rich text renders", "Storage Spine", richText, "spine", true},
		{"not the keys of the rich text's JSON", "Storage Spine", richText, "content", false},
		{"the first letter of a word, as the picker types it", "Storage Spine", "SQLite, migrations, FTS5", "s", true},
		{"a term no doc holds", "Storage Spine", "SQLite, migrations, FTS5", "nonexistenttermxyz", false},
		{"an empty query", "Storage Spine", "SQLite, migrations, FTS5", "", false},
		{"punctuation only", "Storage Spine", "SQLite, migrations, FTS5", "!!!", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := newTestStore(t)
			d := newTestDoc("doc-1")
			d.Title, d.Body = tt.title, tt.body
			require.NoError(t, s.Docs.Create(t.Context(), d))

			got, err := s.Docs.Search(t.Context(), docs.DocScope{All: true}, "", tt.query, 10)
			require.NoError(t, err)
			if !tt.found {
				assert.Empty(t, got)
				return
			}
			require.Len(t, got, 1)
			assert.Equal(t, "doc-1", got[0].ID)
		})
	}
}

func TestSearchDocs_RanksByRelevance(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	require.NoError(t, s.Docs.Create(context.Background(), &docs.Doc{
		ID: "doc-sparse", Title: "one storage mention", Body: "storage appears here once",
		Version: 1, CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}))
	require.NoError(t, s.Docs.Create(context.Background(), &docs.Doc{
		ID: "doc-dense", Title: "storage storage storage", Body: "storage storage storage and more storage",
		Version: 1, CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}))

	got, err := s.Docs.Search(context.Background(), docs.DocScope{All: true}, "", "storage", 10)
	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, "doc-dense", got[0].ID, "higher term frequency ranks first")
}

func TestSearchDocs_TracksDeletes(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	require.NoError(t, s.Docs.Create(context.Background(), newTestDoc("doc-1")))
	require.NoError(t, s.Docs.Delete(context.Background(), "doc-1"))

	got, err := s.Docs.Search(context.Background(), docs.DocScope{All: true}, "", "sqlite", 10)
	require.NoError(t, err)
	assert.Empty(t, got)
}

func TestSearchTickets_RanksByRelevance(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	require.NoError(t, s.Docs.Create(context.Background(), newTestDoc("doc-1")))
	require.NoError(t, s.Tickets.Create(context.Background(), &tickets.Ticket{
		ID: "t-1", Title: "ticket storage note", Body: "storage once",
		Status: tickets.StatusOpen, DocID: "doc-1", ProjectID: "project-general", CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}))
	require.NoError(t, s.Tickets.Create(context.Background(), &tickets.Ticket{
		ID: "t-2", Title: "storage storage ticket", Body: "storage storage storage",
		Status: tickets.StatusOpen, DocID: "doc-1", ProjectID: "project-general", CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}))

	got, err := s.Tickets.Search(context.Background(), tickets.TicketScope{All: true}, "", "storage", 10)
	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, "t-2", got[0].ID)
}

func TestSearchTickets_NoMatch_Empty(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	require.NoError(t, s.Docs.Create(context.Background(), newTestDoc("doc-1")))
	require.NoError(t, s.Tickets.Create(context.Background(), &tickets.Ticket{
		ID: "t-1", Title: "ticket", Body: "body", Status: tickets.StatusOpen,
		DocID: "doc-1", ProjectID: "project-general", CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}))

	got, err := s.Tickets.Search(context.Background(), tickets.TicketScope{All: true}, "", "nonexistenttermxyz", 10)
	require.NoError(t, err)
	assert.Empty(t, got)
}

// seedNoteThread files ticket ticketID with a thread conv-<ticketID> and returns a note-posting helper on it.
func seedNoteThread(t *testing.T, s *Store, ticketID, title, body string) func(noteID, markdown string) *chat.Message {
	t.Helper()
	ctx := context.Background()
	tk := newTestTicket(ticketID, "")
	tk.Title, tk.Body = title, body
	require.NoError(t, s.Tickets.Create(ctx, tk))
	convID := "conv-" + ticketID
	require.NoError(t, s.Chat.CreateConversation(ctx, newTestConversation(convID, chat.KindTicketThread, "", ticketID, "u-1"), []string{"u-1"}))
	return func(noteID, markdown string) *chat.Message {
		m := &chat.Message{ID: noteID, ConversationID: convID, AuthorID: "u-1", AuthorKind: chat.AuthorAgent,
			AttachmentID: noteID + "-file", CreatedAt: chatFixedNow, UpdatedAt: chatFixedNow}
		require.NoError(t, s.Chat.CreateNote(ctx, m, &chat.NoteFile{ID: m.AttachmentID, Name: "context.md", Markdown: markdown}))
		return m
	}
}

func searchIDs(t *testing.T, s *Store, query string) []string {
	t.Helper()
	hits, err := s.Tickets.Search(context.Background(), tickets.TicketScope{All: true}, "", query, 10)
	require.NoError(t, err)
	ids := make([]string, 0, len(hits))
	for _, h := range hits {
		ids = append(ids, h.ID)
	}
	return ids
}

func TestSearchTickets_NoteText_FindsItsTicketAfterTitleAndBodyMatches(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	seedChatUser(t, s, "u-1")
	postOnBodyMatch := seedNoteThread(t, s, "t-body", "Flaky deploys", "the runner drops its websocket")
	postOnNoteOnly := seedNoteThread(t, s, "t-note", "Slow board", "columns lag")
	postOnBodyMatch("n-1", "websocket again")
	postOnNoteOnly("n-2", "# Context\n\nwebsocket websocket websocket reconnect storm")
	postOnNoteOnly("n-3", "the websocket keeps closing")

	assert.Equal(t, []string{"t-body", "t-note"}, searchIDs(t, s, "websocket"),
		"a title or body match ranks above a note-only match, and each ticket appears once")
}

func TestSearchTickets_DeletedNote_StopsMatching(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	seedChatUser(t, s, "u-1")
	note := seedNoteThread(t, s, "t-1", "Slow board", "columns lag")("n-1", "reconnect storm")
	require.Equal(t, []string{"t-1"}, searchIDs(t, s, "reconnect"))

	require.NoError(t, s.Chat.DeleteNote(context.Background(), note, nil, "", chatFixedNow))

	assert.Empty(t, searchIDs(t, s, "reconnect"))
}

func TestSearchTickets_ReplacedNoteFile_MatchesItsNewTextOnly(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	seedChatUser(t, s, "u-1")
	note := seedNoteThread(t, s, "t-1", "Slow board", "columns lag")("n-1", "reconnect storm")

	_, err := s.db.Exec(`UPDATE attachments SET data = ?, size = ? WHERE id = ?`, []byte("virtualized rows"), 16, note.AttachmentID)
	require.NoError(t, err)

	assert.Empty(t, searchIDs(t, s, "reconnect"), "the replaced text no longer matches")
	assert.Equal(t, []string{"t-1"}, searchIDs(t, s, "virtualized"))
}

// TestSearch_FindsAnyPartOfTextWrittenWithoutSpaces: Chinese, Japanese and Korean put no space between words, and a plain
// index takes a whole run of them for one word, so only its start was ever found.
func TestSearch_FindsAnyPartOfTextWrittenWithoutSpaces(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	seedChatUser(t, s, "u-1")
	texts := []struct{ id, title, body string }{
		{"zh", "登录超时问题", "调用API失败，率先重试。"},
		{"zh-body", "看板", "偶尔出现登录超时"},
		{"ja", "ｻｰﾊﾞｰの再起動", "ログインできない"},
		{"ko", "로그인이 느려요", "\u1109\u1175\u1100\u1161\u11ab초과"},
		{"en", "API login times out", "nothing else"},
	}
	for _, x := range texts {
		seedNoteThread(t, s, x.id, x.title, x.body)
		d := newTestDoc(x.id)
		d.Title, d.Body = x.title, x.body
		require.NoError(t, s.Docs.Create(t.Context(), d))
	}
	for query, want := range map[string][]string{
		"超时":          {"zh", "zh-body"},
		"问题":          {"zh"},
		"录":           {"zh", "zh-body"},
		"登录超时问题":      {"zh"},
		"超时 登录":       {"zh", "zh-body"},
		"api 超时":      {"zh"},
		"API失败":       {"zh"},
		"超登":          {},
		"败率":          {}, // the two stand on either side of a comma
		"サーバー":        {"ja"},
		"グイン":         {"ja"},
		"인이":          {"ko"},
		"시간초과":        {"ko"},
		"超时 login":    {},
		"api":         {"en", "zh"}, // a word of its own ranks before one that touches Chinese
		"times login": {"en"},
	} {
		assert.ElementsMatch(t, want, searchIDs(t, s, query), "tickets: %s", query)
		found, err := s.Docs.Search(t.Context(), docs.DocScope{All: true}, "", query, 10)
		require.NoError(t, err)
		var ids []string
		for _, h := range found {
			ids = append(ids, h.ID)
		}
		assert.ElementsMatch(t, want, ids, "docs: %s", query)
		assert.Equal(t, ids, pageTicketIDs(t, s, tickets.TicketFilter{Query: query}, tickets.TicketScope{All: true}), "the list ranks alike: %s", query)
		page, total, err := s.Docs.Page(t.Context(), docs.DocFilter{Query: query}, docs.DocScope{All: true}, paging.Window{Limit: 10})
		require.NoError(t, err)
		assert.Equal(t, len(want), total, query)
		for i, d := range page {
			assert.Equal(t, ids[i], d.ID, "the list of docs: %s", query)
		}
	}
	assert.Equal(t, "en", searchIDs(t, s, "api")[0])
	similar := func(title string) []string {
		return pageTicketIDs(t, s, tickets.TicketFilter{SimilarTo: title}, tickets.TicketScope{All: true})
	}
	assert.ElementsMatch(t, []string{"zh", "zh-body"}, similar("登录时超时"))
	assert.Equal(t, []string{"zh-body", "en"}, similar("看板 login"), "a title in both scripts finds plain ones too, last")
}

// TestSearchTickets_ChineseNote_IsFoundAsItIsNow follows a note through an edit, a merge of its ticket and its deletion.
func TestSearchTickets_ChineseNote_IsFoundAsItIsNow(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	seedChatUser(t, s, "u-1")
	note := seedNoteThread(t, s, "t-1", "Slow board", "columns lag")("n-1", "重新连接风暴")
	seedNoteThread(t, s, "t-2", "看板的连接", "")
	require.Equal(t, []string{"t-2", "t-1"}, searchIDs(t, s, "连接"), "a title before a note")

	execSQL(t, s, `UPDATE attachments SET data = ? WHERE id = ?`, []byte("虚拟化的行"), note.AttachmentID)
	assert.Equal(t, []string{"t-2"}, searchIDs(t, s, "连接"))
	assert.Equal(t, []string{"t-1"}, searchIDs(t, s, "拟化"))

	execSQL(t, s, `UPDATE attachments SET conversation_id = 'conv-t-2' WHERE id = ?`, note.AttachmentID)
	assert.Equal(t, []string{"t-2"}, searchIDs(t, s, "拟化"), "the ticket whose thread it joined")

	require.NoError(t, s.Chat.DeleteNote(t.Context(), note, nil, "", chatFixedNow))
	assert.Empty(t, searchIDs(t, s, "拟化"))
}

// TestSearchIndex_AMovedCard_WritesNothingToIt: the index takes a ticket's or doc's whole text on each write, so only a
// changed title or text may reach it.
func TestSearchIndex_AMovedCard_WritesNothingToIt(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	tk, d := newTestTicket("t-1", ""), newTestDoc("d-1")
	tk.Title, d.Title = "登录 login", "登录 login"
	require.NoError(t, s.Tickets.Create(t.Context(), tk))
	require.NoError(t, s.Docs.Create(t.Context(), d))
	index := func() map[string]string {
		all := map[string]string{}
		for _, table := range []string{"tickets_fts", "docs_fts", "tickets_fts_cjk", "docs_fts_cjk"} {
			for id, sum := range sumsOf(t, s.db, `SELECT id, block FROM `+table+`_data`) {
				all[table+" "+id] = sum
			}
		}
		return all
	}
	before := index()

	execSQL(t, s, `UPDATE tickets SET position = position + 1, updated_at = 9`)
	execSQL(t, s, `UPDATE tickets SET title = title, body = body, developer = 'alice'`)
	execSQL(t, s, `UPDATE docs SET archived = 1, updated_at = 9`)
	execSQL(t, s, `UPDATE docs SET title = title, body_md = body_md, archived = 0`)
	assert.Equal(t, before, index())

	execSQL(t, s, `UPDATE tickets SET title = '注销 logout'`)
	execSQL(t, s, `UPDATE docs SET title = '注销 logout'`)
	for query, found := range map[string]int{"login": 0, "logout": 1, "登录": 0, "注销": 1} {
		assert.Len(t, searchIDs(t, s, query), found, query)
		hits, err := s.Docs.Search(t.Context(), docs.DocScope{All: true}, "", query, 10)
		require.NoError(t, err)
		assert.Len(t, hits, found, query)
	}
}

func pageTicketIDs(t *testing.T, s *Store, f tickets.TicketFilter, scope tickets.TicketScope) []string {
	t.Helper()
	return pageAll(t, 30, func(offset, limit int) ([]string, int) {
		ts, total, err := s.Tickets.Page(t.Context(), f, scope, paging.Window{Offset: offset, Limit: limit})
		require.NoError(t, err)
		ids := make([]string, len(ts))
		for i, tk := range ts {
			ids[i] = tk.ID
		}
		return ids, total
	})
}

// seedPagedTickets files 230 tickets, five to a second, a third in a second project and a seventh from a doc, with
// "login" in every title, then a ticket matched by a note alone, and returns them all oldest first.
func seedPagedTickets(t *testing.T, s *Store) []*tickets.Ticket {
	t.Helper()
	ctx := t.Context()
	seedChatUser(t, s, "u-1")
	seedProject(t, s, "p-hidden", "workspace-default", "HID")
	require.NoError(t, s.Docs.Create(ctx, newTestDoc("doc-1")))
	var all []*tickets.Ticket
	for i := range 230 {
		tk := newTestTicket(fmt.Sprintf("t-%03d", i), "")
		tk.Title = strings.Repeat("login ", 1+i%4) + "times out"
		tk.CreatedAt = tk.CreatedAt.Add(time.Duration(i/5) * time.Second)
		tk.ProjectID = map[bool]string{true: "p-hidden", false: "project-general"}[i%3 == 0]
		tk.DocID = map[bool]string{true: "doc-1", false: ""}[i%7 == 0]
		require.NoError(t, s.Tickets.Create(ctx, inFirstColumn(t, s, tk)))
		all = append(all, tk)
	}
	seedNoteThread(t, s, "t-note", "Slow board", "columns lag")("n-1", "login fails behind the proxy")
	noteTicket, err := s.Tickets.GetByID(ctx, "t-note")
	require.NoError(t, err)
	all = append(all, noteTicket)
	slices.SortStableFunc(all, func(a, b *tickets.Ticket) int {
		if c := a.CreatedAt.Compare(b.CreatedAt); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	return all
}

// TestTicketsRepo_Page_RanksAsSearchAndFiltersInSQL: past the 200 matches search used to stop at, the pages hold every
// match in Search's own order, note-only matches last, and each filter and scope keeps what the per-row rule keeps.
func TestTicketsRepo_Page_RanksAsSearchAndFiltersInSQL(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	byAge := seedPagedTickets(t, s)
	byID := map[string]*tickets.Ticket{}
	var ageOrder []string
	for _, tk := range byAge {
		byID[tk.ID] = tk
		ageOrder = append(ageOrder, tk.ID)
	}
	hits, err := s.Tickets.Search(t.Context(), tickets.TicketScope{All: true}, "", "login", 1000)
	require.NoError(t, err)
	var ranked []string
	for _, h := range hits {
		ranked = append(ranked, h.ID)
	}
	require.Len(t, ranked, 231)

	for _, f := range []tickets.TicketFilter{{}, {ProjectID: "project-general"}, {DocID: "doc-1"}, {Query: "login"}, {Query: "login", DocID: "doc-1"}} {
		for _, scope := range []tickets.TicketScope{{All: true}, {ProjectIDs: []string{"project-general"}}, {ProjectIDs: []string{}}} {
			order := map[bool][]string{true: ranked, false: ageOrder}[f.Query != ""]
			var want []string
			for _, id := range order {
				tk := byID[id]
				if (scope.All || slices.Contains(scope.ProjectIDs, tk.ProjectID)) && (f.ProjectID == "" || tk.ProjectID == f.ProjectID) && (f.DocID == "" || tk.DocID == f.DocID) {
					want = append(want, id)
				}
			}
			assert.Equal(t, want, pageTicketIDs(t, s, f, scope), "%+v %+v", f, scope)
		}
	}
}

// The words to find are folded by Go before they reach SQL, so what they are compared with has to be folded alike.
func TestTitleSearches_FindACapitalOutsideASCII(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	ctx := t.Context()
	at := time.Unix(1_800_000_000, 0).UTC()
	require.NoError(t, s.Meetings.Save(ctx, []*calendar.Meeting{newTestMeeting("m-1", "2026-11-02T10:00:00Z", func(m *calendar.Meeting) { m.Title = "Übergabe Acme" })}))
	require.NoError(t, s.Tickets.CreateRelease(ctx, &tickets.Release{ID: "r-1", ProjectID: "project-general", Name: "Übergabe", State: tickets.ReleasePlanned, CreatedAt: at, UpdatedAt: at}))
	require.NoError(t, s.Tickets.Create(ctx, inFirstColumn(t, s, &tickets.Ticket{ID: "t-1", ProjectID: "project-general", Title: "Übergabe planen", Status: tickets.StatusOpen, CreatedAt: at, UpdatedAt: at})))
	require.NoError(t, s.Tickets.LinkPR(ctx, "t-1", tickets.PRRef{Owner: "acme", Repo: "app", Number: 7, Title: "Übergabe: first part"}, tickets.PRStateOpen))

	meetings, err := s.Meetings.FindVisible(ctx, "workspace-default", "u-alice", []string{"übergabe"}, 10)
	require.NoError(t, err)
	assert.Len(t, meetings, 1)
	releases, err := s.Tickets.SearchReleases(ctx, tickets.TicketScope{All: true}, "workspace-default", "Übergabe", 10)
	require.NoError(t, err)
	assert.Len(t, releases, 1)
	pulls, err := s.Tickets.SearchPRLinks(ctx, tickets.TicketScope{All: true}, "workspace-default", "Übergabe", 10)
	require.NoError(t, err)
	assert.Len(t, pulls, 1)
	onBoard, _, err := s.Tickets.Page(ctx, tickets.TicketFilter{ProjectID: "project-general", View: tickets.ViewFilter{Search: "Übergabe"}}, tickets.TicketScope{All: true}, paging.Window{Limit: 10})
	require.NoError(t, err)
	assert.Len(t, onBoard, 1)
}

// TestTicketsRepo_Page_BlockedOnlyCountsTheBlockersTheReaderSees: a ticket is blocked while a blocker in a project the
// scope reads is neither finished nor in a done-stage column; a cleared blocker or one the reader cannot see holds nothing.
func TestTicketsRepo_Page_BlockedOnlyCountsTheBlockersTheReaderSees(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	s := newTestStore(t)
	seedProject(t, s, "p-hidden", "workspace-default", "HID")
	for _, tk := range []struct{ id, project string }{{"waits-on-open", "project-general"}, {"waits-on-hidden", "project-general"}, {"waits-on-done", "project-general"}, {"waits-on-merged", "project-general"}, {"open", "project-general"}, {"hidden", "p-hidden"}, {"done", "project-general"}, {"merged", "project-general"}} {
		ticket := newTestTicket(tk.id, "")
		ticket.ProjectID = tk.project
		if tk.id == "done" {
			ticket.Status = tickets.StatusDone
		}
		require.NoError(t, s.Tickets.Create(ctx, inFirstColumn(t, s, ticket)))
	}
	require.NoError(t, s.Tickets.LinkPR(ctx, "merged", tickets.PRRef{Owner: "acme", Repo: "web", Number: 1}, tickets.PRStateMerged))
	_, err := s.Tickets.SetFinishedAt(ctx, "merged", time.Now(), nil, nil)
	require.NoError(t, err)
	for blocked, blocker := range map[string]string{"waits-on-open": "open", "waits-on-hidden": "hidden", "waits-on-done": "done", "waits-on-merged": "merged"} {
		require.NoError(t, s.Tickets.PutLink(ctx, tickets.TicketLink{TicketID: blocked, Kind: tickets.LinkBlockedBy, TargetID: blocker, CreatedAt: time.Now()}, nil))
	}
	blocked := tickets.TicketFilter{BlockedOnly: true}

	assert.ElementsMatch(t, []string{"waits-on-open", "waits-on-hidden"}, pageTicketIDs(t, s, blocked, tickets.TicketScope{All: true}))
	assert.ElementsMatch(t, []string{"waits-on-open"}, pageTicketIDs(t, s, blocked, tickets.TicketScope{ProjectIDs: []string{"project-general"}}))
}

// TestSimilarQuery_ALongText_IsHeldToTwelveDistinctTerms: a pasted paragraph repeating its words once took 29.5 s over
// 50,000 tickets, since every repeat was another OR branch for FTS5 to rank.
func TestSimilarQuery_ALongText_IsHeldToTwelveDistinctTerms(t *testing.T) {
	text := strings.Repeat("Login times out on slow networks after the update ", 60) + "alpha beta gamma delta epsilon zeta eta theta iota kappa"
	terms := strings.Split(similarQuery(text), " OR ")
	assert.Len(t, terms, maxSimilarTerms)
	assert.Equal(t, `"login"*`, terms[0])
	assert.Len(t, slices.Compact(slices.Sorted(slices.Values(terms))), len(terms), "no term twice")
	assert.Equal(t, `"login"*`, similarQuery("login LOGIN Login"), "case does not make a new term")
	assert.Len(t, strings.Split(similarQuery(strings.Repeat("登录超时问题偶尔出现在看板上，", 60)), " OR "), maxSimilarTerms)
}
