package runner

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
)

// heldDatabase is work on a database that ends when the test lets it.
type heldDatabase struct {
	*fakeExecutor
	started chan string
	letGo   chan struct{}
}

func (h heldDatabase) Database(_ context.Context, f Frame) Frame {
	h.started <- f.ID
	<-h.letGo
	return Frame{Type: FrameDatabaseDumpResult, ID: f.ID, Status: ShellStatusSucceeded}
}

// TestClient_ADumpsNextStepWaitsForTheOneBefore: the server sends the next step on the answer to the last, which the runner is
// then still about to put away. That step runs once it has, and only work that goes on refuses it.
func TestClient_ADumpsNextStepWaitsForTheOneBefore(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		exec := heldDatabase{&fakeExecutor{}, make(chan string, 4), make(chan struct{})}
		c := NewClient(ClientConfig{Executor: exec, Logger: testLogger()})
		answers := make(chan Frame, 4)
		start := func(id string) {
			c.startDump(t.Context(), Frame{Type: FrameDatabaseDump, ID: id, StackSlug: "shop", Dump: &Dump{Action: DumpRun}}, func(a Frame) { answers <- a })
			synctest.Wait()
		}
		start("save")
		start("load")
		assert.Equal(t, "save", <-exec.started)
		assert.Empty(t, exec.started, "never two at once")
		assert.Empty(t, answers, "the next step is not refused")
		exec.letGo <- struct{}{}
		synctest.Wait()
		assert.Equal(t, ShellStatusSucceeded, (<-answers).Status)
		assert.Len(t, exec.started, 1, "it runs once the last is over")

		start("swap")
		time.Sleep(time.Minute)
		if assert.Len(t, answers, 1) {
			assert.Equal(t, Frame{Status: ShellStatusRefused, Error: "the runner is still at work on this stack's database", Dump: &Dump{NeverStarted: true}}, <-answers)
		}
		close(exec.letGo)
		c.streams.Wait()
		assert.Equal(t, []string{"load"}, drained(exec.started), "one that was refused does not run later")
	})
}

func drained(ids chan string) []string {
	out := []string{}
	for len(ids) > 0 {
		out = append(out, <-ids)
	}
	return out
}
