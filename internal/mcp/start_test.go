package mcp

import (
	"log/slog"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/platform/ratelimit"
)

// Building a server walks every tool's schema several times over. Four of them, one per toolset, were most of what a start
// spent on the tools, and in the tests of server/cmd, which start one each, up to a second apiece under -race.
func TestHandler_BuildsNoServerBeforeACallAsksForIt(t *testing.T) {
	s := server{tools: surface(), instructions: instructions}
	allocs := testing.AllocsPerRun(1, func() { s.handler(nil) })
	assert.Less(t, allocs, float64(len(s.tools)))
}

// A schema the SDK refuses panics, which a start no longer meets.
func TestSDKServer_TakesTheToolsOfEveryToolset(t *testing.T) {
	s := server{tools: surface(), instructions: instructions}
	for _, toolset := range append([]mcptool.Toolset{closedToolset}, mcptool.Toolsets...) {
		assert.NotPanics(t, func() { s.sdkServer(toolset, ratelimit.NewKeyed(callsPerSecond, callBurst, 0), slog.Default()) }, toolset)
	}
}
