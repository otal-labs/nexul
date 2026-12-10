package tickets

import (
	"fmt"
	"net/http"
	"strings"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/httpx"
)

// CIRoutes turn a project's CI test reports on and off (ADR 0280).
func (h *Handler) CIRoutes() http.Handler {
	mux := httpx.NewServeMux()
	mux.HandleFunc("GET /api/projects/{id}/ci-reports", h.ciReports)
	mux.HandleFunc("PUT /api/projects/{id}/ci-reports", h.setCIReports)
	mux.HandleFunc("GET /api/projects/{id}/ci-tests", h.ciTestHistory)
	return mux
}

// A CI job sends a report per suite, so each address gets 1 a second with a burst of 20, checked before the token, so a
// stranger's 401s are bounded too; the route-wide limit is a backstop far above that.
const (
	ciReportsPerAddress  = 1
	ciReportAddressBurst = 20
	ciReportsRouteRate   = 50
	ciReportsRouteBurst  = 100
	maxCIReportAddresses = 10_000
)

// CIReportRoutes take CI's reports, signed in with a project's report token alone, never a session.
func (h *Handler) CIReportRoutes() http.Handler {
	limit := httpx.NewAddrLimiter(ciReportsPerAddress, ciReportAddressBurst, ciReportsRouteRate, ciReportsRouteBurst, maxCIReportAddresses)
	mux := httpx.NewServeMux()
	mux.HandleFunc("POST /api/ci-reports", func(w http.ResponseWriter, r *http.Request) {
		if !limit.Allow(r) {
			w.Header().Set("Retry-After", "1")
			httpx.WriteError(w, fmt.Errorf("%w: at most %d reports a second from one address", apperrs.ErrRateLimited, ciReportsPerAddress))
			return
		}
		h.reportCI(w, r)
	})
	return mux
}

func (h *Handler) ciReports(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.CIReports(r.Context(), r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (h *Handler) setCIReports(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	out, err := h.svc.SetCIReportsOn(r.Context(), r.PathValue("id"), req.Enabled)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (h *Handler) reportCI(w http.ResponseWriter, r *http.Request) {
	token, bearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !bearer {
		token = ""
	}
	q := r.URL.Query()
	target := CIReportTarget{Repository: q.Get("repository"), Commit: q.Get("commit"), Branch: q.Get("branch"), Suite: q.Get("suite"), RunURL: q.Get("run_url")}
	out, err := h.svc.ReportCI(r.Context(), strings.TrimSpace(token), target, r.Body)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, out)
}

func (h *Handler) ciTestHistory(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.CITestHistory(r.Context(), r.PathValue("id"), r.URL.Query())
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}
