package plays

import (
	"errors"
	"fmt"
	"net/http"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
)

// Handler adapts the plays use-cases to the HTTP/JSON gateway (ADR 0019).
type Handler struct {
	svc *Service
}

// NewHandler wires the plays REST gateway over the given service.
func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

type playRequest struct {
	Label              string   `json:"label"`
	Type               Type     `json:"type"`
	Description        string   `json:"description"`
	Instructions       string   `json:"instructions"`
	Enabled            bool     `json:"enabled"`
	ShowWhenStage      *Stage   `json:"show_when_stage"`
	ExcludedProjectIDs []string `json:"excluded_project_ids"`
	// Repository is app or tests; omitted, it is app on create and kept on update.
	Repository Repository `json:"repository"`
	// Needs are labels a computer must have to take its runs; omitted, none on create and kept on update.
	Needs *[]string `json:"needs"`
	// Toolset is full, read_only or tickets_docs; omitted, it is full on create and kept on update.
	Toolset mcptool.Toolset `json:"toolset"`
	// WritesMemories lets narrowed runs write memories; omitted, off on create and kept on update.
	WritesMemories *bool `json:"writes_memories"`
	// Inputs are what a run asks for; omitted, none on create and kept on update.
	Inputs *[]Input `json:"inputs"`
	// Model is the provider, model and options its runs use; omitted, none on create and kept on update, {} clears it.
	Model *ModelPick `json:"model"`
}

// Routes are mounted under the tenancy domain's /api/workspaces prefix.
func (h *Handler) Routes() http.Handler {
	mux := httpx.NewServeMux()
	mux.HandleFunc("GET /api/workspaces/{workspaceID}/plays", h.list)
	mux.HandleFunc("GET /api/workspaces/{workspaceID}/plays/applicable", h.listApplicable)
	mux.HandleFunc("POST /api/workspaces/{workspaceID}/plays", h.create)
	mux.HandleFunc("GET /api/workspaces/{workspaceID}/plays/{playID}", h.get)
	mux.HandleFunc("PATCH /api/workspaces/{workspaceID}/plays/{playID}", h.update)
	mux.HandleFunc("DELETE /api/workspaces/{workspaceID}/plays/{playID}", h.delete)
	mux.HandleFunc("GET /api/workspaces/{workspaceID}/plays/{playID}/rename-impact", h.renameImpact)
	mux.HandleFunc("GET /api/workspaces/{workspaceID}/plays/{playID}/stats", h.runStats)
	mux.HandleFunc("GET /api/workspaces/{workspaceID}/plays/{playID}/auto-plays", h.listAutoPlays)
	mux.HandleFunc("POST /api/workspaces/{workspaceID}/plays/{playID}/auto-plays", h.createAutoPlay)
	mux.HandleFunc("PATCH /api/workspaces/{workspaceID}/plays/{playID}/auto-plays/{autoPlayID}", h.updateAutoPlay)
	mux.HandleFunc("DELETE /api/workspaces/{workspaceID}/plays/{playID}/auto-plays/{autoPlayID}", h.deleteAutoPlay)
	return mux
}

// listedJSON is the plays list's wire row: a listed play, plus its auto plays and how many are switched on, for a caller
// who reads them.
type listedJSON struct {
	Listed
	AutoPlaysOn *int         `json:"auto_plays_on,omitempty"`
	AutoPlays   *[]*AutoPlay `json:"auto_plays,omitempty"`
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	workspaceID := r.PathValue("workspaceID")
	list, err := h.svc.List(r.Context(), workspaceID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	out, err := h.withAutoPlaysOn(r, workspaceID, list)
	httpx.Reply(w, http.StatusOK, out, err)
}

// withAutoPlaysOn reads the listed plays' auto plays in one batch; without autoplays:read the plays go out without the count.
func (h *Handler) withAutoPlaysOn(r *http.Request, workspaceID string, list []Listed) ([]listedJSON, error) {
	ids := make([]string, 0, len(list))
	for _, p := range list {
		ids = append(ids, p.ID)
	}
	byPlay, err := h.svc.AutoPlaysByPlay(r.Context(), workspaceID, ids)
	readable := !errors.Is(err, apperrs.ErrForbidden)
	if err != nil && readable {
		return nil, err
	}
	out := make([]listedJSON, 0, len(list))
	for _, p := range list {
		row := listedJSON{Listed: p}
		if readable {
			on := 0
			for _, a := range byPlay[p.ID] {
				if a.Enabled {
					on++
				}
			}
			row.AutoPlaysOn = &on
			autoPlays := byPlay[p.ID]
			row.AutoPlays = &autoPlays
		}
		out = append(out, row)
	}
	return out, nil
}

// listApplicable serves a target's Plays section: the run buttons the caller may see and fire.
func (h *Handler) listApplicable(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	typeStr := q.Get("type")
	if typeStr == "" {
		httpx.WriteError(w, fmt.Errorf("%w: type is required", apperrs.ErrInvalid))
		return
	}
	var stage *Stage
	if raw := q.Get("stage"); raw != "" {
		s := Stage(raw)
		stage = &s
	}
	list, err := h.svc.ListApplicable(r.Context(), r.PathValue("workspaceID"), actorIDFromRequest(r), q.Get("project_id"), Type(typeStr), stage)
	httpx.Reply(w, http.StatusOK, list, err)
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	var req playRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	p, err := h.svc.Create(r.Context(), r.PathValue("workspaceID"), createInputFrom(req))
	if err != nil {
		writePlayError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, p)
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	p, err := h.svc.Get(r.Context(), r.PathValue("workspaceID"), r.PathValue("playID"))
	httpx.Reply(w, http.StatusOK, p, err)
}

func (h *Handler) update(w http.ResponseWriter, r *http.Request) {
	var req playRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	p, err := h.svc.Update(r.Context(), r.PathValue("workspaceID"), r.PathValue("playID"), updateInputFrom(req))
	if err != nil {
		writePlayError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, p)
}

func (h *Handler) runStats(w http.ResponseWriter, r *http.Request) {
	stats, err := h.svc.RunStats(r.Context(), r.PathValue("workspaceID"), r.PathValue("playID"))
	httpx.Reply(w, http.StatusOK, stats, err)
}

// renameImpact answers the play dialog before a rename: which automations would still call the old label.
func (h *Handler) renameImpact(w http.ResponseWriter, r *http.Request) {
	impact, err := h.svc.RenameImpact(r.Context(), r.PathValue("workspaceID"), r.PathValue("playID"), r.URL.Query().Get("label"))
	httpx.Reply(w, http.StatusOK, impact, err)
}

func (h *Handler) delete(w http.ResponseWriter, r *http.Request) {
	httpx.NoContent(w, h.svc.Delete(r.Context(), r.PathValue("workspaceID"), r.PathValue("playID")))
}

func actorIDFromRequest(r *http.Request) string {
	if a, ok := identity.ActorFromCtx(r.Context()); ok {
		return a.ID
	}
	return ""
}

func createInputFrom(req playRequest) CreateInput {
	in := CreateInput{
		Label: req.Label, Type: req.Type, Description: req.Description, Instructions: req.Instructions,
		Enabled: req.Enabled, ShowWhenStage: req.ShowWhenStage, ExcludedProjectIDs: req.ExcludedProjectIDs, Repository: req.Repository,
		Toolset: req.Toolset, WritesMemories: req.WritesMemories != nil && *req.WritesMemories,
	}
	if req.Needs != nil {
		in.Needs = *req.Needs
	}
	if req.Inputs != nil {
		in.Inputs = *req.Inputs
	}
	if req.Model != nil {
		in.Model = *req.Model
	}
	return in
}

func updateInputFrom(req playRequest) UpdateInput {
	return UpdateInput{
		Label: req.Label, Description: req.Description, Instructions: req.Instructions,
		Enabled: req.Enabled, ShowWhenStage: req.ShowWhenStage, ExcludedProjectIDs: req.ExcludedProjectIDs, Repository: req.Repository,
		Needs: req.Needs, Toolset: req.Toolset, WritesMemories: req.WritesMemories, Inputs: req.Inputs, Model: req.Model,
	}
}

// writePlayError keys a taken label under the label field, the only conflict a play's create or update meets.
func writePlayError(w http.ResponseWriter, err error) {
	if errors.Is(err, apperrs.ErrConflict) {
		httpx.WriteFieldError(w, err, "label")
		return
	}
	httpx.WriteError(w, err)
}
