package workspace

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// A name in a mailed comment would otherwise put a stranger's words in that member's inbox.
func TestThreadMessage_OnlyAMembersOwnWordsTellPeople(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		kind, via string
		want      bool
	}{
		{"user", "", true},
		{"user", "T3", true},
		{"user", "email", false},
		{"external", "github", false},
		{"bot", "", false},
		{"agent", "", false},
		{"system", "", false},
	} {
		assert.Equal(t, tc.want, threadMessage{AuthorKind: tc.kind, Via: tc.via}.tells(), "%s via %q", tc.kind, tc.via)
	}
}
