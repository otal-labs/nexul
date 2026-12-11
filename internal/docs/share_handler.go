package docs

import (
	"net/http"

	"github.com/otal-labs/nexul/internal/platform/httpx"
)

type createShareLinkRequest struct {
	// ExpiresInDays is how long the link lives, 1 to 365; 0 or none for 30.
	ExpiresInDays int `json:"expires_in_days"`
}

func (h *Handler) listShareLinks(w http.ResponseWriter, r *http.Request) {
	links, err := h.svc.ShareLinks(r.Context(), r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, links)
}

// createShareLink answers with the link's url, the one time it is shown.
func (h *Handler) createShareLink(w http.ResponseWriter, r *http.Request) {
	var req createShareLinkRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	own, ok := httpx.OwnDevice(w, r, errShareLinkOnOwnDevice)
	if !ok {
		return
	}
	l, err := h.svc.CreateShareLink(own, r.PathValue("id"), req.ExpiresInDays)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, http.StatusCreated, l)
}

func (h *Handler) revokeShareLink(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.RevokeShareLink(r.Context(), r.PathValue("id"), r.PathValue("linkId")); err != nil {
		httpx.WriteError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
