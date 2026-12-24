package logstore

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// stream is the OpenObserve stream the server's OTLP exporter writes to (the stream-name header).
const stream = "nexul"

// columnName is what OpenObserve normalises every key to, so a schema column that is not one is never selected.
var columnName = regexp.MustCompile(`^[a-z0-9_]+$`)

// bookkeeping are the columns OpenObserve and the OTLP bridge add that tell a reader nothing.
var bookkeeping = []string{"span_id", "severity_number", "flags", "dropped_attributes_count", "instrumentation_library_name"}

// selectable is the schema's columns a line may carry: everything but bookkeeping and anything named like a secret.
func selectable(schema []string) []string {
	var cols []string
	for _, c := range schema {
		if !columnName.MatchString(c) || slices.Contains(bookkeeping, c) || sensitive(c) {
			continue
		}
		if strings.HasPrefix(c, "_") && c != "_timestamp" {
			continue
		}
		cols = append(cols, c)
	}
	return cols
}

// sensitive reports whether an attribute's name says its value is a secret.
func sensitive(name string) bool {
	name = strings.ToLower(name)
	for _, part := range []string{"token", "secret", "password", "key", "auth", "cookie", "credential", "env"} {
		if strings.Contains(name, part) {
			return true
		}
	}
	return false
}

// quote writes v as a SQL string; the API has no bind parameters. Query checks values for backslashes first.
func quote(v string) string {
	return "'" + strings.ReplaceAll(v, "'", "''") + "'"
}

// where is the filter q asks for. none is true when a filter names a column the stream does not have yet, so no
// line can match and no search is needed.
func where(q Query, have func(string) bool) (clause string, none bool) {
	var conds []string
	if i := slices.Index(levels, q.Level); i > 0 {
		var in []string
		for _, l := range levels[i:] {
			in = append(in, quote(strings.ToUpper(l)))
		}
		conds = append(conds, "severity IN ("+strings.Join(in, ", ")+")")
	}
	for _, f := range []struct{ column, value string }{{"trace_id", q.TraceID}, {"name", q.Name}} {
		if f.value == "" {
			continue
		}
		if !have(f.column) {
			return "", true
		}
		conds = append(conds, f.column+" = "+quote(f.value))
	}
	switch {
	case q.Source == "":
	case !have("source"):
		if q.Source != "server" {
			return "", true
		}
	case q.Source == "server":
		conds = append(conds, "(source IS NULL OR source = 'server')")
	default:
		conds = append(conds, "source = "+quote(q.Source))
	}
	if q.Text != "" {
		// The function lowers the line alone, and only the store's own lower() folds every letter as it does.
		conds = append(conds, "str_match_ignore_case(body, lower("+quote(q.Text)+"))")
	}
	if len(conds) == 0 {
		return "", false
	}
	return " WHERE " + strings.Join(conds, " AND "), false
}

// listSQL reads the page's lines, newest first.
func listSQL(cols []string, clause string) string {
	quoted := make([]string, len(cols))
	for i, c := range cols {
		quoted[i] = `"` + c + `"`
	}
	return fmt.Sprintf(`SELECT %s FROM "%s"%s ORDER BY _timestamp DESC`, strings.Join(quoted, ", "), stream, clause)
}

// groupSQL counts the lines alike in every one of cols, the most frequent first.
func groupSQL(cols []string, clause string) string {
	by := `"` + strings.Join(cols, `", "`) + `"`
	return fmt.Sprintf(`SELECT %s, count(*) AS c, min(_timestamp) AS first_seen, max(_timestamp) AS last_seen FROM "%s"%s GROUP BY %s ORDER BY c DESC, last_seen DESC`,
		by, stream, clause, by)
}

func countSQL(clause string) string {
	return fmt.Sprintf(`SELECT count(*) AS c FROM "%s"%s`, stream, clause)
}

// and adds cond to clause, which is what where returned.
func and(clause, cond string) string {
	if clause == "" {
		return " WHERE " + cond
	}
	return clause + " AND " + cond
}

// sidesSQL splits finished work, the lines with a duration, into what q selects and the rest. The cast keeps the
// comparison one of numbers after a sender's text has turned the column into text.
func sidesSQL(q Query) (selected, rest string) {
	const duration = "TRY_CAST(duration AS BIGINT)"
	if q.SlowerThan > 0 {
		return fmt.Sprintf("%s >= %d", duration, q.SlowerThan), fmt.Sprintf("%s < %d", duration, q.SlowerThan)
	}
	return duration + " IS NOT NULL AND severity IN ('WARN', 'ERROR')", duration + " IS NOT NULL AND severity NOT IN ('WARN', 'ERROR')"
}

// What a finished line is about.
const (
	workCall    = "tool call"
	workRequest = "request"
	workOther   = "other"
)

// workSQL answers for a line what kind does, for the columns the stream has.
func workSQL(schema []string) string {
	arms := ""
	for _, a := range []struct{ column, work string }{{"tool", workCall}, {"route", workRequest}} {
		if slices.Contains(schema, a.column) {
			arms += " WHEN " + a.column + " IS NOT NULL THEN " + quote(a.work)
		}
	}
	if arms == "" {
		return quote(workOther)
	}
	return "CASE" + arms + " ELSE " + quote(workOther) + " END"
}

// mixSQL counts the lines of each kind of work, and what they stand for.
func mixSQL(schema []string, clause string) string {
	weight := "1"
	if slices.Contains(schema, "sample_rate") {
		weight = "coalesce(TRY_CAST(sample_rate AS DOUBLE), 1)"
	}
	return fmt.Sprintf(`SELECT %s AS work, count(*) AS c, sum(%s) AS weight FROM "%s"%s GROUP BY %s`, workSQL(schema), weight, stream, clause, workSQL(schema))
}

// sampleSQL keeps about sampleAim of matched lines, picked by a hash of their time. ORDER BY random() would read
// better, but OpenObserve can answer it with the newest lines.
func sampleSQL(matched int) string {
	if matched <= maxSample {
		return ""
	}
	return fmt.Sprintf(" AND md5(CAST(_timestamp AS VARCHAR)) < '%08x'", uint64(sampleAim)<<32/uint64(matched))
}
