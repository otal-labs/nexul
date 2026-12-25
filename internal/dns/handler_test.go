package dns

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

func newTestHandler() (*Handler, *fakeRepo, *fakeProvider) {
	repo := newFakeRepo()
	p := newFakeProvider()
	return NewHandler(newTestService(repo, p, nil)), repo, p
}

func newTestHandlerRoutes() http.Handler {
	h, _, _ := newTestHandler()
	return h.Routes()
}

func doJSON(t *testing.T, h http.Handler, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		require.NoError(t, json.NewEncoder(&buf).Encode(body))
	}
	req := httptest.NewRequest(method, path, &buf)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestHandler_ListZones_BadTokenIsFatal(t *testing.T) {
	h, _, p := newTestHandler()
	p.zonesErr = apperrs.ErrUnauthorized
	rec := doJSON(t, h.Routes(), http.MethodGet, "/api/dns/zones", nil)
	require.Equal(t, http.StatusUnauthorized, rec.Code)
}

func TestHandler_CreateRecord(t *testing.T) {
	h, repo, _ := newTestHandler()
	rec := doJSON(t, h.Routes(), http.MethodPost, "/api/dns/zones/z1/records", RecordInput{Type: RecordA, Name: "api", Content: "1.2.3.4", TTL: 300})
	require.Equal(t, http.StatusCreated, rec.Code)
	var rec_ Record
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &rec_))
	assert.Equal(t, "api.example.com", rec_.Name)
	assert.Equal(t, []string{TopicRecordChanged}, repo.topics(), "record_changed enqueued to outbox")
}

func TestHandler_CreateInstanceRecord(t *testing.T) {
	h, repo, _ := newTestHandler()
	rec := doJSON(t, h.Routes(), http.MethodPost, "/api/dns/instance-record", map[string]string{
		"zone_id": "z1", "zone": "example.com", "type": "A", "target": "10.0.0.1",
	})
	require.Equal(t, http.StatusCreated, rec.Code)
	assert.Equal(t, []string{TopicRecordChanged}, repo.topics())
}

func TestHandler_ServiceHostnames(t *testing.T) {
	h, _, _ := newTestHandler()
	in := ServiceHostnameInput{Service: "api", Hostname: "api.example.com", ZoneID: "z1", Zone: "example.com", Type: RecordA, Target: "1.2.3.4"}

	rec := doJSON(t, h.Routes(), http.MethodPost, "/api/dns/service-hostnames", in)
	require.Equal(t, http.StatusCreated, rec.Code)
	var sh ServiceHostname
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &sh))
	assert.Equal(t, "api.example.com", sh.Hostname)

	rec = doJSON(t, h.Routes(), http.MethodGet, "/api/dns/service-hostnames/api", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &sh))
	assert.Equal(t, "api", sh.Service)

	rec = doJSON(t, h.Routes(), http.MethodDelete, "/api/dns/service-hostnames/api", nil)
	require.Equal(t, http.StatusOK, rec.Code)

	rec = doJSON(t, h.Routes(), http.MethodGet, "/api/dns/service-hostnames/api", nil)
	require.Equal(t, http.StatusNotFound, rec.Code)
}

func TestHandler_Verify(t *testing.T) {
	t.Run("ok", func(t *testing.T) {
		rec := doJSON(t, newTestHandlerRoutes(), http.MethodPost, "/api/dns/verify", nil)
		require.Equal(t, http.StatusOK, rec.Code)
	})
	t.Run("bad credentials surface", func(t *testing.T) {
		h, _, p := newTestHandler()
		p.verifyErr = apperrs.ErrUnauthorized
		rec := doJSON(t, h.Routes(), http.MethodPost, "/api/dns/verify", nil)
		require.Equal(t, http.StatusUnauthorized, rec.Code)
	})
}

func TestHandler_ServiceHostname_CRUD(t *testing.T) {
	h, _, _ := newTestHandler()
	in := ServiceHostnameInput{Service: "api", Hostname: "api.example.com", ZoneID: "z1", Zone: "example.com", Type: RecordA, Target: "1.2.3.4"}

	rec := doJSON(t, h.Routes(), http.MethodGet, "/api/dns/service-hostnames", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	var list []ServiceHostname
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &list))
	assert.Len(t, list, 0)

	rec = doJSON(t, h.Routes(), http.MethodPost, "/api/dns/service-hostnames", in)
	require.Equal(t, http.StatusCreated, rec.Code)

	rec = doJSON(t, h.Routes(), http.MethodGet, "/api/dns/service-hostnames", nil)
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &list))
	assert.Len(t, list, 1)

	rec = doJSON(t, h.Routes(), http.MethodDelete, "/api/dns/service-hostnames/api", nil)
	require.Equal(t, http.StatusOK, rec.Code)

	rec = doJSON(t, h.Routes(), http.MethodDelete, "/api/dns/service-hostnames/api", nil)
	require.Equal(t, http.StatusNotFound, rec.Code)
}

func TestHandler_Routes_RefuseWhatCannotWork(t *testing.T) {
	tests := []struct {
		name   string
		method string
		path   string
		body   any
		want   int
	}{
		{"a record type the provider has no use for", http.MethodPost, "/api/dns/zones/z1/records", RecordInput{Type: "SRV", Name: "x", Content: "y"}, http.StatusBadRequest},
		{"propagation of a record that does not exist", http.MethodGet, "/api/dns/zones/z1/records/ghost/propagation", nil, http.StatusNotFound},
		{"an instance record whose zone name does not match its id", http.MethodPost, "/api/dns/instance-record",
			map[string]string{"zone_id": "z1", "zone": "other.com", "type": "A", "target": "10.0.0.1"}, http.StatusBadRequest},
		{"a service hostname outside its zone", http.MethodPost, "/api/dns/service-hostnames",
			ServiceHostnameInput{Service: "api", Hostname: "api.other.com", ZoneID: "z1", Zone: "example.com", Type: RecordA, Target: "1.2.3.4"}, http.StatusBadRequest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := doJSON(t, newTestHandlerRoutes(), tt.method, tt.path, tt.body)
			require.Equal(t, tt.want, rec.Code)
		})
	}
}

// The trial routes map the use-case's refusals: no such trial, and a keep without a person's browser session.
func TestHandler_TrialRoutes_MapTheirErrors(t *testing.T) {
	h, _, _ := newTestHandler()
	routes := h.Routes()

	rec := doJSON(t, routes, http.MethodPost, "/api/dns/trials/tr-missing/revert", nil)
	assert.Equal(t, http.StatusNotFound, rec.Code, "retrying a trial that does not exist")
	rec = doJSON(t, routes, http.MethodPost, "/api/dns/trials/tr-missing/confirm", nil)
	assert.Equal(t, http.StatusForbidden, rec.Code, "a keep without a person's own session")
	rec = doJSON(t, routes, http.MethodGet, "/api/dns/trials", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, "[]", rec.Body.String())
}
