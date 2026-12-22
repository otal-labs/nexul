package chat

import (
	"context"
	"maps"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/platform/httpx"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/paging"
)

// Handler adapts the chat use-cases to the HTTP/JSON gateway (ADR 0019); the browser never talks to MCP directly.
type Handler struct {
	svc     *Service
	tickets ProjectTickets
}

// ProjectTickets refuses a caller who may not list a project's tickets, so a board asks for its thread markers by project.
type ProjectTickets interface {
	RequireList(ctx context.Context, projectID string) error
}

// NewHandler wires the chat REST gateway over the given service and the project lookup the thread markers take.
func NewHandler(svc *Service, tickets ProjectTickets) *Handler {
	return &Handler{svc: svc, tickets: tickets}
}

type createChannelRequest struct {
	WorkspaceID string   `json:"workspace_id"`
	Name        string   `json:"name"`
	Private     bool     `json:"private"`
	MemberIDs   []string `json:"member_ids"`
}

type setPrivateRequest struct {
	Private   bool     `json:"private"`
	MemberIDs []string `json:"member_ids"`
}

type addMembersRequest struct {
	UserIDs []string `json:"user_ids"`
}

type createDMRequest struct {
	WorkspaceID    string   `json:"workspace_id"`
	ParticipantIDs []string `json:"participant_ids"`
}

type ticketThreadRequest struct {
	WorkspaceID string `json:"workspace_id"`
}

type docThreadRequest struct {
	WorkspaceID string `json:"workspace_id"`
}

type renameConversationRequest struct {
	Name string `json:"name"`
}

type postMessageRequest struct {
	Body string `json:"body"`
	// File makes the post a note, which only a ticket's thread takes.
	File *NoteFileInput `json:"file,omitempty"`
	// Queue makes an Agent turn the post starts wait behind the one under way instead of steering into it.
	Queue bool `json:"queue,omitempty"`
	// ComputerID runs that turn on one of the poster's computers instead of where the conversation's runs land.
	ComputerID string `json:"computer_id,omitempty"`
	// Anchor makes the post a doc comment on that quoted text, ReplyTo a reply to one (ADR 0286).
	Anchor  string `json:"anchor,omitempty"`
	ReplyTo string `json:"reply_to,omitempty"`
	// Ask is a member's user id: the body is posted as the poster's agent's question to that member's agent (ADR 0302).
	Ask string `json:"ask,omitempty"`
}

type resolveRequest struct {
	Resolved bool `json:"resolved"`
}

type reactRequest struct {
	Emoji   string `json:"emoji"`
	Reacted bool   `json:"reacted"`
}

// scheduleRequest is a scheduled message to save, or on a patch the fields to change; an omitted field keeps its value.
type scheduleRequest struct {
	Body     *string    `json:"body,omitempty"`
	SendAt   *time.Time `json:"send_at,omitempty"`
	Repeats  *Repeat    `json:"repeats,omitempty"`
	Timezone *string    `json:"timezone,omitempty"`
}

// sendScheduledRequest's ExpectedUpdatedAt is the updated_at the press was made on, so a second one is refused; omitted
// skips the check, and so does an empty body.
type sendScheduledRequest struct {
	ExpectedUpdatedAt time.Time `json:"expected_updated_at"`
}

type replaceNoteRequest struct {
	Markdown string `json:"markdown"`
}

// Routes returns the chat REST endpoints.
func (h *Handler) Routes() http.Handler {
	mux := httpx.NewServeMux()
	mux.HandleFunc("GET /api/chat/conversations", h.listConversations)
	mux.HandleFunc("POST /api/chat/channels", h.createChannel)
	mux.HandleFunc("POST /api/chat/voice-channels", h.createVoiceChannel)
	mux.HandleFunc("POST /api/chat/dms", h.createDM)
	mux.HandleFunc("POST /api/chat/tickets/{ticketID}/thread", h.getOrCreateTicketThread)
	mux.HandleFunc("GET /api/chat/tickets/thread-status", h.hasTicketThreads)
	mux.HandleFunc("GET /api/chat/tickets/{ticketID}/notes", h.ticketNotes)
	mux.HandleFunc("POST /api/chat/docs/{docID}/thread", h.getOrCreateDocThread)
	mux.HandleFunc("POST /api/chat/projects/{projectID}/interview-thread", h.getOrCreateInterviewThread)
	mux.HandleFunc("PATCH /api/chat/conversations/{id}", h.renameConversation)
	mux.HandleFunc("DELETE /api/chat/conversations/{id}", h.deleteConversation)
	mux.HandleFunc("PUT /api/chat/conversations/{id}/private", h.setPrivate)
	mux.HandleFunc("POST /api/chat/conversations/{id}/members", h.addMembers)
	mux.HandleFunc("DELETE /api/chat/conversations/{id}/members/{userID}", h.removeMember)
	mux.HandleFunc("POST /api/chat/conversations/{id}/leave", h.leave)
	mux.HandleFunc("GET /api/chat/conversations/{id}/messages", h.listMessages)
	mux.HandleFunc("POST /api/chat/conversations/{id}/messages", h.postMessage)
	mux.HandleFunc("POST /api/chat/conversations/{id}/read", h.markRead)
	mux.HandleFunc("GET /api/chat/unread", h.unreadCounts)
	mux.HandleFunc("PATCH /api/chat/messages/{id}", h.editMessage)
	mux.HandleFunc("DELETE /api/chat/messages/{id}", h.deleteMessage)
	mux.HandleFunc("PUT /api/chat/messages/{id}/note", h.replaceNote)
	mux.HandleFunc("PUT /api/chat/messages/{id}/reactions", h.react)
	mux.HandleFunc("PUT /api/chat/messages/{id}/resolved", h.resolve)
	mux.HandleFunc("GET /api/chat/docs/{docID}/comments", h.docComments)
	mux.HandleFunc("PUT /api/chat/messages/{id}/ask", h.decideAsk)
	mux.HandleFunc("GET /api/chat/conversations/{id}/scheduled-messages", h.listScheduled)
	mux.HandleFunc("POST /api/chat/conversations/{id}/scheduled-messages", h.schedule)
	mux.HandleFunc("PATCH /api/chat/scheduled-messages/{id}", h.updateScheduled)
	mux.HandleFunc("DELETE /api/chat/scheduled-messages/{id}", h.cancelScheduled)
	mux.HandleFunc("POST /api/chat/scheduled-messages/{id}/send", h.sendScheduledNow)
	return mux
}

type conversationPage struct {
	Items []*Conversation `json:"items"`
	Total int             `json:"total"`
}

func (h *Handler) listConversations(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var kinds []Kind
	if raw := q.Get("kind"); raw != "" {
		for _, k := range strings.Split(raw, ",") {
			kinds = append(kinds, Kind(strings.TrimSpace(k)))
		}
	}
	// Without a paging parameter the route answers the whole list, as callers before paging expect.
	if q.Has("limit") || q.Has("offset") {
		offset, _ := strconv.Atoi(q.Get("offset")) //nolint:errcheck // not a number reads as the first page
		limit, _ := strconv.Atoi(q.Get("limit"))   //nolint:errcheck // not a number reads as the default size
		cs, total, err := h.svc.PageConversations(r.Context(), q.Get("workspace_id"), identity.UserID(r.Context()), paging.Window{Offset: offset, Limit: limit}, kinds...)
		if err != nil {
			httpx.WriteError(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, conversationPage{Items: cs, Total: total})
		return
	}
	cs, err := h.svc.ListConversations(r.Context(), q.Get("workspace_id"), identity.UserID(r.Context()), kinds...)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, cs)
}

func (h *Handler) createChannel(w http.ResponseWriter, r *http.Request) {
	h.create(w, r, KindChannel, h.svc.CreateChannel)
}

func (h *Handler) createVoiceChannel(w http.ResponseWriter, r *http.Request) {
	h.create(w, r, KindVoiceChannel, h.svc.CreateVoiceChannel)
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request, kind Kind, public func(ctx context.Context, workspaceID, creatorUserID, name string) (*Conversation, error)) {
	var req createChannelRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	c, err := h.createAs(r.Context(), req, kind, public)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, c)
}

func (h *Handler) createAs(ctx context.Context, req createChannelRequest, kind Kind, public func(ctx context.Context, workspaceID, creatorUserID, name string) (*Conversation, error)) (*Conversation, error) {
	creator := identity.UserID(ctx)
	if req.Private {
		return h.svc.CreatePrivateChannel(ctx, req.WorkspaceID, creator, req.Name, kind, req.MemberIDs)
	}
	return public(ctx, req.WorkspaceID, creator, req.Name)
}

func (h *Handler) setPrivate(w http.ResponseWriter, r *http.Request) {
	var req setPrivateRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	h.writeConversation(w)(h.svc.SetChannelPrivate(r.Context(), r.PathValue("id"), req.Private, req.MemberIDs))
}

func (h *Handler) addMembers(w http.ResponseWriter, r *http.Request) {
	var req addMembersRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	h.writeConversation(w)(h.svc.AddChannelMembers(r.Context(), r.PathValue("id"), req.UserIDs))
}

func (h *Handler) removeMember(w http.ResponseWriter, r *http.Request) {
	h.writeConversation(w)(h.svc.RemoveChannelMembers(r.Context(), r.PathValue("id"), []string{r.PathValue("userID")}))
}

func (h *Handler) leave(w http.ResponseWriter, r *http.Request) {
	h.writeConversation(w)(h.svc.RemoveChannelMembers(r.Context(), r.PathValue("id"), []string{identity.UserID(r.Context())}))
}

func (h *Handler) writeConversation(w http.ResponseWriter) func(*Conversation, error) {
	return func(c *Conversation, err error) {
		if err != nil {
			httpx.WriteError(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, c)
	}
}

func (h *Handler) renameConversation(w http.ResponseWriter, r *http.Request) {
	var req renameConversationRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	c, err := h.svc.RenameChannel(r.Context(), r.PathValue("id"), req.Name)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, c)
}

func (h *Handler) deleteConversation(w http.ResponseWriter, r *http.Request) {
	if _, err := h.svc.DeleteChannel(r.Context(), r.PathValue("id")); err != nil {
		httpx.WriteError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) createDM(w http.ResponseWriter, r *http.Request) {
	var req createDMRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	c, err := h.svc.CreateDM(r.Context(), req.WorkspaceID, identity.UserID(r.Context()), req.ParticipantIDs)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, c)
}

func (h *Handler) getOrCreateTicketThread(w http.ResponseWriter, r *http.Request) {
	var req ticketThreadRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	c, err := h.svc.GetOrCreateTicketThread(r.Context(), req.WorkspaceID, r.PathValue("ticketID"), identity.UserID(r.Context()))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, c)
}

func (h *Handler) getOrCreateDocThread(w http.ResponseWriter, r *http.Request) {
	var req docThreadRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	c, err := h.svc.GetOrCreateDocThread(r.Context(), req.WorkspaceID, r.PathValue("docID"), identity.UserID(r.Context()))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, c)
}

func (h *Handler) getOrCreateInterviewThread(w http.ResponseWriter, r *http.Request) {
	var req ticketThreadRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	c, err := h.svc.GetOrCreateInterviewThread(r.Context(), req.WorkspaceID, r.PathValue("projectID"), identity.UserID(r.Context()))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, c)
}

// hasTicketThreads takes ticket_ids, or project_id for every ticket in the project, so a board's URL stays one size.
func (h *Handler) hasTicketThreads(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	out := map[string]bool{}
	if projectID := q.Get("project_id"); projectID != "" {
		if err := h.tickets.RequireList(r.Context(), projectID); err != nil {
			httpx.WriteError(w, err)
			return
		}
		inProject, err := h.svc.TicketThreadsIn(r.Context(), projectID)
		if err != nil {
			httpx.WriteError(w, err)
			return
		}
		out = inProject
	}
	if raw := q.Get("ticket_ids"); raw != "" {
		named, err := h.svc.HasTicketThreads(r.Context(), strings.Split(raw, ","))
		if err != nil {
			httpx.WriteError(w, err)
			return
		}
		maps.Copy(out, named)
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (h *Handler) ticketNotes(w http.ResponseWriter, r *http.Request) {
	notes, err := h.svc.TicketNotes(r.Context(), r.PathValue("ticketID"), identity.UserID(r.Context()))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, notes)
}

func (h *Handler) listMessages(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit")) //nolint:errcheck // not a number reads as the default size
	ms, err := h.svc.ListMessages(r.Context(), r.PathValue("id"), identity.UserID(r.Context()), limit)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, ms)
}

func (h *Handler) postMessage(w http.ResponseWriter, r *http.Request) {
	var req postMessageRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	m, err := h.post(r.Context(), r.PathValue("id"), req)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, m)
}

func (h *Handler) post(ctx context.Context, conversationID string, req postMessageRequest) (*Message, error) {
	if req.Ask != "" {
		return h.svc.AskAgent(ctx, conversationID, identity.UserID(ctx), req.Ask, req.Body)
	}
	if req.Anchor != "" || req.ReplyTo != "" {
		return h.svc.PostComment(ctx, Comment{ConversationID: conversationID, AuthorID: identity.UserID(ctx), Body: req.Body, Anchor: req.Anchor, ReplyTo: req.ReplyTo})
	}
	if req.File == nil {
		return h.svc.PostMessageFor(ctx, conversationID, identity.UserID(ctx), req.Body, AgentTurn{Queue: req.Queue, ComputerID: req.ComputerID})
	}
	m, _, err := h.svc.PostNote(ctx, conversationID, identity.UserID(ctx), req.Body, *req.File)
	return m, err
}

func (h *Handler) editMessage(w http.ResponseWriter, r *http.Request) {
	var req postMessageRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	m, err := h.svc.EditMessage(r.Context(), r.PathValue("id"), identity.UserID(r.Context()), req.Body)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, m)
}

func (h *Handler) react(w http.ResponseWriter, r *http.Request) {
	var req reactRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	m, err := h.svc.React(r.Context(), r.PathValue("id"), identity.UserID(r.Context()), req.Emoji, req.Reacted)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, m)
}

func (h *Handler) resolve(w http.ResponseWriter, r *http.Request) {
	var req resolveRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	m, err := h.svc.ResolveComment(r.Context(), r.PathValue("id"), identity.UserID(r.Context()), req.Resolved)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, m)
}

func (h *Handler) docComments(w http.ResponseWriter, r *http.Request) {
	ms, err := h.svc.CommentsOfDoc(r.Context(), r.PathValue("docID"), identity.UserID(r.Context()), r.URL.Query().Get("open") == "true")
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, ms)
}

func (h *Handler) replaceNote(w http.ResponseWriter, r *http.Request) {
	var req replaceNoteRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	m, _, err := h.svc.ReplaceNote(r.Context(), r.PathValue("id"), identity.UserID(r.Context()), req.Markdown)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, m)
}

func (h *Handler) deleteMessage(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.DeleteMessage(r.Context(), r.PathValue("id"), identity.UserID(r.Context())); err != nil {
		httpx.WriteError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) markRead(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.MarkRead(r.Context(), r.PathValue("id"), identity.UserID(r.Context())); err != nil {
		httpx.WriteError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) unreadCounts(w http.ResponseWriter, r *http.Request) {
	counts, err := h.svc.UnreadCounts(r.Context(), r.URL.Query().Get("workspace_id"), identity.UserID(r.Context()))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, counts)
}

// listScheduled is the caller's own scheduled messages in the conversation, soonest first.
func (h *Handler) listScheduled(w http.ResponseWriter, r *http.Request) {
	ms, _, err := h.svc.PageScheduledMessages(r.Context(), r.PathValue("id"), identity.UserID(r.Context()), paging.Window{Limit: paging.MaxLimit})
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, ms)
}

func (h *Handler) schedule(w http.ResponseWriter, r *http.Request) {
	var req scheduleRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	in := ScheduleInput{Body: valueOf(req.Body), SendAt: valueOf(req.SendAt), Repeats: valueOf(req.Repeats), Timezone: valueOf(req.Timezone)}
	m, err := h.svc.ScheduleMessage(r.Context(), r.PathValue("id"), identity.UserID(r.Context()), in)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, m)
}

func (h *Handler) updateScheduled(w http.ResponseWriter, r *http.Request) {
	var req scheduleRequest
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	m, err := h.svc.UpdateScheduledMessage(r.Context(), r.PathValue("id"), identity.UserID(r.Context()), ScheduleChange(req))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, m)
}

func (h *Handler) cancelScheduled(w http.ResponseWriter, r *http.Request) {
	if err := h.svc.CancelScheduledMessage(r.Context(), r.PathValue("id"), identity.UserID(r.Context())); err != nil {
		httpx.WriteError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) sendScheduledNow(w http.ResponseWriter, r *http.Request) {
	var req sendScheduledRequest
	if r.ContentLength != 0 {
		if err := httpx.DecodeJSON(r, &req); err != nil {
			httpx.WriteError(w, err)
			return
		}
	}
	m, err := h.svc.SendScheduledMessageNow(r.Context(), r.PathValue("id"), identity.UserID(r.Context()), req.ExpectedUpdatedAt)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, m)
}

// valueOf is what p points at, or the zero value when it is nil.
func valueOf[T any](p *T) T {
	if p == nil {
		var zero T
		return zero
	}
	return *p
}

func (h *Handler) decideAsk(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Accept bool `json:"accept"`
	}
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, err)
		return
	}
	own, ok := httpx.OwnDevice(w, r, errDecideAskOnOwnDevice)
	if !ok {
		return
	}
	m, err := h.svc.DecideAsk(own, r.PathValue("id"), identity.UserID(r.Context()), req.Accept)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, m)
}
