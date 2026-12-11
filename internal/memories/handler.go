package memories

import (
	"net/http"
	"strconv"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/httpx"
)

// Handler adapts the memories use-cases to the HTTP/JSON gateway (ADR 0019); the browser never talks to MCP directly.
type Handler struct {
	svc *Service
}

// NewHandler wires the memories REST gateway over the given service.
func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

type saveMemoryRequest struct {
	ProjectID      string `json:"project_id"`
	Title          string `json:"title"`
	WhenToUse      string `json:"when_to_use"`
	Body           string `json:"body"`
	AlwaysIncluded bool   `json:"always_included"`
	// Footer is update only; omitted keeps the memory's current setting.
	Footer *bool `json:"footer"`
	// ExpectedVersion is update only: the version the edit started from, so a newer save refuses it; 0 skips the check.
	ExpectedVersion int `json:"expected_version"`
	// Kind is empty for an ordinary memory or decisions_log for the project's decisions log; create only.
	Kind string `json:"kind"`
}

type cloneMemoryRequest struct {
	ProjectID string `json:"project_id"`
}

// Routes returns the memories REST endpoints. Browser calls never carry MCP provenance, so every use-case
// call here passes an empty via.
func (h *Handler) Routes() http.Handler {
	mux := httpx.NewServeMux()
	mux.HandleFunc("POST /api/memories", h.create)
	mux.HandleFunc("GET /api/memories", h.list)
	mux.HandleFunc("GET /api/memories/{id}", h.get)
	mux.HandleFunc("PUT /api/memories/{id}", h.update)
	mux.HandleFunc("DELETE /api/memories/{id}", h.delete)
	mux.HandleFunc("GET /api/memories/{id}/history", h.history)
	mux.HandleFunc("GET /api/memories/{id}/versions/{version}", h.getVersion)
	mux.HandleFunc("POST /api/memories/{id}/versions/{version}/restore", h.restoreVersion)
	mux.HandleFunc("POST /api/memories/{id}/clone", h.clone)
	mux.HandleFunc("POST /api/memories/{id}/publish", h.publish)
	mux.HandleFunc("POST /api/memories/{id}/discard", h.discard)
	mux.HandleFunc("GET /api/memories/review", h.getReview)
	mux.HandleFunc("PUT /api/memories/review", h.setReview)
	mux.HandleFunc("POST /api/memories/interview", h.createInterview)
	mux.HandleFunc("GET /api/memories/interview-template", h.getInterviewTemplate)
	mux.HandleFunc("PUT /api/memories/interview-template", h.saveInterviewTemplate)
	mux.HandleFunc("GET /api/memories/interview-answers", h.listAnswers)
	mux.HandleFunc("PUT /api/memories/interview-answers", h.saveAnswer)
	mux.HandleFunc("POST /api/memories/interview-answers/skip", h.skipAnswer)
	mux.HandleFunc("POST /api/memories/interview-answers/clear", h.clearAnswer)
	mux.HandleFunc("GET /api/memories/interview-sources", h.listSources)
	mux.HandleFunc("POST /api/memories/interview-sources", h.addSource)
	mux.HandleFunc("PATCH /api/memories/interview-sources/{id}", h.updateSource)
	mux.HandleFunc("DELETE /api/memories/interview-sources/{id}", h.removeSource)
	mux.HandleFunc("GET /api/memories/interview-drafts", h.listDrafts)
	mux.HandleFunc("DELETE /api/memories/interview-drafts/{id}", h.dismissDraft)
	mux.HandleFunc("GET /api/memories/proposals", h.listProposals)
	mux.HandleFunc("POST /api/memories/proposals", h.propose)
	mux.HandleFunc("POST /api/memories/proposals/{id}/accept", h.acceptProposal)
	mux.HandleFunc("DELETE /api/memories/proposals/{id}", h.dismissProposal)
	return mux
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	var req saveMemoryRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	m, err := h.svc.CreateWithKind(r.Context(), req.Kind, req.ProjectID, req.Title, req.WhenToUse, req.Body, req.AlwaysIncluded, "")
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, m)
}

// list branches on project_id (one project) or workspace_id (the whole page, grouped by project client-side).
func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	if projectID := r.URL.Query().Get("project_id"); projectID != "" {
		ms, err := h.svc.ListForProject(r.Context(), projectID)
		if err != nil {
			httpx.WriteError(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, ms)
		return
	}
	ms, err := h.svc.List(r.Context(), r.URL.Query().Get("workspace_id"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, ms)
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	m, err := h.svc.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, m)
}

func (h *Handler) update(w http.ResponseWriter, r *http.Request) {
	var req saveMemoryRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	m, err := h.svc.UpdateWithFooter(r.Context(), r.PathValue("id"), req.Title, req.WhenToUse, req.Body, req.AlwaysIncluded, req.Footer, "", req.ExpectedVersion)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, m)
}

func (h *Handler) delete(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.Delete(r.Context(), r.PathValue("id")); err != nil {
		httpx.WriteError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) history(w http.ResponseWriter, r *http.Request) {
	hist, err := h.svc.History(r.Context(), r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, hist)
}

func (h *Handler) getVersion(w http.ResponseWriter, r *http.Request) {
	version, err := strconv.Atoi(r.PathValue("version"))
	if err != nil {
		httpx.WriteError(w, apperrs.ErrInvalid)
		return
	}
	v, err := h.svc.GetVersion(r.Context(), r.PathValue("id"), version)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, v)
}

// restoreVersion saves the version as a new one on top and answers with the memory as it now stands.
func (h *Handler) restoreVersion(w http.ResponseWriter, r *http.Request) {
	version, err := strconv.Atoi(r.PathValue("version"))
	if err != nil {
		httpx.WriteError(w, apperrs.ErrInvalid)
		return
	}
	m, err := h.svc.Revert(r.Context(), r.PathValue("id"), version, "")
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, m)
}

// publish makes the version the person reviewed the one agents read, and answers with the memory as it now stands.
func (h *Handler) publish(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ExpectedVersion int `json:"expected_version"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	own, ok := httpx.OwnDevice(w, r, errPublishOnOwnDevice)
	if !ok {
		return
	}
	m, err := h.svc.Publish(own, r.PathValue("id"), req.ExpectedVersion)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, m)
}

// discard drops the unpublished changes and answers with the memory as it now stands.
func (h *Handler) discard(w http.ResponseWriter, r *http.Request) {
	own, ok := httpx.OwnDevice(w, r, errDiscardOnOwnDevice)
	if !ok {
		return
	}
	m, err := h.svc.Discard(own, r.PathValue("id"), "")
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, m)
}

type reviewSetting struct {
	ProjectID      string `json:"project_id"`
	ReviewRequired bool   `json:"review_required"`
}

func (h *Handler) getReview(w http.ResponseWriter, r *http.Request) {
	projectID := r.URL.Query().Get("project_id")
	on, err := h.svc.ReviewRequired(r.Context(), projectID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, reviewSetting{ProjectID: projectID, ReviewRequired: on})
}

func (h *Handler) setReview(w http.ResponseWriter, r *http.Request) {
	var req reviewSetting
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	own, ok := httpx.OwnDevice(w, r, errReviewSwitchOnOwnDevice)
	if !ok {
		return
	}
	on, err := h.svc.SetReviewRequired(own, req.ProjectID, req.ReviewRequired)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, reviewSetting{ProjectID: req.ProjectID, ReviewRequired: on})
}

func (h *Handler) clone(w http.ResponseWriter, r *http.Request) {
	var req cloneMemoryRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	m, err := h.svc.Clone(r.Context(), r.PathValue("id"), req.ProjectID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, m)
}

type interviewRequest struct {
	ProjectID string `json:"project_id"`
}

func (h *Handler) createInterview(w http.ResponseWriter, r *http.Request) {
	var req interviewRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	m, err := h.svc.CreateInterview(r.Context(), req.ProjectID, "")
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, m)
}

func (h *Handler) getInterviewTemplate(w http.ResponseWriter, r *http.Request) {
	t, err := h.templateFor(r)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, t)
}

// templateFor reads a project's template with project_id, the Interview page's call, else the workspace's.
func (h *Handler) templateFor(r *http.Request) (*InterviewTemplate, error) {
	q := r.URL.Query()
	if projectID := q.Get("project_id"); projectID != "" {
		return h.svc.ProjectInterviewTemplate(r.Context(), projectID)
	}
	return h.svc.InterviewTemplate(r.Context(), q.Get("workspace_id"))
}

type interviewTemplateRequest struct {
	WorkspaceID string `json:"workspace_id"`
	Body        string `json:"body"`
}

func (h *Handler) saveInterviewTemplate(w http.ResponseWriter, r *http.Request) {
	var req interviewTemplateRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	t, err := h.svc.SaveInterviewTemplate(r.Context(), req.WorkspaceID, req.Body)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, t)
}

func (h *Handler) listAnswers(w http.ResponseWriter, r *http.Request) {
	as, err := h.svc.ListAnswers(r.Context(), r.URL.Query().Get("project_id"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, as)
}

type answerRequest struct {
	ProjectID string   `json:"project_id"`
	Round     int      `json:"round"`
	Question  string   `json:"question"`
	Selected  []string `json:"selected"`
	Text      string   `json:"text"`
}

func (h *Handler) saveAnswer(w http.ResponseWriter, r *http.Request) {
	h.writeAnswer(w, r, false)
}

func (h *Handler) skipAnswer(w http.ResponseWriter, r *http.Request) {
	h.writeAnswer(w, r, true)
}

func (h *Handler) writeAnswer(w http.ResponseWriter, r *http.Request, skip bool) {
	var req answerRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	a, err := h.svc.SaveAnswer(r.Context(), InterviewAnswer{
		ProjectID: req.ProjectID, Round: req.Round, Question: req.Question, Selected: req.Selected, Text: req.Text, Skipped: skip,
	})
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, a)
}

func (h *Handler) clearAnswer(w http.ResponseWriter, r *http.Request) {
	var req answerRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	if err := h.svc.ClearAnswer(r.Context(), req.ProjectID, req.Round, req.Question); err != nil {
		httpx.WriteError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) listSources(w http.ResponseWriter, r *http.Request) {
	srcs, err := h.svc.ListSources(r.Context(), r.URL.Query().Get("project_id"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, srcs)
}

type sourceRequest struct {
	ProjectID string `json:"project_id"`
	Kind      string `json:"kind"`
	Ref       string `json:"ref"`
	Label     string `json:"label"`
	Body      string `json:"body"`
	Stance    string `json:"stance"`
}

func (h *Handler) addSource(w http.ResponseWriter, r *http.Request) {
	var req sourceRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	src, err := h.svc.AddSource(r.Context(), InterviewSource{
		ProjectID: req.ProjectID, Kind: req.Kind, Ref: req.Ref, Label: req.Label, Body: req.Body, Stance: req.Stance,
	})
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, src)
}

func (h *Handler) updateSource(w http.ResponseWriter, r *http.Request) {
	var req SourceChange
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	src, err := h.svc.UpdateSource(r.Context(), r.PathValue("id"), req)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, src)
}

func (h *Handler) removeSource(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.RemoveSource(r.Context(), r.PathValue("id")); err != nil {
		httpx.WriteError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) listDrafts(w http.ResponseWriter, r *http.Request) {
	ds, err := h.svc.ListDrafts(r.Context(), r.URL.Query().Get("project_id"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, ds)
}

func (h *Handler) dismissDraft(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.DismissDraft(r.Context(), r.PathValue("id")); err != nil {
		httpx.WriteError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type proposeRequest struct {
	ProjectID string `json:"project_id"`
	TicketID  string `json:"ticket_id"`
	Title     string `json:"title"`
	WhenToUse string `json:"when_to_use"`
	Body      string `json:"body"`
	Evidence  string `json:"evidence"`
}

func (h *Handler) listProposals(w http.ResponseWriter, r *http.Request) {
	ps, err := h.svc.ListProposals(r.Context(), r.URL.Query().Get("project_id"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, ps)
}

func (h *Handler) propose(w http.ResponseWriter, r *http.Request) {
	var req proposeRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	p, err := h.svc.Propose(r.Context(), ProposalInput(req), "")
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, p)
}

// acceptProposal answers the memory the accept created.
func (h *Handler) acceptProposal(w http.ResponseWriter, r *http.Request) {
	var req ProposalText
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	own, ok := httpx.OwnDevice(w, r, errAcceptProposalOnOwnDevice)
	if !ok {
		return
	}
	m, err := h.svc.AcceptProposal(own, r.PathValue("id"), req, "")
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, m)
}

func (h *Handler) dismissProposal(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.DismissProposal(r.Context(), r.PathValue("id")); err != nil {
		httpx.WriteError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
