package email

import (
	"errors"
	"net/http"
	"time"

	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/mail"
)

// Handler adapts the email use-cases to the HTTP/JSON gateway (ADR 0019).
type Handler struct {
	svc *Service
}

// NewHandler wires the email REST gateway over the given service.
func NewHandler(svc *Service) *Handler {
	return &Handler{svc: svc}
}

// Routes returns the instance's mail settings, its test send, and the caller's own missed-item mail.
func (h *Handler) Routes() http.Handler {
	mux := httpx.NewServeMux()
	mux.HandleFunc("GET /api/email", h.get)
	mux.HandleFunc("PATCH /api/email", h.update)
	mux.HandleFunc("POST /api/email/test", h.test)
	mux.HandleFunc("GET /api/email/preference", h.preference)
	mux.HandleFunc("PUT /api/email/preference", h.setPreference)
	mux.HandleFunc("GET /api/projects/{id}/mail-address", h.projectAddress)
	mux.HandleFunc("PUT /api/projects/{id}/mail-address", h.setProjectAddress)
	return mux
}

// PublicRoutes is the unsubscribe link's action, which the person a mail reached takes without signing in.
func (h *Handler) PublicRoutes() http.Handler {
	mux := httpx.NewServeMux()
	mux.HandleFunc("POST /api/email/unsubscribe", h.unsubscribe)
	mux.HandleFunc("POST /api/inbound-email", h.receive)
	return mux
}

type patchRequest struct {
	Host     *string `json:"host"`
	Port     *string `json:"port"`
	Username *string `json:"username"`
	Password *string `json:"password"`
	From     *string `json:"from"`
	Enabled  *bool   `json:"enabled"`
	Remove   bool    `json:"remove"`

	InboundEnabled *bool   `json:"inbound_enabled"`
	InboundAddress *string `json:"inbound_address"`
	InboundSecret  *string `json:"inbound_secret"`
	RepliesEnabled *bool   `json:"replies_enabled"`
}

// readWindow is how long the relay has to send one mail.
const readWindow = 30 * time.Second

type projectAddressRequest struct {
	Enabled bool `json:"enabled"`
}

type testRequest struct {
	To string `json:"to"`
}

type unsubscribeRequest struct {
	Token string `json:"token"`
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	st, err := h.svc.Settings(r.Context())
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, st)
}

func (h *Handler) update(w http.ResponseWriter, r *http.Request) {
	var req patchRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	own, ok := httpx.OwnDevice(w, r, ErrSettingsOnOwnDevice)
	if !ok {
		return
	}
	st, err := h.svc.Update(own, Patch(req))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, st)
}

func (h *Handler) test(w http.ResponseWriter, r *http.Request) {
	var req testRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	if err := h.svc.SendTest(r.Context(), req.To); err != nil {
		httpx.WriteError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) preference(w http.ResponseWriter, r *http.Request) {
	p, err := h.svc.Preference(r.Context(), identity.UserID(r.Context()))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, p)
}

func (h *Handler) setPreference(w http.ResponseWriter, r *http.Request) {
	var req PreferencePatch
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	p, err := h.svc.SetPreference(r.Context(), identity.UserID(r.Context()), req)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, p)
}

func (h *Handler) unsubscribe(w http.ResponseWriter, r *http.Request) {
	var req unsubscribeRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	if err := h.svc.Unsubscribe(r.Context(), req.Token); err != nil {
		httpx.WriteError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) projectAddress(w http.ResponseWriter, r *http.Request) {
	a, err := h.svc.ProjectAddress(r.Context(), r.PathValue("id"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, a)
}

func (h *Handler) setProjectAddress(w http.ResponseWriter, r *http.Request) {
	var req projectAddressRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	a, err := h.svc.SetProjectAddress(r.Context(), r.PathValue("id"), req.Enabled)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, a)
}

// receive hands the relay's mail to the use-case, which checks the switch and the signed headers before reading it.
func (h *Handler) receive(w http.ResponseWriter, r *http.Request) {
	//nolint:errcheck // The server sets only a header timeout, so a slow sender could hold the read open; a test recorder cannot set one.
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(readWindow))
	res, err := h.svc.Receive(r.Context(), Delivery{
		Timestamp: r.Header.Get("X-Nexul-Timestamp"), Recipient: r.Header.Get("X-Nexul-Recipient"),
		Signature: r.Header.Get("X-Nexul-Signature"), Body: http.MaxBytesReader(w, r.Body, mail.MaxInbound),
	})
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) || errors.Is(err, mail.ErrTooLarge) {
		httpx.WriteJSON(w, http.StatusRequestEntityTooLarge, httpx.Envelope{Message: httpx.Message(mail.ErrTooLarge), Code: "TOO_LARGE"})
		return
	}
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, res)
}
