package logstore

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// lines is n lines alike, their columns given as name, value pairs.
func lines(n int, kv ...string) []map[string]any {
	rows := make([]map[string]any, n)
	for i := range rows {
		rows[i] = map[string]any{}
		for j := 0; j < len(kv); j += 2 {
			rows[i][kv[j]] = kv[j+1]
		}
	}
	return rows
}

// numbered gives each row its own value of col.
func numbered(col string, rows []map[string]any) []map[string]any {
	for i, row := range rows {
		row[col] = fmt.Sprintf("%s-%d", col, i)
	}
	return rows
}

func TestCompare(t *testing.T) {
	tests := []struct {
		name           string
		cols           []string
		selected, rest []map[string]any
		want           []Outlier
	}{
		{"the cause outranks what follows from it, and the kind of work is no field", []string{"actor", "route", "tool"},
			slices.Concat(lines(80, "tool", "ticket_list", "actor", "alice"), lines(20, "route", "GET /api/docs/{id}")),
			slices.Concat(lines(10, "tool", "ticket_list", "actor", "alice"), lines(30, "tool", "doc_get", "actor", "alice"), lines(60, "tool", "doc_get", "actor", "bob"), lines(900, "route", "GET /api/docs/{id}")),
			[]Outlier{
				{Field: "tool", Score: 0.72, Values: []Share{{Value: "ticket_list", Selected: 0.8, Rest: 0.08}, {Value: "doc_get", Rest: 0.72}}},
				{Field: "actor", Score: 0.48, Values: []Share{{Value: "alice", Selected: 0.8, Rest: 0.32}, {Value: "bob", Rest: 0.48}}},
			}},
		{"a sampled line counts for the requests it stands for", []string{"route"},
			lines(100, "route", "GET /a"), slices.Concat(lines(10, "route", "GET /a", "sample_rate", "10"), lines(100, "route", "GET /b", "sample_rate", "1")),
			[]Outlier{{Field: "route", Score: 0.5, Values: []Share{{Value: "GET /a", Selected: 1, Rest: 0.5}, {Value: "GET /b", Rest: 0.5}}}}},
		{"a line without the field is a value too", []string{"version"},
			lines(50, "tool", "a"), lines(50, "tool", "a", "version", "1.2.0"),
			[]Outlier{{Field: "version", Score: 1, Values: []Share{{Absent: true, Selected: 1}, {Value: "1.2.0", Rest: 1}}}}},
		{"an id of its own on nearly every line is left out", []string{"ticket_id"},
			numbered("ticket_id", lines(50, "tool", "a")), lines(50, "tool", "a"), []Outlier{}},
		{"a value only the rest has still leaves examples", []string{"version"},
			numbered("version", lines(50, "tool", "a")), lines(100, "tool", "a", "version", "1.2.0"),
			[]Outlier{{Field: "version", Score: 1, Values: []Share{{Value: "1.2.0", Rest: 1}}}}},
		{"durations compare by magnitude", []string{"duration"},
			slices.Concat(lines(25, "tool", "a", "duration", "30000000000"), lines(25, "tool", "a", "duration", "30000000001")), lines(50, "tool", "a", "duration", "5000000"),
			[]Outlier{{Field: "duration", Score: 1, Values: []Share{{Value: "10s or longer", Selected: 1}, {Value: "under 10ms", Rest: 1}}}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := compare(Query{}, tt.cols, tt.selected, tt.rest)
			assert.Equal(t, tt.want, got.Fields)
			assert.Equal(t, len(tt.want) == 0, got.Note != "", "an empty ranking says why")
			assert.Len(t, got.Examples, maxExamples)
		})
	}
}

func TestCompare_TooFewToCompareSaysSoAndShowsThem(t *testing.T) {
	tests := []struct {
		name           string
		q              Query
		selected, rest []map[string]any
		note           string
		examples       int
	}{
		{"nothing failed", Query{}, nil, lines(50, "tool", "a"), "No finished request or tool call here failed.", 0},
		{"nothing was slow", Query{SlowerThan: 5e8}, nil, lines(50, "tool", "a"), "No finished request or tool call here took 500ms or longer.", 0},
		{"three failed", Query{}, lines(3, "tool", "b"), lines(1000, "tool", "a"), "Only 3 here failed, too few to compare", 3},
		{"the rest is another kind of work", Query{}, lines(50, "tool", "b"), lines(1000, "route", "GET /a"), "Only 0 others of the same kind", maxExamples},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := compare(tt.q, []string{"tool", "route"}, tt.selected, tt.rest)
			assert.Contains(t, got.Note, tt.note)
			assert.Equal(t, []Outlier{}, got.Fields)
			assert.Len(t, got.Examples, tt.examples)
		})
	}
}

func TestCompare_SidesDrawnAlikeRankNothing(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // a fixed seed is what makes the draw repeatable
	var cols []string
	for _, distinct := range []int{2, 5, 20, 60, 400} {
		cols = append(cols, fmt.Sprintf("of_%d", distinct))
	}
	draw := func(n int) []map[string]any {
		rows := make([]map[string]any, n)
		for i := range rows {
			rows[i] = map[string]any{"tool": "a", "sample_rate": json.Number("1")}
			if r.IntN(2) == 0 {
				rows[i]["sample_rate"] = json.Number("10")
			}
			for j, distinct := range []int{2, 5, 20, 60, 400} {
				rows[i][cols[j]] = fmt.Sprint(int(float64(distinct) * r.Float64() * r.Float64()))
			}
		}
		return rows
	}
	for _, size := range []int{minCompared, 30, maxSample} {
		ranked := 0
		for range 40 {
			ranked += len(compare(Query{}, cols, draw(size), draw(maxSample)).Fields)
		}
		assert.LessOrEqual(t, ranked, 1, "of 200 fields, with %d lines selected", size)
	}
}

func TestReader_Read_Outliers(t *testing.T) {
	session := "ses_" + strings.Repeat("a1", 25)
	const schema = `{"schema":[{"name":"_timestamp"},{"name":"actor"},{"name":"api_token"},{"name":"body"},{"name":"duration"},{"name":"err"},{"name":"path"},{"name":"request_id"},{"name":"sample_rate"},{"name":"severity"},{"name":"span_id"},{"name":"stack"},{"name":"status"},{"name":"suppressed"},{"name":"tool"},{"name":"trace_id"}]}`
	hits := func(n int, line string) string {
		return `{"hits":[` + strings.TrimSuffix(strings.Repeat(line+",", n), ",") + `]}`
	}
	answer := func(w http.ResponseWriter, sql string) {
		rest := strings.Contains(sql, "NOT IN") || strings.Contains(sql, "BIGINT) <")
		switch {
		case strings.Contains(sql, "count(*)") && rest:
			reply(`{"hits":[{"c":90000}]}`)(w)
		case strings.Contains(sql, "count(*)"):
			reply(`{"hits":[{"c":20}]}`)(w)
		case rest:
			reply(hits(900, `{"tool":"doc_get","actor":"alice"}`))(w)
		default:
			reply(hits(20, `{"_timestamp":1790000000000000,"severity":"ERROR","tool":"doc_get","actor":"`+session+`","trace_id":"t1","err":"token=`+session+`"}`))(w)
		}
	}

	f := &fakeStore{schema: reply(schema), search: answer}
	page, err := newStore(t, f).Read(t.Context(), mustQuery(t, Params{Group: "outliers", Text: "call"}))
	require.NoError(t, err)
	const (
		filters = ` WHERE severity IN ('INFO', 'WARN', 'ERROR') AND str_match_ignore_case(body, lower('call')) AND TRY_CAST(duration AS BIGINT) IS NOT NULL AND severity `
		failed  = filters + `IN ('WARN', 'ERROR')`
		others  = filters + `NOT IN ('WARN', 'ERROR')`
	)
	require.Len(t, f.reqs, 4)
	assert.Equal(t, []string{
		`SELECT count(*) AS c FROM "nexul"` + failed,
		`SELECT "_timestamp", "actor", "body", "duration", "err", "path", "request_id", "sample_rate", "severity", "status", "suppressed", "tool", "trace_id" FROM "nexul"` + failed + ` ORDER BY _timestamp DESC`,
		`SELECT count(*) AS c FROM "nexul"` + others,
		`SELECT "actor", "duration", "tool", "sample_rate" FROM "nexul"` + others + ` AND md5(CAST(_timestamp AS VARCHAR)) < '028f5c28' ORDER BY _timestamp DESC`,
	}, []string{f.reqs[0].Query.SQL, f.reqs[1].Query.SQL, f.reqs[2].Query.SQL, f.reqs[3].Query.SQL}, "all of a small side, a hundredth of a large one")
	assert.Equal(t, maxSample, f.reqs[3].Query.Size)

	assert.Equal(t, Coverage{Matched: 20, Covered: 20}, page.Outliers.Selected)
	assert.Equal(t, Coverage{Matched: 90000, Covered: 900}, page.Outliers.Rest)
	require.Len(t, page.Outliers.Fields, 1)
	assert.Equal(t, "actor", page.Outliers.Fields[0].Field)
	assert.Equal(t, 1, page.Total)
	require.Len(t, page.Outliers.Examples, maxExamples)
	assert.Equal(t, "t1", page.Outliers.Examples[0].TraceID)
	raw, err := json.Marshal(page)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), session[:12], "neither a value nor an example carries any of the token")

	f.reqs = nil
	_, err = newStore(t, f).Read(t.Context(), mustQuery(t, Params{Group: "outliers", Level: "debug", Slower: "500ms"}))
	require.NoError(t, err)
	assert.Equal(t, `SELECT count(*) AS c FROM "nexul" WHERE TRY_CAST(duration AS BIGINT) >= 500000000`, f.reqs[0].Query.SQL)
	assert.Equal(t, `SELECT "actor", "body", "err", "severity", "status", "tool", "sample_rate" FROM "nexul" WHERE TRY_CAST(duration AS BIGINT) < 500000000 AND md5(CAST(_timestamp AS VARCHAR)) < '028f5c28' ORDER BY _timestamp DESC`,
		f.reqs[3].Query.SQL, "what a failure is by definition can tell slow work apart")
}

func TestReader_Read_OutliersBeforeAnyLineHasADuration(t *testing.T) {
	f := &fakeStore{schema: reply(fullSchema)}
	page, err := newStore(t, f).Read(t.Context(), mustQuery(t, Params{Group: "outliers"}))
	require.NoError(t, err)
	raw, err := json.Marshal(page)
	require.NoError(t, err)
	assert.Equal(t, `{"items":[],"total":0,"has_more":false,"until":"2026-09-25T12:00:00Z","outliers":{"selected":{"matched":0,"covered":0},"rest":{"matched":0,"covered":0},"fields":[],"examples":[],"note":"No finished request or tool call here failed."}}`, string(raw))
	assert.Empty(t, f.reqs, "no search names a column the stream lacks")
}
