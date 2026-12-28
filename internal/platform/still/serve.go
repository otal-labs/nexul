package still

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/otal-labs/nexul/internal/platform/httpx"
)

// Decode reads a stored picture's data URI. Only raster images are served as themselves; anything else goes out as opaque bytes.
func Decode(dataURI string) (contentType string, data []byte, err error) {
	meta, payload, ok := strings.Cut(strings.TrimPrefix(dataURI, "data:"), ",")
	contentType, isBase64 := strings.CutSuffix(meta, ";base64")
	if !ok || !isBase64 {
		return "", nil, errors.New("stored avatar is not a base64 data URI")
	}
	data, err = base64.StdEncoding.DecodeString(payload)
	if err != nil {
		return "", nil, fmt.Errorf("decode stored avatar: %w", err)
	}
	switch contentType {
	case "image/png", "image/jpeg", "image/gif", "image/webp", "image/avif":
		return contentType, data, nil
	}
	return "application/octet-stream", data, nil
}

// Serve answers with the picture in the size the request asks for, its type fixed (nosniff) so an uploaded one can never be
// read as HTML on this origin.
func Serve(w http.ResponseWriter, r *http.Request, contentType string, data []byte, cacheControl string) {
	contentType, data, err := Fit(contentType, data, r.URL.Query().Get("size"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", cacheControl)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data) //nolint:errcheck // the status is already sent; a failed write only means the client went away
}
