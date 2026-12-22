package chat

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"

	"github.com/otal-labs/nexul/internal/platform/identity"
)

// fakeProjectTickets lets one project's tickets be listed; any other project is refused the way an unreadable one is.
type fakeProjectTickets struct{ projectID string }

func (f fakeProjectTickets) RequireList(_ context.Context, projectID string) error {
	if projectID != f.projectID {
		return apperrs.ErrForbidden
	}
	return nil
}

func TestHandler_HasTicketThreads_ByProject(t *testing.T) {
	repo := newFakeRepo()
	repo.projectOf = map[string]string{"t-1": "p-1"}
	s := newTestService(repo)
	_, err := s.GetOrCreateTicketThread(t.Context(), "w-1", "t-1", "u-1")
	require.NoError(t, err)
	h := NewHandler(s, fakeProjectTickets{projectID: "p-1"}).Routes()
	get := func(query string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(identity.WithUserID(t.Context(), "u-1"), http.MethodGet, "/api/chat/tickets/thread-status?"+query, nil))
		return rec
	}

	rec := get("project_id=p-1")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.JSONEq(t, `{"t-1":true}`, rec.Body.String())

	rec = get("ticket_ids=t-1")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.JSONEq(t, `{"t-1":true}`, rec.Body.String(), "ticket_ids keeps working")

	assert.Equal(t, http.StatusForbidden, get("project_id=p-other").Code)
}

func TestHandler_ScheduledMessages_ScheduleChangeSendNowAndCancel(t *testing.T) {
	s := newTestService(newFakeRepo())
	c, err := s.CreateChannel(t.Context(), "w-1", "u-1", "eng")
	require.NoError(t, err)
	h := NewHandler(s, fakeProjectTickets{}).Routes()
	call := func(user, method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(identity.WithUserID(t.Context(), user), method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		h.ServeHTTP(rec, req)
		return rec
	}

	rec := call("u-1", http.MethodPost, "/api/chat/conversations/"+c.ID+"/scheduled-messages",
		`{"body":"Heads up","send_at":"2026-08-27T09:00:00Z","repeats":"weekly","timezone":"Europe/London"}`)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var saved ScheduledMessage
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &saved))

	rec = call("u-1", http.MethodPatch, "/api/chat/scheduled-messages/"+saved.ID, `{"body":"Heads up: moved"}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), `"send_at":"2026-08-27T09:00:00Z"`, "a patch without send_at keeps it")

	assert.Equal(t, http.StatusNotFound, call("u-2", http.MethodDelete, "/api/chat/scheduled-messages/"+saved.ID, "").Code)
	rec = call("u-1", http.MethodPost, "/api/chat/scheduled-messages/"+saved.ID+"/send", "")
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), `"body":"Heads up: moved"`)

	rec = call("u-1", http.MethodGet, "/api/chat/conversations/"+c.ID+"/scheduled-messages", "")
	var listed []ScheduledMessage
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &listed))
	pressed := `{"expected_updated_at":"` + listed[0].UpdatedAt.Format(time.RFC3339) + `"}`
	send := "/api/chat/scheduled-messages/" + saved.ID + "/send"
	assert.Equal(t, http.StatusCreated, call("u-1", http.MethodPost, send, pressed).Code)
	assert.Equal(t, http.StatusConflict, call("u-1", http.MethodPost, send, pressed).Code, "the second press on the same copy")
	rec = call("u-1", http.MethodGet, "/api/chat/conversations/"+c.ID+"/scheduled-messages", "")
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &listed))
	pressed = `{"expected_updated_at":"` + listed[0].UpdatedAt.Format(time.RFC3339) + `"}`
	assert.Equal(t, http.StatusCreated, call("u-1", http.MethodPost, send, pressed).Code, "a press on the copy that shows the last send")
	assert.Equal(t, http.StatusBadRequest, call("u-1", http.MethodPost, send, "{").Code)

	assert.Equal(t, http.StatusNoContent, call("u-1", http.MethodDelete, "/api/chat/scheduled-messages/"+saved.ID, "").Code)
	rec = call("u-1", http.MethodGet, "/api/chat/conversations/"+c.ID+"/scheduled-messages", "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `[]`, rec.Body.String())
}

func TestHandler_DocComments_PostResolveAndList(t *testing.T) {
	s := newTestServiceWithDocAccess(newFakeRepo(), newFakeDocAccess("owner:doc-1", "owner:doc-2"))
	thread, err := s.GetOrCreateDocThread(t.Context(), "w-1", "doc-1", "owner")
	require.NoError(t, err)
	h := NewHandler(s, fakeProjectTickets{}).Routes()
	call := func(user, method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(identity.WithUserID(t.Context(), user), method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		h.ServeHTTP(rec, req)
		return rec
	}

	assert.Equal(t, http.StatusNotFound, call("stranger", http.MethodPost, "/api/chat/conversations/"+thread.ID+"/messages", `{"body":"x","anchor":"a"}`).Code)
	rec := call("owner", http.MethodPost, "/api/chat/conversations/"+thread.ID+"/messages", `{"body":"fix this","anchor":"the sentence"}`)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var comment Message
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &comment))
	assert.Equal(t, "the sentence", comment.Anchor)

	rec = call("owner", http.MethodPut, "/api/chat/messages/"+comment.ID+"/resolved", `{"resolved":true}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), `"resolved_by":"owner"`)
	assert.JSONEq(t, `{"conversation_id":"`+thread.ID+`","comments":[]}`, call("owner", http.MethodGet, "/api/chat/docs/doc-1/comments?open=true", "").Body.String())
	assert.Contains(t, call("owner", http.MethodGet, "/api/chat/docs/doc-1/comments", "").Body.String(), comment.ID)
	assert.JSONEq(t, `{"conversation_id":"","comments":[]}`, call("owner", http.MethodGet, "/api/chat/docs/doc-2/comments", "").Body.String(), "a doc without a thread lists none and starts none")
	assert.Equal(t, http.StatusNotFound, call("stranger", http.MethodGet, "/api/chat/docs/doc-1/comments", "").Code, "a doc they cannot read answers as one that does not exist")
}
