package main

import (
	"net/http"

	"github.com/otal-labs/nexul/internal/mcp/composite"
	"github.com/otal-labs/nexul/internal/platform/httpx"
)

// projectDetailHandler answers a project with its parts through the reader project_get uses.
func projectDetailHandler(reader composite.ProjectReader) http.Handler {
	mux := httpx.NewServeMux()
	mux.HandleFunc("GET /api/projects/{id}/detail", func(w http.ResponseWriter, r *http.Request) {
		d, err := reader.Detail(r.Context(), r.PathValue("id"))
		if err != nil {
			httpx.WriteError(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, d)
	})
	return mux
}
