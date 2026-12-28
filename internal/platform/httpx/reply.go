package httpx

import (
	"net/http"
	"strconv"

	"github.com/otal-labs/nexul/internal/platform/paging"
)

// Reply ends a handler: it writes err when there is one, else v with status.
func Reply(w http.ResponseWriter, status int, v any, err error) {
	if err != nil {
		WriteError(w, err)
		return
	}
	WriteJSON(w, status, v)
}

// NoContent ends a handler with nothing to reply: it writes err when there is one, else 204.
func NoContent(w http.ResponseWriter, err error) {
	if err != nil {
		WriteError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Detail ends a check a form runs: it writes err when there is one, 204 when the check has nothing to say, else what it found.
func Detail(w http.ResponseWriter, detail string, err error) {
	if err == nil && detail == "" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	Reply(w, http.StatusOK, map[string]string{"detail": detail}, err)
}

// Window is the page a list's limit and offset ask for, as they were sent: the list clamps it. What is not a number reads as 0.
func Window(r *http.Request) paging.Window {
	q := r.URL.Query()
	offset, _ := strconv.Atoi(q.Get("offset")) //nolint:errcheck // not a number reads as the first page
	limit, _ := strconv.Atoi(q.Get("limit"))   //nolint:errcheck // not a number reads as the default size
	return paging.Window{Offset: offset, Limit: limit}
}
