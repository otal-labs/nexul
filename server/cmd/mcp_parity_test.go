package main

import (
	"bufio"
	"cmp"
	"flag"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var updateMCPParity = flag.Bool("update-mcp-parity", false, "add a row for every new route as unclassified and drop rows of routes gone")

const mcpParityFile = "testdata/mcp_parity.txt"

// legacyRows is how many routes predate the ledger unanswered; it only goes down, as each is classified.
const legacyRows = 354

// mcpParityChoices is what every failure below tells the builder of a new route.
const mcpParityChoices = "give it one of: `tool <name>` (the MCP tool that does the same, extending an existing tool before adding one), " +
	"`session <why>` (a person's decision, which only their own device may take, ADR 0309) or `browser <why>` (a download, a socket, a sign-in); " +
	"`legacy` is the closed baseline and takes no new row. The classes are defined at the top of server/cmd/" + mcpParityFile +
	"; `make mcp-parity` adds new routes as unclassified"

type parityRow struct{ route, class, detail string }

// readLedger reads a route ledger: its leading comment block, and one row per route.
func readLedger(t *testing.T, file string) (header []string, rows []parityRow) {
	t.Helper()
	f, err := os.Open(file) //nolint:gosec // a ledger under testdata
	require.NoError(t, err)
	defer func() { _ = f.Close() }() //nolint:errcheck // read-only
	for s := bufio.NewScanner(f); s.Scan(); {
		line := strings.TrimSpace(s.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			if rows == nil {
				header = append(header, s.Text())
			}
			continue
		}
		fields := strings.Fields(line)
		require.GreaterOrEqual(t, len(fields), 3, "%s: %q needs METHOD /path class", file, line)
		rows = append(rows, parityRow{route: fields[0] + " " + fields[1], class: fields[2], detail: strings.Join(fields[3:], " ")})
	}
	return header, rows
}

// TestMCPParity_EveryRouteSaysHowAnAgentDoesIt fails when an API route has no row, a row names a tool that is not
// registered, or a new route is left unclassified, so a capability the browser has and agents don't is a choice.
func TestMCPParity_EveryRouteSaysHowAnAgentDoesIt(t *testing.T) {
	t.Parallel()
	c, _ := newPrivacyCast(t)
	served := allRoutes(t, c.h)
	header, rows := readLedger(t, mcpParityFile)
	if *updateMCPParity {
		writeLedger(t, mcpParityFile, header, rows, served)
		_, rows = readLedger(t, mcpParityFile)
	}

	tools := toolProperties(t, c.h, c.owner)
	require.Greater(t, len(tools), 100, "tools/list came from the real registry")
	byRoute := map[string]parityRow{}
	legacy := 0
	for _, row := range rows {
		_, dup := byRoute[row.route]
		assert.False(t, dup, "%s has two rows in %s", row.route, mcpParityFile)
		byRoute[row.route] = row
		switch row.class {
		case "tool":
			_, ok := tools[row.detail]
			assert.True(t, ok, "%s names tool %q, which tools/list does not have; %s", row.route, row.detail, mcpParityChoices)
		case "session", "browser":
			assert.NotEmpty(t, row.detail, "%s is %s without a why; %s", row.route, row.class, mcpParityChoices)
		case "legacy":
			legacy++
		case "unclassified":
			t.Errorf("%s is unclassified; %s", row.route, mcpParityChoices)
		default:
			t.Errorf("%s has unknown class %q; %s", row.route, row.class, mcpParityChoices)
		}
	}
	isServed := map[string]bool{}
	for _, route := range served {
		isServed[route] = true
		_, ok := byRoute[route]
		assert.True(t, ok, "%s has no row in %s; %s", route, mcpParityFile, mcpParityChoices)
	}
	for route := range byRoute {
		assert.True(t, isServed[route], "%s is no longer served; delete its row from %s", route, mcpParityFile)
	}
	assert.Equal(t, legacyRows, legacy, "a new route is never legacy (%s); when you classify a legacy row, lower legacyRows to match", mcpParityChoices)
}

// writeLedger rewrites the ledger with a row per served route: kept rows as they are, new routes unclassified.
func writeLedger(t *testing.T, file string, header []string, rows []parityRow, served []string) {
	t.Helper()
	kept := map[string]parityRow{}
	for _, row := range rows {
		kept[row.route] = row
	}
	out := slices.Clone(header)
	routes := slices.Clone(served)
	slices.SortFunc(routes, func(a, b string) int {
		am, ap, _ := strings.Cut(a, " ")
		bm, bp, _ := strings.Cut(b, " ")
		return cmp.Or(cmp.Compare(ap, bp), cmp.Compare(am, bm))
	})
	for _, route := range routes {
		row, ok := kept[route]
		if !ok {
			row = parityRow{route: route, class: "unclassified"}
		}
		out = append(out, strings.TrimSpace(row.route+" "+row.class+" "+row.detail))
	}
	require.NoError(t, os.WriteFile(file, []byte(strings.Join(out, "\n")+"\n"), 0o600))
}
