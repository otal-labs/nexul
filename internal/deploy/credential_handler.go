package deploy

import (
	"net/http"

	"github.com/otal-labs/nexul/internal/platform/httpx"
)

func (h *Handler) credential(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.CredentialOf(r.Context(), r.PathValue("id"))
	httpx.Reply(w, http.StatusOK, out, err)
}

func (h *Handler) saveCredential(w http.ResponseWriter, r *http.Request) {
	own, ok := httpx.OwnDevice(w, r, errCredentialOnOwnDevice)
	if !ok {
		return
	}
	var in CredentialInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}
	out, err := h.svc.SaveCredential(own, r.PathValue("id"), in)
	httpx.Reply(w, http.StatusOK, out, err)
}

func (h *Handler) dropCredential(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.DropCredential(r.Context(), r.PathValue("id")); err != nil {
		httpx.WriteError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
