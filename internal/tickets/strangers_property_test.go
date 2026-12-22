package tickets

import (
	"testing"

	"pgregory.net/rapid"

	"github.com/otal-labs/nexul/internal/platform/fence/fencetest"
)

// TestBriefReports_WhateverATestSays_StandsBetweenFreshMarkers: the code under test names its tests and writes their
// messages, so an agent reads both as a stranger's.
func TestBriefReports_WhateverATestSays_StandsBetweenFreshMarkers(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		name, message := fencetest.Text(t, "name"), fencetest.Text(t, "message")
		brief := (&Evidence{Reports: []CIReport{{Suite: "unit", Failed: 1, FailedTests: []CIFailedTest{{Name: name, Message: message}}}}}).BriefReports()
		got := brief.Reports[0].FailedTests[0]
		fencetest.Between(t, got.Name, name)
		fencetest.Between(t, got.Message, message)
	})
}
