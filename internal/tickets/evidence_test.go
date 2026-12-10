package tickets

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestBuildEvidence_APassOnAnOlderDeploy_IsNeverProven: CI moved the head to ccc while the preview still ran bbb, so a
// pass recorded then sits on the head but tested code that was never deployed.
func TestBuildEvidence_APassOnAnOlderDeploy_IsNeverProven(t *testing.T) {
	links := []PRLink{{PRRef: PRRef{Owner: "acme", Repo: "app", Number: 7, SHA: "aaa"}, State: PRStateOpen}}
	checks := []PRCheck{{Owner: "acme", Repo: "app", Number: 7, State: "passing", HeadSHA: "ccc"}}
	note := EvidenceItem{Kind: EvidenceNote, Heads: []string{"ccc"}}
	tests := []struct {
		name   string
		commit string
		proven bool
	}{
		{"tested on a deploy of an older commit", "bbb", false},
		{"tested on a deploy of the head", "ccc", true},
		{"no deploy recorded", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			test := EvidenceItem{Kind: EvidenceTest, Passed: true, Heads: []string{"ccc"}, Commit: tt.commit}
			assert.Equal(t, tt.proven, buildEvidence(links, checks, []EvidenceItem{test, note}, nil).Proven)
		})
	}
}
