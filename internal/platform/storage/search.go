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
	"github.com/otal-labs/nexul/internal/platform/cjk"
	"github.com/otal-labs/nexul/internal/tickets"
)

type ftsHit struct {
	id    string
	title string
	rank  float64
}

// Search ranks the docs scope keeps, by words.
func (r *DocsRepo) Search(ctx context.Context, scope docs.DocScope, query string, limit int) ([]docs.SearchResult, error) {
	readable, args := docScopeClause("j", scope)
	return r.search(ctx, boxSearch{readable: readable, readableArgs: args, limit: limit}, query)
}

// SearchIn is Search held to workspaceID's projects, whoever may read them; an empty workspaceID searches every workspace.
func (r *DocsRepo) SearchIn(ctx context.Context, workspaceID, query string, limit int) ([]docs.SearchResult, error) {
	return r.search(ctx, boxSearch{workspaceID: workspaceID, limit: limit}, query)
}

func (r *DocsRepo) search(ctx context.Context, box boxSearch, query string) ([]docs.SearchResult, error) {
	m := searchMatch(query)
	first, second := m.tables("docs_fts")
	box.db, box.table, box.shown = r.db, "docs", " AND j.archived = 0 AND j.deleted_at IS NULL"
	hits, err := box.find(ctx, box.items(first, m.first), box.items(second, m.second))
	if err != nil {
		return nil, fmt.Errorf("search docs: %w", err)
	}
	out := make([]docs.SearchResult, 0, len(hits))
	for _, h := range hits {
		out = append(out, docs.SearchResult{ID: h.id, Title: h.title, Rank: h.rank})
	}
	return out, nil
}

// Search ranks title and body matches first, then tickets found only through a note's text, among those scope keeps.
func (r *TicketsRepo) Search(ctx context.Context, scope tickets.TicketScope, query string, limit int) ([]tickets.SearchResult, error) {
	box := boxSearch{limit: limit}
	if !scope.All {
		box.readable, box.readableArgs = "j.project_id IN (SELECT value FROM json_each(?))", []any{idsJSON(scope.ProjectIDs)}
	}
	return r.search(ctx, box, query)
}

// SearchIn is Search held to workspaceID's projects, whoever may read them; an empty workspaceID searches every workspace.
func (r *TicketsRepo) SearchIn(ctx context.Context, workspaceID, query string, limit int) ([]tickets.SearchResult, error) {
	return r.search(ctx, boxSearch{workspaceID: workspaceID, limit: limit}, query)
}

func (r *TicketsRepo) search(ctx context.Context, box boxSearch, query string) ([]tickets.SearchResult, error) {
	m := searchMatch(query)
	first, second := m.tables("tickets_fts")
	firstNotes, secondNotes := m.tables("ticket_notes_fts")
	box.db, box.table, box.shown = r.db, "tickets", " AND "+notMergedAway("j")
	hits, err := box.find(ctx, box.items(first, m.first), box.items(second, m.second), box.notes(firstNotes, m.first), box.notes(secondNotes, m.second))
	if err != nil {
		return nil, fmt.Errorf("search tickets: %w", err)
	}
	out := make([]tickets.SearchResult, 0, len(hits))
	for _, h := range hits {
		out = append(out, tickets.SearchResult{ID: h.id, Title: h.title, Rank: h.rank})
	}
	return out, nil
}

// notMergedAway keeps out the ticket aliased alias once it is merged into another, which search no longer finds (ADR 0265).
func notMergedAway(alias string) string {
	return alias + `.id NOT IN (SELECT ticket_id FROM ticket_merges WHERE state = 'merged')`
}

// maxSimilarTerms caps the words a similar search ORs together: each is a branch FTS5 ranks over every ticket.
const maxSimilarTerms = 12

// similarQuery matches an item sharing any of the first twelve distinct terms of text, for duplicates of a title being typed:
// its words of three letters or more, whose last may be half typed, and the pairs of characters a Chinese, Japanese or
// Korean run holds. bm25 ranks the items sharing the most and rarest terms first.
func similarQuery(text string) string {
	parts := make([]string, 0, maxSimilarTerms)
	seen := map[string]bool{}
	add := func(term string) {
		if len(parts) < maxSimilarTerms && !seen[term] {
			seen[term] = true
			parts = append(parts, term)
		}
	}
	for _, w := range cjk.Words(text) {
		if cjk.Has(w) {
			for run := []rune(w); len(run) > 1 && len(parts) < maxSimilarTerms; run = run[1:] {
				add(ftsRun(run[:2]))
			}
			continue
		}
		if word := strings.ToLower(w); utf8.RuneCountInString(w) >= 3 && !stopWords[word] {
			add(ftsWord(word))
		}
	}
	if len(parts) == 0 {
		return noWords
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

// boxSearch finds the best items for the search box, which asks on each letter: an index is asked only for the places those
// before it left, and none ranks more than it reads.
type boxSearch struct {
	db                 *sql.DB
	table, workspaceID string
	// shown keeps rows out of search: archived and trashed docs, merged-away tickets.
	shown string
	// readable is the condition on j that keeps what the caller may read; empty keeps everything.
	readable     string
	readableArgs []any
	limit        int
}

func (b boxSearch) within() (string, []any) {
	scope, args := inWorkspace("j", b.workspaceID)
	if b.readable == "" {
		return scope, args
	}
	return scope + " AND " + b.readable, append(args, b.readableArgs...)
}

// boxQuery is one index's statement, whose last placeholder is its limit.
type boxQuery struct {
	stmt string
	args []any
}

func (b boxSearch) items(index, match string) boxQuery {
	scope, args := b.within()
	// hand-written: sqlc cannot express table and column names chosen at runtime
	return boxQuery{stmt: `SELECT j.id, j.title, bm25(` + index + `) AS rank FROM ` + index + ` JOIN ` + b.table + ` j ON j.rowid = ` + index + `.rowid WHERE ` + index + ` MATCH ?
		AND ` + inLiveWorkspace("j") + b.shown + scope + ` ORDER BY rank LIMIT ?`, args: append([]any{match}, args...)}
}

func (b boxSearch) notes(index, match string) boxQuery {
	scope, args := b.within()
	return boxQuery{stmt: `WITH n AS MATERIALIZED (` + notesOf[index] + `)
		SELECT j.id, j.title, MIN(n.rank) AS best FROM n JOIN tickets j ON j.id = n.ticket_id WHERE ` + inLiveWorkspace("j") + b.shown + scope + ` GROUP BY j.id ORDER BY best LIMIT ?`,
		args: append([]any{match}, args...)}
}

func (b boxSearch) find(ctx context.Context, queries ...boxQuery) ([]ftsHit, error) {
	hits, seen := make([]ftsHit, 0, b.limit), map[string]bool{}
	for _, q := range queries {
		if len(hits) >= b.limit {
			return hits, nil
		}
		// The ones found already may be the best of this index too.
		found, err := scanFTS(ctx, b.db, q.stmt, append(q.args, b.limit+len(hits))...)
		if err != nil {
			return nil, err
		}
		for _, h := range found {
			if seen[h.id] || len(hits) >= b.limit {
				continue
			}
			seen[h.id] = true
			hits = append(hits, h)
		}
	}
	return hits, nil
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
		return noWords
	}
	parts := make([]string, 0, len(fields))
	for _, f := range fields {
		parts = append(parts, ftsWord(f))
	}
	return strings.Join(parts, " AND ")
}
