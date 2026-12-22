package httpx

import "net/http"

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
