// Package presence holds one harness connection per paired computer while its owner has a live browser WS.
package presence

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/pairing"
	"github.com/otal-labs/nexul/internal/platform/logging"
)

// DefaultLinger keeps connections up briefly after the last browser socket closes, so a page refresh doesn't flap.
const DefaultLinger = 10 * time.Second

const (
	initialBackoff = time.Second
	maxBackoff     = time.Minute
)

// Config wires a Keeper.
type Config struct {
	// Sessions lists userID's unexpired computers with decrypted bearer tokens; wired to pairing.Service.ActiveSessions.
	Sessions func(ctx context.Context, userID string) ([]pairing.Computer, error)
	// Harnesses holds the client per kind; each computer is held through its own kind's Hold.
	Harnesses harness.Registry
	Logger    *slog.Logger
	// Linger overrides DefaultLinger (tests use a tiny value).
	Linger time.Duration
	// OnState hears each held computer's state change in order, "" once it is no longer held. Only publish from it: changes
	// are told one at a time, so a callback that waits holds back every later one, and one that waits for a change hangs. Optional.
	OnState func(userID, computerID, state string)
}

// Keeper tracks per-user browser WS refcounts and reconciles held harness connections against the user's paired computers.
type Keeper struct {
	cfg Config
	log *slog.Logger

	mu    sync.Mutex
	users map[string]*presence
	// onlineChanged runs outside the lock when a user's first socket opens or their linger window ends.
	onlineChanged func(userID string)
	// onSession hears every session change on a held computer whose harness reports them; nil holds without listening.
	onSession func(userID, computerID string, u harness.SessionUpdate)
	// noted are the state changes OnState has not heard yet, in the order they happened.
	noted []stateChange
	// telling is held while OnState hears them, so two changes can't pass each other; taken before mu, never inside it.
	telling sync.Mutex
}

// stateChange is one computer's new state, "" once it is no longer held.
type stateChange struct{ userID, computerID, state string }

type presence struct {
	refs   int
	ctx    context.Context
	cancel context.CancelFunc
	// computers maps computer ID -> maintain loop; a loop that exits removes its own entry so Refresh can restart it.
	computers map[string]*loop
	linger    *time.Timer
	// reads counts the lists asked for, and held is the latest of them that was applied.
	reads, held int
}

// loop is one maintain goroutine's identity, compared by pointer so a stale cleanup can't remove its replacement.
type loop struct {
	cancel  context.CancelFunc
	state   string
	kind    harness.Kind
	session harness.Session
}

// Presence states surfaced per computer (Status); no entry means nothing is held.
const (
	StateConnected  = "connected"
	StateConnecting = "connecting"
	// StateRejected holds until the computer is paired again, since redialing a refused session can't fix it.
	StateRejected = "rejected"
)

// Status reports userID's per-computer presence for the settings row's dot; a missing entry holds no session.
func (k *Keeper) Status(userID string) map[string]string {
	k.mu.Lock()
	defer k.mu.Unlock()
	p, ok := k.users[userID]
	if !ok {
		return nil
	}
	out := make(map[string]string, len(p.computers))
	for id, l := range p.computers {
		out[id] = l.state
	}
	return out
}

// Online is every user holding a live browser socket, the linger window included so a page refresh never reads as offline.
func (k *Keeper) Online() map[string]bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	out := make(map[string]bool, len(k.users))
	for id := range k.users {
		out[id] = true
	}
	return out
}

// SetOnlineChanged registers the hook for a user coming online or going offline; call it before serving sockets.
func (k *Keeper) SetOnlineChanged(fn func(userID string)) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.onlineChanged = fn
}

// SetOnSession registers the listener for session changes on held computers; call it before serving sockets.
func (k *Keeper) SetOnSession(fn func(userID, computerID string, u harness.SessionUpdate)) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.onSession = fn
}

// setState moves the computer l holds to state; a loop that was replaced says nothing more of it.
func (k *Keeper) setState(userID, computerID string, p *presence, l *loop, state string) {
	k.mu.Lock()
	if l.state != state && p.computers[computerID] == l {
		k.note(userID, computerID, state)
	}
	l.state = state
	k.mu.Unlock()
	k.announce()
}

// note queues a change for announce; the caller holds mu, so the queue is in the order the states changed.
func (k *Keeper) note(userID, computerID, state string) {
	if k.cfg.OnState != nil {
		k.noted = append(k.noted, stateChange{userID, computerID, state})
	}
}

// announce tells OnState every change noted so far; whoever changes a state calls it after letting go of mu.
func (k *Keeper) announce() {
	k.telling.Lock()
	defer k.telling.Unlock()
	k.mu.Lock()
	noted := k.noted
	k.noted = nil
	k.mu.Unlock()
	for _, c := range noted {
		k.cfg.OnState(c.userID, c.computerID, c.state)
	}
}

// New wires a Keeper. A nil logger defaults to slog.Default().
func New(cfg Config) *Keeper {
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	if cfg.Linger <= 0 {
		cfg.Linger = DefaultLinger
	}
	return &Keeper{cfg: cfg, log: cfg.Logger, users: make(map[string]*presence)}
}

// Connected records one more live browser socket for userID; the first one dials their paired computers.
func (k *Keeper) Connected(userID string) {
	if userID == "" {
		return
	}
	k.mu.Lock()
	p := k.users[userID]
	cameOnline := p == nil
	if cameOnline {
		ctx, cancel := context.WithCancel(context.Background())
		p = &presence{ctx: ctx, cancel: cancel, computers: make(map[string]*loop)}
		k.users[userID] = p
	}
	p.refs++
	if p.linger != nil {
		p.linger.Stop()
		p.linger = nil
	}
	notify := k.onlineChanged
	k.mu.Unlock()
	logging.Go(k.log, "presence reconcile", func() { k.reconcile(userID) })
	if cameOnline && notify != nil {
		notify(userID)
	}
}

// Disconnected records one browser socket closing; the last one tears down held connections after the linger window.
func (k *Keeper) Disconnected(userID string) {
	if userID == "" {
		return
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	p := k.users[userID]
	if p == nil {
		return
	}
	p.refs--
	if p.refs > 0 {
		return
	}
	if p.linger != nil {
		p.linger.Stop()
	}
	p.linger = time.AfterFunc(k.cfg.Linger, func() {
		defer logging.Recover(k.log, "presence linger")
		k.mu.Lock()
		if cur := k.users[userID]; cur != p || p.refs > 0 {
			k.mu.Unlock()
			return
		}
		p.cancel()
		delete(k.users, userID)
		notify := k.onlineChanged
		k.mu.Unlock()
		if notify != nil {
			notify(userID)
		}
	})
}

// Refresh reconciles held connections against current paired computers; a no-op with no live browser socket.
func (k *Keeper) Refresh(userID string) {
	logging.Go(k.log, "presence reconcile", func() { k.reconcile(userID) })
}

func (k *Keeper) reconcile(userID string) {
	k.mu.Lock()
	p := k.users[userID]
	if p == nil || p.refs <= 0 {
		k.mu.Unlock()
		return
	}
	ctx := p.ctx
	p.reads++
	read := p.reads
	k.mu.Unlock()

	computers, err := k.cfg.Sessions(ctx, userID)
	if err != nil {
		k.log.Warn("presence: list sessions failed", "user", userID, "error", err)
		return
	}

	k.holdAll(userID, p, read, computers)
	k.announce()
}

// holdAll starts and stops p's loops to match computers, noting each computer whose state changed.
func (k *Keeper) holdAll(userID string, p *presence, read int, computers []pairing.Computer) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.users[userID] != p || read < p.held {
		return // torn down while we were reading, or overtaken by a list asked for later
	}
	p.held = read
	desired := make(map[string]pairing.Computer, len(computers))
	for _, c := range computers {
		desired[c.ID] = c
	}
	for id, l := range p.computers {
		if _, ok := desired[id]; !ok {
			l.cancel()
			delete(p.computers, id)
			k.note(userID, id, "")
		}
	}
	for id, computer := range desired {
		held, ok := p.computers[id]
		if ok && held.kind == computer.Kind && held.session == computer.Session() {
			continue
		}
		// A computer that moved to another harness kind, address or token is held again on its new session.
		if ok {
			held.cancel()
		}
		ctx, cancel := context.WithCancel(p.ctx)
		l := &loop{cancel: cancel, state: StateConnecting, kind: computer.Kind, session: computer.Session()}
		p.computers[id] = l
		if !ok || held.state != StateConnecting {
			k.note(userID, id, StateConnecting)
		}
		logging.Go(k.log, "presence maintain", func() { k.maintain(ctx, userID, p, l, computer) })
	}
}

// logDialFailure logs a failed dial and reports whether a protocol refusal has been logged since the last connection.
func (k *Keeper) logDialFailure(ctx context.Context, userID, computer string, backoff time.Duration, err error, refused bool) bool {
	refusal := errors.Is(err, harness.ErrProtocol)
	// Transient failures retry, but silently invisible ones cost a debugging session.
	level := slog.LevelWarn
	// A protocol refusal lasts until T3 Code is updated, so the retries after its first warning stay quiet.
	if refused && refusal {
		level = slog.LevelDebug
	}
	k.log.Log(ctx, level, "presence: dial failed, retrying", "user", userID, "computer", computer, "backoff", backoff, "error", err)
	return refused || refusal
}

// hold opens the connection, listening to its sessions when the harness reports them and someone hears them.
func (k *Keeper) hold(ctx context.Context, client harness.Client, userID string, computer pairing.Computer) (harness.Conn, error) {
	k.mu.Lock()
	onSession := k.onSession
	k.mu.Unlock()
	watcher, ok := client.(harness.SessionWatcher)
	if !ok || onSession == nil {
		return client.Hold(ctx, computer.Session())
	}
	return watcher.WatchSessions(ctx, computer.Session(), func(u harness.SessionUpdate) { onSession(userID, computer.ID, u) })
}

// maintain holds one connection open, redialing with backoff, and removes itself from p.computers on return.
func (k *Keeper) maintain(ctx context.Context, userID string, p *presence, self *loop, computer pairing.Computer) {
	defer func() {
		k.mu.Lock()
		if p.computers[computer.ID] == self {
			delete(p.computers, computer.ID)
			k.note(userID, computer.ID, "")
		}
		k.mu.Unlock()
		k.announce()
	}()
	client, ok := k.cfg.Harnesses[computer.Kind]
	if !ok {
		k.log.Warn("presence: no harness client for kind", "user", userID, "computer", computer.Name, "kind", computer.Kind)
		return
	}
	backoff := initialBackoff
	refused := false
	for {
		if !computer.TokenExpiresAt.After(time.Now()) {
			return
		}
		k.setState(userID, computer.ID, p, self, StateConnecting)
		conn, err := k.hold(ctx, client, userID, computer)
		if err != nil {
			if errors.Is(err, harness.ErrSessionRejected) {
				k.log.Warn("presence: harness rejected session, giving up until re-pair", "user", userID, "computer", computer.Name)
				k.setState(userID, computer.ID, p, self, StateRejected)
				<-ctx.Done()
				return
			}
			refused = k.logDialFailure(ctx, userID, computer.Name, backoff, err, refused)
		}
		if err == nil {
			k.log.Debug("presence: connected", "user", userID, "computer", computer.Name)
			k.setState(userID, computer.ID, p, self, StateConnected)
			backoff = initialBackoff
			refused = false
			if conn == nil {
				// Nothing to hold for this harness: stay connected until the user's presence is torn down.
				<-ctx.Done()
				return
			}
			select {
			case <-ctx.Done():
				_ = conn.Close() //nolint:errcheck // shutting down; the connection ends either way
				return
			case <-conn.Done():
				_ = conn.Close() //nolint:errcheck // the connection is already done; this frees what it holds
				k.setState(userID, computer.ID, p, self, StateConnecting)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, maxBackoff)
	}
}
