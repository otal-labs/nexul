package t3rpctest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

type object = map[string]any

// State is a T3 Code server on protocol 2 that keeps its threads and runs, reached in memory so a test can drive it on a
// virtual clock. A run works on until the test ends it; what happens to a connection never touches it, as in T3.
type State struct {
	srv      *http.Server
	listener *memoryListener

	mu      sync.Mutex
	threads map[string]*stateThread
	order   []string
	seq     int
	conns   []*stateConn
	// away refuses every new connection, as a computer that is off or has no runner does.
	away bool
	// down refuses them too, as T3 Code does while it restarts, though its computer is there.
	down bool
	// slow holds back the answer to a prompt this long after T3 has it.
	slow time.Duration
	// late starts a prompt's run only this long after T3 took it.
	late time.Duration
	// lost takes prompts and forgets them, as when the connection broke with one on its way.
	lost bool
}

type stateThread struct {
	proj     object
	watchers []stateSub
	// ready is when a new thread's worktree is there, and waiting how many prompts came before that.
	ready   time.Time
	waiting int
}

type stateSub struct {
	c  *stateConn
	id string
}

// Run is one of State's runs: the message that started it, and how it stands.
type Run struct{ ID, ThreadID, MessageID, Text, Status string }

// NewState starts a server; call Close before the test, or its bubble, ends.
func NewState() *State {
	s := &State{threads: map[string]*stateThread{}, seq: 1, listener: &memoryListener{conns: make(chan net.Conn), closed: make(chan struct{})}}
	s.srv = &http.Server{Handler: http.HandlerFunc(s.serve), ReadHeaderTimeout: time.Minute}
	go func() { _ = s.srv.Serve(s.listener) }() //nolint:errcheck // it ends with Close
	return s
}

// URL is the server's address, reached only through a client from Client.
func (s *State) URL() string { return "http://t3.test" }

// plain is what T3 Code answers without a websocket.
var plain = map[string]string{
	"/.well-known/t3/environment": `{"serverVersion":"0.1.4","orchestrationProtocolVersion":2}`,
	"/api/auth/websocket-ticket":  `{"ticket":"t"}`,
}

// Client reaches the server until cut is closed, as one Nexul process does.
func (s *State) Client(cut <-chan struct{}) *http.Client {
	return &http.Client{Transport: &stateTransport{s: s, cut: cut, ws: &http.Transport{DisableKeepAlives: true, DialContext: s.dial}}}
}

// stateTransport answers the plain requests itself: a connection for each would cost a story more than all it tells.
type stateTransport struct {
	s   *State
	cut <-chan struct{}
	ws  *http.Transport
}

func (t *stateTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	t.s.mu.Lock()
	away := t.s.away || t.s.down
	t.s.mu.Unlock()
	select {
	case <-req.Context().Done():
		return nil, req.Context().Err()
	case <-t.cut:
		away = true
	default:
	}
	if away {
		return nil, errors.New("no route to the computer")
	}
	if body, ok := plain[req.URL.Path]; ok {
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
	}
	return t.ws.RoundTrip(req)
}

func (s *State) dial(ctx context.Context, _, _ string) (net.Conn, error) {
	near, far := net.Pipe()
	select {
	case s.listener.conns <- far:
		return near, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-s.listener.closed:
		return nil, net.ErrClosed
	}
}

// Close ends the server and every connection to it.
func (s *State) Close() {
	s.Drop()
	_ = s.srv.Close() //nolint:errcheck // nothing is left to serve
}

// Drop breaks every open connection.
func (s *State) Drop() {
	s.mu.Lock()
	conns := s.conns
	s.conns = nil
	for _, t := range s.threads {
		t.watchers = nil
	}
	s.mu.Unlock()
	for _, c := range conns {
		c.leave()
	}
}

// Away breaks every connection and refuses new ones until it is called with false.
func (s *State) Away(away bool) {
	s.mu.Lock()
	s.away = away
	s.mu.Unlock()
	if away {
		s.Drop()
	}
}

// Down is Away for T3 Code alone: its computer stays there.
func (s *State) Down(down bool) {
	s.mu.Lock()
	s.down = down
	s.mu.Unlock()
	if down {
		s.Drop()
	}
}

// IsAway is whether the computer is away.
func (s *State) IsAway() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.away }

// Slow holds back each answer to a prompt by d; Lose forgets each prompt that comes.
func (s *State) Slow(d time.Duration) { s.mu.Lock(); s.slow = d; s.mu.Unlock() }

// Late has a new thread's first run start only d after T3 took the prompt, as one that waits for its worktree does.
func (s *State) Late(d time.Duration) { s.mu.Lock(); s.late = d; s.mu.Unlock() }

func (s *State) Lose(lost bool) { s.mu.Lock(); s.lost = lost; s.mu.Unlock() }

// Runs lists every run, oldest first within a thread.
func (s *State) Runs() []Run {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Run
	for _, id := range s.order {
		for _, r := range s.threads[id].runs() {
			out = append(out, Run{ID: str(r["id"]), ThreadID: id, MessageID: str(r["userMessageId"]), Text: str(r["text"]), Status: str(r["status"])})
		}
	}
	return out
}

// End ends a running run as status: completed (with a reply that names it), failed or interrupted.
func (s *State) End(runID, status string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, id := range s.order {
		s.endIn(id, runID, status)
	}
}

// Work has every running run report a step, as an agent at work does.
func (s *State) Work() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, id := range s.order {
		for _, r := range s.threads[id].runs() {
			if r["status"] == "running" {
				s.event(id, "turn-item.updated", object{"id": "step:" + str(r["id"]), "threadId": id, "runId": r["id"], "nodeId": "n1", "ordinal": 1, "status": "completed",
					"type": "command_execution", "input": "go test", "output": "ok", "updatedAt": stamp()})
			}
		}
	}
}

// Ask has a running run ask the person a question, which stays open until it is answered or the run ends.
func (s *State) Ask(runID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, id := range s.order {
		t := s.threads[id]
		if !slices.ContainsFunc(t.runs(), func(r object) bool { return r["id"] == runID && r["status"] == "running" }) || s.pending(t, runID) != "" {
			continue
		}
		requests := list(t.proj["runtimeRequests"])
		request := fmt.Sprintf("rq-%d:%s", len(requests)+1, runID)
		t.proj["nodes"] = append(list(t.proj["nodes"]), object{"id": "node:" + request, "runId": runID})
		t.proj["runtimeRequests"] = append(requests, object{"id": request, "nodeId": "node:" + request, "runId": runID, "status": "pending", "responseCapability": object{"type": "live"}})
		s.item(id, object{"id": "item:" + request, "threadId": id, "runId": runID, "nodeId": "node:" + request, "ordinal": 10, "status": "waiting", "type": "user_input_request",
			"requestId": request, "questions": []any{object{"id": "go", "header": "", "question": "Go on?", "options": []any{}}}, "updatedAt": stamp()})
	}
}

// Answer answers every open question in T3 Code's own app, and says whether there was one.
func (s *State) Answer() (found bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, id := range s.order {
		for _, r := range s.threads[id].runs() {
			if request := s.pending(s.threads[id], str(r["id"])); request != "" {
				s.resolve(id, request, "resolved", object{"go": "yes, from T3"})
				found = true
			}
		}
	}
	return found
}

func list(v any) []any { l, _ := v.([]any); return slices.Clone(l) }

// pending is the run's open question, "" for none.
func (s *State) pending(t *stateThread, runID string) string {
	for _, r := range list(t.proj["runtimeRequests"]) {
		if q := r.(object); q["runId"] == runID && q["status"] == "pending" {
			return str(q["id"])
		}
	}
	return ""
}

// resolve closes a question: resolved with answers, or expired with none.
func (s *State) resolve(threadID, request, status string, answers object) {
	t := s.threads[threadID]
	requests := list(t.proj["runtimeRequests"])
	for i, r := range requests {
		if q := r.(object); q["id"] == request {
			q = maps.Clone(q)
			q["status"], requests[i] = status, q
		}
	}
	t.proj["runtimeRequests"] = requests
	for _, v := range list(t.proj["turnItems"]) {
		if it := v.(object); it["requestId"] == request {
			it = maps.Clone(it)
			it["status"], it["updatedAt"] = "cancelled", stamp()
			if answers != nil {
				it["status"], it["questionAnswer"] = "completed", object{"requestId": request, "answers": answers}
			}
			s.item(threadID, it)
			return
		}
	}
}

// item adds a turn item, or replaces the one with its id.
func (s *State) item(threadID string, it object) {
	t := s.threads[threadID]
	items := slices.DeleteFunc(list(t.proj["turnItems"]), func(v any) bool { return v.(object)["id"] == it["id"] })
	t.proj["turnItems"] = append(items, it)
	s.event(threadID, "turn-item.updated", it)
}

// Type starts a run a person asks for on the thread in T3 Code itself.
func (s *State) Type(threadID, messageID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.threads[threadID] != nil {
		s.addRun(threadID, messageID, "typed")
	}
}

func str(v any) string { t, _ := v.(string); return t }

func (t *stateThread) runs() []object {
	all, _ := t.proj["runs"].([]object)
	return all
}

func stamp() string { return time.Now().UTC().Format("2006-01-02T15:04:05.000Z") }

func (s *State) event(threadID, typ string, payload any) {
	s.seq++
	for _, w := range s.threads[threadID].watchers {
		w.c.send(object{"_tag": "Chunk", "requestId": w.id, "values": []any{object{"kind": "event", "sequence": s.seq, "event": object{
			"id": fmt.Sprint("ev-", s.seq), "threadId": threadID, "occurredAt": stamp(), "type": typ, "payload": payload}}}})
	}
	for _, c := range s.conns {
		for _, id := range c.shells {
			c.send(object{"_tag": "Chunk", "requestId": id, "values": []any{object{"kind": "thread.updated", "thread": s.shellThread(threadID)}}})
		}
	}
}

func (s *State) shellThread(id string) object {
	th := object{"id": id, "deletedAt": nil, "status": "idle", "pendingBackgroundTasks": []any{}}
	if runs := s.threads[id].runs(); len(runs) > 0 {
		last := runs[len(runs)-1]
		th["latestRunId"], th["status"], th["latestRunStartedAt"], th["activityRunStatus"] = last["id"], last["status"], last["startedAt"], last["status"]
	}
	return th
}

func (s *State) addThread(id string, cmd object) {
	proj := object{"thread": object{"id": id, "projectId": cmd["projectId"], "title": cmd["title"], "modelSelection": cmd["modelSelection"], "runtimeMode": "full-access", "deletedAt": nil}}
	for _, k := range []string{"nodes", "subagents", "providerSessions", "messages", "turnItems", "runtimeRequests"} {
		proj[k] = []any{}
	}
	proj["runs"] = []object{}
	s.threads[id] = &stateThread{proj: proj}
	s.order = append(s.order, id)
}

// begin adds the prompt's run: at once, or once the thread's worktree is there, in the order the prompts came.
func (s *State) begin(threadID, messageID, text string) {
	t := s.threads[threadID]
	if s.late > 0 && len(t.runs()) == 0 && t.ready.IsZero() {
		t.ready = time.Now().Add(s.late)
	}
	wait := time.Until(t.ready) + time.Duration(t.waiting)
	if wait < 0 {
		s.addRun(threadID, messageID, text)
		return
	}
	t.waiting++
	time.AfterFunc(wait+1, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.addRun(threadID, messageID, text)
	})
}

// addRun starts a run, or queues it behind the one the thread has going, as T3 does.
func (s *State) addRun(threadID, messageID, text string) {
	t := s.threads[threadID]
	n := len(t.runs()) + 1
	id := fmt.Sprintf("run:thread:%s:ordinal:%d", threadID, n)
	run := object{"id": id, "threadId": threadID, "ordinal": n, "userMessageId": messageID, "rootNodeId": "node:" + id, "status": "running", "text": text,
		"queuePosition": nil, "startedAt": stamp(), "completedAt": nil, "checkpointId": nil}
	if slices.ContainsFunc(t.runs(), func(r object) bool { return r["status"] == "running" }) {
		run["status"], run["queuePosition"], run["startedAt"] = "queued", 1, nil
	}
	t.proj["runs"] = append(slices.Clone(t.runs()), run)
	s.event(threadID, "run.created", run)
}

func (s *State) endIn(threadID, runID, status string) {
	t := s.threads[threadID]
	i := slices.IndexFunc(t.runs(), func(r object) bool { return r["id"] == runID && (r["status"] == "running" || r["status"] == "queued") })
	if i < 0 {
		return
	}
	wasRunning := t.runs()[i]["status"] == "running"
	if request := s.pending(t, runID); request != "" {
		s.resolve(threadID, request, "expired", nil)
	}
	if status == "completed" {
		item := object{"id": "item:" + runID, "threadId": threadID, "runId": runID, "nodeId": "n1", "ordinal": 2, "status": "completed",
			"type": "assistant_message", "messageId": "a-" + runID, "text": "Reply of " + runID, "streaming": false}
		s.item(threadID, item)
	}
	if !wasRunning {
		status = "cancelled"
	}
	s.change(threadID, i, object{"status": status, "completedAt": stamp(), "queuePosition": nil})
	next := slices.IndexFunc(t.runs(), func(r object) bool { return r["status"] == "queued" })
	if wasRunning && next >= 0 {
		s.change(threadID, next, object{"status": "running", "startedAt": stamp(), "queuePosition": nil})
	}
}

// change sets fields of the thread's i-th run; what was sent before keeps its own copy.
func (s *State) change(threadID string, i int, fields object) {
	t := s.threads[threadID]
	runs := slices.Clone(t.runs())
	runs[i] = maps.Clone(runs[i])
	maps.Copy(runs[i], fields)
	t.proj["runs"] = runs
	s.event(threadID, "run.updated", runs[i])
}

// stateConn is one websocket; what it sends waits in a queue, so a client that is slow to read holds up nobody.
type stateConn struct {
	ws     *websocket.Conn
	shells []string
	mu     sync.Mutex
	queue  []any
	ready  chan struct{}
	gone   chan struct{}
	once   sync.Once
}

func (c *stateConn) send(v any) {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	c.mu.Lock()
	c.queue = append(c.queue, json.RawMessage(b))
	c.mu.Unlock()
	select {
	case c.ready <- struct{}{}:
	default:
	}
}

func (c *stateConn) leave() {
	c.once.Do(func() { close(c.gone) })
	_ = c.ws.CloseNow() //nolint:errcheck // the point is that it is gone
}

func (c *stateConn) pump(ctx context.Context) {
	for {
		select {
		case <-c.gone:
			return
		case <-c.ready:
		}
		c.mu.Lock()
		queue := c.queue
		c.queue = nil
		c.mu.Unlock()
		for _, v := range queue {
			if wsjson.Write(ctx, c.ws, v) != nil {
				return
			}
		}
	}
}

func (s *State) serve(w http.ResponseWriter, r *http.Request) {
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{CompressionMode: websocket.CompressionDisabled})
	if err != nil {
		return
	}
	ws.SetReadLimit(1 << 24)
	c := &stateConn{ws: ws, ready: make(chan struct{}, 1), gone: make(chan struct{})}
	s.mu.Lock()
	s.conns = append(s.conns, c)
	away := s.away || s.down
	s.mu.Unlock()
	defer s.forget(c)
	// Away and Down cut what they find here, so one that was on its way as they came cuts itself.
	if away {
		return
	}
	go c.pump(context.WithoutCancel(r.Context()))
	for {
		var env struct {
			Tag     string          `json:"_tag"`
			ID      json.RawMessage `json:"id"`
			RPC     string          `json:"tag"`
			Payload json.RawMessage `json:"payload"`
		}
		if wsjson.Read(context.Background(), ws, &env) != nil {
			return
		}
		if env.Tag == "Ping" {
			c.send(object{"_tag": "Pong"})
		}
		if env.Tag != "Request" {
			continue
		}
		in := object{}
		_ = json.Unmarshal(env.Payload, &in) //nolint:errcheck // an RPC without an object has no fields to read
		s.handle(c, idString(env.ID), env.RPC, in)
	}
}

func (s *State) forget(c *stateConn) {
	c.leave()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.conns = slices.DeleteFunc(s.conns, func(o *stateConn) bool { return o == c })
	for _, t := range s.threads {
		t.watchers = slices.DeleteFunc(t.watchers, func(w stateSub) bool { return w.c == c })
	}
}

func (s *State) handle(c *stateConn, id, rpc string, in object) {
	s.mu.Lock()
	defer s.mu.Unlock()
	answer := func(v any) {
		c.send(object{"_tag": "Exit", "requestId": id, "exit": object{"_tag": "Success", "value": v}})
	}
	refuse := func(tag, message string) {
		c.send(object{"_tag": "Exit", "requestId": id, "exit": object{"_tag": "Failure", "cause": []any{object{"_tag": "Fail", "error": object{"_tag": tag, "message": message}}}}})
	}
	threadID := str(in["threadId"])
	t := s.threads[threadID]
	switch rpc {
	case "server.getConfig":
		answer(object{"environment": object{"serverVersion": "0.1.4", "orchestrationProtocolVersion": 2}, "providers": []any{object{"instanceId": "claudeAgent",
			"driver": "claudeAgent", "displayName": "Claude", "enabled": true, "installed": true, "models": []any{object{"slug": "model-1", "name": "Model 1", "isDefault": true}}}}})
	case "orchestration.subscribeShell":
		c.shells = append(c.shells, id)
		threads := []any{}
		for _, id := range s.order {
			threads = append(threads, s.shellThread(id))
		}
		c.send(object{"_tag": "Chunk", "requestId": id, "values": []any{object{"kind": "snapshot", "snapshot": object{"schemaVersion": 2, "snapshotSequence": s.seq, "threads": threads, "projects": []any{}}}}})
	case "orchestration.subscribeThread":
		if t == nil {
			refuse("OrchestrationV2GetThreadProjectionError", "Failed to load orchestration V2 thread "+threadID)
			return
		}
		t.watchers = append(t.watchers, stateSub{c, id})
		c.send(object{"_tag": "Chunk", "requestId": id, "values": []any{object{"kind": "snapshot", "snapshotSequence": s.seq, "projection": t.proj, "historyCursor": nil}}})
	case "orchestration.getThreadProjection":
		if t == nil {
			refuse("OrchestrationV2GetThreadProjectionError", "no such thread")
			return
		}
		answer(t.proj)
	case "orchestration.dispatchCommand":
		s.dispatch(c, id, threadID, in, answer, refuse)
	default:
		refuse("Unknown", "the fake has no "+rpc)
	}
}

func (s *State) dispatch(c *stateConn, id, threadID string, in object, answer func(any), refuse func(tag, message string)) {
	done := object{"sequence": s.seq}
	switch in["type"] {
	case "thread.create":
		s.addThread(threadID, in)
	case "message.dispatch":
		if s.lost {
			return
		}
		s.begin(threadID, str(in["messageId"]), str(in["text"]))
		if s.slow > 0 {
			time.AfterFunc(s.slow, func() {
				c.send(object{"_tag": "Exit", "requestId": id, "exit": object{"_tag": "Success", "value": done}})
			})
			return
		}
	case "runtime-request.respond":
		request := str(in["requestId"])
		for _, r := range list(s.threads[threadID].proj["runtimeRequests"]) {
			if q := r.(object); q["id"] == request && q["status"] != "pending" {
				refuse("OrchestratorDispatchError", fmt.Sprintf("Runtime request %s is %s.", request, q["status"]))
				return
			}
		}
		answers, _ := in["answers"].(object)
		s.resolve(threadID, request, "resolved", answers)
	case "run.interrupt", "queued-run.cancel":
		s.endIn(threadID, str(in["runId"]), "interrupted")
	}
	answer(done)
}

type memoryListener struct {
	conns  chan net.Conn
	closed chan struct{}
	once   sync.Once
}

func (l *memoryListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.conns:
		return c, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

func (l *memoryListener) Close() error {
	l.once.Do(func() { close(l.closed) })
	return nil
}

func (l *memoryListener) Addr() net.Addr { return &net.TCPAddr{} }
