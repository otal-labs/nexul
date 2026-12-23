package searchindex

import (
	"net/http"

	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/modelservice"
)

// Handler adapts the setting to the HTTP gateway.
type Handler struct {
	svc *Service
}

// NewHandler wires the setting's endpoints.
func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

// Routes read, test, save and remove the setting.
func (h *Handler) Routes() http.Handler {
	mux := httpx.NewServeMux()
	mux.HandleFunc("GET /api/instance/search-index", h.get)
	mux.HandleFunc("PUT /api/instance/search-index", h.update)
	mux.HandleFunc("DELETE /api/instance/search-index", h.remove)
	mux.HandleFunc("POST /api/instance/search-index/test", h.test)
	return mux
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	v, err := h.svc.View(r.Context())
	httpx.Reply(w, http.StatusOK, v, err)
}

func (h *Handler) update(w http.ResponseWriter, r *http.Request) {
	var p modelservice.Patch
	if err := httpx.DecodeJSON(r, &p); err != nil {
		httpx.WriteError(w, err)
		return
	}
	own, ok := httpx.OwnDevice(w, r, ErrOnOwnDevice)
	if !ok {
		return
	}
	v, err := h.svc.Update(own, p)
	httpx.Reply(w, http.StatusOK, v, err)
}

func (h *Handler) test(w http.ResponseWriter, r *http.Request) {
	var p modelservice.Patch
	if err := httpx.DecodeJSON(r, &p); err != nil {
		httpx.WriteError(w, err)
		return
	}
	own, ok := httpx.OwnDevice(w, r, ErrOnOwnDevice)
	if !ok {
		return
	}
	v, err := h.svc.Test(own, p)
	httpx.Reply(w, http.StatusOK, v, err)
}

func (h *Handler) remove(w http.ResponseWriter, r *http.Request) {
	own, ok := httpx.OwnDevice(w, r, ErrOnOwnDevice)
	if !ok {
		return
	}
	v, err := h.svc.Remove(own)
	httpx.Reply(w, http.StatusOK, v, err)
}
