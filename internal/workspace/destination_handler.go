package workspace

import (
	"net/http"

	"github.com/otal-labs/nexul/internal/platform/httpx"
)

// DestinationHandler serves notification destinations (ADR 0227); every rule is the use-case's.
type DestinationHandler struct {
	svc *NotificationService
}

// NewDestinationHandler wires the destination routes over the notification use-cases.
func NewDestinationHandler(svc *NotificationService) *DestinationHandler {
	return &DestinationHandler{svc: svc}
}

// Routes are mounted under both /api/workspaces/{workspaceID}/notification-destinations and /api/notification-destinations.
func (h *DestinationHandler) Routes() http.Handler {
	mux := httpx.NewServeMux()
	mux.HandleFunc("GET /api/workspaces/{workspaceID}/notification-destinations", h.list)
	mux.HandleFunc("POST /api/workspaces/{workspaceID}/notification-destinations", h.create)
	mux.HandleFunc("PATCH /api/notification-destinations/{id}", h.update)
	mux.HandleFunc("DELETE /api/notification-destinations/{id}", h.remove)
	mux.HandleFunc("POST /api/notification-destinations/{id}/test", h.test)
	mux.HandleFunc("GET /api/notification-destinations/{id}/deliveries", h.deliveries)
	return mux
}

func (h *DestinationHandler) list(w http.ResponseWriter, r *http.Request) {
	ds, err := h.svc.ListDestinations(r.Context(), r.PathValue("workspaceID"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, ds)
}

func (h *DestinationHandler) create(w http.ResponseWriter, r *http.Request) {
	var in DestinationInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}
	own, ok := httpx.OwnDevice(w, r, ErrDestinationOnOwnDevice)
	if !ok {
		return
	}
	saved, err := h.svc.CreateDestination(own, r.PathValue("workspaceID"), in)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, saved)
}

func (h *DestinationHandler) update(w http.ResponseWriter, r *http.Request) {
	var p DestinationPatch
	if err := httpx.DecodeJSON(r, &p); err != nil {
		httpx.WriteError(w, err)
		return
	}
	own, ok := httpx.OwnDevice(w, r, ErrDestinationOnOwnDevice)
	if !ok {
		return
	}
	d, err := h.svc.UpdateDestination(own, r.PathValue("id"), p)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, d)
}

func (h *DestinationHandler) remove(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.DeleteDestination(r.Context(), r.PathValue("id")); err != nil {
		httpx.WriteError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *DestinationHandler) test(w http.ResponseWriter, r *http.Request) {
	d, err := h.svc.TestDestination(r.Context(), r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, d)
}

func (h *DestinationHandler) deliveries(w http.ResponseWriter, r *http.Request) {
	ds, err := h.svc.DestinationDeliveries(r.Context(), r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, ds)
}
