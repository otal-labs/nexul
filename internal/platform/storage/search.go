package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/otal-labs/nexul/internal/docs"
	"github.com/otal-labs/nexul/internal/tickets"
)

type ftsHit struct {
	id    string
	title string
	rank  float64
}

func (r *DocsRepo) Search(ctx context.Context, query string, limit int) ([]docs.SearchResult, error) {
	return r.SearchIn(ctx, "", query, limit)
}

// SearchIn is Search held to workspaceID's projects; an empty workspaceID searches every workspace.
func (r *DocsRepo) SearchIn(ctx context.Context, workspaceID, query string, limit int) ([]docs.SearchResult, error) {
	hits, err := queryFTS(ctx, r.db, "docs_fts", "docs", "id", workspaceID, query, limit, " AND j.archived = 0 AND j.deleted_at IS NULL")
	if err != nil {
		return nil, fmt.Errorf("search docs: %w", err)
	}
	out := make([]docs.SearchResult, 0, len(hits))
	for _, h := range hits {
		out = append(out, docs.SearchResult{ID: h.id, Title: h.title, Rank: h.rank})
	}
	return out, nil
}

// Search ranks title and body matches first, then tickets found only through a note's text.
func (r *TicketsRepo) Search(ctx context.Context, query string, limit int) ([]tickets.SearchResult, error) {
	return r.SearchIn(ctx, "", query, limit)
}

// SearchIn is Search held to workspaceID's projects; an empty workspaceID searches every workspace.
func (r *TicketsRepo) SearchIn(ctx context.Context, workspaceID, query string, limit int) ([]tickets.SearchResult, error) {
	hits, err := queryFTS(ctx, r.db, "tickets_fts", "tickets", "id", workspaceID, query, limit, " AND "+notMergedAway("j"))
	if err != nil {
		return nil, fmt.Errorf("search tickets: %w", err)
	}
	// hand-written: sqlc cannot express an FTS5 table as the operand of MATCH or bm25
	// MATERIALIZED stops SQLite flattening bm25 into the GROUP BY, where FTS5 refuses to run it.
	scope, scopeArgs := inWorkspace("t", workspaceID)
	noteHits, err := scanFTS(ctx, r.db, `WITH n AS MATERIALIZED (SELECT ticket_id, bm25(ticket_notes_fts) AS rank FROM ticket_notes_fts WHERE ticket_notes_fts MATCH ?)
		SELECT t.id, t.title, MIN(n.rank) AS best FROM n JOIN tickets t ON t.id = n.ticket_id WHERE `+inLiveWorkspace("t")+" AND "+notMergedAway("t")+scope+` GROUP BY t.id ORDER BY best LIMIT ?`,
		append(append([]any{ftsQuery(query)}, scopeArgs...), limit)...)
	if err != nil {
		return nil, fmt.Errorf("search ticket notes: %w", err)
	}
	seen := make(map[string]bool, len(hits))
	for _, h := range hits {
		seen[h.id] = true
	}
	for _, h := range noteHits {
		if len(hits) >= limit {
			break
		}
		if seen[h.id] {
			continue
		}
		hits = append(hits, h)
	}
	out := make([]tickets.SearchResult, 0, len(hits))
	for _, h := range hits {
		out = append(out, tickets.SearchResult{ID: h.id, Title: h.title, Rank: h.rank})
	}
	return out, nil
}

// ticketHits ranks the tickets a query matches, title and body matches first by relevance and then those found only
// through a note's text, as a table of (id, tier, rank) a page query reads from; its one placeholder pair is the query.
// hand-written: sqlc cannot express an FTS5 table as the operand of MATCH or bm25
const ticketHits = `(WITH body AS MATERIALIZED (SELECT j.id, bm25(tickets_fts) AS rank FROM tickets_fts JOIN tickets j ON j.rowid = tickets_fts.rowid WHERE tickets_fts MATCH ?),
	note AS MATERIALIZED (SELECT ticket_id, bm25(ticket_notes_fts) AS rank FROM ticket_notes_fts WHERE ticket_notes_fts MATCH ?)
	SELECT id, 0 AS tier, rank FROM body
	UNION ALL SELECT ticket_id, 1, MIN(rank) FROM note WHERE ticket_id NOT IN (SELECT id FROM body) GROUP BY ticket_id) h
	JOIN tickets t ON t.id = h.id`

// ticketMatches is every ticket ticketHits ranks, unranked, for counting them; its one placeholder pair is the query.
const ticketMatches = `(SELECT * FROM tickets WHERE rowid IN (SELECT rowid FROM tickets_fts WHERE tickets_fts MATCH ?)
	OR id IN (SELECT ticket_id FROM ticket_notes_fts WHERE ticket_notes_fts MATCH ?)) t`

// docMatches is the id of every doc a query matches; its one placeholder is the query.
// hand-written: sqlc cannot express an FTS5 table as the operand of MATCH or bm25
const docMatches = `(SELECT id FROM docs WHERE rowid IN (SELECT rowid FROM docs_fts WHERE docs_fts MATCH ?))`

// notMergedAway keeps out the ticket aliased alias once it is merged into another, which search no longer finds (ADR 0265).
func notMergedAway(alias string) string {
	return alias + `.id NOT IN (SELECT ticket_id FROM ticket_merges WHERE state = 'merged')`
}

// maxSimilarTerms caps the words a similar search ORs together: each is a branch FTS5 ranks over every ticket.
const maxSimilarTerms = 12

// similarQuery matches a ticket sharing any of the first twelve distinct words of three letters or more of text, for
// duplicates of a title being typed: bm25 ranks the tickets sharing the most and rarest words first, and the last word
// may be half typed.
func similarQuery(text string) string {
	fields := strings.FieldsFunc(text, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	parts := make([]string, 0, maxSimilarTerms)
	seen := map[string]bool{}
	for _, f := range fields {
		word := strings.ToLower(f)
		if utf8.RuneCountInString(f) < 3 || stopWords[word] || seen[word] {
			continue
		}
		seen[word] = true
		parts = append(parts, `"`+word+`"*`)
		if len(parts) == maxSimilarTerms {
			break
		}
	}
	if len(parts) == 0 {
		return `""`
	}
	return strings.Join(parts, " OR ")
}

// stopWords are common English words a title shares with nearly every ticket, which would only add noise to an OR.
var stopWords = map[string]bool{
	"the": true, "and": true, "for": true, "with": true, "when": true, "from": true, "that": true, "this": true, "not": true,
	"are": true, "was": true, "but": true, "into": true, "after": true, "can": true, "does": true, "doesn": true, "isn": true,
	"should": true, "add": true, "use": true, "has": true, "have": true, "its": true, "our": true, "you": true, "all": true,
}

// inLiveWorkspace holds the doc or ticket aliased alias to a project outside any archived workspace, so no hit from one takes a place in the limit.
func inLiveWorkspace(alias string) string {
	return `NOT EXISTS (SELECT 1 FROM projects p JOIN workspaces w ON w.id = p.workspace_id WHERE p.id = ` + alias + `.project_id AND w.archived_at IS NOT NULL)`
}

// inWorkspace holds the doc or ticket aliased alias to workspaceID's projects; an empty workspaceID holds nothing back.
func inWorkspace(alias, workspaceID string) (string, []any) {
	if workspaceID == "" {
		return "", nil
	}
	return ` AND ` + alias + `.project_id IN (SELECT id FROM projects WHERE workspace_id = ?)`, []any{workspaceID}
}

// hidden keeps rows out of search: archived and trashed docs, merged-away tickets.
func queryFTS(ctx context.Context, db *sql.DB, ftsTable, joinTable, idCol, workspaceID, query string, limit int, hidden string) ([]ftsHit, error) {
	archived := " AND " + inLiveWorkspace("j") + hidden
	scope, scopeArgs := inWorkspace("j", workspaceID)
	// hand-written: sqlc cannot express table and column names chosen at runtime
	stmt := fmt.Sprintf(
		`SELECT j.%s, j.title, bm25(%s) AS rank FROM %s JOIN %s j ON j.rowid = %s.rowid WHERE %s MATCH ?%s ORDER BY rank LIMIT ?`,
		idCol, ftsTable, ftsTable, joinTable, ftsTable, ftsTable, archived+scope)
	return scanFTS(ctx, db, stmt, append(append([]any{ftsQuery(query)}, scopeArgs...), limit)...)
}

func scanFTS(ctx context.Context, db *sql.DB, stmt string, args ...any) (out []ftsHit, err error) {
	rows, err := db.QueryContext(ctx, stmt, args...)
	if err != nil {
		return nil, err
	}
	defer func() {
		err = errors.Join(err, rows.Close())
	}()

	for rows.Next() {
		var h ftsHit
		if err := rows.Scan(&h.id, &h.title, &h.rank); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// maxSearchWords caps the words a search asks every item for: the index walks every item once per word, so a pasted page
// of text kept a connection busy for minutes. An item holding this many of them in full is found without the rest.
const maxSearchWords = 32

// firstWords is the first maxSearchWords different words, whatever their case.
func firstWords(words []string) []string {
	out := make([]string, 0, min(len(words), maxSearchWords))
	seen := map[string]bool{}
	for _, w := range words {
		if len(out) == maxSearchWords {
			break
		}
		if word := strings.ToLower(w); !seen[word] {
			seen[word] = true
			out = append(out, w)
		}
	}
	return out
}

func ftsQuery(q string) string {
	fields := firstWords(strings.FieldsFunc(q, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}))
	if len(fields) == 0 {
		return `""`
	}
	parts := make([]string, 0, len(fields))
	for _, f := range fields {
		// Prefix match ("t"* finds "Ticket") — the @ picker and search box both feed partial words while typing.
		parts = append(parts, `"`+strings.ReplaceAll(f, `"`, `""`)+`"*`)
	}
	return strings.Join(parts, " AND ")
}
