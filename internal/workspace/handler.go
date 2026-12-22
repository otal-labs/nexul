package workspace

import (
	"net/http"
	"time"

	"github.com/otal-labs/nexul/internal/platform/colors"
	"github.com/otal-labs/nexul/internal/platform/httpx"
)

// Handler adapts the workspace use-cases to the HTTP/JSON gateway (ADR 0019); the browser never talks to MCP.
type Handler struct {
	svc *Service
}

// NewHandler wires the workspace REST gateway over the given service.
func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

// Icon is a pointer to tell "field omitted" (keep current) from `"icon": ""` (clear it explicitly).
type saveProjectRequest struct {
	Name string  `json:"name"`
	Icon *string `json:"icon"`
}

// createProjectRequest is separate from saveProjectRequest since prefix is set once at creation, never renamed.
type createProjectRequest struct {
	Name        string `json:"name"`
	Prefix      string `json:"prefix"`
	WorkspaceID string `json:"workspace_id"`
	Icon        string `json:"icon"`
	// SetupFinished false starts the project in the wizard's setup; omitted, it is finished (ADR 0143).
	SetupFinished *bool `json:"setup_finished"`
}

type changeSetupRequest struct {
	StackID  *string                 `json:"stack_id"`
	EnvKeys  *[]string               `json:"env_keys"`
	Finished *bool                   `json:"finished"`
	Steps    map[SetupStep]SetupMark `json:"steps"`
}

type setPrefixRequest struct {
	Prefix string `json:"prefix"`
}

type reorderProjectsRequest struct {
	IDs         []string `json:"ids"`
	WorkspaceID string   `json:"workspace_id"`
}

type addRepoRequest struct {
	Owner       string `json:"owner"`
	Name        string `json:"name"`
	ConnectorID string `json:"connector_id"`
	Role        string `json:"role"`
}

type setTestsLocationRequest struct {
	TestsLocation string `json:"tests_location"`
}

type saveCategoryRequest struct {
	ProjectID string `json:"project_id"`
	Name      string `json:"name"`
	Color     string `json:"color"`
	// StartsOn and EndsOn, when sent, set or with "" clear a cycle's days; absent keeps them.
	StartsOn *string `json:"starts_on"`
	EndsOn   *string `json:"ends_on"`
}

type reorderCategoriesRequest struct {
	ProjectID string   `json:"project_id"`
	IDs       []string `json:"ids"`
}

type saveTicketTypeRequest struct {
	ProjectID string `json:"project_id"`
	Name      string `json:"name"`
	Color     string `json:"color"`
}

// changeCategoryRequest and changeTicketTypeRequest keep what is absent.
type changeCategoryRequest struct {
	Name     *string       `json:"name"`
	Color    *colors.Color `json:"color"`
	StartsOn *string       `json:"starts_on"`
	EndsOn   *string       `json:"ends_on"`
}

type changeTicketTypeRequest struct {
	Name  *string       `json:"name"`
	Color *colors.Color `json:"color"`
}

type setTicketTypeTemplateRequest struct {
	BodyTemplate string `json:"body_template"`
}

type setTicketTypeDoneChecklistRequest struct {
	Lines []string `json:"lines"`
}

type saveStatusRequest struct {
	ProjectID string `json:"project_id"`
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	Icon      string `json:"icon"`
}

// Routes returns the workspace REST endpoints, mounted behind RequireAuth by the composition root.
func (h *Handler) Routes() http.Handler {
	mux := httpx.NewServeMux()
	mux.HandleFunc("GET /api/projects", h.list)
	mux.HandleFunc("POST /api/projects", h.create)
	mux.HandleFunc("POST /api/projects/reorder", h.reorder)
	mux.HandleFunc("GET /api/projects/{id}", h.get)
	mux.HandleFunc("PATCH /api/projects/{id}", h.rename)
	mux.HandleFunc("POST /api/projects/{id}/prefix", h.setPrefix)
	mux.HandleFunc("PUT /api/projects/{id}/tests-location", h.setTestsLocation)
	mux.HandleFunc("PUT /api/projects/{id}/setup", h.changeSetup)
	mux.HandleFunc("DELETE /api/projects/{id}", h.delete)
	mux.HandleFunc("GET /api/projects/{id}/impact", h.impact)
	mux.HandleFunc("GET /api/projects/{id}/ticket-counts", h.ticketCounts)
	mux.HandleFunc("GET /api/projects/{id}/shipped", h.shipped)
	mux.HandleFunc("GET /api/projects/{id}/access", h.access)
	mux.HandleFunc("GET /api/projects/{id}/repos", h.listRepos)
	mux.HandleFunc("POST /api/projects/{id}/repos", h.addRepo)
	mux.HandleFunc("DELETE /api/projects/repos/{owner}/{name}", h.removeRepo)
	mux.HandleFunc("POST /api/projects/{id}/tickets/{ticketID}", h.moveTicket)

	mux.HandleFunc("GET /api/categories", h.listCategories)
	mux.HandleFunc("POST /api/categories", h.createCategory)
	mux.HandleFunc("POST /api/categories/reorder", h.reorderCategories)
	mux.HandleFunc("GET /api/categories/{id}", h.getCategory)
	mux.HandleFunc("PATCH /api/categories/{id}", h.renameCategory)
	mux.HandleFunc("DELETE /api/categories/{id}", h.deleteCategory)
	mux.HandleFunc("POST /api/categories/{id}/tickets/{ticketID}", h.moveTicketToCategory)
	mux.HandleFunc("DELETE /api/categories/tickets/{ticketID}", h.clearTicketCategory)

	mux.HandleFunc("GET /api/ticket-types", h.listTicketTypes)
	mux.HandleFunc("POST /api/ticket-types", h.createTicketType)
	mux.HandleFunc("POST /api/ticket-types/reorder", h.reorderTicketTypes)
	mux.HandleFunc("GET /api/ticket-types/{id}", h.getTicketType)
	mux.HandleFunc("PATCH /api/ticket-types/{id}", h.renameTicketType)
	mux.HandleFunc("PUT /api/ticket-types/{id}/template", h.setTicketTypeTemplate)
	mux.HandleFunc("PUT /api/ticket-types/{id}/done-checklist", h.setTicketTypeDoneChecklist)
	mux.HandleFunc("DELETE /api/ticket-types/{id}", h.deleteTicketType)

	mux.HandleFunc("GET /api/statuses", h.listStatuses)
	mux.HandleFunc("POST /api/statuses", h.createStatus)
	mux.HandleFunc("POST /api/statuses/reorder", h.reorderStatuses)
	mux.HandleFunc("GET /api/statuses/{id}", h.getStatus)
	mux.HandleFunc("PATCH /api/statuses/{id}", h.renameStatus)
	mux.HandleFunc("DELETE /api/statuses/{id}", h.deleteStatus)
	return mux
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	projects, err := h.svc.List(r.Context(), r.URL.Query().Get("workspace_id"))
	httpx.Reply(w, http.StatusOK, projects, err)
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	var req createProjectRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	create := h.svc.Create
	if req.SetupFinished != nil && !*req.SetupFinished {
		create = h.svc.CreateInSetup
	}
	p, err := create(r.Context(), req.WorkspaceID, req.Name, req.Prefix, ProjectIcon(req.Icon))
	httpx.Reply(w, http.StatusCreated, p, err)
}

func (h *Handler) changeSetup(w http.ResponseWriter, r *http.Request) {
	var req changeSetupRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	p, err := h.svc.ChangeSetup(r.Context(), r.PathValue("id"), SetupChange(req))
	httpx.Reply(w, http.StatusOK, p, err)
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	p, err := h.svc.Get(r.Context(), r.PathValue("id"))
	httpx.Reply(w, http.StatusOK, p, err)
}

func (h *Handler) rename(w http.ResponseWriter, r *http.Request) {
	var req saveProjectRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	p, err := h.svc.Rename(r.Context(), r.PathValue("id"), &req.Name, (*ProjectIcon)(req.Icon))
	httpx.Reply(w, http.StatusOK, p, err)
}

func (h *Handler) setPrefix(w http.ResponseWriter, r *http.Request) {
	var req setPrefixRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	p, err := h.svc.SetPrefix(r.Context(), r.PathValue("id"), req.Prefix)
	httpx.Reply(w, http.StatusOK, p, err)
}

func (h *Handler) setTestsLocation(w http.ResponseWriter, r *http.Request) {
	var req setTestsLocationRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	p, err := h.svc.SetTestsLocation(r.Context(), r.PathValue("id"), TestsLocation(req.TestsLocation))
	httpx.Reply(w, http.StatusOK, p, err)
}

func (h *Handler) delete(w http.ResponseWriter, r *http.Request) {
	httpx.NoContent(w, h.svc.Delete(r.Context(), r.PathValue("id")))
}

func (h *Handler) impact(w http.ResponseWriter, r *http.Request) {
	impact, err := h.svc.DeleteImpact(r.Context(), r.PathValue("id"))
	httpx.Reply(w, http.StatusOK, impact, err)
}

func (h *Handler) ticketCounts(w http.ResponseWriter, r *http.Request) {
	counts, err := h.svc.TicketCounts(r.Context(), r.PathValue("id"))
	httpx.Reply(w, http.StatusOK, counts, err)
}

// shipped is what shipped in the project over since and until, the last week when neither is given.
func (h *Handler) shipped(w http.ResponseWriter, r *http.Request) {
	window, err := ShippedWindowOf(r.URL.Query().Get("since"), r.URL.Query().Get("until"), time.Now())
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	out, err := h.svc.Shipped(r.Context(), r.PathValue("id"), window)
	httpx.Reply(w, http.StatusOK, out, err)
}

// access lists the Restricted members holding access to the project, for project settings' People with access.
func (h *Handler) access(w http.ResponseWriter, r *http.Request) {
	entries, err := h.svc.ProjectAccess(r.Context(), r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"access": entries})
}

func (h *Handler) reorder(w http.ResponseWriter, r *http.Request) {
	var req reorderProjectsRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.NoContent(w, h.svc.Reorder(r.Context(), req.WorkspaceID, req.IDs))
}

func (h *Handler) listRepos(w http.ResponseWriter, r *http.Request) {
	repos, err := h.svc.ListRepos(r.Context(), r.PathValue("id"))
	httpx.Reply(w, http.StatusOK, repos, err)
}

func (h *Handler) addRepo(w http.ResponseWriter, r *http.Request) {
	var req addRepoRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.NoContent(w, h.svc.AddRepo(r.Context(), r.PathValue("id"), req.Owner, req.Name, req.ConnectorID, RepoRole(req.Role)))
}

func (h *Handler) removeRepo(w http.ResponseWriter, r *http.Request) {
	httpx.NoContent(w, h.svc.RemoveRepo(r.Context(), r.PathValue("owner"), r.PathValue("name")))
}

func (h *Handler) moveTicket(w http.ResponseWriter, r *http.Request) {
	httpx.NoContent(w, h.svc.MoveTicket(r.Context(), r.PathValue("ticketID"), r.PathValue("id")))
}

func (h *Handler) listCategories(w http.ResponseWriter, r *http.Request) {
	if projectID := r.URL.Query().Get("project_id"); projectID != "" {
		cats, err := h.svc.ListCategoriesByProject(r.Context(), projectID)
		if err != nil {
			httpx.WriteError(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, cats)
		return
	}
	cats, err := h.svc.ListCategories(r.Context())
	httpx.Reply(w, http.StatusOK, cats, err)
}

func (h *Handler) createCategory(w http.ResponseWriter, r *http.Request) {
	var req saveCategoryRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	c, err := h.svc.CreateCategory(r.Context(), req.ProjectID, req.Name, colors.Color(req.Color), cycleDays(req.StartsOn, req.EndsOn))
	httpx.Reply(w, http.StatusCreated, c, err)
}

func (h *Handler) getCategory(w http.ResponseWriter, r *http.Request) {
	c, err := h.svc.GetCategory(r.Context(), r.PathValue("id"))
	httpx.Reply(w, http.StatusOK, c, err)
}

func (h *Handler) renameCategory(w http.ResponseWriter, r *http.Request) {
	var req changeCategoryRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	c, err := h.svc.UpdateCategory(r.Context(), r.PathValue("id"), req.Name, req.Color, cycleDays(req.StartsOn, req.EndsOn))
	httpx.Reply(w, http.StatusOK, c, err)
}

func (h *Handler) deleteCategory(w http.ResponseWriter, r *http.Request) {
	httpx.NoContent(w, h.svc.DeleteCategory(r.Context(), r.PathValue("id")))
}

func (h *Handler) reorderCategories(w http.ResponseWriter, r *http.Request) {
	var req reorderCategoriesRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.NoContent(w, h.svc.ReorderCategories(r.Context(), req.ProjectID, req.IDs))
}

func (h *Handler) moveTicketToCategory(w http.ResponseWriter, r *http.Request) {
	httpx.NoContent(w, h.svc.MoveTicketToCategory(r.Context(), r.PathValue("ticketID"), r.PathValue("id")))
}

func (h *Handler) clearTicketCategory(w http.ResponseWriter, r *http.Request) {
	httpx.NoContent(w, h.svc.MoveTicketToCategory(r.Context(), r.PathValue("ticketID"), ""))
}

func (h *Handler) listTicketTypes(w http.ResponseWriter, r *http.Request) {
	types, err := h.svc.ListTicketTypesByProject(r.Context(), r.URL.Query().Get("project_id"))
	httpx.Reply(w, http.StatusOK, types, err)
}

func (h *Handler) createTicketType(w http.ResponseWriter, r *http.Request) {
	var req saveTicketTypeRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	tt, err := h.svc.CreateTicketType(r.Context(), req.ProjectID, req.Name, colors.Color(req.Color))
	httpx.Reply(w, http.StatusCreated, tt, err)
}

func (h *Handler) getTicketType(w http.ResponseWriter, r *http.Request) {
	tt, err := h.svc.GetTicketType(r.Context(), r.PathValue("id"))
	httpx.Reply(w, http.StatusOK, tt, err)
}

func (h *Handler) renameTicketType(w http.ResponseWriter, r *http.Request) {
	var req changeTicketTypeRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	tt, err := h.svc.RenameTicketType(r.Context(), r.PathValue("id"), req.Name, req.Color)
	httpx.Reply(w, http.StatusOK, tt, err)
}

func (h *Handler) setTicketTypeTemplate(w http.ResponseWriter, r *http.Request) {
	var req setTicketTypeTemplateRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	tt, err := h.svc.SetTicketTypeTemplate(r.Context(), r.PathValue("id"), req.BodyTemplate)
	httpx.Reply(w, http.StatusOK, tt, err)
}

func (h *Handler) setTicketTypeDoneChecklist(w http.ResponseWriter, r *http.Request) {
	var req setTicketTypeDoneChecklistRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	tt, err := h.svc.SetTicketTypeDoneChecklist(r.Context(), r.PathValue("id"), req.Lines)
	httpx.Reply(w, http.StatusOK, tt, err)
}

func (h *Handler) deleteTicketType(w http.ResponseWriter, r *http.Request) {
	httpx.NoContent(w, h.svc.DeleteTicketType(r.Context(), r.PathValue("id")))
}

func (h *Handler) reorderTicketTypes(w http.ResponseWriter, r *http.Request) {
	var req reorderCategoriesRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.NoContent(w, h.svc.ReorderTicketTypes(r.Context(), req.ProjectID, req.IDs))
}

func (h *Handler) listStatuses(w http.ResponseWriter, r *http.Request) {
	statuses, err := h.svc.ListStatusesByProject(r.Context(), r.URL.Query().Get("project_id"))
	httpx.Reply(w, http.StatusOK, statuses, err)
}

func (h *Handler) createStatus(w http.ResponseWriter, r *http.Request) {
	var req saveStatusRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	st, err := h.svc.CreateStatus(r.Context(), req.ProjectID, req.Name, StatusKind(req.Kind), StatusIcon(req.Icon))
	httpx.Reply(w, http.StatusCreated, st, err)
}

func (h *Handler) getStatus(w http.ResponseWriter, r *http.Request) {
	st, err := h.svc.GetStatus(r.Context(), r.PathValue("id"))
	httpx.Reply(w, http.StatusOK, st, err)
}

func (h *Handler) renameStatus(w http.ResponseWriter, r *http.Request) {
	var req saveStatusRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	st, err := h.svc.RenameStatus(r.Context(), r.PathValue("id"), req.Name, StatusKind(req.Kind), StatusIcon(req.Icon))
	httpx.Reply(w, http.StatusOK, st, err)
}

func (h *Handler) deleteStatus(w http.ResponseWriter, r *http.Request) {
	httpx.NoContent(w, h.svc.DeleteStatus(r.Context(), r.PathValue("id")))
}

func (h *Handler) reorderStatuses(w http.ResponseWriter, r *http.Request) {
	var req reorderCategoriesRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.NoContent(w, h.svc.ReorderStatuses(r.Context(), req.ProjectID, req.IDs))
}

// days is nil when the request sent neither day, so a save without them keeps a cycle's days.
func cycleDays(startsOn, endsOn *string) *CycleDays {
	if startsOn == nil && endsOn == nil {
		return nil
	}
	d := CycleDays{}
	if startsOn != nil {
		d.StartsOn = *startsOn
	}
	if endsOn != nil {
		d.EndsOn = *endsOn
	}
	return &d
}
