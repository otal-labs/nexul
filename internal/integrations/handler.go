package integrations

import (
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/logging"
)

// Handler adapts integrations use-cases to the HTTP/JSON gateway (ADR 0019); token auth lives in RequireIntegration.
type Handler struct {
	svc *Service
}

// NewHandler wires the integrations REST gateway over the given service.
func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

type installRequest struct {
	Name       string   `json:"name"`
	TrustTier  string   `json:"trust_tier"`
	WebhookURL string   `json:"webhook_url"`
	Scopes     []string `json:"scopes"`
}

type subscribeRequest struct {
	Topic string `json:"topic"`
}

// Routes returns the integrations REST endpoints.
func (h *Handler) Routes() http.Handler {
	mux := httpx.NewServeMux()
	mux.HandleFunc("POST /api/integrations", h.install)
	mux.HandleFunc("GET /api/integrations", h.list)
	mux.HandleFunc("GET /api/integrations/{id}", h.get)
	mux.HandleFunc("PATCH /api/integrations/{id}", h.setScopes)
	mux.HandleFunc("DELETE /api/integrations/{id}", h.revoke)
	mux.HandleFunc("POST /api/integrations/{id}/subscriptions", h.subscribe)
	mux.HandleFunc("GET /api/integrations/{id}/subscriptions", h.listSubscriptions)
	mux.HandleFunc("DELETE /api/integrations/{id}/subscriptions/{topic}", h.unsubscribe)
	mux.HandleFunc("GET /api/integrations/{id}/deliveries", h.listDeliveries)
	mux.HandleFunc("POST /api/integrations/{id}/deliveries/retry", h.retryDeliveries)
	mux.HandleFunc("GET /api/integrations/scopes", h.scopes)
	mux.HandleFunc("GET /api/events/catalog", h.catalog)
	mux.HandleFunc("GET /api/audit", h.audit)
	mux.HandleFunc("GET /api/audit/computer-activity", h.computerActivity)
	mux.HandleFunc("GET /api/audit/verify", h.verifyAudit)
	mux.HandleFunc("GET /api/audit/proof", h.auditProof)
	return mux
}

func (h *Handler) install(w http.ResponseWriter, r *http.Request) {
	var req installRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	own, ok := httpx.OwnDevice(w, r, errIntegrationOnOwnDevice)
	if !ok {
		return
	}
	raw, secret, install, err := h.svc.Install(own, identity.ActorID(r.Context()), req.Name, TrustTier(req.TrustTier), req.WebhookURL, toScopes(req.Scopes))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{
		"install":        install,
		"token":          raw,
		"webhook_secret": secret,
	})
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	installs, err := h.svc.ListInstalls(r.Context(), identity.ActorID(r.Context()))
	httpx.Reply(w, http.StatusOK, map[string]any{"installs": installs}, err)
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	install, err := h.svc.GetInstall(r.Context(), identity.ActorID(r.Context()), r.PathValue("id"))
	httpx.Reply(w, http.StatusOK, install, err)
}

// setScopes replaces what the integration's token may do, which is also what it hears.
func (h *Handler) setScopes(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Scopes []string `json:"scopes"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	own, ok := httpx.OwnDevice(w, r, errIntegrationOnOwnDevice)
	if !ok {
		return
	}
	install, err := h.svc.SetScopes(own, identity.ActorID(r.Context()), r.PathValue("id"), toScopes(req.Scopes))
	httpx.Reply(w, http.StatusOK, install, err)
}

func (h *Handler) revoke(w http.ResponseWriter, r *http.Request) {
	httpx.NoContent(w, h.svc.RevokeInstall(r.Context(), identity.ActorID(r.Context()), r.PathValue("id")))
}

func (h *Handler) subscribe(w http.ResponseWriter, r *http.Request) {
	var req subscribeRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	own, ok := httpx.OwnDevice(w, r, errIntegrationOnOwnDevice)
	if !ok {
		return
	}
	err := h.svc.Subscribe(own, identity.ActorID(r.Context()), r.PathValue("id"), req.Topic)
	httpx.Reply(w, http.StatusCreated, map[string]string{"status": "subscribed"}, err)
}

func (h *Handler) listSubscriptions(w http.ResponseWriter, r *http.Request) {
	subs, err := h.svc.ListSubscriptions(r.Context(), identity.ActorID(r.Context()), r.PathValue("id"))
	httpx.Reply(w, http.StatusOK, map[string]any{"subscriptions": subs}, err)
}

func (h *Handler) unsubscribe(w http.ResponseWriter, r *http.Request) {
	httpx.NoContent(w, h.svc.Unsubscribe(r.Context(), identity.ActorID(r.Context()), r.PathValue("id"), r.PathValue("topic")))
}

func (h *Handler) listDeliveries(w http.ResponseWriter, r *http.Request) {
	deliveries, err := h.svc.ListDeliveries(r.Context(), identity.ActorID(r.Context()), r.PathValue("id"))
	httpx.Reply(w, http.StatusOK, map[string]any{"deliveries": deliveries}, err)
}

func (h *Handler) retryDeliveries(w http.ResponseWriter, r *http.Request) {
	n, err := h.svc.RetryFailed(r.Context(), identity.ActorID(r.Context()), r.PathValue("id"))
	httpx.Reply(w, http.StatusOK, map[string]int{"queued": n}, err)
}

func (h *Handler) catalog(w http.ResponseWriter, r *http.Request) {
	entries, err := h.svc.Catalog(r.Context())
	httpx.Reply(w, http.StatusOK, map[string]any{"catalog": entries}, err)
}

func (h *Handler) scopes(w http.ResponseWriter, _ *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"scopes": Catalog()})
}

func (h *Handler) audit(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit")) //nolint:errcheck // not a number reads as the default size
	entries, err := h.svc.ListAudit(r.Context(), identity.ActorID(r.Context()), limit)
	httpx.Reply(w, http.StatusOK, map[string]any{"audit": entries}, err)
}

func (h *Handler) verifyAudit(w http.ResponseWriter, r *http.Request) {
	after, _ := strconv.ParseInt(r.URL.Query().Get("after"), 10, 64) //nolint:errcheck // not a number reads as 0, the chain's start
	rep, err := h.svc.VerifyAuditChain(r.Context(), identity.ActorID(r.Context()), max(after, 0))
	httpx.Reply(w, http.StatusOK, rep, err)
}

func (h *Handler) auditProof(w http.ResponseWriter, r *http.Request) {
	write, err := h.svc.ExportAuditProof(r.Context(), identity.ActorID(r.Context()))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="audit-proof.zip"`)
	if err := write(idleDeadline{w: w, rc: http.NewResponseController(w)}); err != nil {
		logging.FromCtx(r.Context()).Error("audit proof export failed", "err", err)
	}
}

// exportIdle bounds how long a stalled download keeps the export's read snapshot open, which stops the WAL checkpoint.
const exportIdle = 30 * time.Second

// idleDeadline moves the response's write deadline on with each write, so a slow download finishes and a stalled one ends.
type idleDeadline struct {
	w  io.Writer
	rc *http.ResponseController
}

func (d idleDeadline) Write(p []byte) (int, error) {
	//nolint:errcheck // A writer with no connection, as in tests, cannot take a deadline and needs none.
	_ = d.rc.SetWriteDeadline(time.Now().Add(exportIdle))
	return d.w.Write(p)
}

func (h *Handler) computerActivity(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit")) //nolint:errcheck // not a number reads as the default size
	rows, err := h.svc.ListComputerActivity(r.Context(), identity.ActorID(r.Context()), limit)
	httpx.Reply(w, http.StatusOK, map[string]any{"activity": rows}, err)
}

func toScopes(raw []string) []Scope {
	out := make([]Scope, len(raw))
	for i, s := range raw {
		out[i] = Scope(s)
	}
	return out
}
