package auth

import (
	"context"
	"net/http"

	"github.com/otal-labs/nexul/internal/platform/httpx"
)

// bootstrapStatus reports how far first run has got (ADR 0040); public, side-effect free.
func (h *Handler) bootstrapStatus(w http.ResponseWriter, r *http.Request) {
	st, err := h.svc.cfg.Settings.Get(r.Context())
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	open, err := h.svc.SetupOpen(r.Context())
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	// A dev login gets by without a GitHub App, so once it has signed someone in the app opens instead of closed setup.
	devSignedIn := h.svc.DevLoginEnabled() && !open
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"configured":         st.Configured() || devSignedIn,
		"reconfigurable":     st.Configured() && open,
		"google_configured":  st.ProviderConfigured(ProviderGoogle),
		"discord_configured": st.ProviderConfigured(ProviderDiscord),
		"setup_open":         open,
		"instance_url":       st.InstanceURL,
		"local":              h.svc.cfg.Local,
		"passkeys":           h.svc.PasskeysAvailable(h.spaOrigin(r)),
	})
}

type unlockRequest struct {
	Code string `json:"code"`
}

// unlockSetup trades the setup code for a setup pass; public, throttled per client address.
func (h *Handler) unlockSetup(w http.ResponseWriter, r *http.Request) {
	var req unlockRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	pass, err := h.svc.UnlockSetup(r.Context(), httpx.ClientAddr(r), req.Code)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, pass)
}

// SetupRoutes returns the first-run endpoints behind RequireAuth, mounted at /api/setup.
func (h *Handler) SetupRoutes() http.Handler {
	mux := httpx.NewServeMux()
	mux.HandleFunc("PUT /api/setup/instance-url", h.setSetupInstanceURL)
	mux.HandleFunc("POST /api/setup/github-app/start", h.startGitHubManifest)
	mux.HandleFunc("POST /api/setup/github-app/callback", h.completeGitHubManifest)
	mux.HandleFunc("GET /api/setup/public-address", h.publicAddress)
	return mux
}

type setupInstanceURLRequest struct {
	URL string `json:"url"`
}

func (h *Handler) setSetupInstanceURL(w http.ResponseWriter, r *http.Request) {
	var req setupInstanceURLRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	instanceURL, err := h.svc.SetSetupInstanceURL(r.Context(), currentUserID(r), req.URL)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]string{"instance_url": instanceURL})
}

func (h *Handler) publicAddress(w http.ResponseWriter, r *http.Request) {
	addr, err := h.svc.PublicAddress(r.Context(), currentUserID(r))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, addr)
}

type bootstrapRequest struct {
	InstanceURL  string `json:"instance_url"`
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	// AppSlug is the GitHub App's URL slug, needed by connectors' install; collected here since Connect predates Settings.
	AppSlug string `json:"app_slug"`
}

// bootstrap stores the GitHub App credentials (and the instance URL when first run has not) on a fresh instance; setup pass only.
func (h *Handler) bootstrap(w http.ResponseWriter, r *http.Request) {
	var req bootstrapRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	st, err := h.svc.Bootstrap(r.Context(), currentUserID(r), req.InstanceURL, req.ClientID, req.ClientSecret, req.AppSlug)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"instance_url":     st.InstanceURL,
		"settings_version": st.SettingsVersion,
		"client_id":        st.GitHubOAuthClientID,
		"configured":       st.Configured(),
	})
}

// bootstrapVerify runs the one GitHub App check named by ?check= (204 or GitHub's verdict) and stores nothing; setup pass only.
func (h *Handler) bootstrapVerify(w http.ResponseWriter, r *http.Request) {
	var req bootstrapRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	if err := h.runBootstrapCheck(r.Context(), currentUserID(r), r.URL.Query().Get("check"), req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) runBootstrapCheck(ctx context.Context, callerID, check string, req bootstrapRequest) error {
	if check == "instance_url" {
		return h.svc.VerifyBootstrapInstanceURL(ctx, callerID, req.InstanceURL)
	}
	return h.svc.BootstrapVerify(ctx, callerID, check, req.ClientID, req.ClientSecret, req.AppSlug)
}
