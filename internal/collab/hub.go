package collab

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/opensocket"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// Mode gates the join permission: edit needs the hub's edit action, view its view action (ADR 0042).
type Mode string

const (
	ModeEdit Mode = "edit"
	ModeView Mode = "view"
)

// WriteTimeout bounds each frame write to a browser. Slow consumers drop.
const WriteTimeout = 10 * time.Second

// sendBuffer is the per-client frame queue; the write pump drains it.
const sendBuffer = 64

var errUnknownMode = errors.New("mode must be edit or view")

// Hub relays Y.js updates and presence, replays state to joiners, and commits state via the docs seam.
type Hub struct {
	log    *slog.Logger
	store  Store
	access AccessChecker
	writer DocWriter
	edit   permissions.Action
	view   permissions.Action

	mu       sync.Mutex
	sessions map[string]*session
	resets   map[string]int64 // room id → last reset seq, kept past the room; ponytail: lost on restart, persist it if that bites
}

// NewHub wires a collab hub whose rooms join under the edit and view actions. A nil logger defaults to slog.Default().
func NewHub(logger *slog.Logger, store Store, access AccessChecker, writer DocWriter, edit, view permissions.Action) *Hub {
	if logger == nil {
		logger = slog.Default()
	}
	return &Hub{
		log:      logger,
		store:    store,
		access:   access,
		writer:   writer,
		edit:     edit,
		view:     view,
		sessions: make(map[string]*session),
		resets:   make(map[string]int64),
	}
}

// ServeHTTP serves the room named by the {id} wildcard; it assumes the caller already authenticated (RequireWS).
func (h *Hub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	actor, ok := identity.ActorFromCtx(r.Context())
	if !ok || actor.ID == "" {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	docID := strings.TrimSpace(r.PathValue("id"))
	if docID == "" {
		http.Error(w, "missing room id", http.StatusBadRequest)
		return
	}
	mode, action, err := h.modeAction(r.URL.Query().Get("mode"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	may := func(ctx context.Context) error {
		allowed, err := h.access.Can(ctx, actor.ID, docID, action)
		if err != nil || !allowed {
			// Fail closed: a broken checker denies, never allows (the same rule the docs use-case layer applies).
			h.log.Warn("collab denied", "doc", docID, "user", actor.ID, "mode", mode, "error", err)
			return fmt.Errorf("%w: room %s", apperrs.ErrForbidden, docID)
		}
		return nil
	}
	if gate, ok := h.writer.(EditGate); ok && mode == ModeEdit {
		if err := gate.RefuseEdit(r.Context(), docID); err != nil {
			h.log.Info("collab edit join refused", "doc", docID, "user", actor.ID, "error", err)
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
	}

	conn, err := opensocket.Accept(w, r, may)
	if err != nil {
		h.log.Warn("collab socket not opened", "error", err)
		return
	}
	conn.SetReadLimit(MaxFrameBytes)

	if h.missedReset(docID, r.URL.Query().Get("since")) {
		h.log.Info("collab rejoin predates a reset", "doc", docID, "user", actor.ID)
		_ = writeFrame(conn, []byte(`{"type":"`+msgReset+`"}`)) //nolint:errcheck // the close below ends the exchange either way
		_ = conn.Close(websocket.StatusNormalClosure, "reset")  //nolint:errcheck // the reset frame was the message; the connection ends either way
		return
	}

	c := &client{
		id: actor.ID, mode: mode, send: make(chan []byte, sendBuffer), done: make(chan struct{}),
		hangUp: func() { _ = conn.CloseNow() }, //nolint:errcheck // the read loop sees the close and ends the connection
	}
	s := h.session(docID)
	s.join(c)
	h.log.Info("collab joined", "doc", docID, "user", actor.ID, "mode", mode)
	defer func() {
		s.leave(c)
		s.endSittingIfUnattended(context.WithoutCancel(r.Context()))
		h.removeSession(docID)
	}()

	logging.Go(h.log, "collab pump", func() { h.pump(r.Context(), c, conn, s) })

	if err := s.sendInit(r.Context(), c); err != nil {
		h.log.Warn("collab replay failed", "doc", docID, "user", actor.ID, "error", err)
		_ = conn.Close(websocket.StatusInternalError, "replay failed") //nolint:errcheck // the close frame is a courtesy; the connection ends either way
		return
	}

	for {
		_, data, err := conn.Read(r.Context())
		if err != nil {
			break
		}
		h.dispatch(r.Context(), c, s, data)
	}
	_ = conn.Close(websocket.StatusNormalClosure, "") //nolint:errcheck // the close frame is a courtesy; the connection ends either way
}

// pump writes until the connection's request ends or a write fails, then closes done so blocking session sends give
// up on the peer; a failed write also closes the connection.
func (h *Hub) pump(ctx context.Context, c *client, conn *opensocket.Conn, s *session) {
	for {
		var data []byte
		select {
		case <-ctx.Done():
			close(c.done)
			return
		case data = <-c.send:
		}
		if err := writeFrame(conn, data); err != nil {
			h.log.Warn("collab write failed; dropping client", "user", c.id, "error", err)
			s.leave(c)
			close(c.done)
			_ = conn.Close(websocket.StatusPolicyViolation, "write failed") //nolint:errcheck // the close frame is a courtesy; the connection ends either way
			return
		}
	}
}

func writeFrame(conn *opensocket.Conn, data []byte) error {
	ctx, cancel := context.WithTimeout(context.Background(), WriteTimeout)
	defer cancel()
	return conn.Write(ctx, websocket.MessageText, data)
}

// dispatch routes one inbound frame; malformed frames are dropped with a log rather than killing the session.
func (h *Hub) dispatch(ctx context.Context, c *client, s *session, data []byte) {
	m, err := parseClientMsg(data)
	if err != nil {
		h.log.Warn("collab dropped frame", "user", c.id, "error", err)
		return
	}
	switch m.Type {
	case msgHello:
		s.setClientID(c, m.ClientID)
	case msgUpdate:
		s.handleUpdate(ctx, c, m)
	case msgCommit:
		s.handleCommit(ctx, c, m)
	case msgPresence:
		if c.clientID == 0 {
			h.log.Warn("collab presence before hello", "user", c.id)
			return
		}
		s.handlePresence(c, m)
	default:
		h.log.Warn("collab dropped unknown frame", "user", c.id, "type", m.Type)
	}
}

// missedReset reports a rejoin whose last seen seq predates the room's last reset, so its local state is stale.
func (h *Hub) missedReset(roomID, since string) bool {
	if since == "" {
		return false
	}
	seq, err := strconv.ParseInt(since, 10, 64)
	if err != nil {
		return false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return seq < h.resets[roomID]
}

// Reset runs write fenced against the room's live edits, then drops the room's stored state and sends every
// participant a reset, so a server-side write wins over open editors and they reload it.
func (h *Hub) Reset(ctx context.Context, roomID string, write func(context.Context) error) error {
	// Held even with nobody in the room, so one opened during the write is this room and fenced by its writeMu.
	s := h.session(roomID)
	defer h.removeSession(roomID)
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	s.commitSitting(ctx)
	if err := write(ctx); err != nil {
		return err
	}
	seq, err := h.store.Reset(ctx, roomID)
	if err != nil {
		return fmt.Errorf("reset collab room %s: %w", roomID, err)
	}
	h.mu.Lock()
	h.resets[roomID] = seq
	h.mu.Unlock()
	s.reset(seq)
	return nil
}

// session returns the doc's room and holds it until a matching removeSession, so a join between the two never lands
// in a room the hub has dropped; the store keeps the persisted state.
func (h *Hub) session(docID string) *session {
	h.mu.Lock()
	defer h.mu.Unlock()
	s, ok := h.sessions[docID]
	if !ok {
		s = &session{
			log:      h.log,
			docID:    docID,
			store:    h.store,
			writer:   h.writer,
			clients:  make(map[*client]struct{}),
			presence: make(map[int]string),
			resetSeq: h.resets[docID],
		}
		h.sessions[docID] = s
	}
	s.holds++
	return s
}

// removeSession releases a session hold and reclaims the room once nothing holds it.
func (h *Hub) removeSession(docID string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	s, ok := h.sessions[docID]
	if !ok {
		return
	}
	s.holds--
	if s.holds <= 0 {
		delete(h.sessions, docID)
	}
}

// modeAction maps the requested mode to the hub's permission bit for it.
func (h *Hub) modeAction(mode string) (Mode, permissions.Action, error) {
	switch Mode(mode) {
	case ModeEdit:
		return ModeEdit, h.edit, nil
	case ModeView:
		return ModeView, h.view, nil
	default:
		return "", "", errUnknownMode
	}
}
