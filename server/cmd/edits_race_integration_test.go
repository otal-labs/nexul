package main

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestEdits_TwoAgentsEditingOneDocOrMemoryAtOnceBothLand: two doc_update, memory_update or ticket_update calls with edits to different
// words, sent at the same moment, each answer saved, so each edit must be in the text afterwards.
func TestEdits_TwoAgentsEditingOneDocOrMemoryAtOnceBothLand(t *testing.T) {
	t.Parallel()
	h, store, svc := newRouter(t)
	_, owner := signedInOwner(t, store, svc)
	call := func(tool, args string) (string, bool) {
		for {
			text, failed := toolText(t, h, owner, tool, args)
			if !strings.HasPrefix(text, "Too many tool calls") {
				return text, failed
			}
			time.Sleep(200 * time.Millisecond)
		}
	}
	field := func(tool, args, name string) string {
		text, failed := call(tool, args)
		require.False(t, failed, text)
		var out map[string]any
		require.NoError(t, json.Unmarshal([]byte(text), &out), text)
		return out[name].(string)
	}
	kinds := []struct{ create, createArgs, update, get string }{
		{"doc_create", `{"project_id":"project-general","title":"Race","body":"alpha beta"}`, "doc_update", "doc_get"},
		{"memory_create", `{"project_id":"project-general","title":"Race","when_to_use":"always","body":"alpha beta"}`, "memory_update", "memory_get"},
		{"ticket_create", `{"project_id":"project-general","title":"Race","body":"alpha beta"}`, "ticket_update", "ticket_get"},
	}
	for _, k := range kinds {
		for range 10 {
			id := field(k.create, k.createArgs, "id")
			var wg sync.WaitGroup
			for _, edit := range []string{`{"find":"alpha","replace":"ALPHA"}`, `{"find":"beta","replace":"BETA"}`} {
				wg.Go(func() {
					text, failed := call(k.update, `{"id":"`+id+`","edits":[`+edit+`]}`)
					assert.False(t, failed, text)
				})
			}
			wg.Wait()
			got := field(k.get, `{"id":"`+id+`"}`, "body")
			require.Equal(t, "ALPHA BETA", strings.TrimSpace(got), "%s: an edit answered as saved was overwritten by the other", k.update)
		}
	}
}
