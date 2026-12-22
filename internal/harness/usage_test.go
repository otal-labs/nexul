package harness

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestUsageWindowSpentFor_AModelsLimitCountsForThatModelAlone(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	later := now.Add(time.Hour)
	for _, tt := range []struct {
		window, slug string
		want         bool
	}{
		{"", "any-model", true},
		{"", "", true},
		{"Sonnet", "claude-sonnet-5", true},
		{"Sonnet 5", "claude-sonnet-5", true},
		{"Sonnet 5", "claude-sonnet-5[1m]", true},
		{"Sonnet 5", "claude-sonnet-5-6", false},
		{"Sonnet 5.6", "claude-sonnet-5-6", true},
		{"Go", "google/gemini-3", false},
		{"Sonnet", "claude-opus-5", false},
		{"Sonnet", "", false},
	} {
		w := UsageWindow{UsedPercent: 100, ResetsAt: &later, Model: tt.window}
		assert.Equal(t, tt.want, w.SpentFor(tt.slug, now), "%q on %q", tt.window, tt.slug)
	}
	assert.False(t, UsageWindow{UsedPercent: 100, ResetsAt: &later, ShownOnly: true}.SpentFor("any-model", now))
}
