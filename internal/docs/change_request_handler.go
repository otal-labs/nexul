package docs

import (
	"net/http"

	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/textedit"
)

type proposeChangeRequest struct {
	Edits []textedit.Edit `json:"edits"`
}

type folderReviewRequest struct {
	Required bool `json:"required"`
}

func (h *Handler) listChangeRequests(w http.ResponseWriter, r *http.Request) {
	cs, err := h.svc.ChangeRequestsOf(r.Context(), r.PathValue("id"))
	httpx.Reply(w, http.StatusOK, cs, err)
}

// proposeChange answers with the request as its proposer sent it, never the live text it would change.
func (h *Handler) proposeChange(w http.ResponseWriter, r *http.Request) {
	var req proposeChangeRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	c, err := h.svc.ProposeChange(r.Context(), r.PathValue("id"), req.Edits)
	httpx.Reply(w, http.StatusCreated, c, err)
}

func (h *Handler) acceptChange(w http.ResponseWriter, r *http.Request) {
	own, ok := httpx.OwnDevice(w, r, errDecideChangeOnOwnDevice)
	if !ok {
		return
	}
	d, err := h.svc.AcceptChange(own, r.PathValue("id"), r.PathValue("requestId"))
	httpx.Reply(w, http.StatusOK, d, err)
}

func (h *Handler) declineChange(w http.ResponseWriter, r *http.Request) {
	own, ok := httpx.OwnDevice(w, r, errDecideChangeOnOwnDevice)
	if !ok {
		return
	}
	httpx.NoContent(w, h.svc.DeclineChange(own, r.PathValue("id"), r.PathValue("requestId")))
}

func (h *Handler) setFolderReview(w http.ResponseWriter, r *http.Request) {
	var req folderReviewRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	own, ok := httpx.OwnDevice(w, r, errFolderReviewOnOwnDevice)
	if !ok {
		return
	}
	f, err := h.svc.SetFolderReview(own, r.PathValue("id"), req.Required)
	httpx.Reply(w, http.StatusOK, f, err)
}
