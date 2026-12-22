package plays

import (
	"net/http"

	"github.com/otal-labs/nexul/internal/platform/httpx"
)

type attemptsRequest struct {
	runRequest
	Attempts int `json:"attempts"`
}

func (h *RunHandler) runAttempts(w http.ResponseWriter, r *http.Request) {
	var req attemptsRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	a, err := h.runner.RunAttempts(r.Context(), req.input(r.PathValue("id")), req.Attempts)
	httpx.Reply(w, http.StatusAccepted, a, err)
}

func (h *RunHandler) listAttempts(w http.ResponseWriter, r *http.Request) {
	list, err := h.runner.ListAttempts(r.Context(), r.URL.Query().Get("ticket_id"))
	httpx.Reply(w, http.StatusOK, list, err)
}

type keepAttemptRequest struct {
	TrailID string `json:"trail_id"`
}

func (h *RunHandler) keepAttempt(w http.ResponseWriter, r *http.Request) {
	var req keepAttemptRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	own, ok := httpx.OwnDevice(w, r, errKeepOnDevice)
	if !ok {
		return
	}
	a, err := h.runner.KeepAttempt(own, r.PathValue("attemptsID"), req.TrailID)
	httpx.Reply(w, http.StatusOK, a, err)
}

func (h *RunHandler) unkeepAttempt(w http.ResponseWriter, r *http.Request) {
	own, ok := httpx.OwnDevice(w, r, errKeepOnDevice)
	if !ok {
		return
	}
	a, err := h.runner.UnkeepAttempt(own, r.PathValue("attemptsID"))
	httpx.Reply(w, http.StatusOK, a, err)
}
