package webui

import (
	"compress/gzip"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// readCounted counts how often a file's whole content is read, which packing it does and serving it plain does not.
type readCounted struct {
	fstest.MapFS
	reads *atomic.Int64
}

func (f readCounted) ReadFile(name string) ([]byte, error) {
	if name != "index.html" {
		f.reads.Add(1)
	}
	return fs.ReadFile(f.MapFS, name)
}

func TestHandler_PacksTextAssetsOnceForAClientThatTakesGzip(t *testing.T) {
	t.Parallel()
	script := strings.Repeat("console.log(1);", 500)
	assets := readCounted{fstest.MapFS{
		"index.html": {Data: []byte("<html>root</html>")}, "assets/app.js": {Data: []byte(script)}, "assets/inter.woff2": {Data: []byte("font")},
	}, &atomic.Int64{}}
	h := Handler(assets)
	get := func(path string, headers ...string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		for i := 0; i < len(headers); i += 2 {
			req.Header.Set(headers[i], headers[i+1])
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	var first sync.WaitGroup
	for range 8 {
		first.Go(func() {
			rec := get("/assets/app.js", "Accept-Encoding", "gzip, br")
			assert.Equal(t, "gzip", rec.Header().Get("Content-Encoding"))
			assert.Contains(t, rec.Header().Get("Content-Type"), "javascript")
			assert.Equal(t, "public, max-age=31536000, immutable", rec.Header().Get("Cache-Control"))
			zr, err := gzip.NewReader(rec.Body)
			if !assert.NoError(t, err) {
				return
			}
			got, err := io.ReadAll(zr)
			assert.NoError(t, err)
			assert.Equal(t, script, string(got))
		})
	}
	first.Wait()
	assert.Equal(t, int64(1), assets.reads.Load(), "eight first requests at once pack the file once")

	plain := get("/assets/app.js")
	assert.Empty(t, plain.Header().Get("Content-Encoding"))
	assert.Equal(t, script, plain.Body.String())
	assert.Equal(t, "Accept-Encoding", plain.Header().Get("Vary"), "a cache keeps the two versions apart")

	part := get("/assets/app.js", "Accept-Encoding", "gzip", "Range", "bytes=0-6")
	require.Equal(t, http.StatusPartialContent, part.Code)
	assert.Equal(t, "console", part.Body.String(), "a range is of the file itself")

	assert.Empty(t, get("/assets/inter.woff2", "Accept-Encoding", "gzip").Header().Get("Content-Encoding"), "a font is compressed already")
}
