package botwebhook

import (
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/otal-labs/nexul/internal/platform/fence/fencetest"
)

// TestPayload_AnAcceptedUsername_IsOnePlainLine: whoever holds a bot's address names the post's author.
func TestPayload_AnAcceptedUsername_IsOnePlainLine(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		c, err := Payload{Content: "hi", Username: fencetest.Line(t, "username")}.check()
		if err != nil {
			t.Skip("refused")
		}
		fencetest.OneLine(t, c.username, strings.TrimSpace)
	})
}
