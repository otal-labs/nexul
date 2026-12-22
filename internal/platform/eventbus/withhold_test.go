package eventbus

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestWithIDs_AddsWhatTheVersionShownLacks: a version that is no object, null included, stays as it is.
func TestWithIDs_AddsWhatTheVersionShownLacks(t *testing.T) {
	payload := json.RawMessage(`{"id":"d-1","title":"private","folder":{"id":"f-1","name":"private"}}`)
	for seen, want := range map[string]string{
		`null`:                        `null`,
		`"text"`:                      `"text"`,
		`{}`:                          `{"id":"d-1","folder":{"id":"f-1"}}`,
		`{"folder":{"parent":"p-1"}}`: `{"id":"d-1","folder":{"id":"f-1","parent":"p-1"}}`,
	} {
		assert.JSONEq(t, want, string(withIDs(json.RawMessage(seen), payload)), seen)
	}
}
