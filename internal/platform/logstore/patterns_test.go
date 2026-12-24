package logstore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/contrib/bridges/otelslog"
	"go.opentelemetry.io/otel/attribute"
	sdklog "go.opentelemetry.io/otel/sdk/log"
)

func TestMask(t *testing.T) {
	tests := []struct{ name, in, want string }{
		{"a uuid", "deploy 0191f3a2-7c1e-7d10-9a51-0d5a3c1e9b7f failed", "deploy <id> failed"},
		{"a uuid behind a prefix", "run-0191f3a2-7c1e-7d10-9a51-0d5a3c1e9b7f: gone", "run-<id>: gone"},
		{"an email, bare and framed", "mail to alice@example.com, <bob@example.com>", "mail to <email>, <email>"},
		{"a version after an at sign is no email", "install react@19.1.0", "install react@<num>"},
		{"a url with its query", `Get "https://example.com/a?b=1": EOF at https://example.com/x.`, "Get <value>: EOF at <url>."},
		{"addresses with and without a port", "read tcp 10.0.0.1:41234->[::1]:443: 10.0.0.2 reset", "read tcp <ip>-><ip>: <ip> reset"},
		{"a hex literal", "panic at 0x7ffee4", "panic at <hex>"},
		{"a long mixed id", "commit 9f86d081884c7d65 lost", "commit <id> lost"},
		{"numbers with a unit", "took 3012ms, 1h30m15s at 45% of 1.5GB", "took <num>, <num> at <num>% of <num>"},
		{"a time", "since 2026-12-24T10:00:00Z", "since <time>"},
		{"quotes hold spaces, single ones do not", `stack "acme shop" and 'api' can't start, won't stop`, "stack <value> and <value> can't start, won't stop"},
		{"an escaped quote does not close", `name "a \"b\" c" taken`, "name <value> taken"},
		{"a quote never closed stays", `bad " at end`, `bad " at end`},
		{"the value side of a pair", `retry key=abc url="a b" (n=3)`, "retry key=<value> url=<value> (n=<value>)"},
		{"the names in an object stay", `sent {"code":5, "0191f3a2-7c1e-7d10-9a51-0d5a3c1e9b7f": "x"}`, `sent {"code":<num>, "<id>": <value>}`},
		{"a path keeps its names", "GET /orders/9f86d081884c7d65/items", "GET /orders/<id>/items"},
		{"words with a digit stay", "utf8 s3 v2 sha256 http2 größe", "utf8 s3 v2 sha256 http2 größe"},
		{"a redacted secret is one word", "used [redacted token] and [masked secret]", "used <secret> and <secret>"},
		{"only the first line", "\npanic: boom\n goroutine 12", "panic: boom"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, strings.Join(mask(tt.in), " "))
		})
	}
}

// counted is one row of the grouped search.
func counted(n, body, errText string) map[string]any {
	return map[string]any{"body": body, "severity": "WARN", "error": errText, "c": json.Number(n), "first_seen": json.Number("1790000000000000"), "last_seen": json.Number("1790000000000000")}
}

func grouped(t *testing.T, rows []map[string]any) []Pattern {
	t.Helper()
	patterns, _, err := patternsOf(t.Context(), rows)
	require.NoError(t, err)
	return patterns
}

func TestPatternsOf_Merging(t *testing.T) {
	from := func(source, level string, row map[string]any) map[string]any {
		row["source"], row["severity"] = source, level
		return row
	}
	tests := []struct {
		name string
		rows []map[string]any
		want []string
	}{
		{"one word apart, seeded by the most frequent", []map[string]any{counted("1", "pull image web failed", ""), counted("5", "pull image api failed", "")}, []string{"6 pull image <*> failed"}},
		{"a merge never widens past 60%", []map[string]any{counted("9", "a b c d e", ""), counted("8", "a b c d x", ""), counted("7", "a b c x e", ""), counted("6", "a b x d e", "")},
			[]string{"24 a b c <*> <*>", "6 a b x d e"}},
		{"under 60% alike", []map[string]any{counted("2", "backup done", ""), counted("1", "backup failed", "")}, []string{"2 backup done", "1 backup failed"}},
		{"another word count", []map[string]any{counted("2", "stack went down", ""), counted("1", "stack went down again", "")}, []string{"2 stack went down", "1 stack went down again"}},
		{"another first word", []map[string]any{counted("2", "start stack on host", ""), counted("1", "stop stack on host", "")}, []string{"2 start stack on host", "1 stop stack on host"}},
		{"values alone", []map[string]any{counted("2", "12 10.0.0.1 7", ""), counted("1", "12 9f86d081884c7d65 7", "")}, []string{"2 <num> <ip> <num>", "1 <num> <id> <num>"}},
		{"another level", []map[string]any{from("", "ERROR", counted("2", "disk is full", "")), from("", "WARN", counted("1", "disk is full", ""))}, []string{"2 disk is full", "1 disk is full"}},
		{"another source", []map[string]any{from("web", "WARN", counted("2", "socket closed", "")), from("", "WARN", counted("1", "socket closed", ""))}, []string{"2 socket closed", "1 socket closed"}},
		{"another error under a long equal message", []map[string]any{counted("2", "the nightly copy to the bucket did not finish", "access denied"), counted("1", "the nightly copy to the bucket did not finish", "connection refused")},
			[]string{"2 the nightly copy to the bucket did not finish | access denied", "1 the nightly copy to the bucket did not finish | connection refused"}},
		{"another error of the same shape", []map[string]any{counted("2", "backup did not finish", "open bucket: access denied"), counted("1", "backup did not finish", "open volume: disk full")},
			[]string{"2 backup did not finish | open bucket: access denied", "1 backup did not finish | open volume: disk full"}},
		{"objects with other names", []map[string]any{counted("2", `{"event":"login","ok":true}`, ""), counted("1", `{"disk":"full","ok":true}`, "")},
			[]string{`2 {"event":<value>,"ok":true}`, `1 {"disk":<value>,"ok":true}`}},
		{"errors that differ in an id", []map[string]any{counted("2", "call failed", "get ticket 9f86d081884c7d65: not found"), counted("1", "call failed", "get ticket 1a86d081884c7d65: not found")},
			[]string{"3 call failed | get ticket <id>: not found"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			patterns := grouped(t, tt.rows)
			var got []string
			for _, p := range patterns {
				line := fmt.Sprintf("%d %s", p.Count, p.Pattern)
				if p.Error != "" {
					line += " | " + p.Error
				}
				got = append(got, line)
			}
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestPatternsOf_TextFindsEveryLineCounted(t *testing.T) {
	tests := []struct {
		name   string
		bodies []string
		want   string
	}{
		{"the longest stretch between masks", []string{"pull 12 of image api failed", "pull 13 of image web failed"}, "of image"},
		{"no word of its own", []string{"9f86d081884c7d65 12"}, ""},
		{"no stretch a filter would refuse", []string{`read C:\acme data	of the site`}, "of the site"},
		{"cut to what the filter takes", []string{strings.Repeat("é", maxValueLen)}, strings.Repeat("é", maxValueLen/2)},
		{"redaction rewrote the message, so nothing it left is offered", []string{`{"ok":  true, "token": "abcdefgh1"}`}, ""},
		{"nor when it rewrote one of two", []string{`{"ok":true,"token":"abcdefgh1"}`, `{"ok":  true, "token": "abcdefgh1"}`}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var rows []map[string]any
			for _, b := range tt.bodies {
				rows = append(rows, counted("1", b, ""))
			}
			patterns := grouped(t, rows)
			require.Len(t, patterns, 1)
			got := patterns[0].Text
			assert.Equal(t, tt.want, got)
			require.NoError(t, checkValue("text", got))
			for _, b := range tt.bodies {
				assert.Contains(t, b, got)
			}
		})
	}
}

func TestPatternsOf_ComparingLongTextsAllocatesNothing(t *testing.T) {
	// Two thirds of the words are equal and none of those is a real one, so every pair is read to its end and none merges.
	allocated := func(n int) float64 {
		rows := make([]map[string]any, n)
		for i := range rows {
			own := string([]rune{'w', 'a' + rune(i%26), 'a' + rune(i/26), ' '})
			rows[i] = counted("1", strings.Repeat("- ", 60)+strings.Repeat(own, 30), "")
		}
		return testing.AllocsPerRun(1, func() { require.Len(t, grouped(t, rows), n) })
	}
	assert.Less(t, allocated(200), 40*allocated(10), "20 times the lines cost about 20 times as much, not 400")
}

func TestPatternsOf_StopsWhenTheCallerHasLeft(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, _, err := patternsOf(ctx, []map[string]any{counted("1", "disk is full", "")})
	require.ErrorIs(t, err, context.Canceled)
}

// recorded is the column names of the last record, as OpenObserve writes them.
type recorded map[string]any

func (r recorded) Export(_ context.Context, records []sdklog.Record) error {
	for _, rec := range records {
		rec.WalkAttributes(func(kv attribute.KeyValue) bool {
			r[strings.ReplaceAll(string(kv.Key), ".", "_")] = kv.Value.AsString()
			return true
		})
	}
	return nil
}
func (recorded) Shutdown(context.Context) error   { return nil }
func (recorded) ForceFlush(context.Context) error { return nil }

func TestPatternsOf_FindsTheErrorWhereTheLogBridgePutsIt(t *testing.T) {
	for _, cause := range []any{errors.New("disk is full"), "disk is full"} {
		row := recorded(counted("1", "webhook relay flush", ""))
		delete(row, "error")
		bridge := otelslog.NewHandler("nexul", otelslog.WithLoggerProvider(sdklog.NewLoggerProvider(sdklog.WithProcessor(sdklog.NewSimpleProcessor(row)))))
		slog.New(bridge).Error("webhook relay flush", "err", cause)
		assert.Equal(t, "disk is full", grouped(t, []map[string]any{row})[0].Error, "%T", cause)
	}
}

func TestReader_Read_Patterns(t *testing.T) {
	session := "ses_" + strings.Repeat("a1", 25)
	f := &fakeStore{
		schema: reply(fullSchema),
		search: func(w http.ResponseWriter, sql string) {
			if !strings.Contains(sql, "GROUP BY") {
				reply(`{"hits":[{"c":5000}]}`)(w)
				return
			}
			reply(`{"hits":[
				{"body":"mcp tool call failed","severity":"ERROR","error":"get ticket 12: gone","c":4000,"first_seen":1790000000000005,"last_seen":1790000000000007},
				{"body":"signed in with ` + session + ` from 10.0.0.1","severity":"INFO","source":"web","error":"token=\"` + session + `\"","c":150,"first_seen":1790000000000001,"last_seen":1790000000000002},
				{"body":"mcp tool call failed","severity":"ERROR","error":"get ticket 7: gone","c":50,"first_seen":1790000000000001,"last_seen":1790000000000009}]}`)(w)
		},
	}
	r := newStore(t, f)
	page, err := r.Read(t.Context(), mustQuery(t, Params{Group: "patterns", Text: "it's", Limit: 1}))
	require.NoError(t, err)

	require.Len(t, f.reqs, 2, "a count and one grouped search, however many lines match")
	assert.Equal(t, `SELECT "body", "severity", "source", "error", count(*) AS c, min(_timestamp) AS first_seen, max(_timestamp) AS last_seen FROM "nexul"`+
		` WHERE severity IN ('INFO', 'WARN', 'ERROR') AND str_match_ignore_case(body, lower('it''s')) GROUP BY "body", "severity", "source", "error" ORDER BY c DESC, last_seen DESC`,
		f.reqs[1].Query.SQL, "the err column is not in the schema, so it is not named")
	assert.Equal(t, 0, f.reqs[1].Query.From)
	assert.Equal(t, maxDistinct, f.reqs[1].Query.Size)

	assert.Equal(t, []Pattern{{
		Pattern: "mcp tool call failed", Error: "get ticket <num>: gone", Count: 4050, Level: "error", Source: "server",
		FirstSeen: time.UnixMicro(1790000000000001).UTC(), LastSeen: time.UnixMicro(1790000000000009).UTC(),
		Example: "mcp tool call failed", ExampleError: "get ticket 12: gone", Text: "mcp tool call failed",
	}}, page.Patterns)
	assert.Equal(t, &Coverage{Matched: 5000, Covered: 4200}, page.Lines, "800 lines are past the limit, and the answer says so")
	assert.Equal(t, 2, page.Total)
	assert.True(t, page.HasMore)
	assert.Equal(t, 1, page.NextOffset)

	page, err = r.Read(t.Context(), mustQuery(t, Params{Group: "patterns", Offset: page.NextOffset}))
	require.NoError(t, err)
	require.Len(t, page.Patterns, 1)
	assert.Equal(t, "signed in with <secret> from <ip>", page.Patterns[0].Pattern)
	assert.False(t, page.HasMore)
	raw, err := json.Marshal(page)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), session[:12], "no field carries any of the token")
}

func TestReader_Read_NoPatternsIsAnEmptyListAndAPlainReadHasNone(t *testing.T) {
	read := func(p Params) string {
		page, err := newStore(t, &fakeStore{schema: reply(`{"schema":[]}`)}).Read(t.Context(), mustQuery(t, p))
		require.NoError(t, err)
		raw, err := json.Marshal(page)
		require.NoError(t, err)
		return string(raw)
	}
	assert.Equal(t, `{"items":[],"total":0,"has_more":false,"until":"2026-09-25T12:00:00Z"}`, read(Params{}))
	assert.Equal(t, `{"items":[],"total":0,"has_more":false,"until":"2026-09-25T12:00:00Z","patterns":[],"lines":{"matched":0,"covered":0}}`, read(Params{Group: "patterns"}))
}
