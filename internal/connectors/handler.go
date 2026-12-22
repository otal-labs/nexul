package connectors

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/secretref"
)

const oauthStateCookie = "nexul_connector_oauth_state"

// Handler adapts the connectors use-cases to the HTTP/JSON gateway (ADR 0019).
type Handler struct {
	svc *Service
}

// NewHandler wires the connectors REST gateway over the given service.
func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

// Routes returns the connectors REST endpoints, mounted behind RequireAuth at /api/connectors.
func (h *Handler) Routes() http.Handler {
	mux := httpx.NewServeMux()
	mux.HandleFunc("GET /api/connectors", h.list)
	mux.HandleFunc("GET /api/connectors/managers", h.managers)
	mux.HandleFunc("GET /api/connectors/{id}/oauth/start", h.oauthStart)
	mux.HandleFunc("POST /api/connectors/{id}/manual/verify", h.verifyManual)
	mux.HandleFunc("POST /api/connectors/{id}/manual", h.saveManual)
	mux.HandleFunc("POST /api/connectors/{id}/disconnect", h.disconnect)
	mux.HandleFunc("GET /api/connectors/{id}/app-config", h.appConfig)
	mux.HandleFunc("PUT /api/connectors/{id}/app-config", h.setAppConfig)
	mux.HandleFunc("POST /api/connectors/{id}/private-key/verify", h.verifyPrivateKey)
	mux.HandleFunc("PUT /api/connectors/{id}/private-key", h.setPrivateKey)
	mux.HandleFunc("DELETE /api/connectors/{id}/private-key", h.removePrivateKey)
	return mux
}

// PublicRoutes lives under /auth/: a provider redirect has no Authorization header and would 401 under RequireAuth.
func (h *Handler) PublicRoutes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /auth/connectors/{id}/callback", h.oauthCallback)
	return mux
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	st, err := h.svc.List(r.Context())
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, st)
}

// managers answers who may read any connector with the secrets managers the server holds a token for, each with its
// state; it names no manager but by its reference scheme.
func (h *Handler) managers(w http.ResponseWriter, r *http.Request) {
	managers, err := h.svc.Managers(r.Context())
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string][]secretref.ManagerState{"managers": managers})
}

// oauthStart begins a sign-in at the provider, its state kept in a cookie the callback checks.
func (h *Handler) oauthStart(w http.ResponseWriter, r *http.Request) {
	userID := identity.UserID(r.Context())
	if userID == "" {
		httpx.WriteError(w, apperrs.ErrUnauthorized)
		return
	}
	start, err := h.svc.StartOAuth(r.Context(), r.PathValue("id"), userID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	h.setStateCookie(w, r, start.State, start.Life)
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"url": start.URL})
}

func (h *Handler) setStateCookie(w http.ResponseWriter, r *http.Request, state string, life time.Duration) {
	http.SetCookie(w, &http.Cookie{
		Name:     oauthStateCookie,
		Value:    state,
		Path:     "/",
		MaxAge:   int(life.Seconds()),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   h.secure(r),
	})
}

// secure is whether the browser reaches this server over https, also through a proxy that ends TLS.
func (h *Handler) secure(r *http.Request) bool {
	return r.TLS != nil || strings.HasPrefix(strings.ToLower(h.svc.InstanceURL(r.Context())), "https://")
}

// oauthCallback verifies the state cookie, completes the sign-in, and redirects to the SPA; failures redirect too.
func (h *Handler) oauthCallback(w http.ResponseWriter, r *http.Request) {
	connectorID, state := r.PathValue("id"), r.URL.Query().Get("state")
	cookie, err := r.Cookie(oauthStateCookie)
	if err != nil || cookie.Value == "" || cookie.Value != state {
		h.redirectSPAError(w, r, connectorID, errSignInState.Error())
		return
	}
	http.SetCookie(w, &http.Cookie{Name: oauthStateCookie, Value: "", MaxAge: -1, Path: "/", HttpOnly: true, Secure: h.secure(r)})
	next, err := h.svc.CompleteOAuth(r.Context(), connectorID, state, r.URL.Query().Get("code"))
	if err != nil {
		h.redirectSPAError(w, r, connectorID, err.Error())
		return
	}
	if next != nil {
		h.setStateCookie(w, r, next.State, next.Life)
		http.Redirect(w, r, next.URL, http.StatusFound)
		return
	}
	http.Redirect(w, r, h.spaBase(r)+"/settings/connectors?connector="+url.QueryEscape(connectorID)+"&connected=1", http.StatusFound)
}

// spaBase resolves the configured instance URL, not r.Host: a split-origin dev API origin isn't browser-reachable.
func (h *Handler) spaBase(r *http.Request) string {
	if base := h.svc.InstanceURL(r.Context()); base != "" {
		return base
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

// redirectSPAError lands an OAuth-callback failure back in the SPA Settings page, where ConnectorsSection toasts it.
func (h *Handler) redirectSPAError(w http.ResponseWriter, r *http.Request, connectorID, msg string) {
	http.Redirect(w, r,
		h.spaBase(r)+"/settings/connectors?connector="+url.QueryEscape(connectorID)+"&error="+url.QueryEscape(msg),
		http.StatusFound)
}

// saveManual is the non-OAuth connect path; Verify runs before anything is stored, so a bad credential never saves.
// verifyManual runs the provider check only (204 or the provider's error), leaving storage to saveManual.
func (h *Handler) verifyManual(w http.ResponseWriter, r *http.Request) {
	if identity.UserID(r.Context()) == "" {
		httpx.WriteError(w, apperrs.ErrUnauthorized)
		return
	}
	var fields map[string]string
	if err := json.NewDecoder(r.Body).Decode(&fields); err != nil {
		httpx.WriteError(w, fmt.Errorf("%w: invalid request body", apperrs.ErrInvalid))
		return
	}
	if key := r.URL.Query().Get("check"); key != "" {
		detail, err := h.svc.VerifyManualCheck(r.Context(), r.PathValue("id"), fields, key)
		if err != nil {
			httpx.WriteError(w, err)
			return
		}
		if detail == "" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]string{"detail": detail})
		return
	}
	if err := h.svc.VerifyManualCredentials(r.Context(), r.PathValue("id"), fields); err != nil {
		httpx.WriteError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) saveManual(w http.ResponseWriter, r *http.Request) {
	connectorID := r.PathValue("id")
	userID := identity.UserID(r.Context())
	if userID == "" {
		httpx.WriteError(w, apperrs.ErrUnauthorized)
		return
	}
	var fields map[string]string
	if err := json.NewDecoder(r.Body).Decode(&fields); err != nil {
		httpx.WriteError(w, fmt.Errorf("%w: invalid request body", apperrs.ErrInvalid))
		return
	}
	st, err := h.svc.SaveManualCredentials(r.Context(), connectorID, userID, fields)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, st)
}

func (h *Handler) disconnect(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.Disconnect(r.Context(), r.PathValue("id")); err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "disconnected"})
}

// appConfig reads connectorID's app registration without its secret.
func (h *Handler) appConfig(w http.ResponseWriter, r *http.Request) {
	st, err := h.svc.AppConfigStatus(r.Context(), r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, st)
}

// setAppConfig stores connectorID's app-level OAuth registration (CN3a); the use-case enforces connectors:write.
func (h *Handler) setAppConfig(w http.ResponseWriter, r *http.Request) {
	connectorID := r.PathValue("id")
	userID := identity.UserID(r.Context())
	var body struct {
		ClientID     string `json:"client_id"`
		ClientSecret string `json:"client_secret"`
		BaseURL      string `json:"base_url"`
		AppSlug      string `json:"app_slug"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		httpx.WriteError(w, fmt.Errorf("%w: invalid request body", apperrs.ErrInvalid))
		return
	}
	st, err := h.svc.SetAppConfig(r.Context(), userID, connectorID, body.ClientID, body.ClientSecret, body.BaseURL, body.AppSlug)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, st)
}

type privateKeyRequest struct {
	PrivateKey string `json:"private_key"`
}

func decodePrivateKey(r *http.Request) (string, error) {
	var body privateKeyRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		return "", fmt.Errorf("%w: invalid request body", apperrs.ErrInvalid)
	}
	return body.PrivateKey, nil
}

// verifyPrivateKey is the ticker's one check: GitHub accepts the key as this App. Nothing is stored.
func (h *Handler) verifyPrivateKey(w http.ResponseWriter, r *http.Request) {
	key, err := decodePrivateKey(r)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	if err := h.svc.VerifyPrivateKey(r.Context(), identity.UserID(r.Context()), r.PathValue("id"), key); err != nil {
		httpx.WriteError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// setPrivateKey stores the App's private key once GitHub accepts it; the response says only that one is set.
func (h *Handler) setPrivateKey(w http.ResponseWriter, r *http.Request) {
	key, err := decodePrivateKey(r)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	st, err := h.svc.SetPrivateKey(r.Context(), identity.UserID(r.Context()), r.PathValue("id"), key)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, st)
}

func (h *Handler) removePrivateKey(w http.ResponseWriter, r *http.Request) {
	st, err := h.svc.RemovePrivateKey(r.Context(), identity.UserID(r.Context()), r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, st)
}

func newNonce() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate oauth state: %w", err)
	}
	return hex.EncodeToString(b), nil
}
