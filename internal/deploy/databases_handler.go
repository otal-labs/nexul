package deploy

import (
	"errors"
	"net/http"

	"github.com/otal-labs/nexul/internal/platform/httpx"
)

// getDatabase answers null for a stack with no database, which is how its page knows to show no Database tab.
func (h *Handler) getDatabase(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.Database(r.Context(), r.PathValue("id"))
	if errors.Is(err, errNoDatabase) {
		httpx.WriteJSON(w, http.StatusOK, nil)
		return
	}
	httpx.Reply(w, http.StatusOK, out, err)
}

func (h *Handler) changeDatabase(w http.ResponseWriter, r *http.Request) {
	var in DatabaseChange
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}
	out, err := h.svc.ChangeDatabase(r.Context(), r.PathValue("id"), in)
	httpx.Reply(w, http.StatusOK, out, err)
}

func (h *Handler) backUpDatabase(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.BackUpDatabase(r.Context(), r.PathValue("id"))
	httpx.Reply(w, http.StatusAccepted, out, err)
}

func (h *Handler) restoreDatabase(w http.ResponseWriter, r *http.Request) {
	own, ok := httpx.OwnDevice(w, r, errRestoreOnOwnDevice)
	if !ok {
		return
	}
	var in struct {
		// Confirm is the stack's name, typed.
		Confirm string `json:"confirm"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}
	out, err := h.svc.RestoreDatabase(own, r.PathValue("id"), r.PathValue("dump_id"), in.Confirm)
	httpx.Reply(w, http.StatusAccepted, out, err)
}

func (h *Handler) removeDatabaseLeftover(w http.ResponseWriter, r *http.Request) {
	own, ok := httpx.OwnDevice(w, r, errForgetOnOwnDevice)
	if !ok {
		return
	}
	out, err := h.svc.RemoveDatabaseLeftover(own, r.PathValue("id"), r.PathValue("name"))
	httpx.Reply(w, http.StatusOK, out, err)
}

func (h *Handler) databaseConnection(w http.ResponseWriter, r *http.Request) {
	own, ok := httpx.OwnDevice(w, r, errConnectionOnOwnDevice)
	if !ok {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	out, err := h.svc.DatabaseConnection(own, r.PathValue("id"))
	httpx.Reply(w, http.StatusOK, out, err)
}

func (h *Handler) databaseUsers(w http.ResponseWriter, r *http.Request) {
	users, more, err := h.svc.DatabaseUsers(r.Context(), r.PathValue("id"))
	httpx.Reply(w, http.StatusOK, struct {
		Stacks []DatabaseUser `json:"stacks"`
		// More is how many others use it that the caller may not see.
		More int `json:"more"`
	}{users, more}, err)
}

func (h *Handler) connectDatabase(w http.ResponseWriter, r *http.Request) {
	var in ConnectInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}
	out, err := h.svc.ConnectDatabase(r.Context(), r.PathValue("id"), in)
	httpx.Reply(w, http.StatusOK, out, err)
}
