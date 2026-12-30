package richtext

import (
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestMarkdownToDoc_ManyAtOnceReadEachTheirOwn(t *testing.T) {
	t.Parallel()
	bodies := []string{"**one** `two`", "- [ ] task\n- [x] done", "[a](https://example.com/a) ~~b~~", "| a | b |\n|---|---|\n| 1 | 2 |"}
	want := make([]string, len(bodies))
	for i, body := range bodies {
		want[i] = MarshalJSON(MarkdownToDoc(body))
	}
	var wg sync.WaitGroup
	for n := range 64 {
		wg.Go(func() { assert.Equal(t, want[n%len(bodies)], MarshalJSON(MarkdownToDoc(bodies[n%len(bodies)]))) })
	}
	wg.Wait()
}
