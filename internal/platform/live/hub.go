// Package live fans bus events out to connected browser WebSockets; callers decide which topics to bridge.
package live

import (
	"context"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/jsonx"
	"github.com/otal-labs/nexul/internal/platform/logging"
)

// Frame is the wire shape pushed to browser clients. The SPA parses
// {topic, type, payload} and dispatches on topic (web/src/api/ws.tsx).
type Frame struct {
	Topic   string `json:"topic"`
	Type    string `json:"type"`
	Payload any    `json:"payload"`
}

// WriteTimeout bounds each frame write to a browser. Slow consumers drop.
const WriteTimeout = 10 * time.Second

// sendBuffer is how many frames a socket may fall behind before it is dropped; it reconnects and refetches.
const sendBuffer = 64

// Audience prepares a frame once and returns the check that decides whether it may reach the person behind one socket;
// the check's ctx carries them as the actor, and one frame's checks run on one goroutine.
type Audience func(topic string, payload any) func(ctx context.Context) bool

// Socket names who holds one open socket and the session or token they opened it with.
type Socket struct {
	UserID     string
	Credential string
}

type credentialKey struct{}

// WithCredential names the session or token a socket is opened with, so Drop can close it when that ends.
func WithCredential(ctx context.Context, credential string) context.Context {
	return context.WithValue(ctx, credentialKey{}, credential)
}

// Hub manages browser WS connections and pushes each frame to the ones its audience allows.
type Hub struct {
	log      *slog.Logger
	mu       sync.Mutex
	clients  map[*client]struct{}
	sockets  map[string]int
	audience Audience
	before   func(context.Context)
	gone     func(userID string)
}

type client struct {
	ws         *websocket.Conn
	userID     string
	credential string
	send       chan []byte
}

// New wires a hub. A nil logger defaults to slog.Default().
func New(logger *slog.Logger) *Hub {
	if logger == nil {
		logger = slog.Default()
	}
	return &Hub{log: logger, clients: make(map[*client]struct{}), sockets: map[string]int{}}
}

// SetBeforeFrame wires what runs before each frame is sent to anyone, such as closing the sockets whose sign-in ended.
func (h *Hub) SetBeforeFrame(before func(context.Context)) {
	h.before = before
}

// SetGone wires what hears of a person whose last socket closed.
func (h *Hub) SetGone(gone func(userID string)) {
	h.gone = gone
}

// Sockets lists who holds each open socket.
func (h *Hub) Sockets() []Socket {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]Socket, 0, len(h.clients))
	for c := range h.clients {
		out = append(out, Socket{UserID: c.userID, Credential: c.credential})
	}
	return out
}

// Drop closes every socket ended accepts and returns how many; a browser reconnects, and is refused at sign-in.
func (h *Hub) Drop(ended func(Socket) bool) int {
	h.mu.Lock()
	var drop []*client
	for c := range h.clients {
		if ended(Socket{UserID: c.userID, Credential: c.credential}) {
			drop = append(drop, c)
		}
	}
	h.mu.Unlock()
	for _, c := range drop {
		h.remove(c)
		_ = c.ws.CloseNow() //nolint:errcheck // the read loop sees the close and ends the connection
	}
	return len(drop)
}

// SetAudience wires the per-socket check every frame passes; unset, no socket receives any frame.
func (h *Hub) SetAudience(a Audience) {
	h.audience = a
}

// ServeHTTP upgrades a browser connection and pushes to it until it closes.
// Authentication is the caller's job (mount behind a RequireWS-style guard that attaches the actor).
func (h *Hub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		h.log.Warn("browser ws upgrade failed", "error", err)
		return
	}
	actor, _ := identity.ActorFromCtx(r.Context())
	credential, _ := r.Context().Value(credentialKey{}).(string)
	c := &client{ws: conn, userID: actor.ID, credential: credential, send: make(chan []byte, sendBuffer)}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	logging.Go(h.log, "live write loop", func() { h.writeLoop(ctx, c) })
	h.add(c)
	h.log.Info("browser ws connected", "remote", r.RemoteAddr)

	// Drain inbound until the peer closes; browsers send nothing, but reading
	// is what detects a closed connection.
	for {
		if _, _, err := conn.Read(r.Context()); err != nil {
			break
		}
	}
	h.remove(c)
	_ = conn.Close(websocket.StatusNormalClosure, "") //nolint:errcheck // the close frame is a courtesy; the connection ends either way
}

// Publish queues a frame for every browser its audience allows; a client too far behind is dropped and reconnects
// with backoff, so one stalled socket never holds up the others.
func (h *Hub) Publish(ctx context.Context, topic string, payload any) error {
	if h.audience == nil {
		return nil
	}
	if h.before != nil {
		h.before(ctx)
	}
	data, err := jsonx.Marshal(Frame{Topic: topic, Type: "event", Payload: payload})
	if err != nil {
		return err
	}
	h.mu.Lock()
	clients := make([]*client, 0, len(h.clients))
	for c := range h.clients {
		clients = append(clients, c)
	}
	h.mu.Unlock()
	// A person's tabs and phone share one read check per frame, and the frame is prepared once for everyone; agent streams publish at token rate.
	allowed := make(map[string]bool, len(clients))
	var check func(context.Context) bool
	for _, c := range clients {
		ok, seen := allowed[c.userID]
		if !seen {
			if check == nil {
				check = h.audience(topic, payload)
			}
			ok = check(identity.WithActor(ctx, identity.Actor{ID: c.userID}))
			allowed[c.userID] = ok
		}
		if !ok {
			continue
		}
		select {
		case c.send <- data:
		default:
			h.log.Warn("browser ws too far behind; dropping client", "user_id", c.userID)
			h.remove(c)
			_ = c.ws.CloseNow() //nolint:errcheck // the read loop sees the close and ends the connection
		}
	}
	return nil
}

func (h *Hub) add(c *client) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.clients[c] = struct{}{}
	h.sockets[c.userID]++
}

// remove forgets c, once however often it is called, and tells gone when it was its person's last socket.
func (h *Hub) remove(c *client) {
	h.mu.Lock()
	_, open := h.clients[c]
	delete(h.clients, c)
	last := false
	if open {
		h.sockets[c.userID]--
		if last = h.sockets[c.userID] == 0; last {
			delete(h.sockets, c.userID)
		}
	}
	h.mu.Unlock()
	if last && h.gone != nil {
		h.gone(c.userID)
	}
}

// writeLoop sends a client's queued frames in order until its connection ends; a failed write drops the client.
func (h *Hub) writeLoop(ctx context.Context, c *client) {
	for {
		select {
		case <-ctx.Done():
			return
		case data := <-c.send:
			wctx, cancel := context.WithTimeout(ctx, WriteTimeout)
			err := c.ws.Write(wctx, websocket.MessageText, data)
			cancel()
			if err != nil {
				h.log.Warn("browser ws write failed; dropping client", "error", err)
				h.remove(c)
				_ = c.ws.CloseNow() //nolint:errcheck // the read loop sees the close and ends the connection
				return
			}
		}
	}
}
