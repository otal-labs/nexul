//go:build !race

// Left to the merge gate with read_cost_test.go, whose server it asks.

package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// tableEnds is how a table's growth ends, by testdata/table_growth.txt.
type tableEnds struct{ how, why string }

func readTableGrowth(t *testing.T) map[string]tableEnds {
	t.Helper()
	raw, err := os.ReadFile("testdata/table_growth.txt")
	require.NoError(t, err)
	out := map[string]tableEnds{}
	for line := range strings.Lines(string(raw)) {
		if strings.HasPrefix(line, "#") {
			continue
		}
		entry, why, ok := strings.Cut(strings.TrimSpace(line), " # ")
		f := strings.Fields(entry)
		require.Truef(t, ok && len(f) == 2 && why != "", "%q is not a table, how it ends and # why", line)
		out[f[0]] = tableEnds{f[1], why}
	}
	return out
}

// longAgo is older than any retention, the audit setting's 1,095 days included.
const longAgo = 4 * 365 * 24 * time.Hour

// TestTables_EachSaysHowItsGrowthEnds holds testdata/table_growth.txt to the schema and to what the server does: every
// table is listed, one the server fills loses its old rows to the sweeps or to the query it names, and one that keeps
// them says so.
func TestTables_EachSaysHowItsGrowthEnds(t *testing.T) {
	t.Parallel()
	listed := readTableGrowth(t)
	p := costedServer(t)
	g := p.g
	// A sweep keeps an event that is not sent yet, and so would each clone of one.
	require.Eventually(t, func() bool { return len(g.query(`SELECT 1 FROM outbox WHERE published = 0`)) == 0 }, loopWait, 5*time.Millisecond, "the relay sends what the setup wrote")
	g.grow(5)
	deletes := deletesByQuery(t)

	var swept []*grownTable
	for _, tbl := range g.tables {
		ends, ok := listed[tbl.name]
		delete(listed, tbl.name)
		assert.Truef(t, ok, "%s is not in testdata/table_growth.txt: say how its rows end", tbl.name)
		assert.Equalf(t, strings.Contains(tbl.ddl, oneRowOnly), ends.how == "one", "%s holds one row for good", tbl.name)
		if query, ok := strings.CutPrefix(ends.how, "deleted:"); ok {
			assert.Containsf(t, deletes[query], tbl.name, "%s: %s deletes no row of it", tbl.name, query)
		}
		if ends.how == "swept" {
			g.age(tbl)
			swept = append(swept, tbl)
		}
	}
	assert.Empty(t, listed, "a line outlived its table")

	ctx := t.Context()
	_, err := p.f.svc.integrationsSvc.PurgeAudit(ctx, nil)
	require.NoError(t, err)
	_, err = p.f.svc.integrationsSvc.PurgeEvents(ctx)
	require.NoError(t, err)
	_, err = p.f.svc.automationRunsSvc.Cleanup(ctx, 30*24*time.Hour)
	require.NoError(t, err)
	_, _, err = p.f.svc.notifSvc.CleanupExpired(ctx)
	require.NoError(t, err)
	_, err = p.f.svc.notifSvc.CleanupDestinationSends(ctx)
	require.NoError(t, err)
	for _, tbl := range swept {
		assert.Zerof(t, g.aged(tbl), "%s keeps rows four years old after every sweep", tbl.name)
	}
}

// deletesByQuery is the tables each named query the store runs deletes from.
func deletesByQuery(t *testing.T) map[string][]string {
	t.Helper()
	calls := sourceOf(t, "../../internal/platform/storage/*_repo.go")
	from := regexp.MustCompile(`DELETE FROM (\w+)`)
	out := map[string][]string{}
	for _, query := range strings.Split(sourceOf(t, "../../internal/platform/storage/queries/*.sql"), "-- name: ")[1:] {
		name := strings.Fields(query)[0]
		if !strings.Contains(calls, "."+name+"(") {
			continue
		}
		for _, m := range from.FindAllStringSubmatch(query, -1) {
			out[name] = append(out[name], m[1])
		}
	}
	return out
}

func sourceOf(t *testing.T, pattern string) string {
	t.Helper()
	files, err := filepath.Glob(pattern)
	require.NoError(t, err)
	require.NotEmpty(t, files)
	var out strings.Builder
	for _, file := range files {
		raw, err := os.ReadFile(file)
		require.NoError(t, err)
		out.Write(raw)
	}
	return out.String()
}

// clock is the column that says how old a row of tbl is, and a time long ago in its unit.
func (tbl *grownTable) clock() (column string, old int64) {
	then := time.Now().Add(-longAgo)
	for _, name := range []string{"created_at", "processed_at", "started_at", "updated_at", "last_seen", "last_seen_at", "at"} {
		if tbl.col(name) != nil {
			return name, then.Unix()
		}
	}
	return "ts", then.UnixMilli()
}

// age makes every row of tbl one from long ago, in every time it holds.
func (g *tableGrower) age(tbl *grownTable) {
	column, old := tbl.clock()
	set := []string{fmt.Sprintf(`"%s" = %d`, column, old)}
	for _, c := range tbl.cols {
		if strings.HasSuffix(c.name, "_at") && c.name != column {
			set = append(set, fmt.Sprintf(`"%s" = CASE WHEN "%s" > 0 THEN %d ELSE "%s" END`, c.name, c.name, old, c.name))
		}
	}
	g.exec(fmt.Sprintf(`UPDATE "%s" SET %s`, tbl.name, strings.Join(set, ", ")))
	require.NotZerof(g.t, g.aged(tbl), "%s has no row to sweep", tbl.name)
}

// aged is how many rows of tbl are still from long ago.
func (g *tableGrower) aged(tbl *grownTable) int {
	column, old := tbl.clock()
	return len(g.query(fmt.Sprintf(`SELECT 1 FROM "%s" WHERE "%s" <= %d`, tbl.name, column, old)))
}

// hugeLimit is what no list needs: a page size a caller sends in the hope of everything.
const hugeLimit = 1_000_000

// TestReads_AHugeLimitReachesNoStatement asks every GET route and every read-only tool that takes a size for a million:
// the database is never asked for it, so one call reads one page however much the caller wants.
func TestReads_AHugeLimitReachesNoStatement(t *testing.T) {
	t.Parallel()
	listed := readCostLines(t)
	p := costedServer(t)
	g := p.g
	g.grow(2)
	ask := func(read string, send func() int) {
		p.st.Reset()
		if send() != http.StatusOK {
			return
		}
		for _, call := range p.st.Calls() {
			for _, arg := range call.Args {
				if n, ok := arg.(int64); ok {
					assert.Falsef(t, n >= hugeLimit && n <= hugeLimit+1, "%s passes the limit it is sent to the database: clamp it with paging.Window.Clamped\n%s", read, call.Text)
				}
			}
		}
	}
	asked := 0
	for _, read := range parityRoutes(t, http.MethodGet) {
		if listed[read].cost == "uncalled" {
			continue
		}
		path := g.request(strings.TrimPrefix(read, "GET "))
		route, query, _ := strings.Cut(path, "?")
		values, err := url.ParseQuery(query)
		require.NoError(t, err)
		values.Set("limit", strconv.Itoa(hugeLimit))
		ask(read, func() int {
			return callAPI(t, p.h, http.MethodGet, route+"?"+values.Encode(), p.tokens[uOwner], "").Code
		})
	}
	for tool, sizes := range toolSizes(t, p.h, p.tokens[uOwner]) {
		if listed["tool "+tool].cost == "uncalled" {
			continue
		}
		for _, name := range []string{tool, tool + ":id"} {
			args := map[string]any{}
			require.NoError(t, json.Unmarshal([]byte(g.fill(cmp.Or(toolArgs[name], "{}"))), &args))
			for _, size := range sizes {
				args[size] = hugeLimit
			}
			body, err := json.Marshal(args)
			require.NoError(t, err)
			asked++
			require.NoError(t, p.calls[uOwner].Wait(t.Context()))
			ask("tool "+name, func() int { return callMCP(t, p.h, p.tokens[uOwner], "tools/call", tool, string(body)).Code })
		}
	}
	assert.Greater(t, asked, 30, "the tools that take a size are asked")
}

// notSizes are the whole numbers that name a place or a version, not how much to read.
var notSizes = []string{"offset", "version", "number"}

// toolSizes is every size each read-only tool takes.
func toolSizes(t *testing.T, h http.Handler, token string) map[string][]string {
	t.Helper()
	var out struct {
		Result struct {
			Tools []struct {
				Name        string `json:"name"`
				InputSchema struct {
					Properties map[string]struct{ Type any }
				} `json:"inputSchema"`
				Annotations struct {
					ReadOnly bool `json:"readOnlyHint"`
				} `json:"annotations"`
			} `json:"tools"`
		} `json:"result"`
	}
	rec := callMCP(t, h, token, "tools/list", "", "{}")
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out), rec.Body.String())
	sizes := map[string][]string{}
	for _, tool := range out.Result.Tools {
		for name, prop := range tool.InputSchema.Properties {
			if tool.Annotations.ReadOnly && !slices.Contains(notSizes, name) && strings.Contains(fmt.Sprint(prop.Type), "integer") {
				sizes[tool.Name] = append(sizes[tool.Name], name)
			}
		}
	}
	return sizes
}
