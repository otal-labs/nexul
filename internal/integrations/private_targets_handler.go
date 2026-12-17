package integrations

import (
	"net/http"

	"github.com/otal-labs/nexul/internal/platform/httpx"
)

// PrivateTargetsHandler adapts the Owner's private-network switch to the HTTP gateway.
type PrivateTargetsHandler struct {
	svc *PrivateTargets
}

// NewPrivateTargetsHandler wires the switch's endpoints.
func NewPrivateTargetsHandler(svc *PrivateTargets) *PrivateTargetsHandler {
	return &PrivateTargetsHandler{svc: svc}
}

// Routes reads and sets the switch.
func (h *PrivateTargetsHandler) Routes() http.Handler {
	mux := httpx.NewServeMux()
	mux.HandleFunc("GET /api/instance/private-network-targets", h.get)
	mux.HandleFunc("PUT /api/instance/private-network-targets", h.set)
	return mux
}

func (h *PrivateTargetsHandler) get(w http.ResponseWriter, r *http.Request) {
	st, err := h.svc.View(r.Context())
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, st)
}

func (h *PrivateTargetsHandler) set(w http.ResponseWriter, r *http.Request) {
	var req PrivateTargetsSetting
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	own, ok := httpx.OwnDevice(w, r, errPrivateTargetsOnOwnDevice)
	if !ok {
		return
	}
	st, err := h.svc.Set(own, req.Enabled)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, st)
}
