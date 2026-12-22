package automations

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"

	"github.com/otal-labs/nexul/internal/platform/fence/fencetest"
)

// TestFencedRun_WhateverTheCodeWrites_StandsBetweenFreshMarkers: an automation's logs, errors and step results can
// repeat anything it read, so an agent reads each as output.
func TestFencedRun_WhateverTheCodeWrites_StandsBetweenFreshMarkers(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		text := fencetest.Text(t, "text")
		result, err := json.Marshal(text)
		require.NoError(t, err)
		run := fencedRun(&Run{Logs: text, Error: text, Steps: []Step{{Error: text, Result: result}}})
		var shown string
		require.NoError(t, json.Unmarshal(run.Steps[0].Result, &shown))
		fencetest.Between(t, shown, string(result))
		for _, out := range []string{run.Logs, run.Error, run.Steps[0].Error} {
			fencetest.Between(t, out, text)
		}
	})
}
