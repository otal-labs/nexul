package deploy

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/publicweb/testutil"
)

// A stack's overlapping stretches are one incident as bad as its worst, still open while any is; stretches apart are
// two; another stack's are its own; and open incidents come first.
func TestFoldIncidents(t *testing.T) {
	at := func(m int) time.Time { return time.Date(2026, 12, 1, 9, m, 0, 0, time.UTC) }
	end := func(m int) *time.Time { e := at(m); return &e }
	listed := []StatusPageStack{{StackID: "s-api", Name: "API"}, {StackID: "s-web", Name: "Web"}}
	got := foldIncidents(listed, []StatusStretch{
		{Kind: "outage", ID: "o-1", StackID: "s-api", StartedAt: at(0), EndedAt: end(10)},
		{Kind: "check", ID: "c-1", StackID: "s-api", StartedAt: at(5), EndedAt: end(20)},
		{Kind: "error_rate", ID: "e-1", StackID: "s-api", StartedAt: at(30), EndedAt: end(40)},
		{Kind: "outage", ID: "o-2", StackID: "s-web", StartedAt: at(1)},
		{Kind: "check", ID: "c-9", StackID: "s-gone", StartedAt: at(2)},
	})
	assert.Equal(t, []StatusIncident{
		{ID: "o-2", StackID: "s-web", Name: "Web", State: StatusDegraded, StartedAt: at(1)},
		{ID: "e-1", StackID: "s-api", Name: "API", State: StatusDegraded, StartedAt: at(30), EndedAt: end(40)},
		{ID: "o-1", StackID: "s-api", Name: "API", State: StatusDown, StartedAt: at(0), EndedAt: end(20)},
	}, got, "a stack no longer listed shows nothing")

	// A check that failed and recovered inside an outage still open leaves the incident degraded, not down: an open
	// incident reads only what is still open, while a past one keeps the worst it was.
	got = foldIncidents(listed[:1], []StatusStretch{
		{Kind: "outage", ID: "o-1", StackID: "s-api", StartedAt: at(0)},
		{Kind: "check", ID: "c-1", StackID: "s-api", StartedAt: at(5), EndedAt: end(20)},
	})
	assert.Equal(t, []StatusIncident{{ID: "o-1", StackID: "s-api", Name: "API", State: StatusDegraded, StartedAt: at(0)}}, got)

	// Two that start in one second are one incident of one name, whichever is read first: its note is kept under it.
	pair := []StatusStretch{{Kind: "outage", ID: "o-1", StackID: "s-api", StartedAt: at(0)}, {Kind: "check", ID: "c-1", StackID: "s-api", StartedAt: at(0)}}
	for range 2 {
		got = foldIncidents(listed[:1], pair)
		require.Len(t, got, 1)
		assert.Equal(t, "c-1", got[0].ID)
		slices.Reverse(pair)
	}
}

func TestLasted(t *testing.T) {
	assert.Equal(t, "under a minute", lasted(20*time.Second))
	assert.Equal(t, "40 min", lasted(40*time.Minute))
	assert.Equal(t, "2 h", lasted(2*time.Hour+10*time.Second))
	assert.Equal(t, "1 h 5 min", lasted(65*time.Minute))
	assert.Equal(t, "1 h", lasted(59*time.Minute+40*time.Second))
	assert.Equal(t, "2 h", lasted(time.Hour+59*time.Minute+40*time.Second))
}

func TestStatusPage_ShowsTypedTextInItsOwnDirection(t *testing.T) {
	const typed = "المتجر (EU)."
	incident := StatusIncident{Name: typed, Summary: typed}
	var page strings.Builder
	require.NoError(t, statusPageTemplate.Execute(&page, PublicStatus{Title: typed, Stacks: []PublicStatusStack{{Name: typed}}, Open: []StatusIncident{incident}, Past: []StatusIncident{incident}}))
	testutil.AssertOwnDirection(t, page.String(), typed, 6)
}
