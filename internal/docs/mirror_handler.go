package docs

import (
	"net/http"

	"github.com/otal-labs/nexul/internal/platform/httpx"
)

type saveMirrorRequest struct {
	ProjectID  string `json:"project_id"`
	Repository string `json:"repository"`
	Path       string `json:"path"`
	Enabled    bool   `json:"enabled"`
}

type mirrorResponse struct {
	Mirror *Mirror `json:"mirror"`
}

func (h *Handler) getMirror(w http.ResponseWriter, r *http.Request) {
	m, err := h.svc.GetMirror(r.Context(), r.URL.Query().Get("project_id"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, mirrorResponse{Mirror: m})
}

func (h *Handler) saveMirror(w http.ResponseWriter, r *http.Request) {
	var req saveMirrorRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	own, ok := httpx.OwnDevice(w, r, errMirrorOnOwnDevice)
	if !ok {
		return
	}
	m, err := h.svc.SaveMirror(own, req.ProjectID, req.Repository, req.Path, req.Enabled)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, mirrorResponse{Mirror: m})
}

func (h *Handler) syncMirror(w http.ResponseWriter, r *http.Request) {
	var req saveMirrorRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	own, ok := httpx.OwnDevice(w, r, errMirrorOnOwnDevice)
	if !ok {
		return
	}
	m, err := h.svc.SyncMirror(own, req.ProjectID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusAccepted, mirrorResponse{Mirror: m})
}

func (h *Handler) deleteMirror(w http.ResponseWriter, r *http.Request) {
	own, ok := httpx.OwnDevice(w, r, errMirrorOnOwnDevice)
	if !ok {
		return
	}
	if err := h.svc.DeleteMirror(own, r.URL.Query().Get("project_id")); err != nil {
		httpx.WriteError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
