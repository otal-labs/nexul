// Package live fans bus events out to connected browser WebSockets; callers decide which topics to bridge.
package live

import (
	"context"
	"encoding/json"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/jsonx"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/opensocket"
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

// heldFrames is how many frames wait for sockets still opening; past it a socket misses the oldest, as if none were held.
const heldFrames = 256

// Audience prepares a frame once and returns the check that decides whether it may reach the person behind one socket;
// the check's ctx carries them as the actor, and one frame's checks run on one goroutine.
type Audience func(topic string, payload any) func(ctx context.Context) bool

// Hub manages browser WS connections and pushes each frame to the ones its audience allows.
type Hub struct {
	log      *slog.Logger
	mu       sync.Mutex
	clients  map[*client]struct{}
	sockets  map[string]int
	audience Audience
	gone     func(userID string)
	// seq numbers every published frame. While a socket may still open from a mark, the frames since are held for it.
	seq       int64
	held      []heldFrame
	holdFor   time.Duration
	holdUntil time.Time
}

type heldFrame struct {
	seq   int64
	at    time.Time
	topic string
	data  []byte
}

type markKey struct{}

// WithMark opens the socket behind ctx from mark: it is first sent the frames published since.
func WithMark(ctx context.Context, mark int64) context.Context {
	return context.WithValue(ctx, markKey{}, mark)
}

// Mark is where the feed stands now, for a socket that opens within d. What its client reads after it holds every
// earlier frame, so between the two nothing is missed.
func (h *Hub) Mark(d time.Duration) int64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.holdFor, h.holdUntil = d, time.Now().Add(d)
	return h.seq
}

type client struct {
	ws     *opensocket.Conn
	userID string
	send   chan []byte
}

// New wires a hub. A nil logger defaults to slog.Default().
func New(logger *slog.Logger) *Hub {
	if logger == nil {
		logger = slog.Default()
	}
	return &Hub{log: logger, clients: make(map[*client]struct{}), sockets: map[string]int{}}
}

// SetGone wires what hears of a person whose last socket closed.
func (h *Hub) SetGone(gone func(userID string)) {
	h.gone = gone
}

// SetAudience wires the per-socket check every frame passes; unset, no socket receives any frame.
func (h *Hub) SetAudience(a Audience) {
	h.audience = a
}

// ServeHTTP upgrades a browser connection and pushes to it until it closes.
// Authentication is the caller's job: mount it behind RequireWS, which holds the socket, with the actor attached.
func (h *Hub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	conn, err := opensocket.Accept(w, r, opensocket.EachFrameChecked)
	if err != nil {
		h.log.Warn("browser ws upgrade failed", "error", err)
		return
	}
	actor, _ := identity.ActorFromCtx(r.Context())
	c := &client{ws: conn, userID: actor.ID, send: make(chan []byte, sendBuffer)}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	held := h.add(r.Context(), c)
	logging.Go(h.log, "live write loop", func() {
		if h.writeHeld(ctx, c, held) {
			h.writeLoop(ctx, c)
		}
	})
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
	data, err := jsonx.Marshal(Frame{Topic: topic, Type: "event", Payload: payload})
	if err != nil {
		return err
	}
	clients := h.takeFrame(topic, data)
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

// takeFrame numbers a frame, holds it while a socket may still open from a mark, and returns the sockets open now. One
// lock covers all three, so a socket gets each frame from the held ones or live, never both or neither.
func (h *Hub) takeFrame(topic string, data []byte) []*client {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.seq++
	now := time.Now()
	if now.Before(h.holdUntil) {
		h.held = append(h.held, heldFrame{seq: h.seq, at: now, topic: topic, data: data})
	}
	h.held = slices.DeleteFunc(h.held, func(f heldFrame) bool {
		return f.seq <= h.seq-heldFrames || now.Sub(f.at) > h.holdFor
	})
	return slices.Collect(maps.Keys(h.clients))
}

// add opens c to the frames published from now on, and returns the held ones since the mark ctx carries.
func (h *Hub) add(ctx context.Context, c *client) []heldFrame {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.clients[c] = struct{}{}
	h.sockets[c.userID]++
	mark, marked := ctx.Value(markKey{}).(int64)
	if !marked {
		return nil
	}
	return slices.DeleteFunc(slices.Clone(h.held), func(f heldFrame) bool { return f.seq <= mark })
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

// writeHeld sends the frames held for a client, and reports whether it is still connected. Who may read each is asked
// now, not when it was published, since access can end while a socket opens.
func (h *Hub) writeHeld(ctx context.Context, c *client, held []heldFrame) bool {
	viewer := identity.WithActor(ctx, identity.Actor{ID: c.userID})
	for _, f := range held {
		var frame struct {
			Payload json.RawMessage `json:"payload"`
		}
		if err := json.Unmarshal(f.data, &frame); err != nil {
			h.log.Error("held frame does not decode", "topic", f.topic, "error", err)
			continue
		}
		if h.audience(f.topic, frame.Payload)(viewer) && !h.write(ctx, c, f.data) {
			return false
		}
	}
	return true
}

// writeLoop sends a client's queued frames in order until its connection ends; a failed write drops the client.
func (h *Hub) writeLoop(ctx context.Context, c *client) {
	for {
		select {
		case <-ctx.Done():
			return
		case data := <-c.send:
			if !h.write(ctx, c, data) {
				return
			}
		}
	}
}

func (h *Hub) write(ctx context.Context, c *client, data []byte) bool {
	err := c.ws.WriteWithin(ctx, WriteTimeout, websocket.MessageText, data)
	if err == nil {
		return true
	}
	h.log.Warn("browser ws write failed; dropping client", "error", err)
	h.remove(c)
	_ = c.ws.CloseNow() //nolint:errcheck // the read loop sees the close and ends the connection
	return false
}
