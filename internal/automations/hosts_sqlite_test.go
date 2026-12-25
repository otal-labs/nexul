package automations_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/automations"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/eventbus/testutil"
	"github.com/otal-labs/nexul/internal/platform/hostcred"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/secretref"
	"github.com/otal-labs/nexul/internal/platform/storage"
)

type instanceURL string

func (u instanceURL) GetInstanceURL(context.Context) (string, error) { return string(u), nil }

// recordingConns records which automations lost their live connection, then drops them for real.
type recordingConns struct {
	mu   sync.Mutex
	ids  []string
	next automations.DeliveryRegistry
}

func (c *recordingConns) SkipBacklog(ctx context.Context, automationID string) error {
	return c.next.SkipBacklog(ctx, automationID)
}

func (c *recordingConns) HeldTo(automationID string) []string { return c.next.HeldTo(automationID) }

func (c *recordingConns) Disconnect(automationID, reason string) {
	c.mu.Lock()
	c.ids = append(c.ids, automationID)
	c.mu.Unlock()
	c.next.Disconnect(automationID, reason)
}

func (c *recordingConns) snapshot() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.ids...)
}

// loggedRecords keeps what the log relay wrote, standing in for the log store.
type loggedRecords struct {
	mu   sync.Mutex
	recs []slog.Record
}

func (l *loggedRecords) Enabled(context.Context, slog.Level) bool { return true }
func (l *loggedRecords) WithAttrs([]slog.Attr) slog.Handler       { return l }
func (l *loggedRecords) WithGroup(string) slog.Handler            { return l }
func (l *loggedRecords) Handle(_ context.Context, r slog.Record) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.recs = append(l.recs, r)
	return nil
}

func (l *loggedRecords) snapshot() []map[string]any {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]map[string]any, len(l.recs))
	for i, r := range l.recs {
		out[i] = map[string]any{"message": r.Message}
		r.Attrs(func(a slog.Attr) bool {
			out[i][a.Key] = a.Value.Any()
			return true
		})
	}
	return out
}

type hostsFixture struct {
	logs      *loggedRecords
	db        *sql.DB
	store     *storage.Store
	svc       *automations.Service
	hosts     *automations.HostsService
	conns     *recordingConns
	srv       *httptest.Server
	enrollDir string
	// passed is how far the dial-in's clock runs ahead, in nanoseconds.
	passed *atomic.Int64
}

func adminCtx() context.Context {
	return identity.WithActor(context.Background(), identity.Actor{ID: "admin"})
}

// allowAnywhere passes every machine check, standing in for the instance Owner.
type allowAnywhere struct{}

func (allowAnywhere) CallerMachines(context.Context) ([]string, bool, error) { return nil, true, nil }

func (allowAnywhere) RequireMachineNamed(context.Context, string, permissions.Action) error {
	return nil
}

func (allowAnywhere) IsInstanceOwner(context.Context, string) (bool, error) { return true, nil }

// newHostsFixture serves the automations host endpoints, the placement endpoint, a token-gated self-read and the
// dial-in socket over a real, migrated SQLite database, the way the composition root mounts them.
func newHostsFixture(t *testing.T) *hostsFixture {
	t.Helper()
	db, store := newTestStore(t)
	svc := automations.NewService(store.Automations, allowAllPerm{})
	svc.SetGateway(func(string, string, []string) error { return apperrs.ErrForbidden }, nil)
	enrollDir := filepath.Join(t.TempDir(), "enroll")
	logs := &loggedRecords{}
	hosts := automations.NewHostsService(store.AutomationHosts, store.Automations, []byte("host-token-key")).
		WithGate(allowAnywhere{}).WithInstanceURL(instanceURL("https://nexul.example.com/")).WithEnrollDir(enrollDir).WithLogs(logging.NewRelay(logs))
	svc.SetHosts(hosts)
	passed := &atomic.Int64{}
	dial := automations.NewDialinHandler(svc, automations.DialinConfig{
		Now:  func() time.Time { return time.Now().Add(time.Duration(passed.Load())) },
		Repo: store.Automations, Cursors: store.AutomationCursors, EventLog: store.AutomationEventLog,
		Runs: store.AutomationRuns, Logger: testutil.DiscardLogger(), PollInterval: 10 * time.Millisecond,
	})
	conns := &recordingConns{next: dial}
	svc.SetConnectionRegistry(conns)
	hosts.SetConnectionRegistry(conns)

	asAdmin := func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h.ServeHTTP(w, r.WithContext(identity.WithActor(r.Context(), identity.Actor{ID: "admin"})))
		})
	}
	hostsHTTP := automations.NewHostsHandler(hosts)
	automationsHTTP := automations.NewHandler(svc).Routes()
	mux := http.NewServeMux()
	public := hostsHTTP.PublicRoutes()
	mux.Handle("POST /api/automation-hosts/enroll", public)
	mux.Handle("POST /api/automation-hosts/self/remove", public)
	mux.Handle("GET /api/automation-hosts/self/assignments", public)
	mux.Handle("POST /api/automation-hosts/self/logs", public)
	mux.Handle("POST /api/automation-hosts/self/managers", public)
	mux.Handle("GET /api/automation-hosts/self/workspace", public)
	mux.Handle("/api/automation-hosts", asAdmin(hostsHTTP.Routes()))
	mux.Handle("/api/automation-hosts/", asAdmin(hostsHTTP.Routes()))
	mux.Handle("PATCH /api/automations/{id}/host", asAdmin(automationsHTTP))
	mux.Handle("GET /api/automations/{id}", svc.RequireAutomation(fellThroughUserAuth, automationsHTTP))
	mux.Handle("/ws/automations", dial)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return &hostsFixture{logs: logs, db: db, store: store, svc: svc, hosts: hosts, conns: conns, srv: srv, enrollDir: enrollDir, passed: passed}
}

func (f *hostsFixture) do(t *testing.T, method, path, bearer string, body any) (int, []byte) {
	t.Helper()
	var payload io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		require.NoError(t, err)
		payload = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(t.Context(), method, f.srv.URL+path, payload)
	require.NoError(t, err)
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }() //nolint:errcheck // read-only response
	data, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return resp.StatusCode, data
}

func errorCode(t *testing.T, body []byte) string {
	t.Helper()
	var e struct {
		Code string `json:"code"`
	}
	require.NoError(t, json.Unmarshal(body, &e), string(body))
	return e.Code
}

// enroll mints a code for name through the admin endpoint and trades it, returning the host id and credential.
func (f *hostsFixture) enroll(t *testing.T, name string) (id, credential string) {
	t.Helper()
	status, body := f.do(t, http.MethodPost, "/api/automation-hosts/enrollments", "", map[string]string{"name": name})
	require.Equal(t, http.StatusCreated, status, string(body))
	var e automations.HostEnrollment
	require.NoError(t, json.Unmarshal(body, &e))
	status, body = f.do(t, http.MethodPost, "/api/automation-hosts/enroll", "", automations.HostEnrollRequest{
		Code: e.Code, Name: name, OS: "linux", Arch: "amd64", Version: "v0.3.0",
	})
	require.Equal(t, http.StatusCreated, status, string(body))
	var got automations.HostEnrolled
	require.NoError(t, json.Unmarshal(body, &got))
	return got.ID, got.Credential
}

func (f *hostsFixture) assignments(t *testing.T, credential string) []automations.Assignment {
	t.Helper()
	status, body := f.do(t, http.MethodGet, "/api/automation-hosts/self/assignments", credential, nil)
	require.Equal(t, http.StatusOK, status, string(body))
	var a automations.Assignments
	require.NoError(t, json.Unmarshal(body, &a))
	return a.Automations
}

func (f *hostsFixture) tokenFor(t *testing.T, credential, automationID string) string {
	t.Helper()
	for _, a := range f.assignments(t, credential) {
		if a.ID == automationID {
			return a.Token
		}
	}
	t.Fatalf("automation %s is not assigned to this host", automationID)
	return ""
}

func (f *hostsFixture) createAutomation(t *testing.T, name string, enabled bool) string {
	t.Helper()
	a, _, err := f.svc.Create(adminCtx(), "admin", "ws-1", name, []string{"tickets:read"})
	require.NoError(t, err)
	if enabled {
		_, err = f.svc.SetEnabled(adminCtx(), "admin", a.ID, true)
		require.NoError(t, err)
	}
	return a.ID
}

// selfRead is the host's state fetch: the automation reading itself with its worker's token.
func (f *hostsFixture) selfRead(t *testing.T, automationID, token string) int {
	t.Helper()
	status, _ := f.do(t, http.MethodGet, "/api/automations/"+automationID, token, nil)
	return status
}

// dialStatus is the HTTP status /ws/automations answers the token with: 101 once upgraded.
func (f *hostsFixture) dialStatus(t *testing.T, token string) int {
	t.Helper()
	url := "ws" + strings.TrimPrefix(f.srv.URL, "http") + "/ws/automations?token=" + token
	conn, resp, err := websocket.Dial(t.Context(), url, nil)
	if err == nil {
		_ = conn.CloseNow() //nolint:errcheck // the upgrade is all this checks
	}
	if resp == nil {
		return 0
	}
	return resp.StatusCode
}

func TestHostEnroll_RefusedCodes(t *testing.T) {
	f := newHostsFixture(t)
	status, body := f.do(t, http.MethodPost, "/api/automation-hosts/enrollments", "", map[string]string{"name": "jobs"})
	require.Equal(t, http.StatusCreated, status)
	var e automations.HostEnrollment
	require.NoError(t, json.Unmarshal(body, &e))

	expired, expiredHash := hostcred.MintCode()
	past := time.Now().Add(-2 * time.Hour)
	require.NoError(t, f.store.AutomationHosts.CreateHostEnrollment(t.Context(), &automations.HostEnrollmentCode{
		CodeHash: expiredHash, Name: "old", CreatedAt: past, ExpiresAt: past.Add(time.Hour),
	}))

	tests := []struct {
		name       string
		code       string
		host       string
		wantStatus int
		wantCode   string
	}{
		{"an unknown code", "nxe_nope", "jobs", http.StatusUnauthorized, "invalid_code"},
		{"an expired code", expired, "old", http.StatusUnauthorized, "invalid_code"},
		{"a code made for another name", e.Code, "other", http.StatusConflict, "name_mismatch"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, body := f.do(t, http.MethodPost, "/api/automation-hosts/enroll", "", automations.HostEnrollRequest{Code: tt.code, Name: tt.host})
			assert.Equal(t, tt.wantStatus, status)
			assert.Equal(t, tt.wantCode, errorCode(t, body))
		})
	}

	t.Run("a used code", func(t *testing.T) {
		status, _ := f.do(t, http.MethodPost, "/api/automation-hosts/enroll", "", automations.HostEnrollRequest{Code: e.Code, Name: "jobs"})
		require.Equal(t, http.StatusCreated, status)
		status, body := f.do(t, http.MethodPost, "/api/automation-hosts/enroll", "", automations.HostEnrollRequest{Code: e.Code, Name: "jobs"})
		assert.Equal(t, http.StatusUnauthorized, status)
		assert.Equal(t, "invalid_code", errorCode(t, body))
	})
}

func TestHostCreateEnrollment_Refusals(t *testing.T) {
	f := newHostsFixture(t)
	f.enroll(t, "taken")
	noURL := automations.NewHostsService(f.store.AutomationHosts, f.store.Automations, []byte("k")).WithGate(allowAnywhere{})

	tests := []struct {
		name string
		svc  *automations.HostsService
		ctx  context.Context
		host string
		want error
	}{
		{"no instance URL to point the command at", noURL, adminCtx(), "jobs", apperrs.ErrConflict},
		{"a name the installer cannot use", f.hosts, adminCtx(), "Jobs Box", apperrs.ErrInvalid},
		{"a name already enrolled", f.hosts, adminCtx(), "taken", apperrs.ErrConflict},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := tt.svc.CreateEnrollment(tt.ctx, tt.host, "")
			assert.ErrorIs(t, err, tt.want)
		})
	}
}

func TestHostEnroll_WithoutAMachineOnTheCode_UsesTheReportedHostname(t *testing.T) {
	f := newHostsFixture(t)
	e, err := f.hosts.CreateEnrollment(adminCtx(), "jobs", "")
	require.NoError(t, err)

	got, err := f.hosts.Enroll(t.Context(), automations.HostEnrollRequest{Code: e.Code, Name: "jobs", Machine: "box-1"})
	require.NoError(t, err)

	assert.Equal(t, "box-1", got.Machine)
}

func TestHostEnroll_RendersCommandsAndFilesUnderMachine(t *testing.T) {
	f := newHostsFixture(t)
	e, err := f.hosts.CreateEnrollment(adminCtx(), "jobs", "prod")
	require.NoError(t, err)
	assert.Equal(t, "curl -fsSL https://nexul.io/automations.sh | sh -s -- --server https://nexul.example.com --name jobs --code "+e.Code, e.Commands.Unix)
	assert.Equal(t, "& ([scriptblock]::Create((irm https://nexul.io/automations.ps1))) --server https://nexul.example.com --name jobs --code "+e.Code, e.Commands.Windows)

	got, err := f.hosts.Enroll(t.Context(), automations.HostEnrollRequest{Code: e.Code, Name: "jobs", OS: "linux", Arch: "arm64", Version: "v1"})
	require.NoError(t, err)
	assert.Equal(t, "prod", got.Machine)
	assert.True(t, strings.HasPrefix(got.Credential, "nxa_"))

	list, err := f.hosts.List(t.Context())
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, automations.HostView{
		ID: got.ID, Name: "jobs", Machine: "prod", OS: "linux", Arch: "arm64", Version: "v1", Connected: true, LastSeen: list[0].LastSeen, Managers: []automations.HostManager{},
	}, list[0])
}

func TestHostAssignments_RefusesUnknownAndRemovedHosts(t *testing.T) {
	f := newHostsFixture(t)
	id, credential := f.enroll(t, "jobs")

	status, _ := f.do(t, http.MethodGet, "/api/automation-hosts/self/assignments", "", nil)
	assert.Equal(t, http.StatusUnauthorized, status, "no credential")
	status, _ = f.do(t, http.MethodGet, "/api/automation-hosts/self/assignments", "nxa_unknown", nil)
	assert.Equal(t, http.StatusUnauthorized, status, "unknown credential")

	status, _ = f.do(t, http.MethodDelete, "/api/automation-hosts/"+id, "", nil)
	require.Equal(t, http.StatusNoContent, status)
	status, body := f.do(t, http.MethodGet, "/api/automation-hosts/self/assignments", credential, nil)
	assert.Equal(t, http.StatusUnauthorized, status)
	assert.JSONEq(t, automations.HostRemovedRefusal, string(body))
}

func TestHostAssignments_RecordTheVersionTheHostReports(t *testing.T) {
	f := newHostsFixture(t)
	_, credential := f.enroll(t, "jobs")
	listed := func() string {
		hosts, err := f.hosts.List(adminCtx())
		require.NoError(t, err)
		require.Len(t, hosts, 1)
		return hosts[0].Version
	}

	status, body := f.do(t, http.MethodGet, "/api/automation-hosts/self/assignments?version=v0.3.85", credential, nil)
	require.Equal(t, http.StatusOK, status, string(body))
	assert.Equal(t, "v0.3.85", listed(), "an upgraded host reports its new build, not the one it enrolled with")

	f.assignments(t, credential)
	assert.Equal(t, "v0.3.85", listed(), "a poll that reports no version keeps the last one")
}

func TestHostAssignments_FollowPlacement(t *testing.T) {
	f := newHostsFixture(t)
	_, instanceCred := f.enroll(t, automations.InstanceHostName)
	jobsID, jobsCred := f.enroll(t, "jobs")
	onInstance := f.createAutomation(t, "on instance", true)
	disabled := f.createAutomation(t, "disabled", false)
	moved := f.createAutomation(t, "moved", true)

	status, body := f.do(t, http.MethodPatch, "/api/automations/"+moved+"/host", "", map[string]string{"host_id": jobsID})
	require.Equal(t, http.StatusOK, status, string(body))

	ids := func(as []automations.Assignment) []string {
		out := []string{}
		for _, a := range as {
			out = append(out, a.ID)
		}
		return out
	}
	assert.ElementsMatch(t, []string{onInstance}, ids(f.assignments(t, instanceCred)), "unplaced enabled automations run on instance; %s is disabled", disabled)
	assert.ElementsMatch(t, []string{moved}, ids(f.assignments(t, jobsCred)))
	assert.Contains(t, f.conns.snapshot(), moved, "a move drops the live connection")

	status, _ = f.do(t, http.MethodPatch, "/api/automations/"+moved+"/host", "", map[string]any{"host_id": nil})
	require.Equal(t, http.StatusOK, status)
	assert.ElementsMatch(t, []string{onInstance, moved}, ids(f.assignments(t, instanceCred)))
	assert.Empty(t, f.assignments(t, jobsCred))
}

func TestSetHost_Refusals(t *testing.T) {
	f := newHostsFixture(t)
	instanceID, _ := f.enroll(t, automations.InstanceHostName)
	id := f.createAutomation(t, "a", true)

	status, _ := f.do(t, http.MethodPatch, "/api/automations/"+id+"/host", "", map[string]string{"host_id": "ghost"})
	assert.Equal(t, http.StatusNotFound, status, "an unknown host")
	status, _ = f.do(t, http.MethodPatch, "/api/automations/ghost/host", "", map[string]string{"host_id": ""})
	assert.Equal(t, http.StatusNotFound, status, "an unknown automation")

	a, err := f.svc.SetHost(adminCtx(), "admin", id, instanceID)
	require.NoError(t, err)
	assert.Nil(t, a.HostID, "the instance host by id is stored as no host")

	unwired := automations.NewService(f.store.Automations, allowAllPerm{})
	_, err = unwired.SetHost(adminCtx(), "admin", id, instanceID)
	assert.ErrorIs(t, err, apperrs.ErrInvalid)
}

func TestHostToken_AcceptedOnlyWhilePlacementAndCredentialHold(t *testing.T) {
	f := newHostsFixture(t)
	instanceID, instanceCred := f.enroll(t, automations.InstanceHostName)
	jobsID, jobsCred := f.enroll(t, "jobs")
	id := f.createAutomation(t, "a", true)

	onInstance := f.tokenFor(t, instanceCred, id)
	assert.Equal(t, http.StatusOK, f.selfRead(t, id, onInstance), "the automation auth path accepts it")
	assert.Equal(t, http.StatusSwitchingProtocols, f.dialStatus(t, onInstance), "the dial-in accepts it")

	t.Run("a forged or malformed token is refused", func(t *testing.T) {
		for _, token := range []string{"dat_h." + id + ".AAAA", "dat_h." + id, "dat_h..AAAA", "dat_h.ghost." + strings.Split(onInstance, ".")[2]} {
			assert.Equal(t, http.StatusUnauthorized, f.selfRead(t, id, token), token)
			assert.Equal(t, http.StatusUnauthorized, f.dialStatus(t, token), token)
		}
	})

	t.Run("a move invalidates the old host's token", func(t *testing.T) {
		_, err := f.svc.SetHost(adminCtx(), "admin", id, jobsID)
		require.NoError(t, err)
		assert.Equal(t, http.StatusUnauthorized, f.selfRead(t, id, onInstance))
		assert.Equal(t, http.StatusUnauthorized, f.dialStatus(t, onInstance))
		onJobs := f.tokenFor(t, jobsCred, id)
		assert.Equal(t, http.StatusOK, f.selfRead(t, id, onJobs))

		status, _ := f.do(t, http.MethodDelete, "/api/automation-hosts/"+jobsID, "", nil)
		require.Equal(t, http.StatusNoContent, status)
		assert.Equal(t, http.StatusUnauthorized, f.selfRead(t, id, onJobs), "a removed host's token")
		assert.Equal(t, http.StatusUnauthorized, f.dialStatus(t, onJobs))
		assert.Equal(t, http.StatusOK, f.selfRead(t, id, f.tokenFor(t, instanceCred, id)), "it falls back to the instance host")
	})

	t.Run("switching the automation off refuses its host token until it is switched on", func(t *testing.T) {
		token := f.tokenFor(t, instanceCred, id)
		_, err := f.svc.SetEnabled(adminCtx(), "admin", id, false)
		require.NoError(t, err)
		status, body := f.do(t, http.MethodGet, "/api/automations/"+id, token, nil)
		assert.Equal(t, http.StatusUnauthorized, status)
		assert.Equal(t, "automation_switched_off", errorCode(t, body))
		assert.Equal(t, http.StatusUnauthorized, f.dialStatus(t, token), "a host never runs a switched-off automation")

		_, err = f.svc.SetEnabled(adminCtx(), "admin", id, true)
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, f.selfRead(t, id, token))
		assert.Equal(t, http.StatusSwitchingProtocols, f.dialStatus(t, token))
	})

	t.Run("rotating or revoking the automation's token invalidates it", func(t *testing.T) {
		token := f.tokenFor(t, instanceCred, id)
		_, _, err := f.svc.MintToken(adminCtx(), "admin", id)
		require.NoError(t, err)
		assert.Equal(t, http.StatusUnauthorized, f.selfRead(t, id, token))

		token = f.tokenFor(t, instanceCred, id)
		_, err = f.svc.RevokeToken(adminCtx(), "admin", id)
		require.NoError(t, err)
		assert.Equal(t, http.StatusUnauthorized, f.selfRead(t, id, token))
	})

	t.Run("no instance host enrolled", func(t *testing.T) {
		other := f.createAutomation(t, "b", true)
		token := f.tokenFor(t, instanceCred, other)
		status, _ := f.do(t, http.MethodDelete, "/api/automation-hosts/"+instanceID, "", nil)
		require.Equal(t, http.StatusNoContent, status)
		assert.Equal(t, http.StatusUnauthorized, f.selfRead(t, other, token))
	})
}

func TestHostRemove(t *testing.T) {
	f := newHostsFixture(t)
	jobsID, _ := f.enroll(t, "jobs")
	id := f.createAutomation(t, "a", true)
	_, err := f.svc.SetHost(adminCtx(), "admin", id, jobsID)
	require.NoError(t, err)

	status, _ := f.do(t, http.MethodDelete, "/api/automation-hosts/ghost", "", nil)
	assert.Equal(t, http.StatusNotFound, status, "an unknown host")

	status, _ = f.do(t, http.MethodDelete, "/api/automation-hosts/"+jobsID, "", nil)
	require.Equal(t, http.StatusNoContent, status)
	a, err := f.svc.Get(adminCtx(), "admin", id)
	require.NoError(t, err)
	assert.Nil(t, a.HostID, "its automations move back to the instance host")
	assert.Contains(t, f.conns.snapshot(), id)
	list, err := f.hosts.List(t.Context())
	require.NoError(t, err)
	assert.Empty(t, list)
}

func TestHostRemoveSelf(t *testing.T) {
	f := newHostsFixture(t)
	_, credential := f.enroll(t, "jobs")

	status, _ := f.do(t, http.MethodPost, "/api/automation-hosts/self/remove", "nxa_unknown", nil)
	assert.Equal(t, http.StatusUnauthorized, status)

	status, _ = f.do(t, http.MethodPost, "/api/automation-hosts/self/remove", credential, nil)
	require.Equal(t, http.StatusNoContent, status)
	status, _ = f.do(t, http.MethodPost, "/api/automation-hosts/self/remove", credential, nil)
	assert.Equal(t, http.StatusNoContent, status, "a host already removed has nothing left to remove")
	list, err := f.hosts.List(t.Context())
	require.NoError(t, err)
	assert.Empty(t, list)
}

func TestHostLogs_RelayedRecordsAreStampedFromTheCredentialNotThePayload(t *testing.T) {
	f := newHostsFixture(t)
	jobsID, jobsCredential := f.enroll(t, "jobs")
	_, otherCredential := f.enroll(t, "other")

	spoof := map[string]any{"source": "server", "name": "other", "machine": "elsewhere", "version": "v9", "automationId": "a1"}
	body := map[string]any{"records": []map[string]any{{"time": "2026-10-01T12:00:00Z", "level": "error", "message": "poll tick failed", "attrs": spoof}}}
	status, resp := f.do(t, http.MethodPost, "/api/automation-hosts/self/logs", jobsCredential, body)
	require.Equal(t, http.StatusNoContent, status, string(resp))

	got := f.logs.snapshot()
	require.Len(t, got, 1)
	assert.Equal(t, map[string]any{
		"message": "poll tick failed", "source": "automations", "name": "jobs", "source_id": jobsID, "machine": "jobs", "version": "v0.3.0", "automationId": "a1",
	}, got[0])

	status, _ = f.do(t, http.MethodPost, "/api/automation-hosts/self/logs", otherCredential, body)
	require.Equal(t, http.StatusNoContent, status)
	assert.Equal(t, "other", f.logs.snapshot()[1]["name"], "another host's credential stamps another host")
}

func TestHostLogs_Refusals(t *testing.T) {
	f := newHostsFixture(t)
	_, credential := f.enroll(t, "jobs")
	one := map[string]any{"records": []map[string]any{{"level": "info", "message": "x"}}}

	status, _ := f.do(t, http.MethodPost, "/api/automation-hosts/self/logs", "", one)
	assert.Equal(t, http.StatusUnauthorized, status, "no credential")
	status, _ = f.do(t, http.MethodPost, "/api/automation-hosts/self/logs", "nxa_unknown", one)
	assert.Equal(t, http.StatusUnauthorized, status, "an unknown credential")

	status, body := f.do(t, http.MethodPost, "/api/automation-hosts/self/logs", credential, map[string]any{"records": []map[string]any{}})
	assert.Equal(t, http.StatusBadRequest, status, string(body))
	tooMany := make([]map[string]any, logging.MaxBatch+1)
	for i := range tooMany {
		tooMany[i] = map[string]any{"level": "info", "message": "x"}
	}
	status, body = f.do(t, http.MethodPost, "/api/automation-hosts/self/logs", credential, map[string]any{"records": tooMany})
	assert.Equal(t, http.StatusBadRequest, status, string(body))
	assert.Empty(t, f.logs.snapshot(), "nothing refused was relayed")

	status, _ = f.do(t, http.MethodPost, "/api/automation-hosts/self/remove", credential, nil)
	require.Equal(t, http.StatusNoContent, status)
	status, body = f.do(t, http.MethodPost, "/api/automation-hosts/self/logs", credential, one)
	assert.Equal(t, http.StatusUnauthorized, status, "a removed host")
	assert.Equal(t, "automations_host_removed", errorCode(t, body))
	assert.Empty(t, f.logs.snapshot())
}

func TestHostAssignments_CarryTheIDAndSlugOfTheAutomationsWorkspace(t *testing.T) {
	f := newHostsFixture(t)
	_, credential := f.enroll(t, automations.InstanceHostName)
	f.workspace(t, "ws-1", "acme-ops")
	id := f.createAutomation(t, "on instance", true)

	got := f.assignments(t, credential)

	require.Len(t, got, 1)
	assert.Equal(t, id, got[0].ID)
	assert.Equal(t, "ws-1", got[0].WorkspaceID, "the host keys its token by workspace id, which a rename never moves")
	assert.Equal(t, "acme-ops", got[0].Workspace)
}

func (f *hostsFixture) workspace(t *testing.T, id, slug string) {
	t.Helper()
	_, err := f.db.ExecContext(t.Context(), `INSERT INTO workspaces (id, name, slug, created_at, updated_at) VALUES (?, ?, ?, 1, 1)`, id, slug, slug)
	require.NoError(t, err)
}

// holdsToken has the host report a ready 1Password token for each workspace id, as it does at start.
func (f *hostsFixture) holdsToken(t *testing.T, credential string, workspaceIDs ...string) {
	t.Helper()
	report := automations.HostManagersReport{Managers: []automations.HostManager{}}
	for _, id := range workspaceIDs {
		report.Managers = append(report.Managers, automations.HostManager{WorkspaceID: id, Manager: "op", State: automations.ManagerReady})
	}
	status, body := f.do(t, http.MethodPost, "/api/automation-hosts/self/managers", credential, report)
	require.Equal(t, http.StatusNoContent, status, string(body))
}

func (f *hostsFixture) mcpTool(t *testing.T, name string) func(ctx context.Context, args json.RawMessage) (any, error) {
	t.Helper()
	for _, tool := range automations.MCPTools(automations.MCPServices{Automations: f.svc}) {
		if tool.Name == name {
			return tool.Call
		}
	}
	t.Fatalf("no tool %s", name)
	return nil
}

func TestPlacement_OnAHostHoldingAnotherWorkspacesToken_IsRefused(t *testing.T) {
	f := newHostsFixture(t)
	f.workspace(t, "ws-1", "acme")
	f.workspace(t, "ws-2", "globex")
	jobsID, jobsCred := f.enroll(t, "jobs")
	_, instanceCred := f.enroll(t, automations.InstanceHostName)
	own := f.createAutomation(t, "acme's", true)
	other, _, err := f.svc.Create(adminCtx(), "admin", "ws-2", "globex's", []string{"tickets:read"})
	require.NoError(t, err)
	f.holdsToken(t, jobsCred, "ws-1")
	refused := "jobs holds a 1Password token for another workspace"

	status, body := f.do(t, http.MethodPatch, "/api/automations/"+own+"/host", "", map[string]string{"host_id": jobsID})
	require.Equal(t, http.StatusOK, status, "the token's own workspace moves on: %s", body)

	status, body = f.do(t, http.MethodPatch, "/api/automations/"+other.ID+"/host", "", map[string]string{"host_id": jobsID})
	assert.Equal(t, http.StatusConflict, status)
	assert.Contains(t, string(body), refused)

	update := f.mcpTool(t, "automation_update")
	_, err = update(adminCtx(), json.RawMessage(`{"id":"`+other.ID+`","host_id":"`+jobsID+`"}`))
	require.ErrorIs(t, err, apperrs.ErrConflict)
	assert.Contains(t, err.Error(), refused)
	a, err := f.store.Automations.Get(t.Context(), other.ID)
	require.NoError(t, err)
	assert.Nil(t, a.HostID, "a refused move leaves it where it was")

	f.holdsToken(t, instanceCred, "ws-1")
	_, _, err = f.svc.Create(adminCtx(), "admin", "ws-2", "new", []string{"tickets:read"})
	require.ErrorIs(t, err, apperrs.ErrConflict, "a new automation lands on the instance host")
	create := f.mcpTool(t, "automation_create")
	_, err = create(adminCtx(), json.RawMessage(`{"workspace_id":"ws-2","name":"new","scopes":["tickets:read"]}`))
	require.ErrorIs(t, err, apperrs.ErrConflict)
	assert.Contains(t, err.Error(), "instance holds a 1Password token for another workspace")
	_, err = f.svc.SetEnabled(adminCtx(), "admin", other.ID, true)
	require.ErrorIs(t, err, apperrs.ErrConflict, "one already there stays off")
	_, _, err = f.svc.Create(adminCtx(), "admin", "ws-1", "acme's second", []string{"tickets:read"})
	require.NoError(t, err)
}

func TestHostWorkspaceLookup_KeysTheTokenByIDThroughARename(t *testing.T) {
	f := newHostsFixture(t)
	f.workspace(t, "ws-1", "acme")
	jobsID, jobsCred := f.enroll(t, "jobs")
	own := f.createAutomation(t, "acme's", true)
	_, err := f.svc.SetHost(adminCtx(), "admin", own, jobsID)
	require.NoError(t, err)
	lookup := func(slug string) (int, automations.HostWorkspaceLookup) {
		status, body := f.do(t, http.MethodGet, "/api/automation-hosts/self/workspace?slug="+slug, jobsCred, nil)
		var got automations.HostWorkspaceLookup
		if status == http.StatusOK {
			require.NoError(t, json.Unmarshal(body, &got))
		}
		return status, got
	}

	status, got := lookup("acme")
	require.Equal(t, http.StatusOK, status)
	assert.Equal(t, automations.HostWorkspace{ID: "ws-1", Slug: "acme"}, got.Workspace)
	assert.Equal(t, []automations.HostWorkspace{{ID: "ws-1", Slug: "acme"}}, got.Placed)
	f.holdsToken(t, jobsCred, "ws-1")

	_, err = f.db.ExecContext(t.Context(), `UPDATE workspaces SET slug = 'acme-old' WHERE id = 'ws-1'`)
	require.NoError(t, err)
	f.workspace(t, "ws-2", "acme")
	other, _, err := f.svc.Create(adminCtx(), "admin", "ws-2", "the new acme's", []string{"tickets:read"})
	require.NoError(t, err)

	status, got = lookup("acme")
	require.Equal(t, http.StatusOK, status)
	assert.Equal(t, "ws-2", got.Workspace.ID, "the old slug now names the new workspace, which holds no token here")
	assert.Equal(t, []automations.HostWorkspace{{ID: "ws-1", Slug: "acme-old"}}, got.Placed, "placed workspaces carry today's slug")
	_, err = f.svc.SetHost(adminCtx(), "admin", other.ID, jobsID)
	require.ErrorIs(t, err, apperrs.ErrConflict, "the new workspace with the old slug gets no use of the token")
	second := f.createAutomation(t, "acme's second", false)
	_, err = f.svc.SetHost(adminCtx(), "admin", second, jobsID)
	require.NoError(t, err, "the renamed workspace keeps its own token")

	status, _ = lookup("initech")
	assert.Equal(t, http.StatusNotFound, status, "an unknown slug")
	status, body := f.do(t, http.MethodGet, "/api/automation-hosts/self/workspace?slug=%20", jobsCred, nil)
	assert.Equal(t, http.StatusNotFound, status, "a blank slug")
	assert.Contains(t, string(body), `no workspace has the slug \"\"`)
	status, _ = f.do(t, http.MethodGet, "/api/automation-hosts/self/workspace?slug=acme", "nxa_unknown", nil)
	assert.Equal(t, http.StatusUnauthorized, status, "an unknown credential")
	status, _ = f.do(t, http.MethodPost, "/api/automation-hosts/self/remove", jobsCred, nil)
	require.Equal(t, http.StatusNoContent, status)
	status, _ = lookup("acme")
	assert.Equal(t, http.StatusUnauthorized, status, "a removed host")
}

func TestSeeder_OnAnInstanceHostHoldingAnotherWorkspacesToken_CreatesTheDefaultsSwitchedOff(t *testing.T) {
	f := newHostsFixture(t)
	f.workspace(t, "ws-2", "globex")
	_, instanceCred := f.enroll(t, automations.InstanceHostName)
	f.holdsToken(t, instanceCred, "ws-1")
	defs := []automations.DefaultDefinition{{ID: "default-x", Name: "X", Code: "export default {}", Scopes: []string{"tickets:read"}, Enabled: true}}
	seeder := automations.NewSeeder(f.store.Automations, automations.NewVersionsService(f.store.AutomationVersions, f.store.Automations, allowAllPerm{}), defs, nil, "ws-1", testutil.DiscardLogger())
	seeder.SetHosts(f.hosts)

	require.NoError(t, seeder.SeedWorkspace(t.Context(), "ws-1"))
	require.NoError(t, seeder.SeedWorkspace(t.Context(), "ws-2"), "a new workspace is still created")

	own, err := f.store.Automations.Get(t.Context(), "default-x")
	require.NoError(t, err)
	assert.True(t, own.Enabled, "the token's own workspace runs its defaults")
	other, err := f.store.Automations.Get(t.Context(), "default-x-ws-2")
	require.NoError(t, err)
	assert.False(t, other.Enabled, "another workspace's default waits switched off")
	_, err = f.svc.SetEnabled(adminCtx(), "admin", other.ID, true)
	require.ErrorIs(t, err, apperrs.ErrConflict)
	assert.Contains(t, err.Error(), "instance holds a 1Password token for another workspace", "switching it on says why")
}

func TestHostManagers_AReportReplacesTheLastAndBelongsToOneHost(t *testing.T) {
	f := newHostsFixture(t)
	jobsID, jobsCredential := f.enroll(t, "jobs")
	_, otherCredential := f.enroll(t, "other")
	report := func(credential string, managers ...automations.HostManager) {
		status, body := f.do(t, http.MethodPost, "/api/automation-hosts/self/managers", credential, automations.HostManagersReport{Managers: managers})
		require.Equal(t, http.StatusNoContent, status, string(body))
	}
	managersOf := func() map[string][]automations.HostManager {
		hosts, err := f.hosts.List(adminCtx())
		require.NoError(t, err)
		out := map[string][]automations.HostManager{}
		for _, h := range hosts {
			out[h.Name] = h.Managers
		}
		return out
	}
	ready := automations.HostManager{WorkspaceID: "ws-acme", Manager: "op", State: automations.ManagerReady}
	rejected := automations.HostManager{WorkspaceID: "ws-globex", Manager: "op", State: automations.ManagerTokenRejected}

	report(jobsCredential, ready, rejected)
	assert.Equal(t, []automations.HostManager{ready, rejected}, managersOf()["jobs"])
	assert.Empty(t, managersOf()["other"], "another host's list is its own")

	report(jobsCredential, rejected)
	assert.Equal(t, []automations.HostManager{rejected}, managersOf()["jobs"], "a token the host no longer holds is gone from its report")

	report(otherCredential, ready)
	assert.Equal(t, []automations.HostManager{rejected}, managersOf()["jobs"])

	report(jobsCredential)
	status, body := f.do(t, http.MethodGet, "/api/automation-hosts", "", nil)
	require.Equal(t, http.StatusOK, status)
	assert.Contains(t, string(body), `"id":"`+jobsID+`"`)
	assert.Contains(t, string(body), `"managers":[]`, "a host with no token lists an empty array, never null")
}

func TestHostManagers_Refusals(t *testing.T) {
	f := newHostsFixture(t)
	_, credential := f.enroll(t, "jobs")
	ready := automations.HostManager{WorkspaceID: "ws-acme", Manager: "op", State: automations.ManagerReady}
	tests := []struct {
		name     string
		managers []automations.HostManager
	}{
		{"an unknown manager", []automations.HostManager{{WorkspaceID: "ws-acme", Manager: "vault", State: automations.ManagerReady}}},
		{"an unknown state", []automations.HostManager{{WorkspaceID: "ws-acme", Manager: "op", State: "fine"}}},
		{"no workspace", []automations.HostManager{{Manager: "op", State: automations.ManagerReady}}},
		{"the same workspace twice", []automations.HostManager{ready, ready}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, body := f.do(t, http.MethodPost, "/api/automation-hosts/self/managers", credential, automations.HostManagersReport{Managers: tt.managers})
			assert.Equal(t, http.StatusBadRequest, status, string(body))
		})
	}

	one := automations.HostManagersReport{Managers: []automations.HostManager{ready}}
	status, _ := f.do(t, http.MethodPost, "/api/automation-hosts/self/managers", "", one)
	assert.Equal(t, http.StatusUnauthorized, status, "no credential")
	status, _ = f.do(t, http.MethodPost, "/api/automation-hosts/self/managers", "nxa_unknown", one)
	assert.Equal(t, http.StatusUnauthorized, status, "an unknown credential")
	hosts, err := f.hosts.List(adminCtx())
	require.NoError(t, err)
	assert.Empty(t, hosts[0].Managers, "nothing refused was stored")

	status, _ = f.do(t, http.MethodPost, "/api/automation-hosts/self/remove", credential, nil)
	require.Equal(t, http.StatusNoContent, status)
	status, body := f.do(t, http.MethodPost, "/api/automation-hosts/self/managers", credential, one)
	assert.Equal(t, http.StatusUnauthorized, status, "a removed host")
	assert.Equal(t, "automations_host_removed", errorCode(t, body))
}

func TestWriteInstanceEnrollment_UntilTheInstanceHostEnrolls(t *testing.T) {
	f := newHostsFixture(t)
	file := filepath.Join(f.enrollDir, "automations-instance")

	require.NoError(t, f.hosts.WriteInstanceEnrollment(t.Context()))
	if runtime.GOOS != "windows" {
		info, err := os.Stat(file)
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	}
	code, err := os.ReadFile(file)
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(string(code), hostcred.CodePrefix))

	_, err = f.hosts.Enroll(t.Context(), automations.HostEnrollRequest{Code: string(code), Name: automations.InstanceHostName})
	require.NoError(t, err)
	assert.NoFileExists(t, file, "enrolling the instance host deletes its code")

	require.NoError(t, os.WriteFile(file, []byte("stale"), 0o600))
	require.NoError(t, f.hosts.WriteInstanceEnrollment(t.Context()))
	assert.NoFileExists(t, file, "a boot with the instance host enrolled writes no code")
}

func TestAutomationUpdateTool_MovesBetweenHosts(t *testing.T) {
	f := newHostsFixture(t)
	jobsID, _ := f.enroll(t, "jobs")
	id := f.createAutomation(t, "a", true)
	tools := automations.MCPTools(automations.MCPServices{Automations: f.svc})
	var update func(ctx context.Context, args json.RawMessage) (any, error)
	for _, tool := range tools {
		if tool.Name == "automation_update" {
			update = tool.Call
		}
	}
	require.NotNil(t, update)

	_, err := update(adminCtx(), json.RawMessage(`{"id":"`+id+`","enabled":false,"host_id":"ghost"}`))
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	assert.Contains(t, err.Error(), "enabled", "the error says what already took effect")

	got, err := update(adminCtx(), json.RawMessage(`{"id":"`+id+`","host_id":"`+jobsID+`"}`))
	require.NoError(t, err)
	out, err := json.Marshal(got)
	require.NoError(t, err)
	assert.Contains(t, string(out), `"host_id":"`+jobsID+`"`)

	got, err = update(adminCtx(), json.RawMessage(`{"id":"`+id+`","host_id":""}`))
	require.NoError(t, err)
	out, err = json.Marshal(got)
	require.NoError(t, err)
	assert.NotContains(t, string(out), "host_id", "back on the instance host")
}

// TestHostManagers_ANotificationFollowsEachChangeIntoTokenRejected: a workspace's token turning rejected, on a first
// report or after it was ready, writes one event naming the host and the workspace; reporting it again writes none, and
// another workspace's token turning rejected is its own change.
func TestHostManagers_ANotificationFollowsEachChangeIntoTokenRejected(t *testing.T) {
	f := newHostsFixture(t)
	_, credential := f.enroll(t, "jobs")
	report := func(managers ...automations.HostManager) {
		status, body := f.do(t, http.MethodPost, "/api/automation-hosts/self/managers", credential, automations.HostManagersReport{Managers: managers})
		require.Equal(t, http.StatusNoContent, status, string(body))
	}
	var payloads []string
	told := func() []string {
		rows, err := f.db.QueryContext(t.Context(), `SELECT payload FROM outbox WHERE topic = ? ORDER BY created_at, rowid`, secretref.TopicTokenRejected)
		require.NoError(t, err)
		defer func() { _ = rows.Close() }() //nolint:errcheck // read-only
		payloads = nil
		for rows.Next() {
			var p string
			require.NoError(t, rows.Scan(&p))
			payloads = append(payloads, p)
		}
		require.NoError(t, rows.Err())
		return payloads
	}
	f.workspace(t, "ws-acme", "acme")
	acme := func(state string) automations.HostManager {
		return automations.HostManager{WorkspaceID: "ws-acme", Manager: "op", State: state}
	}
	globex := automations.HostManager{WorkspaceID: "ws-globex", Manager: "op", State: automations.ManagerTokenRejected}

	report(acme(automations.ManagerTokenRejected))
	require.Len(t, told(), 1)
	assert.JSONEq(t, `{"source":"automations_host","name":"jobs","machine":"`+f.hostMachine(t, "jobs")+`","manager":"op","workspace":"acme","workspace_id":"ws-acme"}`, payloads[0],
		"the id names the workspace for good, the slug it bears now is for the notice's text")

	report(acme(automations.ManagerTokenRejected))
	assert.Len(t, told(), 1, "a report that is still rejected tells nobody")

	report(acme(automations.ManagerReady))
	assert.Len(t, told(), 1, "recovering tells nobody")

	report(acme(automations.ManagerTokenRejected), globex)
	assert.Len(t, told(), 3, "failing again tells again, and another workspace's rejection is its own")
}

func (f *hostsFixture) hostMachine(t *testing.T, name string) string {
	t.Helper()
	host, err := f.store.AutomationHosts.GetHostByName(t.Context(), name)
	require.NoError(t, err)
	return host.Machine
}

// TestRequireAutomation_CallsAreHeldToTheEventsTheyReactTo: a call carries the ask-first list of the token whose call
// wrote the event being handled, on the automation's own token and on a host's alike. The list ends five minutes after
// the handler reports, for a call it did not wait for; until then the next event's list joins it. A hold to one doc is a
// play run's own and is never passed on.
func TestRequireAutomation_CallsAreHeldToTheEventsTheyReactTo(t *testing.T) {
	f := newHostsFixture(t)
	f.svc.SetGateway(func(string, string, []string) error { return nil }, nil)
	created, own, err := f.svc.Create(adminCtx(), "admin", "ws-1", "Notes", []string{"tickets:read"})
	require.NoError(t, err)
	_, err = f.svc.SetEnabled(adminCtx(), "admin", created.ID, true)
	require.NoError(t, err)
	_, credential := f.enroll(t, automations.InstanceHostName)
	host := f.tokenFor(t, credential, created.ID)

	heldTo := func() []string {
		var held [][]string
		for _, token := range []string{own, host} {
			h := f.svc.RequireAutomation(fellThroughUserAuth, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { held = append(held, eventbus.HeldTo(r.Context())) }))
			r := httptest.NewRequest(http.MethodPost, "/api/plays/queue", nil)
			r.Header.Set("Authorization", "Bearer "+token)
			h.ServeHTTP(httptest.NewRecorder(), r)
		}
		require.Len(t, held, 2)
		require.Equal(t, held[0], held[1], "either token")
		return held[0]
	}
	conn := dialAnnounce(t, "ws"+strings.TrimPrefix(f.srv.URL, "http")+"/ws/automations?token="+host, automations.Frame{Subscriptions: []string{"ticket.created"}})
	assert.Empty(t, heldTo(), "nothing handled yet")

	running := ""
	// deliver reports the event being handled, if any, and hands over the next, by when the report is in.
	deliver := func(id, held string) {
		t.Helper()
		if running != "" {
			require.NoError(t, wsjson.Write(t.Context(), conn, automations.Frame{Type: automations.FrameRunFinished, RunID: running, Outcome: automations.OutcomeSuccess}))
		}
		_, err := f.db.Exec(`INSERT INTO outbox (id, topic, payload, created_at, published, held_to) VALUES (?, 'ticket.created', '{}', ?, 0, ?)`, id, time.Now().Unix(), held)
		require.NoError(t, err)
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		var ev automations.Frame
		require.NoError(t, wsjson.Read(ctx, conn, &ev))
		require.Equal(t, id, ev.EventID)
		running = ev.RunID
	}
	pass := func(d time.Duration) { f.passed.Add(int64(d)) }

	deliver("ev-1", "stack_deploy,project:p-1,doc:d-1")
	assert.Equal(t, []string{"project:p-1", "stack_deploy"}, heldTo(), "tools and projects, never the doc")
	pass(time.Hour)
	assert.Equal(t, []string{"project:p-1", "stack_deploy"}, heldTo(), "for as long as it is handled")

	deliver("ev-2", "ticket_delete")
	assert.Equal(t, []string{"project:p-1", "stack_deploy", "ticket_delete"}, heldTo(), "a late call of the first event does not get out with the second")
	pass(5*time.Minute + time.Second)
	assert.Equal(t, []string{"ticket_delete"}, heldTo())

	deliver("ev-3", "")
	assert.Equal(t, []string{"ticket_delete"}, heldTo())
	pass(5*time.Minute + time.Second)
	assert.Empty(t, heldTo())
}
