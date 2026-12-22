package auth

import (
	"cmp"
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/paging"
)

func (h *Handler) listMembers(w http.ResponseWriter, r *http.Request) {
	members, err := h.svc.ListMembers(r.Context(), currentUserID(r))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string][]string{"members": members})
}

func (h *Handler) lookupMembers(w http.ResponseWriter, r *http.Request) {
	matches, err := h.svc.LookupMembers(r.Context(), currentUserID(r), r.URL.Query().Get("q"))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string][]LoginMatch{"matches": matches})
}

type memberRequest struct {
	Login string `json:"login"`
}

func (h *Handler) addMember(w http.ResponseWriter, r *http.Request) {
	var req memberRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	if err := h.svc.AddMember(r.Context(), currentUserID(r), req.Login); err != nil {
		httpx.WriteError(w, err)
		return
	}
	members, err := h.svc.ListMembers(r.Context(), currentUserID(r))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string][]string{"members": members})
}

func (h *Handler) removeMember(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.RemoveMember(r.Context(), currentUserID(r), r.PathValue("login")); err != nil {
		httpx.WriteError(w, err)
		return
	}
	members, err := h.svc.ListMembers(r.Context(), currentUserID(r))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string][]string{"members": members})
}

func (h *Handler) listAccounts(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	accounts, err := h.svc.ListAccounts(ctx, currentUserID(r))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	out := make([]accountResponse, 0, len(accounts))
	for _, account := range accounts {
		out = append(out, accountResponse{
			ID: account.ID, Login: account.Login, Name: account.Name,
			AvatarURL: account.AvatarURL, Status: account.AccountStatus, CreatedAt: account.CreatedAt,
		})
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"accounts": out})
}

type accessReviewPage struct {
	Items      []AccessReviewPerson `json:"items"`
	Total      int                  `json:"total"`
	StaleDays  int                  `json:"stale_days"`
	HasMore    bool                 `json:"has_more"`
	NextOffset int                  `json:"next_offset"`
}

// accessReview pages every account, stale first; stale_days sets how long unused counts as stale.
func (h *Handler) accessReview(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	offset, _ := strconv.Atoi(q.Get("offset"))        //nolint:errcheck // not a number reads as the first page
	limit, _ := strconv.Atoi(q.Get("limit"))          //nolint:errcheck // not a number reads as the default size
	staleDays, _ := strconv.Atoi(q.Get("stale_days")) //nolint:errcheck // not a number reads as the default
	window := paging.Window{Offset: offset, Limit: limit}.Clamped()
	items, total, err := h.svc.AccessReview(r.Context(), currentUserID(r), staleDays, window)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	next := window.Offset + len(items)
	httpx.WriteJSON(w, http.StatusOK, accessReviewPage{
		Items: items, Total: total, StaleDays: cmp.Or(staleDays, DefaultStaleDays), HasMore: next < total, NextOffset: next,
	})
}

type accessReviewCredentialsPage struct {
	Items      []AccessReviewCredential `json:"items"`
	Total      int                      `json:"total"`
	StaleDays  int                      `json:"stale_days"`
	HasMore    bool                     `json:"has_more"`
	NextOffset int                      `json:"next_offset"`
}

// accessReviewCredentials pages every live credential no person signs in with, stale first, for the instance Owner.
func (h *Handler) accessReviewCredentials(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	offset, _ := strconv.Atoi(q.Get("offset"))        //nolint:errcheck // not a number reads as the first page
	limit, _ := strconv.Atoi(q.Get("limit"))          //nolint:errcheck // not a number reads as the default size
	staleDays, _ := strconv.Atoi(q.Get("stale_days")) //nolint:errcheck // not a number reads as the default
	window := paging.Window{Offset: offset, Limit: limit}.Clamped()
	items, total, err := h.svc.AccessReviewCredentials(r.Context(), currentUserID(r), staleDays, window)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	next := window.Offset + len(items)
	httpx.WriteJSON(w, http.StatusOK, accessReviewCredentialsPage{
		Items: items, Total: total, StaleDays: cmp.Or(staleDays, DefaultStaleDays), HasMore: next < total, NextOffset: next,
	})
}

type accessReviewSignOffsPage struct {
	Items      []AccessReviewSignOff `json:"items"`
	Total      int                   `json:"total"`
	HasMore    bool                  `json:"has_more"`
	NextOffset int                   `json:"next_offset"`
}

// accessReviewSignOffs pages who signed off each access review and when, newest first, for the instance Owner.
func (h *Handler) accessReviewSignOffs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	offset, _ := strconv.Atoi(q.Get("offset")) //nolint:errcheck // not a number reads as the first page
	limit, _ := strconv.Atoi(q.Get("limit"))   //nolint:errcheck // not a number reads as the default size
	window := paging.Window{Offset: offset, Limit: limit}.Clamped()
	items, total, err := h.svc.AccessReviewSignOffs(r.Context(), currentUserID(r), window)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	next := window.Offset + len(items)
	httpx.WriteJSON(w, http.StatusOK, accessReviewSignOffsPage{Items: items, Total: total, HasMore: next < total, NextOffset: next})
}

func (h *Handler) signOffAccessReview(w http.ResponseWriter, r *http.Request) {
	own, ok := httpx.OwnDevice(w, r, errReviewOnOwnDevice)
	if !ok {
		return
	}
	httpx.NoContent(w, h.svc.SignOffAccessReview(own))
}

type accessReviewReminderState struct {
	On bool `json:"on"`
}

func (h *Handler) accessReviewReminder(w http.ResponseWriter, r *http.Request) {
	on, err := h.svc.AccessReviewReminderOn(r.Context(), currentUserID(r))
	httpx.Reply(w, http.StatusOK, accessReviewReminderState{On: on}, err)
}

func (h *Handler) setAccessReviewReminder(w http.ResponseWriter, r *http.Request) {
	own, ok := httpx.OwnDevice(w, r, errReviewOnOwnDevice)
	if !ok {
		return
	}
	var req accessReviewReminderState
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.Reply(w, http.StatusOK, req, h.svc.SetAccessReviewReminder(own, req.On))
}

type accountResponse struct {
	ID        string        `json:"id"`
	Login     string        `json:"login"`
	Name      string        `json:"name"`
	AvatarURL string        `json:"avatar_url"`
	Status    AccountStatus `json:"status"`
	CreatedAt time.Time     `json:"created_at"`
}

type updateAccountStatusRequest struct {
	Status AccountStatus `json:"status"`
}

func (h *Handler) updateAccountStatus(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	var req updateAccountStatusRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.NoContent(w, h.svc.UpdateAccountStatus(ctx, currentUserID(r), r.PathValue("id"), req.Status))
}

func (h *Handler) disableAccount(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	httpx.NoContent(w, h.svc.DisableAccount(ctx, currentUserID(r), r.PathValue("id")))
}

func (h *Handler) reactivateAccount(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	httpx.NoContent(w, h.svc.ReactivateAccount(ctx, currentUserID(r), r.PathValue("id")))
}

func (h *Handler) removeAccount(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	httpx.NoContent(w, h.svc.RemoveAccount(ctx, currentUserID(r), r.PathValue("id")))
}

func (h *Handler) restoreAccount(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	httpx.NoContent(w, h.svc.RestoreAccount(ctx, currentUserID(r), r.PathValue("id")))
}
