package collab

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/otal-labs/nexul/internal/platform/logging"
)

// errPeerGone reports a send to a client whose write pump already exited.
var errPeerGone = errors.New("collab peer gone")

// client is one joined connection; the write pump drains send and closes done on exit.
type client struct {
	id       string // actor id (auth user)
	mode     Mode
	clientID int // y client id announced in hello (presence routing)
	send     chan []byte
	done     chan struct{} // closed by the pump when the peer is gone
	hangUp   func()        // closes the socket so the read loop ends and the peer reconnects
	closed   bool
	stale    bool // joined before a reset, so its writes describe state the room no longer holds
}

// session is one document's live collaboration room; a persistence failure logs but still relays.
type session struct {
	log    *slog.Logger
	docID  string
	store  Store
	writer DocWriter
	holds  int // Hub.session calls not yet released by removeSession; guarded by Hub.mu

	// writeMu fences each stored write against Hub.Reset, so none lands between a server-side write and the reset.
	writeMu sync.Mutex

	mu        sync.Mutex
	clients   map[*client]struct{}
	presence  map[int]string // y client id → base64 awareness state
	seq       int64          // latest seq persisted for this doc
	lastBody  string         // last canonical body committed (write dedupe)
	lastTitle string         // last canonical title committed (write dedupe)
	titledBy  *client        // whose commit lastTitle came from
	resetSeq  int64          // commits whose base predates the last reset are dropped
	hasState  bool           // the room holds stored or relayed state, so nobody seeds it
	seeder    *client        // the one joiner told to seed the empty room
	editors   []string       // users who sent a writable update since the last sitting version, first edit first
	loaded    bool           // the first joiner's replay has set leftover
	leftover  []string       // who typed each stored update the saved text lacks, in order; empty once somebody edits
	sitting   *time.Timer    // ends the sitting once SittingIdle passes with no writable update
}

// SittingIdle is how long a room's text may go without a writable update before the sitting's version is written.
const SittingIdle = 5 * time.Minute

func (s *session) join(c *client) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.clients[c] = struct{}{}
}

// sendInit pushes the stored replay to the joined client: snapshot, increments, seq, and presence roster.
func (s *session) sendInit(ctx context.Context, c *client) error {
	replay, err := s.store.LoadReplay(ctx, s.docID)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.seq = replay.Seq
	if !s.loaded {
		s.loaded, s.leftover = true, unsavedTypers(replay)
	}
	if replay.Snapshot != nil || len(replay.Increments) > 0 {
		s.hasState = true
	}
	seed := s.claimSeed(c)
	presence := make([]PresenceMsg, 0, len(s.presence))
	for id, p := range s.presence {
		presence = append(presence, PresenceMsg{ClientID: id, Payload: p})
	}
	s.mu.Unlock()
	if err := s.send(c, ServerMsg{Type: msgInit, Seq: replay.Seq, Snapshot: replay.Snapshot, Updates: replay.Increments, Presence: presence}); err != nil {
		return err
	}
	if !seed {
		return nil
	}
	return s.send(c, ServerMsg{Type: msgSeed})
}

// unsavedTypers names who typed each stored update no commit holds: a commit holds all its author had sent, and an empty
// room's first update is its seed, which mirrors the saved text.
func unsavedTypers(r Replay) []string {
	rows := r.Increments
	if r.Snapshot == nil && len(rows) > 0 {
		rows = rows[1:]
	}
	var typers []string
	for _, u := range rows {
		if r.Snapshot != nil && u.Seq < r.Snapshot.Seq && u.ActorID == r.Snapshot.ActorID {
			continue
		}
		typers = append(typers, u.ActorID)
	}
	return typers
}

// claimSeed makes c the empty room's one seeder, since two seeding it would show the body twice; callers hold s.mu.
func (s *session) claimSeed(c *client) bool {
	if s.hasState || s.seeder != nil || c.mode != ModeEdit || c.stale || c.closed {
		return false
	}
	s.seeder = c
	return true
}

// writable refuses a viewer's writes, a dropped peer's, and any write to a locked doc; a failed lock lookup refuses too.
func (s *session) writable(ctx context.Context, c *client) bool {
	if c.mode != ModeEdit {
		s.log.Warn("collab: dropped a write from a viewer", "doc", s.docID, "user", c.id)
		return false
	}
	s.mu.Lock()
	_, member := s.clients[c]
	stale := c.stale
	s.mu.Unlock()
	if !member {
		s.log.Info("collab: dropped a write from a peer no longer in the room", "doc", s.docID, "user", c.id)
		return false
	}
	if stale {
		s.log.Info("collab: dropped a write made before a reset", "doc", s.docID, "user", c.id)
		return false
	}
	// ponytail: one doc read per relayed update; cache the flag in the session if it ever shows in a profile.
	locked, err := s.writer.Locked(ctx, s.docID)
	if err != nil || locked {
		s.log.Info("collab: dropped a write to a locked doc", "doc", s.docID, "user", c.id, "error", err)
		return false
	}
	return true
}

// handleUpdate persists and relays one Y.js update; a persistence failure logs but still relays.
func (s *session) handleUpdate(ctx context.Context, c *client, m ClientMsg) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if !s.writable(ctx, c) {
		return
	}
	var seq int64
	stored, err := s.store.AppendUpdate(ctx, s.docID, c.id, KindUpdate, m.Update, 0)
	if err != nil {
		s.log.Warn("collab: persist update failed; relaying anyway", "doc", s.docID, "error", err)
	}
	s.mu.Lock()
	s.hasState = true
	if err == nil {
		seq = stored
		if seq > s.seq {
			s.seq = seq
		}
	}
	s.noteEdit(c.id)
	s.mu.Unlock()
	s.broadcast(c, ServerMsg{Type: msgUpdate, From: c.id, Seq: seq, Payload: m.Update})
}

// noteEdit credits userID with the sitting and restarts its idle timer; callers hold s.mu.
func (s *session) noteEdit(userID string) {
	s.creditLeftover()
	s.credit(userID)
	if s.sitting != nil {
		s.sitting.Reset(SittingIdle)
		return
	}
	s.sitting = time.AfterFunc(SittingIdle, func() {
		defer logging.Recover(s.log, "collab sitting timer")
		s.sittingIdle()
	})
}

// credit adds each user to the sitting's editors once, in order; callers hold s.mu.
func (s *session) credit(userIDs ...string) {
	for _, id := range userIDs {
		if !slices.Contains(s.editors, id) {
			s.editors = append(s.editors, id)
		}
	}
}

// creditLeftover gives the leftover's typers their share of the sitting whose commit will hold it; callers hold s.mu.
func (s *session) creditLeftover() {
	s.credit(s.leftover...)
	s.leftover = nil
}

// sittingIdle ends the sitting from its timer, fenced like any stored write.
func (s *session) sittingIdle() {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	s.commitSitting(context.Background())
}

// endSittingIfUnattended ends the sitting once no editor remains in the room.
func (s *session) endSittingIfUnattended(ctx context.Context) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	s.mu.Lock()
	attended := false
	for c := range s.clients {
		attended = attended || c.mode == ModeEdit
	}
	s.mu.Unlock()
	if attended {
		return
	}
	s.commitSitting(ctx)
}

// commitSitting hands the editors since the last version to the writer and starts a fresh sitting; callers hold
// writeMu, so no update lands mid-commit and a Hub.Reset write cannot overtake it.
func (s *session) commitSitting(ctx context.Context) {
	s.mu.Lock()
	editors := s.editors
	s.editors = nil
	if s.sitting != nil {
		s.sitting.Stop()
		s.sitting = nil
	}
	s.mu.Unlock()
	if len(editors) == 0 {
		return
	}
	if err := s.writer.CommitSitting(ctx, s.docID, editors); err != nil {
		s.log.Warn("collab: commit sitting failed", "doc", s.docID, "error", err)
	}
}

// handleCommit persists a snapshot, which replaces the stored rows before it, writes the canonical body, and broadcasts.
func (s *session) handleCommit(ctx context.Context, c *client, m ClientMsg) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if !s.writable(ctx, c) {
		return
	}
	s.mu.Lock()
	predatesReset := m.BaseSeq < s.resetSeq
	s.mu.Unlock()
	if predatesReset {
		s.log.Info("collab: dropped a commit based on state from before a reset", "doc", s.docID, "user", c.id)
		return
	}
	if m.Leftover {
		s.commitLeftover(ctx, c, m)
		return
	}
	seq, err := s.storeSnapshot(ctx, c, m)
	if err != nil {
		s.log.Warn("collab: persist snapshot failed", "doc", s.docID, "error", err)
		return
	}
	s.mu.Lock()
	s.hasState = true
	s.creditLeftover()
	if seq > s.seq {
		s.seq = seq
	}
	// Write only on an actual title/body change; a peer's stale mount-time title would otherwise clobber a rename.
	titleChanged := m.Title != "" && m.Title != s.lastTitle
	skip := m.Body == "" || (m.Body == s.lastBody && !titleChanged)
	overPeer := titleChanged && s.titledBy != nil && s.titledBy != c
	s.mu.Unlock()
	// Only what was written may be skipped when it is sent again.
	if !skip && s.writeBody(ctx, m.Title, m.Body) {
		s.mu.Lock()
		s.lastBody = m.Body
		if titleChanged {
			s.lastTitle, s.titledBy = m.Title, c
		}
		s.mu.Unlock()
	}
	s.answerCommit(c, m.Title, seq, titleChanged, overPeer)
}

// commitLeftover saves what was typed before the room last closed and never reached the saved text, as whoever typed it
// last: opening a room is no edit. The first one lands, and none once somebody edits, whose own commit holds it.
func (s *session) commitLeftover(ctx context.Context, c *client, m ClientMsg) {
	s.mu.Lock()
	typers := s.leftover
	s.mu.Unlock()
	if len(typers) == 0 || m.Body == "" {
		return
	}
	// Before the snapshot, unlike an edit's commit: a refused save (past 2 MB, ADR 0604) leaves the updates marked unsaved.
	if err := s.writer.CommitLeftover(ctx, s.docID, m.Body, typers[len(typers)-1]); err != nil {
		s.log.Warn("collab: commit leftover failed", "doc", s.docID, "error", err)
		return
	}
	s.mu.Lock()
	s.creditLeftover()
	s.lastBody = m.Body
	s.mu.Unlock()
	s.commitSitting(ctx)
	seq, err := s.storeSnapshot(ctx, c, m)
	if err != nil {
		s.log.Warn("collab: persist snapshot failed", "doc", s.docID, "error", err)
		return
	}
	s.mu.Lock()
	s.seq = max(s.seq, seq)
	s.mu.Unlock()
	s.answerCommit(c, "", seq, false, false)
}

// answerCommit tells the peers of a stored commit, and the committer its seq.
func (s *session) answerCommit(c *client, title string, seq int64, titleChanged, overPeer bool) {
	// Broadcast carries the rename since peers hold the title in plain component state, not the CRDT.
	out := ServerMsg{Type: msgCommit, From: c.id, Seq: seq}
	if titleChanged {
		out.Title = title
	}
	s.broadcast(c, out)
	// The committer learns its snapshot's seq too, so its next commit's base is not refused as behind it (NEXUL-512).
	if seq > 0 || overPeer {
		ack := ServerMsg{Type: msgCommit, From: c.id, Seq: seq}
		// The peer's rename may have reached the committer after its own left, so it hears that its own came last.
		if overPeer {
			ack.Title = title
		}
		_ = s.send(c, ack) //nolint:errcheck // a committer gone mid-commit rejoins from init
	}
}

// storeSnapshot keeps the stored snapshot when m's is based below it: that one and the increments after it already replay
// everything, so only the body write is left to do.
func (s *session) storeSnapshot(ctx context.Context, c *client, m ClientMsg) (int64, error) {
	seq, err := s.store.AppendUpdate(ctx, s.docID, c.id, KindSnapshot, m.Update, m.BaseSeq)
	if errors.Is(err, ErrSnapshotBehind) {
		s.log.Info("collab: kept the stored snapshot over a commit based below it", "doc", s.docID, "user", c.id)
		return seq, nil
	}
	return seq, err
}

// writeBody pushes a converged state into the canonical doc, firing doc.updated per commit, not per keystroke, and reports
// whether it was written.
func (s *session) writeBody(ctx context.Context, title, body string) bool {
	err := s.writer.CommitCollab(ctx, s.docID, title, body)
	if err != nil {
		s.log.Warn("collab: commit body failed", "doc", s.docID, "error", err)
	}
	return err == nil
}

// handlePresence relays a participant's awareness state and remembers it for late joiners.
func (s *session) handlePresence(c *client, m ClientMsg) {
	s.mu.Lock()
	if _, member := s.clients[c]; !member {
		s.mu.Unlock()
		return
	}
	s.presence[m.ClientID] = m.Payload
	s.mu.Unlock()
	s.broadcast(c, ServerMsg{Type: msgPresence, From: c.id, ClientID: m.ClientID, Payload: m.Payload})
}

// leave drops a participant: its awareness states are removed for the rest and its presence entry is forgotten.
func (s *session) leave(c *client) {
	s.mu.Lock()
	if c.closed {
		s.mu.Unlock()
		return
	}
	delete(s.presence, c.clientID)
	delete(s.clients, c)
	c.closed = true
	next := s.handOffSeed(c)
	s.mu.Unlock()
	s.broadcast(nil, ServerMsg{Type: msgLeave, ClientID: c.clientID})
	if next != nil {
		_ = s.send(next, ServerMsg{Type: msgSeed}) //nolint:errcheck // a peer gone mid-handoff leaves the next join to claim the seed
	}
}

// handOffSeed passes the seed on when the seeder leaves an empty room unseeded; callers hold s.mu.
func (s *session) handOffSeed(gone *client) *client {
	if s.seeder != gone {
		return nil
	}
	s.seeder = nil
	for c := range s.clients {
		if s.claimSeed(c) {
			return c
		}
	}
	return nil
}

// reset forgets the room's state after a server-side write: current participants turn stale and are told to rejoin.
func (s *session) reset(seq int64) {
	s.mu.Lock()
	s.resetSeq, s.seq = seq, seq
	s.lastBody, s.lastTitle, s.titledBy = "", "", nil
	s.hasState, s.seeder, s.leftover = false, nil, nil
	for c := range s.clients {
		c.stale = true
	}
	s.mu.Unlock()
	s.broadcast(nil, ServerMsg{Type: msgReset, Seq: seq})
}

// broadcast sends to every participant but one; a stuck peer leaves and is hung up on, never blocking the session.
func (s *session) broadcast(except *client, m ServerMsg) {
	data, err := json.Marshal(m)
	if err != nil {
		s.log.Warn("collab: marshal broadcast failed", "doc", s.docID, "error", err)
		return
	}
	s.mu.Lock()
	var dropped []*client
	for c := range s.clients {
		if c == except {
			continue
		}
		select {
		case c.send <- data:
		default:
			s.log.Warn("collab: dropping slow peer", "doc", s.docID, "client", c.id)
			dropped = append(dropped, c)
		}
	}
	s.mu.Unlock()
	for _, c := range dropped {
		s.leave(c)
		c.hangUp()
	}
}

// send gives up when the peer's pump died; the done check runs first so a dead peer never swallows a frame.
func (s *session) send(c *client, m ServerMsg) error {
	data, err := json.Marshal(m)
	if err != nil {
		return err
	}
	select {
	case <-c.done:
		return errPeerGone
	default:
	}
	select {
	case c.send <- data:
		return nil
	case <-c.done:
		return errPeerGone
	}
}

// setClientID remembers the y client id announced in hello so leave frames can name it.
func (s *session) setClientID(c *client, id int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c.clientID = id
}
