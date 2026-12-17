package tickets

import (
	"net/http"
	"strconv"
	"time"

	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/paging"
)

type createReleaseRequest struct {
	ProjectID string `json:"project_id"`
	Name      string `json:"name"`
	Date      string `json:"date"`
}

type setReleaseRequest struct {
	ReleaseID string `json:"release_id"`
}

type releasePage struct {
	Items []*Release `json:"items"`
	Total int        `json:"total"`
}

// releaseEntryJSON is a release page row: the ticket without its body, its developer, and its pull requests.
type releaseEntryJSON struct {
	ID           string     `json:"id"`
	ProjectID    string     `json:"project_id"`
	Number       int        `json:"number"`
	Title        string     `json:"title"`
	Status       Status     `json:"status"`
	Developer    string     `json:"developer"`
	FinishedAt   *time.Time `json:"finished_at,omitempty"`
	PullRequests []PRLink   `json:"pull_requests"`
}

type releaseEntryPage struct {
	Items []releaseEntryJSON `json:"items"`
	Total int                `json:"total"`
}

// ReleaseRoutes returns the releases endpoints; a ticket joins one through PUT /api/tickets/{id}/release.
func (h *Handler) ReleaseRoutes() http.Handler {
	mux := httpx.NewServeMux()
	mux.HandleFunc("GET /api/releases", h.listReleases)
	mux.HandleFunc("POST /api/releases", h.createRelease)
	mux.HandleFunc("GET /api/releases/{id}", h.getRelease)
	mux.HandleFunc("PATCH /api/releases/{id}", h.updateRelease)
	mux.HandleFunc("GET /api/releases/{id}/tickets", h.releaseTickets)
	mux.HandleFunc("POST /api/releases/{id}/notes", h.draftNotes)
	return mux
}

func window(r *http.Request) paging.Window {
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset")) //nolint:errcheck // not a number reads as the first page
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))   //nolint:errcheck // not a number reads as the default size
	return paging.Window{Offset: offset, Limit: limit}
}

func (h *Handler) listReleases(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	rs, total, err := h.svc.ListReleases(r.Context(), q.Get("project_id"), q.Get("archived") == "true", window(r))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, releasePage{Items: rs, Total: total})
}

func (h *Handler) createRelease(w http.ResponseWriter, r *http.Request) {
	var req createReleaseRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	rel, err := h.svc.CreateRelease(r.Context(), req.ProjectID, req.Name, req.Date)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, rel)
}

func (h *Handler) getRelease(w http.ResponseWriter, r *http.Request) {
	rel, err := h.svc.GetRelease(r.Context(), r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, rel)
}

func (h *Handler) updateRelease(w http.ResponseWriter, r *http.Request) {
	var req ReleasePatch
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	rel, err := h.svc.UpdateRelease(r.Context(), r.PathValue("id"), req)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, rel)
}

func (h *Handler) releaseTickets(w http.ResponseWriter, r *http.Request) {
	entries, total, err := h.svc.ReleaseTickets(r.Context(), r.PathValue("id"), window(r))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	items := make([]releaseEntryJSON, len(entries))
	for i, e := range entries {
		t := e.Ticket
		items[i] = releaseEntryJSON{ID: t.ID, ProjectID: t.ProjectID, Number: t.Number, Title: t.ShownTitle(), Status: t.Status,
			Developer: t.Developer, FinishedAt: t.FinishedAt, PullRequests: e.PullRequests}
	}
	httpx.WriteJSON(w, http.StatusOK, releaseEntryPage{Items: items, Total: total})
}

func (h *Handler) draftNotes(w http.ResponseWriter, r *http.Request) {
	rel, err := h.svc.DraftNotes(r.Context(), r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, rel)
}

// ticketRelease answers the release a ticket is in, or null.
func (h *Handler) ticketRelease(w http.ResponseWriter, r *http.Request) {
	rel, err := h.svc.TicketRelease(r.Context(), r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, rel)
}

func (h *Handler) setRelease(w http.ResponseWriter, r *http.Request) {
	var req setReleaseRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	rel, err := h.svc.SetRelease(r.Context(), r.PathValue("id"), req.ReleaseID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, rel)
}
