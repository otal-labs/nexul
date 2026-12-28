package workspace

import (
	"net/http"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/httpx"
)

// NotificationHandler is mounted behind RequireAuth by the composition root.
type NotificationHandler struct {
	svc         *NotificationService
	currentUser func(*http.Request) string
}

// NewNotificationHandler's currentUser extracts the authenticated user's ID from the request context.
func NewNotificationHandler(svc *NotificationService, currentUser func(*http.Request) string) *NotificationHandler {
	return &NotificationHandler{svc: svc, currentUser: currentUser}
}

// Routes returns the notifications REST endpoints; list, unread-count, and read-all take an optional workspace_id.
func (h *NotificationHandler) Routes() http.Handler {
	mux := httpx.NewServeMux()
	mux.HandleFunc("GET /api/notifications", h.list)
	mux.HandleFunc("GET /api/notifications/unread-count", h.unreadCount)
	mux.HandleFunc("POST /api/notifications/{id}/read", h.markRead)
	mux.HandleFunc("POST /api/notifications/{id}/unread", h.markUnread)
	mux.HandleFunc("POST /api/notifications/read-all", h.markAllRead)
	mux.HandleFunc("GET /api/notifications/shipped-digest", h.shippedDigest)
	mux.HandleFunc("PUT /api/notifications/shipped-digest", h.setShippedDigest)
	return mux
}

func (h *NotificationHandler) list(w http.ResponseWriter, r *http.Request) {
	userID := h.currentUser(r)
	if userID == "" {
		httpx.WriteError(w, apperrs.ErrUnauthorized)
		return
	}
	f := InboxFilter{WorkspaceID: r.URL.Query().Get("workspace_id"), UnreadOnly: r.URL.Query().Get("unread_only") == "true"}
	ns, _, err := h.svc.Page(r.Context(), userID, f, httpx.Window(r))
	httpx.Reply(w, http.StatusOK, ns, err)
}

type unreadCountResponse struct {
	Count      int            `json:"count"`
	Workspaces map[string]int `json:"workspaces"`
}

func (h *NotificationHandler) unreadCount(w http.ResponseWriter, r *http.Request) {
	userID := h.currentUser(r)
	if userID == "" {
		httpx.WriteError(w, apperrs.ErrUnauthorized)
		return
	}
	byWorkspace, err := h.svc.UnreadByWorkspace(r.Context(), userID, r.URL.Query().Get("workspace_id"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	n := 0
	for _, c := range byWorkspace {
		n += c
	}
	httpx.WriteJSON(w, http.StatusOK, unreadCountResponse{Count: n, Workspaces: byWorkspace})
}

func (h *NotificationHandler) markRead(w http.ResponseWriter, r *http.Request) {
	userID := h.currentUser(r)
	if userID == "" {
		httpx.WriteError(w, apperrs.ErrUnauthorized)
		return
	}
	httpx.NoContent(w, h.svc.MarkRead(r.Context(), userID, r.PathValue("id")))
}

func (h *NotificationHandler) markUnread(w http.ResponseWriter, r *http.Request) {
	userID := h.currentUser(r)
	if userID == "" {
		httpx.WriteError(w, apperrs.ErrUnauthorized)
		return
	}
	httpx.NoContent(w, h.svc.MarkUnread(r.Context(), userID, r.PathValue("id")))
}

func (h *NotificationHandler) markAllRead(w http.ResponseWriter, r *http.Request) {
	userID := h.currentUser(r)
	if userID == "" {
		httpx.WriteError(w, apperrs.ErrUnauthorized)
		return
	}
	httpx.NoContent(w, h.svc.MarkAllRead(r.Context(), userID, r.URL.Query().Get("workspace_id")))
}

// shippedDigestState is whether the caller gets the weekly what-shipped notice.
type shippedDigestState struct {
	On bool `json:"on"`
}

func (h *NotificationHandler) shippedDigest(w http.ResponseWriter, r *http.Request) {
	userID := h.currentUser(r)
	if userID == "" {
		httpx.WriteError(w, apperrs.ErrUnauthorized)
		return
	}
	on, err := h.svc.ShippedDigestOn(r.Context(), userID)
	httpx.Reply(w, http.StatusOK, shippedDigestState{On: on}, err)
}

func (h *NotificationHandler) setShippedDigest(w http.ResponseWriter, r *http.Request) {
	userID := h.currentUser(r)
	if userID == "" {
		httpx.WriteError(w, apperrs.ErrUnauthorized)
		return
	}
	var req shippedDigestState
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	err := h.svc.SetShippedDigest(r.Context(), userID, req.On)
	httpx.Reply(w, http.StatusOK, req, err)
}
