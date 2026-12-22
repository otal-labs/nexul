package automations

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/logging"
)

// HostsHandler adapts the automations host use-cases to the HTTP gateway (ADR 0019).
type HostsHandler struct {
	svc     *HostsService
	dryRuns *DryRunService
}

// WithDryRuns hands hosts the dry runs waiting for them and takes their reports.
func (h *HostsHandler) WithDryRuns(d *DryRunService) *HostsHandler {
	h.dryRuns = d
	return h
}

// NewHostsHandler wires the automations host endpoints over the given service.
func NewHostsHandler(svc *HostsService) *HostsHandler {
	return &HostsHandler{svc: svc}
}

// Routes returns the endpoints mounted behind the user session: list, enroll and remove.
func (h *HostsHandler) Routes() http.Handler {
	mux := httpx.NewServeMux()
	mux.HandleFunc("GET /api/automation-hosts", h.list)
	mux.HandleFunc("POST /api/automation-hosts/enrollments", h.createEnrollment)
	mux.HandleFunc("DELETE /api/automation-hosts/{id}", h.remove)
	return mux
}

// PublicRoutes are the endpoints a host calls without a user session: enrolling with a code, then polling and
// removing itself with its own credential. They must sit outside RequireAuth.
func (h *HostsHandler) PublicRoutes() http.Handler {
	mux := httpx.NewServeMux()
	mux.HandleFunc("POST /api/automation-hosts/enroll", h.enroll)
	mux.HandleFunc("POST /api/automation-hosts/self/remove", h.removeSelf)
	mux.HandleFunc("GET /api/automation-hosts/self/assignments", h.assignments)
	mux.HandleFunc("POST /api/automation-hosts/self/logs", h.logs)
	mux.HandleFunc("POST /api/automation-hosts/self/managers", h.managers)
	mux.HandleFunc("POST /api/automation-hosts/self/dry-runs/{id}", h.dryRunReport)
	mux.HandleFunc("GET /api/automation-hosts/self/workspace", h.workspace)
	return mux
}

func (h *HostsHandler) workspace(w http.ResponseWriter, r *http.Request) {
	lookup, err := h.svc.LookupWorkspace(r.Context(), bearerToken(r), r.URL.Query().Get("slug"))
	httpx.Reply(w, http.StatusOK, lookup, err)
}

func (h *HostsHandler) list(w http.ResponseWriter, r *http.Request) {
	hosts, err := h.svc.List(r.Context())
	httpx.Reply(w, http.StatusOK, hosts, err)
}

// createHostEnrollmentRequest is the POST /api/automation-hosts/enrollments wire shape.
type createHostEnrollmentRequest struct {
	Name    string `json:"name"`
	Machine string `json:"machine,omitempty"`
}

func (h *HostsHandler) createEnrollment(w http.ResponseWriter, r *http.Request) {
	var req createHostEnrollmentRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	e, err := h.svc.CreateEnrollment(r.Context(), req.Name, req.Machine)
	httpx.Reply(w, http.StatusCreated, e, err)
}

func (h *HostsHandler) enroll(w http.ResponseWriter, r *http.Request) {
	var req HostEnrollRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	enrolled, err := h.svc.Enroll(r.Context(), req)
	httpx.Reply(w, http.StatusCreated, enrolled, err)
}

func (h *HostsHandler) remove(w http.ResponseWriter, r *http.Request) {
	httpx.NoContent(w, h.svc.Remove(r.Context(), r.PathValue("id")))
}

func (h *HostsHandler) removeSelf(w http.ResponseWriter, r *http.Request) {
	httpx.NoContent(w, h.svc.RemoveSelf(r.Context(), bearerToken(r)))
}

func (h *HostsHandler) assignments(w http.ResponseWriter, r *http.Request) {
	a, err := h.svc.Assignments(r.Context(), bearerToken(r), r.URL.Query().Get("version"))
	if errors.Is(err, errHostRemoved) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(HostRemovedRefusal)) //nolint:errcheck // the status alone already refuses; the body is the reason
		return
	}
	if err == nil && h.dryRuns != nil {
		a.DryRuns, err = h.dryRuns.Take(r.Context(), bearerToken(r), r.URL.Query().Get("dry_runs") != "")
	}
	httpx.Reply(w, http.StatusOK, a, err)
}

// maxDryRunBody holds the largest report a host makes: 200 calls with 8 KB bodies, escaped.
const maxDryRunBody = 4 << 20

func (h *HostsHandler) dryRunReport(w http.ResponseWriter, r *http.Request) {
	// The body is larger than a stranger may send, so the host is known before it is read.
	if _, _, err := h.svc.liveHost(r.Context(), bearerToken(r)); err != nil {
		httpx.WriteError(w, err)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxDryRunBody)
	var report DryRunReport
	if err := httpx.DecodeJSON(r, &report); err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.NoContent(w, h.dryRuns.Report(r.Context(), bearerToken(r), r.PathValue("id"), report))
}

func (h *HostsHandler) managers(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxLogsBody)
	var body HostManagersReport
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.NoContent(w, h.svc.ReportManagers(r.Context(), bearerToken(r), body.Managers))
}

// maxLogsBody caps a log request like the browser's: a batch is at most logging.MaxBatchBytes of records.
const maxLogsBody = 64 << 10

func (h *HostsHandler) logs(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxLogsBody)
	var body struct {
		Records []logging.Record `json:"records"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.WriteError(w, err)
		return
	}
	if len(body.Records) == 0 || len(body.Records) > logging.MaxBatch {
		httpx.WriteError(w, fmt.Errorf("%w: records must hold 1..%d entries", apperrs.ErrInvalid, logging.MaxBatch))
		return
	}
	httpx.NoContent(w, h.svc.RelayLogs(r.Context(), bearerToken(r), body.Records))
}

func bearerToken(r *http.Request) string {
	return strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
}
