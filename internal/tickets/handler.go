package tickets

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/platform/colors"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/paging"
)

// Handler adapts tickets use-cases to HTTP/JSON, since the browser never talks to MCP directly.
type Handler struct {
	svc *Service
}

// NewHandler wires the tickets REST gateway over the given service.
func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

type saveTicketRequest struct {
	Title         string `json:"title"`
	Body          string `json:"body"`
	DocID         string `json:"doc_id"`
	Developer     string `json:"developer"`
	Tester        string `json:"tester"`
	ProjectID     string `json:"project_id"`
	CategoryID    string `json:"category_id"`
	TypeID        string `json:"type_id"`
	OriginID      string `json:"origin_id"`
	OriginUnknown bool   `json:"origin_unknown"`
	ParentID      string `json:"parent_id"`
	Priority      string `json:"priority"`
}

type updateStatusRequest struct {
	Status Status `json:"status"`
}

type updateTicketRequest struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	// ExpectedUpdatedAt is the updated_at the edit started from, so a newer save refuses it; omitted skips the check.
	ExpectedUpdatedAt time.Time `json:"expected_updated_at"`
}

type setTypeRequest struct {
	TypeID string `json:"type_id"`
}

type setSourceRequest struct {
	DocID string `json:"doc_id"`
}

type setDueOnRequest struct {
	DueOn string `json:"due_on"`
}

type setPriorityRequest struct {
	Priority string `json:"priority"`
}

// claimResponse is the one place a claim's id is returned: only its holder may renew it.
type claimResponse struct {
	Ticket  *Ticket `json:"ticket"`
	ClaimID string  `json:"claim_id"`
}

// claimRequest takes or renews a claim; minutes defaults to DefaultClaimMinutes, and claim_id renews the claim it names.
type claimRequest struct {
	Minutes int    `json:"minutes"`
	ClaimID string `json:"claim_id"`
}

type setPersonRequest struct {
	Login string `json:"login"`
}

type updatePositionRequest struct {
	Position int `json:"position"`
}

type labelRequest struct {
	Label string `json:"label"`
}

type linkPRRequest struct {
	Owner  string `json:"owner"`
	Repo   string `json:"repo"`
	Number int    `json:"number"`
	Title  string `json:"title"`
	SHA    string `json:"sha"`
}

type linkBranchRequest struct {
	Owner  string `json:"owner"`
	Repo   string `json:"repo"`
	Branch string `json:"branch"`
}

// ticketLinks is the ticket page's development-section payload.
type ticketLinks struct {
	PRs      []PRLink     `json:"prs"`
	Branches []BranchLink `json:"branches"`
}

type devStatusRequest struct {
	TicketIDs []string `json:"ticket_ids"`
}

type setLabelColorRequest struct {
	ProjectID string `json:"project_id"`
	Color     string `json:"color"`
}

type labelColorsRequest struct {
	ProjectID string   `json:"project_id"`
	Labels    []string `json:"labels"`
}

// Routes returns the tickets REST endpoints.
func (h *Handler) Routes() http.Handler {
	mux := httpx.NewServeMux()
	mux.HandleFunc("POST /api/tickets", h.create)
	mux.HandleFunc("GET /api/projects/{id}/feedback-board", h.getBoard)
	mux.HandleFunc("PUT /api/projects/{id}/feedback-board", h.saveBoard)
	mux.HandleFunc("PUT /api/projects/{id}/feedback-board/requests/{request_id}", h.archiveBoardRequest)
	mux.HandleFunc("POST /api/projects/{id}/feedback-board/requests/{request_id}/ticket", h.promoteBoardRequest)
	mux.HandleFunc("GET /api/tickets", h.list)
	mux.HandleFunc("GET /api/tickets/search", h.search)
	mux.HandleFunc("GET /api/tickets/labels", h.listAllLabels)
	mux.HandleFunc("POST /api/tickets/labels/colors", h.labelColors)
	mux.HandleFunc("PUT /api/tickets/labels/{label}/color", h.setLabelColor)
	mux.HandleFunc("DELETE /api/tickets/labels/colors/{label}", h.deleteLabel)
	mux.HandleFunc("POST /api/tickets/dev-status", h.devStatus)
	mux.HandleFunc("POST /api/tickets/doc-feedback", h.reportDoc)
	mux.HandleFunc("POST /api/tickets/from-message", h.fromMessage)
	mux.HandleFunc("GET /api/tickets/blockers", h.unclearedBlockers)
	mux.HandleFunc("GET /api/tickets/sub-progress", h.subProgress)
	mux.HandleFunc("GET /api/tickets/due", h.due)
	mux.HandleFunc("GET /api/tickets/evidence", h.provenTickets)
	mux.HandleFunc("GET /api/tickets/lanes", h.lane)
	mux.HandleFunc("GET /api/tickets/{id}", h.get)
	mux.HandleFunc("PATCH /api/tickets/{id}", h.update)
	mux.HandleFunc("PATCH /api/tickets/{id}/status", h.updateStatus)
	mux.HandleFunc("PATCH /api/tickets/{id}/position", h.updatePosition)
	mux.HandleFunc("PATCH /api/tickets/{id}/type", h.setType)
	mux.HandleFunc("PATCH /api/tickets/{id}/developer", h.setPerson(RoleDeveloper))
	mux.HandleFunc("PATCH /api/tickets/{id}/tester", h.setPerson(RoleTester))
	mux.HandleFunc("PATCH /api/tickets/{id}/due-date", h.setDueOn)
	mux.HandleFunc("PATCH /api/tickets/{id}/priority", h.setPriority)
	mux.HandleFunc("PUT /api/tickets/{id}/claim", h.claim)
	mux.HandleFunc("DELETE /api/tickets/{id}/claim", h.releaseClaim)
	mux.HandleFunc("PATCH /api/tickets/{id}/source", h.setSource)
	mux.HandleFunc("GET /api/tickets/{id}/labels", h.listLabels)
	mux.HandleFunc("POST /api/tickets/{id}/labels", h.addLabel)
	mux.HandleFunc("DELETE /api/tickets/{id}/labels/{label}", h.removeLabel)
	mux.HandleFunc("DELETE /api/tickets/{id}", h.delete)
	mux.HandleFunc("GET /api/tickets/{id}/links", h.listLinks)
	mux.HandleFunc("POST /api/tickets/{id}/prs", h.linkPR)
	mux.HandleFunc("POST /api/tickets/{id}/branches", h.linkBranch)
	mux.HandleFunc("DELETE /api/tickets/{id}/prs", h.unlinkPR)
	mux.HandleFunc("DELETE /api/tickets/{id}/branches", h.unlinkBranch)
	mux.HandleFunc("GET /api/tickets/{id}/ticket-links", h.ticketLinks)
	mux.HandleFunc("PUT /api/tickets/{id}/found-in", h.setFoundIn)
	mux.HandleFunc("DELETE /api/tickets/{id}/found-in", h.removeFoundIn)
	mux.HandleFunc("POST /api/tickets/{id}/blocked-by", h.addBlocker)
	mux.HandleFunc("DELETE /api/tickets/{id}/blocked-by/{blockerId}", h.removeBlocker)
	mux.HandleFunc("PUT /api/tickets/{id}/parent", h.setParent)
	mux.HandleFunc("GET /api/tickets/{id}/release", h.ticketRelease)
	mux.HandleFunc("PUT /api/tickets/{id}/release", h.setRelease)
	mux.HandleFunc("DELETE /api/tickets/{id}/parent", h.removeParent)
	mux.HandleFunc("POST /api/tickets/{id}/merge", h.merge)
	mux.HandleFunc("DELETE /api/tickets/{id}/merge", h.unmerge)
	mux.HandleFunc("DELETE /api/tickets/{id}/merge-proposal", h.dismissMerge)
	mux.HandleFunc("GET /api/tickets/{id}/test-target", h.testTarget)
	mux.HandleFunc("POST /api/tickets/{id}/test/pass", h.testPass)
	mux.HandleFunc("POST /api/tickets/{id}/test/fail", h.testFail)
	mux.HandleFunc("PUT /api/tickets/{id}/tests/{resultID}/classification", h.classifyTest)
	mux.HandleFunc("POST /api/tickets/{id}/reviews", h.reviewPR)
	mux.HandleFunc("GET /api/tickets/{id}/history", h.history)
	mux.HandleFunc("GET /api/tickets/{id}/evidence", h.evidence)
	mux.HandleFunc("GET /api/tickets/{id}/versions/{version}", h.getVersion)
	mux.HandleFunc("POST /api/tickets/{id}/versions/{version}/restore", h.restoreVersion)
	return mux
}

func (h *Handler) history(w http.ResponseWriter, r *http.Request) {
	hist, err := h.svc.History(r.Context(), r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, hist)
}

// versionNumber reads the {version} path value, which counts from 1.
func versionNumber(r *http.Request) (int, error) {
	version, err := strconv.Atoi(r.PathValue("version"))
	if err != nil || version < 1 {
		return 0, fmt.Errorf("%w: version must be a positive integer", apperrs.ErrInvalid)
	}
	return version, nil
}

func (h *Handler) getVersion(w http.ResponseWriter, r *http.Request) {
	version, err := versionNumber(r)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	v, err := h.svc.GetVersion(r.Context(), r.PathValue("id"), version)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, v)
}

func (h *Handler) restoreVersion(w http.ResponseWriter, r *http.Request) {
	version, err := versionNumber(r)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	t, err := h.svc.RestoreVersion(r.Context(), r.PathValue("id"), version)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, t)
}

type docFeedbackRequest struct {
	DocID string `json:"doc_id"`
	Text  string `json:"text"`
	Quote string `json:"quote"`
}

// reportDoc answers 201 when the report opened the doc's feedback ticket and 200 when it joined the open one.
func (h *Handler) reportDoc(w http.ResponseWriter, r *http.Request) {
	var req docFeedbackRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	res, err := h.svc.ReportDoc(r.Context(), DocReport{DocID: req.DocID, Text: req.Text, Quote: req.Quote})
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	if res.Joined {
		httpx.WriteJSON(w, http.StatusOK, res)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, res)
}

type fromMessageRequest struct {
	MessageID string `json:"message_id"`
	ProjectID string `json:"project_id"`
	Title     string `json:"title"`
}

// fromMessage answers 201 when it made the message's ticket and 200 when the message already had one.
func (h *Handler) fromMessage(w http.ResponseWriter, r *http.Request) {
	var req fromMessageRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	res, err := h.svc.CreateFromMessage(r.Context(), MessageTicket{MessageID: req.MessageID, ProjectID: req.ProjectID, Title: req.Title})
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	if res.Joined {
		httpx.WriteJSON(w, http.StatusOK, res)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, res)
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	var req saveTicketRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	t, err := h.svc.Create(r.Context(), req.ProjectID, req.Title, req.Body, req.DocID, req.Developer, CreateOptions{
		CategoryID: req.CategoryID, TypeID: req.TypeID, Tester: req.Tester, OriginID: req.OriginID, OriginUnknown: req.OriginUnknown,
		ParentID: req.ParentID, Priority: Priority(req.Priority),
	})
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, t)
}

// list takes ?without=body for a board, which shows titles only: bodies are most of a list's bytes.
func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	if q := r.URL.Query(); q.Get("waiting_on") != "" || q.Get("ids") != "" || q.Get("view_id") != "" || q.Get("parent_id") != "" || q.Get("release_id") != "" || q.Has("priority") || q.Get("ready") == "true" || q.Get("similar_to") != "" || q.Has("category_id") {
		h.rows(w, r)
		return
	}
	ts, err := h.listFiltered(r)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	out := jsonList(ts)
	if r.URL.Query().Get("without") == "body" {
		for i := range out {
			out[i].Body = ""
		}
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

// ticketRow is what a row of a short list shows of a ticket: its key, title, column and last change.
type ticketRow struct {
	ID        string    `json:"id"`
	ProjectID string    `json:"project_id"`
	Number    int       `json:"number"`
	Title     string    `json:"title"`
	Status    Status    `json:"status"`
	Priority  Priority  `json:"priority"`
	UpdatedAt time.Time `json:"updated_at"`
	// Claim names whose lease a claimed or lapsed lane row is about; the other lists leave it out.
	Claim *Claim `json:"claim,omitempty"`
}

type ticketRowsPage struct {
	Items []ticketRow `json:"items"`
	Total int         `json:"total"`
}

// rows serves one page of the tickets waiting_on (a login, or me), ids (comma separated), a saved view_id, parent_id,
// priority (comma separated, empty for none, highest first), ready=true (free to pick up, next first), similar_to (a
// title being typed, most alike first) or category_id (empty for uncategorized, current for the running cycle) keep, as
// rows, and how many they keep in all: the home's lists, which read a few rows where the board reads the whole project.
func (h *Handler) rows(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	offset, _ := strconv.Atoi(q.Get("offset")) //nolint:errcheck // not a number reads as the first page
	limit, _ := strconv.Atoi(q.Get("limit"))   //nolint:errcheck // not a number reads as the default size
	f := TicketFilter{ProjectID: q.Get("project_id"), WaitingOn: q.Get("waiting_on"), ViewID: q.Get("view_id"), ParentID: q.Get("parent_id"), ReleaseID: q.Get("release_id"),
		Ready: q.Get("ready") == "true", SimilarTo: q.Get("similar_to")}
	if ids := q.Get("ids"); ids != "" {
		f.IDs = strings.Split(ids, ",")
	}
	if q.Has("category_id") {
		category := q.Get("category_id")
		f.CategoryID = &category
	}
	if q.Has("priority") {
		for _, p := range strings.Split(q.Get("priority"), ",") {
			f.Priorities = append(f.Priorities, Priority(p))
		}
	}

	ts, total, err := h.svc.PageTickets(r.Context(), f, paging.Window{Offset: offset, Limit: limit})
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	items := make([]ticketRow, len(ts))
	for i, t := range ts {
		items[i] = ticketRow{ID: t.ID, ProjectID: t.ProjectID, Number: t.Number, Title: t.ShownTitle(), Status: t.Status, Priority: t.Priority, UpdatedAt: t.UpdatedAt}
	}
	httpx.WriteJSON(w, http.StatusOK, ticketRowsPage{Items: items, Total: total})
}

type laneRow struct {
	Ticket ticketRow `json:"ticket"`
	Lane   Lane      `json:"lane"`
	LaneDetail
}

type lanePage struct {
	Items  []laneRow    `json:"items"`
	Total  int          `json:"total"`
	Counts map[Lane]int `json:"counts"`
}

// lane serves one page of a lane for waiting_on (me when absent) in a project or workspace, with every lane's count.
func (h *Handler) lane(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	offset, _ := strconv.Atoi(q.Get("offset")) //nolint:errcheck // not a number reads as the first page
	limit, _ := strconv.Atoi(q.Get("limit"))   //nolint:errcheck // not a number reads as the default size
	f := TicketFilter{ProjectID: q.Get("project_id"), WorkspaceID: q.Get("workspace_id"), WaitingOn: q.Get("waiting_on"), Lane: Lane(q.Get("lane"))}
	page, err := h.svc.PageLane(r.Context(), f, paging.Window{Offset: offset, Limit: limit})
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	items := make([]laneRow, len(page.Items))
	for i, it := range page.Items {
		t := it.Ticket
		items[i] = laneRow{
			Ticket: ticketRow{ID: t.ID, ProjectID: t.ProjectID, Number: t.Number, Title: t.ShownTitle(), Status: t.Status, UpdatedAt: t.UpdatedAt, Claim: t.Claim},
			Lane:   f.Lane, LaneDetail: it.LaneDetail,
		}
	}
	httpx.WriteJSON(w, http.StatusOK, lanePage{Items: items, Total: page.Total, Counts: page.Counts})
}

func (h *Handler) listFiltered(r *http.Request) ([]*Ticket, error) {
	if docID := r.URL.Query().Get("doc_id"); docID != "" {
		return h.svc.ListByDoc(r.Context(), docID)
	}
	if projectID := r.URL.Query().Get("project_id"); projectID != "" {
		if r.URL.Query().Get("without") == "body" {
			return h.svc.ListByProjectWithoutBody(r.Context(), projectID)
		}
		return h.svc.ListByProject(r.Context(), projectID)
	}
	return h.svc.List(r.Context())
}

func (h *Handler) search(w http.ResponseWriter, r *http.Request) {
	results, err := h.svc.Search(r.Context(), r.URL.Query().Get("q"), 0)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, results)
}

// get takes an id or a key; ?workspace= (an id or slug) picks the workspace a key is unique in (ADR 0089).
func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	t, err := h.svc.Resolve(r.Context(), r.URL.Query().Get("workspace"), r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, t)
}

func (h *Handler) update(w http.ResponseWriter, r *http.Request) {
	var req updateTicketRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	t, err := h.svc.UpdateTicketFrom(r.Context(), r.PathValue("id"), req.Title, req.Body, req.ExpectedUpdatedAt)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, t)
}

func (h *Handler) updateStatus(w http.ResponseWriter, r *http.Request) {
	var req updateStatusRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	if req.Status == "" {
		httpx.WriteError(w, fmt.Errorf("%w: status is required", apperrs.ErrInvalid))
		return
	}
	t, err := h.svc.UpdateStatus(r.Context(), r.PathValue("id"), req.Status)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, t)
}

func (h *Handler) updatePosition(w http.ResponseWriter, r *http.Request) {
	var req updatePositionRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	t, err := h.svc.SetPosition(r.Context(), r.PathValue("id"), req.Position)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, t)
}

func (h *Handler) setType(w http.ResponseWriter, r *http.Request) {
	var req setTypeRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	if req.TypeID == "" {
		httpx.WriteError(w, fmt.Errorf("%w: type_id is required", apperrs.ErrInvalid))
		return
	}
	t, err := h.svc.SetType(r.Context(), r.PathValue("id"), req.TypeID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, t)
}

// setSource sets the doc the ticket was derived from; an empty doc_id clears it.
func (h *Handler) setSource(w http.ResponseWriter, r *http.Request) {
	var req setSourceRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	t, err := h.svc.SetSource(r.Context(), r.PathValue("id"), req.DocID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, t)
}

func (h *Handler) setPerson(role Role) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req setPersonRequest
		if err := httpx.DecodeJSON(r, &req); err != nil {
			httpx.WriteError(w, err)
			return
		}
		t, err := h.svc.SetPerson(r.Context(), r.PathValue("id"), role, req.Login)
		if err != nil {
			httpx.WriteError(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, t)
	}
}

// setPriority sets the ticket's priority: urgent, high, normal or low; an empty priority clears it.
func (h *Handler) setPriority(w http.ResponseWriter, r *http.Request) {
	var req setPriorityRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	t, err := h.svc.SetPriority(r.Context(), r.PathValue("id"), req.Priority)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, t)
}

// claim takes the ticket for the caller, or renews their claim; another live claim answers 409 naming its holder.
func (h *Handler) claim(w http.ResponseWriter, r *http.Request) {
	var req claimRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	if req.Minutes == 0 {
		req.Minutes = DefaultClaimMinutes
	}
	t, claimID, err := h.svc.Claim(r.Context(), r.PathValue("id"), req.Minutes, req.ClaimID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, claimResponse{Ticket: t, ClaimID: claimID})
}

// releaseClaim frees the ticket from its claim, whoever holds it.
func (h *Handler) releaseClaim(w http.ResponseWriter, r *http.Request) {
	t, err := h.svc.ReleaseClaim(r.Context(), r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, t)
}

// setDueOn sets the ticket's due date as YYYY-MM-DD; an empty due_on clears it.
func (h *Handler) setDueOn(w http.ResponseWriter, r *http.Request) {
	var req setDueOnRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	t, err := h.svc.SetDueOn(r.Context(), r.PathValue("id"), req.DueOn)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, t)
}

// dueList is the tickets due in a range of days.
type dueList struct {
	Items []ticketJSON `json:"items"`
}

// due lists the workspace's tickets due from..to inclusive.
func (h *Handler) due(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	ts, err := h.svc.DueBetween(r.Context(), q.Get("workspace_id"), q.Get("from"), q.Get("to"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, dueList{Items: jsonList(ts)})
}

func (h *Handler) listLabels(w http.ResponseWriter, r *http.Request) {
	labels, err := h.svc.ListLabels(r.Context(), r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, labels)
}

func (h *Handler) addLabel(w http.ResponseWriter, r *http.Request) {
	var req labelRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	t, err := h.svc.AddLabel(r.Context(), r.PathValue("id"), req.Label)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, t)
}

func (h *Handler) removeLabel(w http.ResponseWriter, r *http.Request) {
	t, err := h.svc.RemoveLabel(r.Context(), r.PathValue("id"), r.PathValue("label"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, t)
}

func (h *Handler) listAllLabels(w http.ResponseWriter, r *http.Request) {
	labels, err := h.svc.ListAllLabels(r.Context(), r.URL.Query().Get("project_id"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, labels)
}

func (h *Handler) setLabelColor(w http.ResponseWriter, r *http.Request) {
	var req setLabelColorRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	lc, err := h.svc.SetLabelColor(r.Context(), req.ProjectID, r.PathValue("label"), colors.Color(req.Color))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, lc)
}

func (h *Handler) deleteLabel(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.DeleteLabel(r.Context(), r.URL.Query().Get("project_id"), r.PathValue("label")); err != nil {
		httpx.WriteError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) labelColors(w http.ResponseWriter, r *http.Request) {
	var req labelColorsRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	out, err := h.svc.LabelColors(r.Context(), req.ProjectID, req.Labels)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (h *Handler) devStatus(w http.ResponseWriter, r *http.Request) {
	var req devStatusRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	statuses, err := h.svc.DevStatus(r.Context(), req.TicketIDs)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, statuses)
}

func (h *Handler) evidence(w http.ResponseWriter, r *http.Request) {
	e, err := h.svc.Evidence(r.Context(), r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, e)
}

// provenTickets maps each proven ticket of project_id to true, for the board's marker.
func (h *Handler) provenTickets(w http.ResponseWriter, r *http.Request) {
	proven, err := h.svc.ProvenTickets(r.Context(), r.URL.Query().Get("project_id"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, proven)
}

func (h *Handler) delete(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.Delete(r.Context(), r.PathValue("id")); err != nil {
		httpx.WriteError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) listLinks(w http.ResponseWriter, r *http.Request) {
	prs, branches, err := h.svc.ListLinks(r.Context(), r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, ticketLinks{PRs: prs, Branches: branches})
}

func (h *Handler) linkPR(w http.ResponseWriter, r *http.Request) {
	var req linkPRRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	if err := h.svc.LinkPR(r.Context(), r.PathValue("id"), PRRef(req)); err != nil {
		httpx.WriteError(w, err)
		return
	}
	prs, branches, err := h.svc.ListLinks(r.Context(), r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, ticketLinks{PRs: prs, Branches: branches})
}

func (h *Handler) linkBranch(w http.ResponseWriter, r *http.Request) {
	var req linkBranchRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	if err := h.svc.LinkBranch(r.Context(), r.PathValue("id"), req.Owner, req.Repo, req.Branch); err != nil {
		httpx.WriteError(w, err)
		return
	}
	prs, branches, err := h.svc.ListLinks(r.Context(), r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, ticketLinks{PRs: prs, Branches: branches})
}

func (h *Handler) unlinkPR(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	number, _ := strconv.Atoi(q.Get("number")) //nolint:errcheck // not a number is 0, which UnlinkPR refuses as invalid
	if err := h.svc.UnlinkPR(r.Context(), r.PathValue("id"), PRRef{Owner: q.Get("owner"), Repo: q.Get("repo"), Number: number}); err != nil {
		httpx.WriteError(w, err)
		return
	}
	h.writeLinks(w, r)
}

func (h *Handler) unlinkBranch(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if err := h.svc.UnlinkBranch(r.Context(), r.PathValue("id"), q.Get("owner"), q.Get("repo"), q.Get("branch")); err != nil {
		httpx.WriteError(w, err)
		return
	}
	h.writeLinks(w, r)
}

func (h *Handler) writeLinks(w http.ResponseWriter, r *http.Request) {
	prs, branches, err := h.svc.ListLinks(r.Context(), r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, ticketLinks{PRs: prs, Branches: branches})
}
