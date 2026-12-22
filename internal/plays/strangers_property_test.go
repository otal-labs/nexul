package plays

import (
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/otal-labs/nexul/internal/platform/fence/fencetest"
)

// TestRenderLinkBlocks_WhateverAStrangersTicketIsCalled_StandsBetweenFreshMarkers: another ticket's run names a
// stranger's ticket as its origin or a blocker, its title fenced each time.
func TestRenderLinkBlocks_WhateverAStrangersTicketIsCalled_StandsBetweenFreshMarkers(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		text := fencetest.Text(t, "title")
		mailed := LinkedTicket{Key: "ACM-1", Title: text, Mailed: true, Done: rapid.Bool().Draw(t, "done")}
		links := TicketLinks{Blockers: []LinkedTicket{{Key: "ACM-2", Title: "Ours"}, mailed}}
		if rapid.Bool().Draw(t, "origin") {
			links.Origin = &mailed
		}
		fencetest.Between(t, strings.Join(renderLinkBlocks(links), "\n\n"), text)
	})
}
