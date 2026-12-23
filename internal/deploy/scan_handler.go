package deploy

import (
	"fmt"
	"net/http"
	"strconv"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/paging"
)

var errAcceptOnOwnDevice = fmt.Errorf("%w: accept a vulnerability from your browser, not with a token", apperrs.ErrForbidden)

// ScanSwitchRoutes reads and sets whether the instance scans images; they sit beside its other settings.
func (h *Handler) ScanSwitchRoutes() http.Handler {
	mux := httpx.NewServeMux()
	mux.HandleFunc("GET /api/instance/image-scans", h.getScanSwitch)
	mux.HandleFunc("PUT /api/instance/image-scans", h.setScanSwitch)
	return mux
}

func (h *Handler) getScan(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))   //nolint:errcheck // not a number reads as the default size
	offset, _ := strconv.Atoi(q.Get("offset")) //nolint:errcheck // not a number reads as the first page
	out, err := h.svc.Scan(r.Context(), r.PathValue("id"), q.Get("accepted") == "true", paging.Window{Limit: limit, Offset: offset})
	httpx.Reply(w, http.StatusOK, out, err)
}

func (h *Handler) scanNow(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.ScanNow(r.Context(), r.PathValue("id"))
	httpx.Reply(w, http.StatusAccepted, out, err)
}

func (h *Handler) acceptFinding(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Reason string `json:"reason"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}
	own, ok := httpx.OwnDevice(w, r, errAcceptOnOwnDevice)
	if !ok {
		return
	}
	httpx.NoContent(w, h.svc.AcceptFinding(own, r.PathValue("id"), r.PathValue("finding_id"), in.Reason))
}

func (h *Handler) reopenFinding(w http.ResponseWriter, r *http.Request) {
	own, ok := httpx.OwnDevice(w, r, errAcceptOnOwnDevice)
	if !ok {
		return
	}
	httpx.NoContent(w, h.svc.ReopenFinding(own, r.PathValue("id"), r.PathValue("finding_id")))
}

func (h *Handler) getScanSwitch(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.ScanSwitch(r.Context())
	httpx.Reply(w, http.StatusOK, out, err)
}

func (h *Handler) setScanSwitch(w http.ResponseWriter, r *http.Request) {
	var in ScanSwitch
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, err)
		return
	}
	out, err := h.svc.SetScanSwitch(r.Context(), in.Enabled)
	httpx.Reply(w, http.StatusOK, out, err)
}
