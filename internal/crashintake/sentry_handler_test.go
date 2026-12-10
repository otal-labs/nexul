package crashintake

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// TestReadEnvelope_StopsAGzipBombAtTheCap streams gzip that inflates without end: the read refuses it having inflated
// little past the 1 MB cap, where an uncapped read would inflate until the compressed limit, about a gigabyte.
func TestReadEnvelope_StopsAGzipBombAtTheCap(t *testing.T) {
	pr, pw := io.Pipe()
	var inflated atomic.Int64
	go func() {
		gz := gzip.NewWriter(pw)
		zeros := make([]byte, 64<<10)
		for {
			if _, err := gz.Write(zeros); err != nil {
				return
			}
			inflated.Add(int64(len(zeros)))
		}
	}()
	t.Cleanup(func() { _ = pr.CloseWithError(io.ErrClosedPipe) }) // ends the writer goroutine; the close itself can't fail
	req := httptest.NewRequest(http.MethodPost, "/api/1/envelope/", pr)
	req.Header.Set("Content-Encoding", "gzip")

	_, err := readEnvelope(httptest.NewRecorder(), req)

	require.ErrorIs(t, err, apperrs.ErrInvalid)
	assert.Less(t, inflated.Load(), int64(8*maxEnvelope))
}
