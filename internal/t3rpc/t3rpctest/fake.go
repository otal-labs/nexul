// Package t3rpctest is a fake T3 Code server every T3 client's tests share: the pairing exchange, the wsTicket mint,
// the /ws Effect RPC socket, and the environment descriptor.
package t3rpctest

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/otal-labs/nexul/internal/harness"
)

// Server stands in for T3 Code, which is never reachable in CI; it speaks frames recorded from the real server.
type Server struct {
	*httptest.Server
	t      testing.TB
	bearer string
	ticket string

	// TicketField names the websocket-ticket response field, since T3 has used more than one.
	TicketField string
	// Version is the T3 Code version the descriptor and getConfig name, 0.0.34 when empty.
	Version string
	// ProviderVersion is every provider's CLI version, 2.1.288 when empty.
	ProviderVersion string
	// Protocol is the orchestration protocol the descriptor and getConfig name, 0 to leave it out as T3 before
	// negotiation does. From 2 the /ws dial needs a matching orchestrationProtocol query, or it is refused with 426.
	Protocol int

	// PairToken is the one-time `t3 pair` token /oauth/token accepts, once.
	PairToken string
	// Exchanges counts /oauth/token requests, spent or refused.
	Exchanges atomic.Int32

	ConfigCalls atomic.Int32
	Dialed      chan url.Values     // query of each /ws dial, the ticket left out
	Subscribed  chan string         // requestId of each subscribeThread stream
	SubscribeIn chan map[string]any // payload of each subscribeThread request
	Acks        chan string         // requestId of each Ack frame received
	Dispatched  chan map[string]any // payload of each dispatchCommand (auto-acked)
	Persisted   chan map[string]any // payload of each assets.persistChatAttachments call, answered with one reference per image
	Launched    chan map[string]any // payload of each orchestration.launchThread call (auto-acked)
	Cloned      chan map[string]any // payload of each projectClone.start call
	Mutated     chan map[string]any // payload of each projects.mutate call
	Secrets     chan map[string]any // payload of each secrets.answerRequest call
	// Instances are the provider instances settings hold, by id; server.updateSettings applies its mutation to them.
	Instances map[string]map[string]any
	// SessionPermissions is what /api/auth/session says the session holds; nil answers 404, as an older T3 does.
	SessionPermissions []string
	// SettingsUpdates gets the payload of each server.updateSettings call.
	SettingsUpdates chan map[string]any
	// GoneFolders are the paths filesystem.getMetadata answers as missing; every other path is a directory.
	GoneFolders map[string]bool
	// Branches answers vcs.refreshStatus per folder with the branch it is on; an unnamed folder is not a git repository.
	Branches map[string]string
	// DispatchCause fails every dispatchCommand when set; set it before connect.
	DispatchCause any
	// CommandCauses fails only the dispatchCommands of the command types it names, and the image upload, the thread
	// launch, the clone, the project mutation or the secret answer when it names that RPC; set it before connect.
	CommandCauses map[string]any
	// Unanswered takes the thread launch and the dispatchCommands of the types it names and never answers them; set it
	// before connect.
	Unanswered map[string]bool
	// CloneError ends each clone in phase failed with this error; empty ends it done. Set it before connect.
	CloneError string
	// CloneRetired lists no clones at all, as T3 does once a finished clone is retired; set it before connect.
	CloneRetired bool
	// Projections answers getThreadProjection per thread id; an unnamed thread fails as T3 fails one it cannot load.
	Projections     map[string]any
	ProjectionCause any
	// AfterCommand swaps in Projections entries when a command of the named type arrives, taken or refused.
	AfterCommand map[string]map[string]any
	// ShellThreads are the threads the shell snapshot lists; set it before connect.
	ShellThreads []any
	// ColdRepositories sends the shell snapshot before any git remote is resolved, as T3 does once its cache expired, and
	// each remote in a refresh after it; set it before connect.
	ColdRepositories bool
	// ShellSubscribed gets the requestId of each subscribeShell stream, for the changes a test writes after its snapshot.
	ShellSubscribed chan string
	// Pings gets each Ping frame received, answered with a Pong unless IgnorePings is set.
	Pings       chan struct{}
	IgnorePings bool
	// IdleDrop cuts a socket that sends nothing for this long without a close frame, as a tunnel does; set it before connect.
	IdleDrop time.Duration

	// clonedID is the project of the clone last started; only the socket's reader goroutine touches it.
	clonedID string

	connMu sync.Mutex
	// mu guards Instances.
	mu   sync.Mutex
	conn *websocket.Conn

	pairMu    sync.Mutex
	pairSpent bool
}

const (
	persistRPC  = "assets.persistChatAttachments"
	launchRPC   = "orchestration.launchThread"
	cloneRPC    = "projectClone.start"
	mutateRPC   = "projects.mutate"
	secretRPC   = "secrets.answerRequest"
	clonesRPC   = "subscribeProjectClones"
	metadataRPC = "filesystem.getMetadata"
)

type clientEnv struct {
	Tag       string          `json:"_tag"`
	ID        json.RawMessage `json:"id"`
	RequestID string          `json:"requestId"`
	RPCTag    string          `json:"tag"`
	Payload   json.RawMessage `json:"payload"`
}

// New starts a fake T3 server that t's cleanup stops.
func New(t testing.TB) *Server {
	f, mux := newFake(t)
	f.Server = httptest.NewServer(mux)
	t.Cleanup(f.Close)
	return f
}

// NewInMemory starts the fake over in-memory pipes, so a test can run it inside a synctest bubble on the virtual clock;
// only its Client reaches it.
func NewInMemory(t testing.TB) *Server {
	f, mux := newFake(t)
	l := &memListener{conns: make(chan net.Conn), closed: make(chan struct{})}
	f.Server = &httptest.Server{Listener: l, Config: &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}}
	f.Start()
	f.Client().Transport = &http.Transport{DialContext: l.dial}
	t.Cleanup(f.Close)
	return f
}

func newFake(t testing.TB) (*Server, *http.ServeMux) {
	f := &Server{
		t:               t,
		bearer:          "bearer-token",
		ticket:          "ws-ticket-1",
		TicketField:     "ticket",
		PairToken:       "pair-token",
		Dialed:          make(chan url.Values, 8),
		Subscribed:      make(chan string, 4),
		SubscribeIn:     make(chan map[string]any, 4),
		Acks:            make(chan string, 16),
		Dispatched:      make(chan map[string]any, 16),
		Persisted:       make(chan map[string]any, 4),
		Launched:        make(chan map[string]any, 4),
		Cloned:          make(chan map[string]any, 4),
		Mutated:         make(chan map[string]any, 4),
		Secrets:         make(chan map[string]any, 4),
		SettingsUpdates: make(chan map[string]any, 4),

		ShellSubscribed: make(chan string, 4),
		Pings:           make(chan struct{}, 64),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/oauth/token", f.handleExchange)
	mux.HandleFunc("/api/auth/websocket-ticket", f.handleTicket)
	mux.HandleFunc("/ws", f.handleWS)
	mux.HandleFunc("/api/auth/session", func(w http.ResponseWriter, _ *http.Request) {
		if f.SessionPermissions == nil {
			http.NotFound(w, nil)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"permissions": f.SessionPermissions}) //nolint:errcheck // a test fake: a client that hung up fails its own read
	})
	mux.HandleFunc("/.well-known/t3/environment", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(f.descriptor()) //nolint:errcheck // a test fake: a client that hung up fails its own read
	})
	return f, mux
}

type memListener struct {
	conns  chan net.Conn
	closed chan struct{}
	once   sync.Once
}

func (l *memListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.conns:
		return c, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

func (l *memListener) Close() error {
	l.once.Do(func() { close(l.closed) })
	return nil
}

func (l *memListener) Addr() net.Addr { return memAddr{} }

func (l *memListener) dial(ctx context.Context, _, _ string) (net.Conn, error) {
	client, server := net.Pipe()
	select {
	case l.conns <- server:
		return client, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

type memAddr struct{}

func (memAddr) Network() string { return "mem" }
func (memAddr) String() string  { return "mem" }

// Session is a session the fake accepts.
func (f *Server) Session() harness.Session {
	return harness.Session{ServerURL: f.URL, BearerToken: f.bearer}
}

func (f *Server) descriptor() map[string]any {
	d := map[string]any{"serverVersion": cmp.Or(f.Version, "0.0.34")}
	if f.Protocol != 0 {
		d["orchestrationProtocolVersion"] = f.Protocol
	}
	return d
}

// handleExchange spends PairToken on its first exchange, as T3 does with a one-time token.
func (f *Server) handleExchange(w http.ResponseWriter, r *http.Request) {
	f.Exchanges.Add(1)
	f.pairMu.Lock()
	ok := r.PostFormValue("subject_token") == f.PairToken && !f.pairSpent
	f.pairSpent = f.pairSpent || ok
	f.pairMu.Unlock()
	if !ok {
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": "invalid_grant"}) //nolint:errcheck // a test fake: a client that hung up fails its own read
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"access_token": f.bearer, "token_type": "Bearer", "expires_in": 2592000}) //nolint:errcheck // a test fake: a client that hung up fails its own read
}

func (f *Server) handleTicket(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer "+f.bearer {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{f.TicketField: f.ticket}) //nolint:errcheck // a test fake: a client that hung up fails its own read
}

// refuseProtocol answers a dial from another protocol the way T3 does, before it looks at the ticket.
func (f *Server) refuseProtocol(w http.ResponseWriter, r *http.Request) bool {
	if f.Protocol < 2 || r.URL.Query().Get("orchestrationProtocol") == strconv.Itoa(f.Protocol) {
		return false
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusUpgradeRequired)
	_ = json.NewEncoder(w).Encode(map[string]any{ //nolint:errcheck // a test fake: a client that hung up fails its own read
		"code":                         "orchestration_protocol_incompatible",
		"message":                      fmt.Sprintf("Update this client to one that supports orchestration protocol %d.", f.Protocol),
		"orchestrationProtocolVersion": f.Protocol,
	})
	return true
}

func (f *Server) handleWS(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	query.Del("wsTicket")
	select {
	case f.Dialed <- query:
	default:
	}
	if f.refuseProtocol(w, r) {
		return
	}
	if r.URL.Query().Get("wsTicket") != f.ticket {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	f.connMu.Lock()
	f.conn = conn
	f.connMu.Unlock()
	for {
		var env clientEnv
		if err := f.read(r.Context(), conn, &env); err != nil {
			_ = conn.CloseNow() //nolint:errcheck // a test fake: the read failed, so the connection is over
			return
		}
		if env.Tag == "Ping" {
			select {
			case f.Pings <- struct{}{}:
			default:
			}
			if !f.IgnorePings {
				f.Write(map[string]any{"_tag": "Pong"})
			}
			continue
		}
		if env.Tag == "Ack" {
			select {
			case f.Acks <- env.RequestID:
			default:
			}
			continue
		}
		if env.Tag != "Request" {
			continue // Interrupt / Pong / anything else: fine to ignore in the fake
		}
		f.handleRequest(env)
	}
}

// read takes the next client frame, giving up after IdleDrop when it is set.
func (f *Server) read(ctx context.Context, conn *websocket.Conn, env *clientEnv) error {
	if f.IdleDrop <= 0 {
		return wsjson.Read(ctx, conn, env)
	}
	ctx, cancel := context.WithTimeout(ctx, f.IdleDrop)
	defer cancel()
	return wsjson.Read(ctx, conn, env)
}

func (f *Server) handleRequest(env clientEnv) {
	handlers := map[string]func(clientEnv){
		"server.getConfig": f.handleServer, "server.getSettings": f.handleServer, "server.updateSettings": f.handleServer,
		"orchestration.dispatchCommand": f.handleDispatch, "orchestration.getThreadProjection": f.handleProjection,
		persistRPC: f.handlePersist, launchRPC: f.handleLaunch, cloneRPC: f.handleClone, mutateRPC: f.handleMutate,
		secretRPC: f.handleSecret, clonesRPC: f.writeClones, "vcs.refreshStatus": f.handleStatus, metadataRPC: f.handleMetadata,
	}
	if handle, ok := handlers[env.RPCTag]; ok {
		handle(env)
		return
	}
	switch env.RPCTag {
	case "orchestration.subscribeThread":
		var in map[string]any
		if err := json.Unmarshal(env.Payload, &in); err != nil {
			f.t.Errorf("fake: undecodable subscribe payload: %v", err)
		}
		select {
		case f.SubscribeIn <- in:
		default:
		}
		f.Subscribed <- idString(env.ID)
	case "orchestration.subscribeShell":
		f.writeShell(idString(env.ID))
	default:
		f.t.Errorf("fake: unexpected RPC %q", env.RPCTag)
	}
}

// providers is what server.getConfig lists: Claude, then each instance settings hold, all ready.
func (f *Server) providers() []map[string]any {
	claude := func(id string) map[string]any {
		return map[string]any{
			"instanceId": id, "driver": "claudeAgent", "displayName": "Claude", "enabled": true, "installed": true,
			"version": cmp.Or(f.ProviderVersion, "2.1.288"), "models": []map[string]any{{"slug": "claude-opus-5-5", "name": "Claude Opus 5.5", "isDefault": true}},
		}
	}
	out := []map[string]any{claude("claudeAgent")}
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, id := range slices.Sorted(maps.Keys(f.Instances)) {
		if id != "claudeAgent" {
			out = append(out, claude(id))
		}
	}
	return out
}

// handleServer answers the config and settings calls.
func (f *Server) handleServer(env clientEnv) {
	if env.RPCTag == "server.updateSettings" {
		f.handleSettings(env)
		return
	}
	if env.RPCTag == "server.getConfig" {
		f.ConfigCalls.Add(1)
		f.Write(ExitSuccess(idString(env.ID), map[string]any{"environment": f.descriptor(), "providers": f.providers()}))
		return
	}
	f.mu.Lock()
	instances := maps.Clone(f.Instances)
	f.mu.Unlock()
	f.Write(ExitSuccess(idString(env.ID), map[string]any{"providerInstances": instances}))
}

// handleSettings applies an updateSettings call's instance mutation and answers with the settings after it.
func (f *Server) handleSettings(env clientEnv) {
	var in map[string]any
	if err := json.Unmarshal(env.Payload, &in); err != nil {
		f.t.Errorf("fake: undecodable updateSettings payload: %v", err)
	}
	select {
	case f.SettingsUpdates <- in:
	default:
	}
	f.mu.Lock()
	if m, ok := in["providerInstanceMutation"].(map[string]any); ok {
		id, _ := m["instanceId"].(string)
		if f.Instances == nil {
			f.Instances = map[string]map[string]any{}
		}
		if m["operation"] == "remove" {
			delete(f.Instances, id)
		}
		if inst, ok := m["instance"].(map[string]any); ok {
			f.Instances[id] = inst
		}
	}
	instances := maps.Clone(f.Instances)
	f.mu.Unlock()
	f.Write(ExitSuccess(idString(env.ID), map[string]any{"providerInstances": instances}))
}

// writeShell sends the shell snapshot; from protocol 2 it is schemaVersion 2 and a second snapshot follows.
func (f *Server) writeShell(requestID string) {
	threads := f.ShellThreads
	if threads == nil {
		threads = []any{}
	}
	// The id goes out once the snapshots are written, so a change a test writes next always follows them.
	defer func() {
		select {
		case f.ShellSubscribed <- requestID:
		default:
		}
	}()
	live := map[string]any{"id": "proj-live", "title": "My App", "workspaceRoot": "/home/me/app", "deletedAt": nil}
	resolved := map[string]any{"repositoryIdentity": map[string]any{"canonicalKey": "github.com/acme/app"}}
	if !f.ColdRepositories {
		maps.Copy(live, resolved)
	}
	snapshot := map[string]any{
		"snapshotSequence": 1,
		"threads":          threads,
		"projects": []map[string]any{
			live,
			{"id": "proj-gone", "title": "Old", "deletedAt": "2026-01-01T00:00:00Z"},
			{"id": "proj-two", "title": "Second", "workspaceRoot": "/home/me/second"},
		},
	}
	if f.Protocol < 2 {
		f.Write(Chunk(requestID, map[string]any{"kind": "snapshot", "snapshot": snapshot}))
		return
	}
	snapshot["schemaVersion"] = 2
	f.Write(Chunk(requestID, map[string]any{"kind": "snapshot", "snapshot": snapshot}))
	if !f.ColdRepositories {
		f.Write(Chunk(requestID, map[string]any{"kind": "snapshot", "snapshot": snapshot, "resolvedRepositoryIdentityRoots": []string{"/home/me/app", "/home/me/second"}}))
		return
	}
	refresh := func(project map[string]any) {
		f.Write(Chunk(requestID, map[string]any{"kind": "snapshot", "snapshot": map[string]any{"schemaVersion": 2, "snapshotSequence": 1,
			"projects": []map[string]any{project}, "threads": []any{}}, "resolvedRepositoryIdentityRoots": []string{project["workspaceRoot"].(string)}}))
	}
	refresh(map[string]any{"id": "proj-two", "title": "Second", "workspaceRoot": "/home/me/second", "repositoryIdentity": nil})
	maps.Copy(live, resolved)
	refresh(live)
}

func (f *Server) handleDispatch(env clientEnv) {
	var cmd map[string]any
	if err := json.Unmarshal(env.Payload, &cmd); err != nil {
		f.t.Errorf("fake: undecodable dispatch payload: %v", err)
		return
	}
	maps.Copy(f.Projections, f.AfterCommand[fmt.Sprint(cmd["type"])])
	cause := f.DispatchCause
	if c, ok := f.CommandCauses[fmt.Sprint(cmd["type"])]; ok {
		cause = c
	}
	if cause != nil {
		f.writeFailure(env, cause)
		return
	}
	if !f.Unanswered[fmt.Sprint(cmd["type"])] {
		f.Write(ExitSuccess(idString(env.ID), map[string]any{"sequence": 1}))
	}
	f.Dispatched <- cmd
}

func (f *Server) handleProjection(env clientEnv) {
	if f.ProjectionCause != nil {
		f.writeFailure(env, f.ProjectionCause)
		return
	}
	var in struct {
		ThreadID string `json:"threadId"`
	}
	if err := json.Unmarshal(env.Payload, &in); err != nil {
		f.t.Errorf("fake: undecodable projection payload: %v", err)
	}
	p, ok := f.Projections[in.ThreadID]
	if !ok {
		f.writeFailure(env, []any{map[string]any{"_tag": "Fail", "error": map[string]any{"_tag": "OrchestrationV2GetThreadProjectionError",
			"threadId": in.ThreadID, "message": "Failed to load orchestration V2 thread " + in.ThreadID}}})
		return
	}
	f.Write(ExitSuccess(idString(env.ID), p))
}

// handlePersist stores nothing and answers the way T3 does: one reference per image, with an id the server mints.
func (f *Server) handlePersist(env clientEnv) {
	var in map[string]any
	if err := json.Unmarshal(env.Payload, &in); err != nil {
		f.t.Errorf("fake: undecodable persist payload: %v", err)
		return
	}
	f.Persisted <- in
	if cause, ok := f.CommandCauses[persistRPC]; ok {
		f.writeFailure(env, cause)
		return
	}
	refs := []map[string]any{}
	images, _ := in["attachments"].([]any)
	for i, raw := range images {
		image, _ := raw.(map[string]any)
		refs = append(refs, map[string]any{"type": "image", "id": fmt.Sprintf("%v-ref-%d", in["threadId"], i),
			"name": image["name"], "mimeType": image["mimeType"], "sizeBytes": image["sizeBytes"]})
	}
	f.Write(ExitSuccess(idString(env.ID), map[string]any{"attachments": refs}))
}

func (f *Server) handleLaunch(env clientEnv) {
	var in map[string]any
	if err := json.Unmarshal(env.Payload, &in); err != nil {
		f.t.Errorf("fake: undecodable launch payload: %v", err)
		return
	}
	if cause, ok := f.CommandCauses[launchRPC]; ok {
		f.writeFailure(env, cause)
		return
	}
	if !f.Unanswered[launchRPC] {
		f.Write(ExitSuccess(idString(env.ID), map[string]any{"threadId": in["threadId"], "resumed": false}))
	}
	f.Launched <- in
}

func (f *Server) handleSecret(env clientEnv) {
	var in map[string]any
	if err := json.Unmarshal(env.Payload, &in); err != nil {
		f.t.Errorf("fake: undecodable secret payload: %v", err)
		return
	}
	if cause, ok := f.CommandCauses[secretRPC]; ok {
		f.writeFailure(env, cause)
		return
	}
	f.Write(ExitSuccess(idString(env.ID), nil))
	f.Secrets <- in
}

func (f *Server) handleClone(env clientEnv) {
	var in map[string]any
	if err := json.Unmarshal(env.Payload, &in); err != nil {
		f.t.Errorf("fake: undecodable clone payload: %v", err)
		return
	}
	f.clonedID = fmt.Sprint(in["projectId"])
	f.Cloned <- in
	if cause, ok := f.CommandCauses[cloneRPC]; ok {
		f.writeFailure(env, cause)
		return
	}
	f.Write(ExitSuccess(idString(env.ID), map[string]any{"projectId": in["projectId"], "cwd": in["destinationPath"],
		"remoteUrl": in["remoteUrl"], "repository": nil}))
}

func (f *Server) handleMutate(env clientEnv) {
	var in map[string]any
	if err := json.Unmarshal(env.Payload, &in); err != nil {
		f.t.Errorf("fake: undecodable mutation payload: %v", err)
		return
	}
	f.Mutated <- in
	if cause, ok := f.CommandCauses[mutateRPC]; ok {
		f.writeFailure(env, cause)
		return
	}
	f.Write(ExitSuccess(idString(env.ID), map[string]any{"id": in["projectId"], "title": in["title"], "workspaceRoot": in["workspaceRoot"],
		"scripts": []any{}, "deletedAt": nil}))
}

func (f *Server) handleStatus(env clientEnv) {
	var in struct {
		Cwd string `json:"cwd"`
	}
	if err := json.Unmarshal(env.Payload, &in); err != nil {
		f.t.Errorf("fake: undecodable status payload: %v", err)
	}
	branch, ok := f.Branches[in.Cwd]
	if !ok {
		f.Write(ExitSuccess(idString(env.ID), map[string]any{"isRepo": false, "refName": nil}))
		return
	}
	f.Write(ExitSuccess(idString(env.ID), map[string]any{"isRepo": true, "refName": branch}))
}

func (f *Server) handleMetadata(env clientEnv) {
	if cause, ok := f.CommandCauses[metadataRPC]; ok {
		f.writeFailure(env, cause)
		return
	}
	var in struct {
		Paths []string `json:"paths"`
	}
	if err := json.Unmarshal(env.Payload, &in); err != nil {
		f.t.Errorf("fake: undecodable metadata payload: %v", err)
	}
	entries := make([]any, len(in.Paths))
	for i, path := range in.Paths {
		if !f.GoneFolders[path] {
			entries[i] = map[string]any{"kind": "directory"}
		}
	}
	f.Write(ExitSuccess(idString(env.ID), map[string]any{"entries": entries}))
}

func (f *Server) writeFailure(env clientEnv, cause any) {
	f.Write(map[string]any{"_tag": "Exit", "requestId": idString(env.ID),
		"exit": map[string]any{"_tag": "Failure", "cause": cause}})
}

// Write pushes one frame to the connected client.
func (f *Server) Write(v any) {
	f.connMu.Lock()
	defer f.connMu.Unlock()
	if err := wsjson.Write(context.Background(), f.conn, v); err != nil {
		f.t.Logf("fake: write failed: %v", err)
	}
}

// Drop kills the current socket without a close frame, the way a tunnel or network blip ends it.
func (f *Server) Drop() {
	f.connMu.Lock()
	defer f.connMu.Unlock()
	_ = f.conn.CloseNow() //nolint:errcheck // a test fake: dropping the socket is the point
}

// WriteRaw pushes arbitrary bytes as one text frame, for malformed-frame tests.
func (f *Server) WriteRaw(data string) {
	f.connMu.Lock()
	defer f.connMu.Unlock()
	if err := f.conn.Write(context.Background(), websocket.MessageText, []byte(data)); err != nil {
		f.t.Logf("fake: raw write failed: %v", err)
	}
}

func idString(raw json.RawMessage) string {
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s
	}
	return string(raw)
}

// ExitSuccess is the Exit frame that ends requestID with value.
func ExitSuccess(requestID string, value any) map[string]any {
	return map[string]any{
		"_tag": "Exit", "requestId": requestID,
		"exit": map[string]any{"_tag": "Success", "value": value},
	}
}

// Chunk is one Chunk frame of requestID's stream carrying items.
func Chunk(requestID string, items ...any) map[string]any {
	return map[string]any{"_tag": "Chunk", "requestId": requestID, "values": items}
}

// WaitFor receives one value from ch, failing t after five seconds.
func WaitFor[T any](t testing.TB, ch <-chan T, what string) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(5 * time.Second):
		t.Fatalf("timeout waiting for %s", what)
		panic("unreachable")
	}
}

// writeClones answers a subscribeProjectClones stream the way T3 does for the clone last started: its running snapshot,
// then the one it ended with, and the stream stays open.
func (f *Server) writeClones(env clientEnv) {
	id := idString(env.ID)
	snapshot := func(phase, errText string) []any {
		return []any{map[string]any{"projectId": f.clonedID, "phase": phase, "error": nullable(errText)}}
	}
	if f.CloneRetired {
		f.Write(Chunk(id, []any{}))
		return
	}
	f.Write(Chunk(id, snapshot("running", "")))
	if f.CloneError != "" {
		f.Write(Chunk(id, snapshot("failed", f.CloneError)))
		return
	}
	f.Write(Chunk(id, snapshot("done", "")))
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}
