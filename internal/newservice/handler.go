package newservice

import (
	"net/http"

	"github.com/otal-labs/nexul/internal/platform/httpx"
)

// Handler adapts the use-cases to the HTTP/JSON gateway (ADR 0019).
type Handler struct {
	svc *Service
}

// NewHandler wires the routes over svc.
func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

// Routes returns the endpoints of a project's new services.
func (h *Handler) Routes() http.Handler {
	mux := httpx.NewServeMux()
	mux.HandleFunc("GET /api/projects/{id}/new-services", h.list)
	mux.HandleFunc("GET /api/projects/{id}/new-services/accounts", h.accounts)
	mux.HandleFunc("POST /api/projects/{id}/new-services/plan", h.plan)
	mux.HandleFunc("POST /api/projects/{id}/new-services", h.start)
	mux.HandleFunc("GET /api/projects/{id}/new-services/{new_service_id}", h.get)
	mux.HandleFunc("POST /api/projects/{id}/new-services/{new_service_id}/run", h.run)
	mux.HandleFunc("DELETE /api/projects/{id}/new-services/{new_service_id}", h.dismiss)
	return mux
}

type runList struct {
	Items []Run `json:"items"`
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	runs, err := h.svc.List(r.Context(), r.PathValue("id"))
	httpx.Reply(w, http.StatusOK, runList{runs}, err)
}

type accountList struct {
	Accounts []Account `json:"accounts"`
}

func (h *Handler) accounts(w http.ResponseWriter, r *http.Request) {
	accounts, err := h.svc.Accounts(r.Context(), r.PathValue("id"))
	httpx.Reply(w, http.StatusOK, accountList{accounts}, err)
}

func (h *Handler) plan(w http.ResponseWriter, r *http.Request) {
	var a Answers
	if err := httpx.DecodeJSON(r, &a); err != nil {
		httpx.WriteError(w, err)
		return
	}
	p, err := h.svc.Plan(r.Context(), r.PathValue("id"), a)
	httpx.Reply(w, http.StatusOK, p, err)
}

func (h *Handler) start(w http.ResponseWriter, r *http.Request) {
	var a Answers
	if err := httpx.DecodeJSON(r, &a); err != nil {
		httpx.WriteError(w, err)
		return
	}
	run, err := h.svc.Start(r.Context(), r.PathValue("id"), a)
	httpx.Reply(w, http.StatusCreated, run, err)
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	run, err := h.svc.Get(r.Context(), r.PathValue("id"), r.PathValue("new_service_id"))
	httpx.Reply(w, http.StatusOK, run, err)
}

func (h *Handler) run(w http.ResponseWriter, r *http.Request) {
	run, err := h.svc.Run(r.Context(), r.PathValue("id"), r.PathValue("new_service_id"))
	httpx.Reply(w, http.StatusOK, run, err)
}

func (h *Handler) dismiss(w http.ResponseWriter, r *http.Request) {
	httpx.NoContent(w, h.svc.Dismiss(r.Context(), r.PathValue("id"), r.PathValue("new_service_id")))
}
