package main

import (
	"bufio"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const liveSettingsFile = "testdata/live_settings.txt"

// openSettings is how many settings predate the ledger with no frame; it only goes down, as each gets one.
const openSettings = 11

// TestLiveSettings_EverySettingNamesItsFrame fails when a route a client reads with GET and replaces with PUT has no row
// in the ledger, or names a topic no open client hears, so a new setting cannot leave other tabs and phones stale.
func TestLiveSettings_EverySettingNamesItsFrame(t *testing.T) {
	t.Parallel()
	c, _ := newPrivacyCast(t)
	served := allRoutes(t, c.h)
	settings := map[string]bool{}
	for _, route := range served {
		if path, ok := strings.CutPrefix(route, "PUT "); ok && slices.Contains(served, "GET "+path) {
			settings[route] = true
		}
	}
	require.Greater(t, len(settings), 20, "the routes came from the real router")

	f, err := os.Open(liveSettingsFile)
	require.NoError(t, err)
	defer func() { _ = f.Close() }() //nolint:errcheck // read-only
	rows, open := map[string]bool{}, 0
	for s := bufio.NewScanner(f); s.Scan(); {
		line := strings.TrimSpace(s.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		require.GreaterOrEqual(t, len(fields), 3, "%s: %q needs PUT /path <topic>", liveSettingsFile, line)
		route := fields[0] + " " + fields[1]
		assert.False(t, rows[route], "%s has two rows", route)
		rows[route] = true
		assert.True(t, settings[route], "%s is no longer a PUT with a GET beside it; delete its row from %s", route, liveSettingsFile)
		switch topic := fields[2]; topic {
		case "open":
			open++
		case "none":
			assert.Greater(t, len(fields), 3, "%s is none without a why", route)
		default:
			_, live := liveRules[topic]
			assert.True(t, live || slices.Contains(directLiveTopics, topic), "%s names %s, which reaches no open client; give it a rule in live_audience.go", route, topic)
		}
	}
	for route := range settings {
		assert.True(t, rows[route], "%s is a setting with no row in %s: publish an event naming it from the use-case, give it a live rule and a client follower, then add `%s <topic>`", route, liveSettingsFile, route)
	}
	assert.Equal(t, openSettings, open, "a new setting is never open; when one gets its frame, lower openSettings to match")
}
