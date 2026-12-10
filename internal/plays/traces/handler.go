package traces

import (
	"net/http"

	"github.com/otal-labs/nexul/internal/platform/httpx"
)

// Handler adapts the play traces switch to the HTTP/JSON gateway.
type Handler struct {
	svc *Service
}

// NewHandler wires the play traces endpoints over the given service.
func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

// Routes returns read the switch and turn it on or off.
func (h *Handler) Routes() http.Handler {
	mux := httpx.NewServeMux()
	mux.HandleFunc("GET /api/instance/play-traces", h.get)
	mux.HandleFunc("PUT /api/instance/play-traces", h.set)
	return mux
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	st, err := h.svc.View(r.Context())
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, st)
}

type setRequest struct {
	Enabled bool `json:"enabled"`
}

func (h *Handler) set(w http.ResponseWriter, r *http.Request) {
	var req setRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	st, err := h.svc.SetEnabled(r.Context(), req.Enabled)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, st)
}
