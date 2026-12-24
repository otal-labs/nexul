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

// among is n lines spread evenly over so many values of col.
func among(n, values int, col string, kv ...string) []map[string]any {
	rows := lines(n, kv...)
	for i, row := range rows {
		row[col] = fmt.Sprintf("%s-%d", col, i%values)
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
		{"a modest difference that chance would not make", []string{"actor"},
			slices.Concat(lines(60, "tool", "a", "actor", "alice"), lines(40, "tool", "a", "actor", "bob")), slices.Concat(lines(300, "tool", "a", "actor", "alice"), lines(700, "tool", "a", "actor", "bob")),
			[]Outlier{{Field: "actor", Score: 0.3, Values: []Share{{Value: "alice", Selected: 0.6, Rest: 0.3}, {Value: "bob", Selected: 0.4, Rest: 0.7}}}}},
		{"a few calls beside many requests are few", []string{"tool"},
			slices.Concat(lines(900, "route", "GET /a"), among(100, 20, "tool")), slices.Concat(lines(900, "route", "GET /a"), lines(3, "tool", "tool-0"), lines(2, "tool", "tool-1")), []Outlier{}},
		{"the value that differs most is among the few shown", []string{"actor"},
			among(500, 5, "actor", "tool", "a"), lines(500, "tool", "a", "actor", "bob"),
			[]Outlier{{Field: "actor", Score: 1, Values: []Share{{Value: "actor-0", Selected: 0.2}, {Value: "actor-1", Selected: 0.2}, {Value: "actor-2", Selected: 0.2}, {Value: "actor-3", Selected: 0.2}, {Value: "bob", Rest: 1}}}}},
		{"durations compare by magnitude, a float's too", []string{"duration"},
			slices.Concat(lines(25, "tool", "a", "duration", "30000000000"), lines(25, "tool", "a", "duration", "30000000001.0")), lines(50, "tool", "a", "duration", "5000000"),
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
		{"four failed", Query{}, lines(4, "tool", "b"), lines(1000, "tool", "a"), "Only 4 here failed, too few to compare", 4},
		{"the rest is another kind of work", Query{}, lines(50, "tool", "b"), lines(1000, "route", "GET /a"), "Left out: tool call, with only 0 others of its kind here to compare with. Widen the window or the filters.", maxExamples},
		{"nearly all was slow", Query{SlowerThan: 1}, lines(50, "tool", "b"), lines(4, "tool", "a"), "with only 4 others of its kind here to compare with. Widen the window or the filters, or raise slower_than.", maxExamples},
		{"four are left when a kind is out", Query{}, slices.Concat(lines(4, "route", "GET /b"), lines(50, "tool", "b")), lines(1000, "route", "GET /a"), "Widen the window or the filters. Only 4 here failed", maxExamples},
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

func TestCompare_AKindWithTooFewOthersIsLeftOutAndTheOtherStillCompared(t *testing.T) {
	calls := lines(20, "tool", "doc_get", "body", "mcp tool call")
	rest := slices.Concat(lines(4, "tool", "doc_get", "body", "mcp tool call"), lines(900, "route", "GET /a", "body", "http request"))

	got := compare(Query{}, []string{"body", "route", "tool"}, slices.Concat(calls, lines(100, "route", "GET /a", "body", "http request")), slices.Clone(rest[4:]))
	assert.Empty(t, got.Fields, "that there are calls among them is for kinds to say")
	assert.Equal(t, []string{"request", "tool call"}, []string{got.Kinds[0].Value, got.Kinds[1].Value})

	got = compare(Query{}, []string{"body", "route", "tool"}, slices.Concat(calls, lines(25, "route", "GET /a", "body", "http request"), lines(75, "route", "GET /b", "body", "http request")), rest)
	assert.Equal(t, []Outlier{{Field: "route", Score: 0.75, Values: []Share{{Value: "GET /b", Selected: 0.75}, {Value: "GET /a", Selected: 0.25, Rest: 1}}}}, got.Fields)
	assert.Contains(t, got.Note, "Left out: tool call, with only 4 others of its kind")
	assert.Equal(t, []int{100, 900}, []int{got.Selected.Covered, got.Rest.Covered})
	for _, line := range got.Examples {
		assert.Equal(t, "GET /b", line.Attrs["route"], "an example has the value that won")
	}
}

func TestCompare_ShowsNoMoreThanAReaderCanUse(t *testing.T) {
	var cols []string
	selected, rest := lines(400, "tool", "a"), lines(400, "tool", "a")
	for c := range maxOutliers + 5 {
		cols = append(cols, fmt.Sprintf("col_%d", c))
		for i := range selected {
			selected[i][cols[c]], rest[i][cols[c]] = fmt.Sprint("s", i%8), fmt.Sprint("r", i%8)
		}
	}
	got := compare(Query{}, cols, selected, rest)
	require.Len(t, got.Fields, 15)
	assert.Len(t, got.Fields[0].Values, 5)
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
	const schema = `{"schema":[{"name":"_timestamp"},{"name":"actor"},{"name":"api_token"},{"name":"body"},{"name":"duration"},{"name":"err"},{"name":"exception_message"},{"name":"exception_type"},{"name":"path"},{"name":"request_id"},{"name":"route"},{"name":"sample_rate"},{"name":"severity"},{"name":"span_id"},{"name":"stack"},{"name":"status"},{"name":"suppressed"},{"name":"tool"},{"name":"trace_id"}]}`
	hits := func(n int, line string) string { return strings.TrimSuffix(strings.Repeat(line+",", n), ",") }
	answer := func(w http.ResponseWriter, sql string) {
		found := hits(15, `{"_timestamp":1790000000000000,"severity":"ERROR","tool":"doc_get","actor":"`+session+`","trace_id":"t1","err":"token=`+session+`"}`) + "," + hits(5, `{"severity":"ERROR","route":"GET /a"}`)
		switch {
		case strings.Contains(sql, "GROUP BY"):
			found = `{"work":"request","c":90000,"weight":900000.0},{"work":"tool call","c":70,"weight":70.0},{"work":"other","c":30,"weight":99930.0}`
		case strings.Contains(sql, "count(*)"):
			found = `{"c":20}`
		case strings.Contains(sql, " END = 'tool call'"):
			found = hits(70, `{"tool":"doc_get","actor":"alice"}`)
		case strings.Contains(sql, " END = 'request'"):
			found = hits(900, `{"route":"GET /a","sample_rate":10}`)
		}
		reply(`{"hits":[` + found + `]}`)(w)
	}

	f := &fakeStore{schema: reply(schema), search: answer}
	page, err := newStore(t, f).Read(t.Context(), mustQuery(t, Params{Group: "outliers", Text: "call"}))
	require.NoError(t, err)
	const (
		filters = ` WHERE severity IN ('INFO', 'WARN', 'ERROR') AND str_match_ignore_case(body, lower('call')) AND TRY_CAST(duration AS BIGINT) IS NOT NULL AND severity `
		failed  = filters + `IN ('WARN', 'ERROR')`
		others  = filters + `NOT IN ('WARN', 'ERROR')`
		work    = `CASE WHEN tool IS NOT NULL THEN 'tool call' WHEN route IS NOT NULL THEN 'request' ELSE 'other' END`
	)
	var sent []string
	for _, req := range f.reqs {
		sent = append(sent, req.Query.SQL)
	}
	assert.Equal(t, []string{
		`SELECT count(*) AS c FROM "nexul"` + failed,
		`SELECT "_timestamp", "actor", "body", "duration", "err", "exception_message", "exception_type", "path", "request_id", "route", "sample_rate", "severity", "status", "suppressed", "tool", "trace_id" FROM "nexul"` + failed + ` ORDER BY _timestamp DESC`,
		`SELECT ` + work + ` AS work, count(*) AS c, sum(coalesce(TRY_CAST(sample_rate AS DOUBLE), 1)) AS weight FROM "nexul"` + others + ` GROUP BY ` + work,
		`SELECT "actor", "duration", "route", "tool", "sample_rate" FROM "nexul"` + others + ` AND ` + work + ` = 'request' AND md5(CAST(_timestamp AS VARCHAR)) < '028f5c28' ORDER BY _timestamp DESC`,
		`SELECT "actor", "duration", "route", "tool", "sample_rate" FROM "nexul"` + others + ` AND ` + work + ` = 'tool call' ORDER BY _timestamp DESC`,
	}, sent, "a hundredth of the requests, and still every tool call")
	assert.Equal(t, maxSample, f.reqs[3].Query.Size)

	assert.Equal(t, Coverage{Matched: 20, Covered: 20}, page.Outliers.Selected)
	assert.Equal(t, Coverage{Matched: 90100, Covered: 970}, page.Outliers.Rest)
	assert.Equal(t, []Share{{Value: "request", Selected: 0.25, Rest: 0.9}, {Value: "tool call", Selected: 0.75}}, page.Outliers.Kinds, "the mix is the window's, not the samples'")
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
	assert.Contains(t, f.reqs[3].Query.SQL, `SELECT "actor", "body", "err", "exception_message", "exception_type", "route", "severity", "status", "tool", "sample_rate" FROM "nexul" WHERE TRY_CAST(duration AS BIGINT) < 500000000 AND `,
		"what a failure is by definition can tell slow work apart")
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
