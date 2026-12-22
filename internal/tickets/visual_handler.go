package tickets

import (
	"fmt"
	"io"
	"net/http"
	"strconv"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/logging"
)

type visualPagesRequest struct {
	ProjectID string   `json:"project_id"`
	Pages     []string `json:"pages"`
}

// VisualRoutes returns the visual check endpoints that are a project's; a ticket's are under /api/tickets/{id}/visual.
func (h *Handler) VisualRoutes() http.Handler {
	mux := httpx.NewServeMux()
	mux.HandleFunc("GET /api/visual/pages", h.visualPages)
	mux.HandleFunc("PUT /api/visual/pages", h.setVisualPages)
	mux.HandleFunc("GET /api/visual/pictures/{id}", h.visualPicture)
	mux.HandleFunc("DELETE /api/visual/baselines/{id}", h.undoVisualBaseline)
	return mux
}

func (h *Handler) visualPages(w http.ResponseWriter, r *http.Request) {
	pages, err := h.svc.VisualPages(r.Context(), r.URL.Query().Get("project_id"))
	httpx.Reply(w, http.StatusOK, pages, err)
}

func (h *Handler) setVisualPages(w http.ResponseWriter, r *http.Request) {
	var req visualPagesRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	pages, err := h.svc.SetVisualPages(r.Context(), req.ProjectID, req.Pages)
	httpx.Reply(w, http.StatusOK, pages, err)
}

func (h *Handler) visualCheck(w http.ResponseWriter, r *http.Request) {
	check, err := h.svc.VisualCheck(r.Context(), r.PathValue("id"))
	httpx.Reply(w, http.StatusOK, check, err)
}

func (h *Handler) captureVisual(w http.ResponseWriter, r *http.Request) {
	// The slack over the picture's own cap covers the multipart framing and the two fields.
	r.Body = http.MaxBytesReader(w, r.Body, MaxVisualPicture+64<<10)
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		httpx.WriteError(w, fmt.Errorf("%w: send path, width and file as a multipart form, the file at most %d MiB", apperrs.ErrInvalid, MaxVisualPicture>>20))
		return
	}
	f, _, err := r.FormFile("file")
	if err != nil {
		httpx.WriteError(w, fmt.Errorf("%w: file is required", apperrs.ErrInvalid))
		return
	}
	defer func() {
		if cerr := f.Close(); cerr != nil {
			logging.FromCtx(r.Context()).Debug("close uploaded picture", "error", cerr)
		}
	}()
	data, err := io.ReadAll(f)
	if err != nil {
		httpx.WriteError(w, fmt.Errorf("%w: the picture was cut short", apperrs.ErrInvalid))
		return
	}
	width, err := strconv.Atoi(r.FormValue("width"))
	if err != nil {
		httpx.WriteError(w, fmt.Errorf("%w: width is a number of pixels", apperrs.ErrInvalid))
		return
	}
	shot, err := h.svc.CaptureVisual(r.Context(), r.PathValue("id"), r.FormValue("path"), width, data)
	httpx.Reply(w, http.StatusCreated, shot, err)
}

func (h *Handler) approveVisual(w http.ResponseWriter, r *http.Request) {
	own, ok := httpx.OwnDevice(w, r, errVisualOnOwnDevice)
	if !ok {
		return
	}
	var req VisualApproval
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	check, err := h.svc.ApproveVisual(own, r.PathValue("id"), req)
	httpx.Reply(w, http.StatusOK, check, err)
}

func (h *Handler) undoVisualBaseline(w http.ResponseWriter, r *http.Request) {
	own, ok := httpx.OwnDevice(w, r, errVisualOnOwnDevice)
	if !ok {
		return
	}
	httpx.NoContent(w, h.svc.UndoVisualBaseline(own, r.PathValue("id")))
}

// visualPicture serves a picture as an attachment's image is: its stored type, never sniffed, kept by the browser since
// its bytes never change.
func (h *Handler) visualPicture(w http.ResponseWriter, r *http.Request) {
	file, err := h.svc.VisualPicture(r.Context(), r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Content-Length", strconv.Itoa(len(file.Data)))
	w.Header().Set("Content-Disposition", "inline")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(file.Data) //nolint:errcheck // a failed write only means the client went away; the status is already sent
}
