package calendar

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/identity"
)

func serve(t *testing.T, h http.Handler, method, path, body, actor string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if actor != "" {
		r = r.WithContext(identity.WithActor(r.Context(), identity.Actor{ID: actor}))
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestBookingRoutes(t *testing.T) {
	h := newHarness()
	own := NewHandler(h.svc).BookingRoutes()
	public := NewHandler(h.svc).PublicBookingRoutes()

	w := serve(t, own, "PATCH", "/api/booking-page", `{"enabled":true}`, "alice")
	assert.Equal(t, http.StatusBadRequest, w.Code, "online needs a workspace")
	w = serve(t, own, "PATCH", "/api/booking-page", `{`, "alice")
	assert.Equal(t, http.StatusBadRequest, w.Code)
	w = serve(t, own, "PATCH", "/api/booking-page", `{"enabled":true,"workspace_id":"ws-1","hours":[{"day":1,"start":"09:00","end":"10:00"}]}`, "alice")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var page map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &page))
	assert.Equal(t, "https://nexul.example.com/book/alice", page["url"])
	assert.Equal(t, true, page["email_ready"])

	assert.Equal(t, http.StatusNotFound, serve(t, public, "GET", "/api/booking-pages/nobody", "", "").Code)
	w = serve(t, public, "GET", "/api/booking-pages/alice", "", "")
	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "no-store", w.Header().Get("Cache-Control"))

	req := visitor(t, h, "2026-11-02T09:00:00Z")
	body, err := json.Marshal(map[string]any{
		"starts_at": req.StartsAt, "name": req.Name, "email": req.Email, "challenge": req.Challenge, "nonce": req.Nonce,
	})
	require.NoError(t, err)
	w = serve(t, public, "POST", "/api/booking-pages/alice/bookings", string(body), "")
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	var receipt BookingReceipt
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &receipt))
	assert.Equal(t, http.StatusBadRequest, serve(t, public, "POST", "/api/booking-pages/alice/bookings", strings.Repeat("x", publicBody+1), "").Code, "a body past 16 KiB is refused")

	path := "/api/bookings/" + receipt.ID
	assert.Equal(t, http.StatusNotFound, serve(t, public, "POST", path+"/view", `{"token":"wrong"}`, "").Code)
	assert.Equal(t, http.StatusOK, serve(t, public, "POST", path+"/view", `{"token":"`+receipt.Token+`"}`, "").Code)
	assert.Equal(t, http.StatusConflict, serve(t, public, "POST", path+"/reschedule", `{"token":"`+receipt.Token+`","starts_at":"2026-11-02T13:00:00Z"}`, "").Code)
	assert.Equal(t, http.StatusOK, serve(t, public, "POST", path+"/reschedule", `{"token":"`+receipt.Token+`","starts_at":"2026-11-02T09:30:00Z"}`, "").Code)
	w = serve(t, public, "POST", path+"/cancel", `{"token":"`+receipt.Token+`"}`, "")
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"cancelled":true`)
}
