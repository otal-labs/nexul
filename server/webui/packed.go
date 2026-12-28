package webui

import (
	"bytes"
	"compress/gzip"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"slices"
	"strconv"
	"sync"

	"github.com/otal-labs/nexul/internal/platform/httpx"
)

// packedKinds are the text files under assets/; its fonts and images are compressed already.
var packedKinds = []string{".js", ".css", ".svg", ".json"}

// packedAssets gzips each text file under assets/ the first time it is asked for and keeps it, at the best level, since a
// fingerprinted file never changes. All of them together take about 6 MB.
type packedAssets struct {
	assets fs.FS
	files  sync.Map
}

// serve answers r with file p gzipped, or reports false for one that goes out as it is.
func (a *packedAssets) serve(w http.ResponseWriter, r *http.Request, p string) bool {
	if !slices.Contains(packedKinds, path.Ext(p)) {
		return false
	}
	w.Header().Add("Vary", "Accept-Encoding")
	if !httpx.AcceptsGzip(r) || r.Header.Get("Range") != "" {
		return false
	}
	once, _ := a.files.LoadOrStore(p, sync.OnceValue(func() []byte { return a.pack(p) }))
	body := once.(func() []byte)() //nolint:forcetypeassert // the map holds nothing else
	if body == nil {
		return false
	}
	w.Header().Set("Content-Type", mime.TypeByExtension(path.Ext(p)))
	w.Header().Set("Content-Encoding", "gzip")
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	_, _ = w.Write(body) //nolint:errcheck // a failed write only means the client went away; the status is already sent
	return true
}

// pack is file p gzipped, nil when it can't be read or comes out no smaller.
func (a *packedAssets) pack(p string) []byte {
	raw, err := fs.ReadFile(a.assets, p)
	if err != nil {
		return nil
	}
	var out bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&out, gzip.BestCompression) //nolint:errcheck // the level is a valid one
	if _, err := zw.Write(raw); err != nil {
		return nil
	}
	if err := zw.Close(); err != nil || out.Len() >= len(raw) {
		return nil
	}
	return out.Bytes()
}
