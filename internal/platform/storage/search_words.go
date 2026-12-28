package storage

import (
	"database/sql/driver"
	"fmt"
	"slices"
	"strings"

	"modernc.org/sqlite"

	"github.com/otal-labs/nexul/internal/platform/cjk"
)

// errSearchFunctions is why the functions the search triggers (ADR 0600) and title searches call could not be given to every connection. They
// are registered as the program starts, since the driver's list of them has no lock and any open reads it.
var errSearchFunctions = func() error {
	text := func(args []driver.Value) string {
		switch v := args[0].(type) {
		case string:
			return v
		case []byte:
			return string(v)
		}
		return ""
	}
	if err := sqlite.RegisterDeterministicScalarFunction("has_cjk", 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		return cjk.Has(text(args)), nil
	}); err != nil {
		return fmt.Errorf("register has_cjk: %w", err)
	}
	if err := sqlite.RegisterDeterministicScalarFunction("cjk_spaced", 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		return cjk.Spaced(text(args)), nil
	}); err != nil {
		return fmt.Errorf("register cjk_spaced: %w", err)
	}
	// SQLite's own lower folds A to Z alone, and the words it is compared with are folded by Go.
	if err := sqlite.RegisterDeterministicScalarFunction("folded", 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		return strings.ToLower(text(args)), nil
	}); err != nil {
		return fmt.Errorf("register folded: %w", err)
	}
	return nil
}()

// noWords is a full-text query that matches nothing.
const noWords = `""`

// wordMatch is what a search asks the two word indexes of a kind: every item's, and the one of items holding Chinese,
// Japanese or Korean (ADR 0600). What the second finds beside the first ranks after it.
type wordMatch struct {
	first, second string
	// cjkFirst asks the Chinese, Japanese and Korean index first.
	cjkFirst bool
}

// tables names the first and second index of table's kind.
func (m wordMatch) tables(table string) (string, string) {
	if m.cjkFirst {
		return table + "_cjk", table
	}
	return table, table + "_cjk"
}

// searchMatch asks for every word of q. A plain word asks both indexes, since the first takes 调用API失败 for one word; one
// with these scripts asks the second alone, which holds every item that can match.
func searchMatch(q string) wordMatch {
	if !cjk.Has(q) {
		m := ftsQuery(q)
		return wordMatch{first: m, second: m}
	}
	words, room := []string{}, maxSearchWords
	for _, w := range firstWords(cjk.Words(cjk.Fold(q))) {
		if room == 0 {
			break
		}
		if !cjk.Has(w) {
			words, room = append(words, ftsWord(w)), room-1
			continue
		}
		run := []rune(w)
		run = run[:min(len(run), room)]
		words, room = append(words, ftsRun(run)), room-len(run)
	}
	return wordMatch{first: strings.Join(words, " AND "), second: noWords, cjkFirst: true}
}

// similarMatch asks for the items sharing any word of text, or for these scripts any two characters in a row.
func similarMatch(text string) wordMatch {
	if !cjk.Has(text) {
		m := similarQuery(text)
		return wordMatch{first: m, second: m}
	}
	text = cjk.Fold(text)
	plain := slices.DeleteFunc(cjk.Words(text), cjk.Has)
	return wordMatch{first: similarQuery(text), second: similarQuery(strings.Join(plain, " ")), cjkFirst: true}
}

// ftsWord is a word or the start of one ("t"* finds "Ticket"): the @ picker and search box both feed partial words while typing.
func ftsWord(w string) string { return `"` + w + `"*` }

// ftsRun is a run of characters each of which the index holds as a word.
func ftsRun(run []rune) string { return `"` + strings.Join(strings.Split(string(run), ""), " ") + `"` }

// itemHits is the items of table a match finds in its two indexes, one row each, as the common table expressions body and
// more; its placeholders are the first and the second query.
// hand-written: sqlc cannot express an FTS5 table as the operand of MATCH or bm25
func (m wordMatch) itemHits(table string) string {
	first, second := m.tables(table + "_fts")
	hits := func(index string) string {
		return `SELECT j.id, bm25(` + index + `) AS rank FROM ` + index + ` JOIN ` + table + ` j ON j.rowid = ` + index + `.rowid WHERE ` + index + ` MATCH ?`
	}
	return `body AS MATERIALIZED (` + hits(first) + `), more AS MATERIALIZED (` + hits(second) + `)`
}

// docHits ranks the docs a match finds by relevance, as docs d beside a table h of (at, tier, rank).
func (m wordMatch) docHits() (string, []any) {
	first, second := m.tables("docs_fts")
	return `(SELECT rowid AS at, 0 AS tier, bm25(` + first + `) AS rank FROM ` + first + ` WHERE ` + first + ` MATCH ?
	UNION ALL SELECT rowid, 1, bm25(` + second + `) FROM ` + second + ` WHERE ` + second + ` MATCH ? AND rowid NOT IN (SELECT rowid FROM ` + first + ` WHERE ` + first + ` MATCH ?)) h
	JOIN docs d ON d.rowid = h.at`, []any{m.first, m.second, m.first}
}

// docMatches is every doc docHits ranks, unranked, as docs d.
func (m wordMatch) docMatches() (string, []any) {
	return `(SELECT * FROM docs WHERE rowid IN (SELECT rowid FROM docs_fts WHERE docs_fts MATCH ?)
	OR rowid IN (SELECT rowid FROM docs_fts_cjk WHERE docs_fts_cjk MATCH ?)) d`, m.inTableOrder()
}

// inTableOrder is the queries as the plain index and then the other one take them.
func (m wordMatch) inTableOrder() []any {
	if m.cjkFirst {
		return []any{m.second, m.first}
	}
	return []any{m.first, m.second}
}

// notesOf reads the tickets whose notes an index of them finds; MATERIALIZED around it stops SQLite flattening bm25 into
// the GROUP BY, where FTS5 refuses to run it.
var notesOf = map[string]string{
	"ticket_notes_fts": `SELECT ticket_id, bm25(ticket_notes_fts) AS rank FROM ticket_notes_fts WHERE ticket_notes_fts MATCH ?`,
	"ticket_notes_fts_cjk": `SELECT c.ticket_id, bm25(ticket_notes_fts_cjk) AS rank FROM ticket_notes_fts_cjk JOIN attachments a ON a.rowid = ticket_notes_fts_cjk.rowid
		JOIN conversations c ON c.id = a.conversation_id WHERE ticket_notes_fts_cjk MATCH ? AND c.ticket_id IS NOT NULL`,
}

// ticketHits ranks the tickets a match finds, title and body matches first by relevance and then those found only through a
// note's text, as tickets t beside a table h of (id, tier, rank).
func (m wordMatch) ticketHits() (string, []any) {
	first, second := m.tables("ticket_notes_fts")
	return `(WITH ` + m.itemHits("tickets") + `, note AS MATERIALIZED (` + notesOf[first] + `), morenote AS MATERIALIZED (` + notesOf[second] + `)
	SELECT id, 0 AS tier, rank FROM body
	UNION ALL SELECT id, 1, rank FROM more WHERE id NOT IN (SELECT id FROM body)
	UNION ALL SELECT ticket_id, 2, MIN(rank) FROM note WHERE ticket_id NOT IN (SELECT id FROM body) AND ticket_id NOT IN (SELECT id FROM more) GROUP BY ticket_id
	UNION ALL SELECT ticket_id, 3, MIN(rank) FROM morenote WHERE ticket_id NOT IN (SELECT id FROM body) AND ticket_id NOT IN (SELECT id FROM more)
		AND ticket_id NOT IN (SELECT ticket_id FROM note) GROUP BY ticket_id) h
	JOIN tickets t ON t.id = h.id`, []any{m.first, m.second, m.first, m.second}
}

// ticketMatches is every ticket ticketHits ranks, unranked, as tickets t. It names rowid, which * leaves out and waitingOn reads.
func (m wordMatch) ticketMatches() (string, []any) {
	args := m.inTableOrder()
	return `(SELECT rowid, * FROM tickets WHERE rowid IN (SELECT rowid FROM tickets_fts WHERE tickets_fts MATCH ?)
	OR rowid IN (SELECT rowid FROM tickets_fts_cjk WHERE tickets_fts_cjk MATCH ?)
	OR id IN (SELECT ticket_id FROM ticket_notes_fts WHERE ticket_notes_fts MATCH ?)
	OR id IN (SELECT c.ticket_id FROM ticket_notes_fts_cjk JOIN attachments a ON a.rowid = ticket_notes_fts_cjk.rowid
		JOIN conversations c ON c.id = a.conversation_id WHERE ticket_notes_fts_cjk MATCH ? AND c.ticket_id IS NOT NULL)) t`, append(args, args...)
}
