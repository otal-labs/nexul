package main

import (
	"fmt"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestStackUpdate_VariablesSetAtTheSameMomentAllStay: an agent sends several calls at once, each answers as saved, so each
// variable must be there afterwards, and so must the ones it named none of.
func TestStackUpdate_VariablesSetAtTheSameMomentAllStay(t *testing.T) {
	t.Parallel()
	h, store, svc := newRouter(t)
	_, owner := signedInOwner(t, store, svc)
	statusStacks(t, store)
	text, failed := toolText(t, h, owner, "stack_update", `{"id":"stack-site","env":{"set":{"KEPT":"from before"}}}`)
	require.False(t, failed, text)
	const calls = 8
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range calls {
		wg.Go(func() {
			<-start
			text, failed := toolText(t, h, owner, "stack_update", fmt.Sprintf(`{"id":"stack-site","env":{"set":{"KEY_%d":"value"}}}`, i))
			assert.False(t, failed, text)
		})
	}
	close(start)
	wg.Wait()
	stack, err := store.Stacks.GetByID(t.Context(), "stack-site")
	require.NoError(t, err)
	assert.Equal(t, "from before", stack.Env["KEPT"])
	assert.Len(t, stack.Env, calls+1, "every call said its variable was saved")
}
