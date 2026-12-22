package main

import (
	"cmp"
	"flag"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var updateLiveWrites = flag.Bool("update-live-writes", false, "add a row for every new writing route as unclassified and drop rows of routes gone")

const liveWritesFile = "testdata/live_writes.txt"

// liveGaps is how many writing routes leave another open page old; it only goes down, as each gets its event.
const liveGaps = 101

const liveWritesChoices = "give it `live <topic>...` (the frame the write sends; add an event if it has none) or " +
	"`silent <why>` (nothing an open page shows changes); the classes are defined at the top of server/cmd/" + liveWritesFile

// TestLiveWrites_EveryWritingRouteNamesAFrameOrSaysWhyNot fails when a writing route has no row, names a topic no rule
// pushes, or is left unclassified, so a change other open pages never hear of is a choice.
func TestLiveWrites_EveryWritingRouteNamesAFrameOrSaysWhyNot(t *testing.T) {
	t.Parallel()
	served := writingRoutes(t)
	require.Greater(t, len(served), 200, "the route table came from the real router")
	header, rows := readLedger(t, liveWritesFile)
	if *updateLiveWrites {
		writeLedger(t, liveWritesFile, header, rows, served)
		_, rows = readLedger(t, liveWritesFile)
	}
	named := map[string]bool{}
	gaps := 0
	for _, row := range rows {
		assert.False(t, named[row.route], "%s has two rows in %s", row.route, liveWritesFile)
		named[row.route] = true
		assert.True(t, slices.Contains(served, row.route), "%s is no longer served; delete its row from %s", row.route, liveWritesFile)
		switch row.class {
		case "live":
			topics := strings.Fields(row.detail)
			assert.NotEmpty(t, topics, "%s is live without a topic; %s", row.route, liveWritesChoices)
			for _, topic := range topics {
				assert.Contains(t, liveRules, topic, "%s names %q, which no live rule pushes; %s", row.route, topic, liveWritesChoices)
			}
		case "silent", "gap":
			assert.NotEmpty(t, row.detail, "%s is %s without a why; %s", row.route, row.class, liveWritesChoices)
			if row.class == "gap" {
				gaps++
			}
		default:
			t.Errorf("%s is %s; %s", row.route, cmp.Or(row.class, "unclassified"), liveWritesChoices)
		}
	}
	for _, route := range served {
		assert.True(t, named[route], "%s has no row in %s; %s", route, liveWritesFile, liveWritesChoices)
	}
	assert.Equal(t, liveGaps, gaps, "a new route is never a gap (%s); when an event closes one, lower liveGaps to match", liveWritesChoices)
}
