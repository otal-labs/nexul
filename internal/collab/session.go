package collab

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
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
	stale    bool  // joined before a reset, so its writes describe state the room no longer holds
	openedAt int64 // the room's last reset when the join began: one since then replaced the text the peer came with
	typedAt  int64 // the seq of its last update, or where the room stood when it joined; guarded by session.mu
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
	blank     bool           // the saved text is blank, so an empty room lacks nothing
	seeder    *client        // the one joiner told to seed the empty room
	seedsLate int            // seeders hung up on for being late since the room last had its text, each giving the next one twice as long
	editors   []string       // users who sent a writable update since the last sitting version, first edit first
	loaded    bool           // the first joiner's replay has set leftover and snapSeq
	snapSeq   int64          // the stored snapshot's seq: another's commit based below it lacks what that snapshot holds
	snapBase  int64          // how far that commit's text goes: it holds every update up to here
	snapBy    *client        // whose commit it was, whose next one holds it whether or not its answer has arrived
	text      string         // the saved text, which goes with the word to seed
	saved     string         // names the saved text, as the browsers in the room know it
	leftover  []string       // who typed each stored update the saved text lacks, in order; empty once somebody edits
	sitting   *time.Timer    // ends the sitting once SittingIdle passes with no writable update
}

// seedWithin is how long the first seeder has to load the text before another peer is told to: it may be a tab that sleeps.
// Doubled up to maxSeedsLate times, five minutes, so that two slow lines don't take it from each other for ever.
const (
	seedWithin   = 10 * time.Second
	maxSeedsLate = 5
)

// SittingIdle is how long a room's text may go without a writable update before the sitting's version is written.
const SittingIdle = 5 * time.Minute

// sendInit lets c into the room with the stored replay as its first frame: snapshot, increments, seq, and presence roster.
// Under writeMu, so the room it reads is still the room it joins: no edit, save or reset lands in between. A reset it waited
// for is all c hears, as its page holds what was there before.
func (s *session) sendInit(ctx context.Context, c *client) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	replay, err := s.store.LoadReplay(ctx, s.docID)
	if err != nil {
		return err
	}
	body, blank, err := s.writer.SavedText(ctx, s.docID)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if c.closed {
		return errPeerGone
	}
	if c.openedAt != s.resetSeq {
		return s.send(c, ServerMsg{Type: msgReset, Seq: s.resetSeq})
	}
	s.clients[c] = struct{}{}
	s.seq, c.typedAt = replay.Seq, replay.Seq
	s.text, s.blank, s.saved = body, blank, nameOf(body)
	if !s.loaded {
		s.loaded, s.leftover = true, unsavedTypers(replay, blank)
		if replay.Snapshot != nil {
			s.snapSeq = replay.Snapshot.Seq
		}
	}
	if replay.Snapshot != nil || len(replay.Increments) > 0 {
		s.hasState = true
	}
	seed := s.claimSeed(c)
	presence := make([]PresenceMsg, 0, len(s.presence))
	for id, p := range s.presence {
		presence = append(presence, PresenceMsg{ClientID: id, Payload: p})
	}
	init := ServerMsg{Type: msgInit, Seq: replay.Seq, Snapshot: replay.Snapshot, Updates: replay.Increments, Presence: presence, Saved: s.saved, Seeds: seed, Unseeded: blank, Awaits: !seed && s.lacksText()}
	if err := s.send(c, init); err != nil {
		return err
	}
	if !seed {
		return nil
	}
	return s.send(c, ServerMsg{Type: msgSeed, Body: s.text})
}

func (s *session) lastReset() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.resetSeq
}

// nameOf tells one saved text from another without sending it.
func nameOf(body string) string {
	sum := sha256.Sum256([]byte(body))
	return hex.EncodeToString(sum[:8])
}

// unsavedTypers names who typed each stored update no commit holds: a commit holds all its author had sent, and an empty
// room's first update is its seed, which mirrors the saved text unless that is blank and seeds nothing.
func unsavedTypers(r Replay, blank bool) []string {
	rows := r.Increments
	if r.Snapshot == nil && !blank && len(rows) > 0 {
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
	s.timeSeed(c)
	return true
}

// lacksText is whether the saved text is still to be loaded into the room; callers hold s.mu.
func (s *session) lacksText() bool { return !s.hasState && !s.blank }

// timeSeed has another editor seed the room if c, told to, has not in time. c is hung up on: its page may hold its own copy
// by then, and merged with the other's it would show the text twice.
func (s *session) timeSeed(c *client) {
	time.AfterFunc(seedWithin<<s.seedsLate, func() {
		defer logging.Recover(s.log, "collab seed timer")
		s.mu.Lock()
		if s.seeder != c || !s.lacksText() {
			s.mu.Unlock()
			return
		}
		if !s.otherEditor(c) {
			s.timeSeed(c)
			s.mu.Unlock()
			return
		}
		s.seedsLate = min(s.seedsLate+1, maxSeedsLate)
		s.mu.Unlock()
		s.leave(c)
		c.hangUp()
	})
}

// otherEditor is whether somebody besides c could seed the room; callers hold s.mu.
func (s *session) otherEditor(c *client) bool {
	for p := range s.clients {
		if p != c && p.mode == ModeEdit && !p.stale {
			return true
		}
	}
	return false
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

// handleUpdate persists and relays one Y.js update; a persistence failure logs but still relays, except of the first one, such
// as the seed: a room that stored nothing has to be seeded again, or it would open blank from then on. Nor is anything taken
// before the seed, or the room would hold that instead of the text: only a page from before it was told to wait types that
// early, and a reset has it start afresh and offer the words as a copy.
func (s *session) handleUpdate(ctx context.Context, c *client, m ClientMsg) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if !s.writable(ctx, c) {
		return
	}
	s.mu.Lock()
	if c.closed { // since writable looked, and the seed may have been handed on
		s.mu.Unlock()
		return
	}
	if s.lacksText() && c != s.seeder {
		c.stale = true
		s.mu.Unlock()
		s.log.Info("collab: reset a peer that typed before the text was in", "doc", s.docID, "user", c.id)
		_ = s.send(c, ServerMsg{Type: msgReset, Seq: s.lastReset()}) //nolint:errcheck // a peer gone has nothing to start afresh
		return
	}
	first := !s.hasState
	s.hasState = true // before it is stored: a seeder leaving meanwhile hands nothing on
	s.mu.Unlock()
	var seq int64
	stored, err := s.store.AppendUpdate(ctx, s.docID, c.id, KindUpdate, m.Update, 0)
	if err != nil {
		s.log.Warn("collab: persist update failed", "doc", s.docID, "relayed", !first, "error", err)
	}
	if err != nil && first {
		s.startOver(c)
		return
	}
	s.mu.Lock()
	if err == nil {
		seq = stored
		if seq > s.seq {
			s.seq = seq
		}
		s.seedsLate = 0
	}
	c.typedAt = s.seq
	if err != nil {
		c.typedAt++ // in no replay, so only this browser's own commit is sure to hold it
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

// handleCommit writes the canonical body, then persists the snapshot that replaces the stored rows before it, and broadcasts:
// a crash or a refused save in between leaves the rows, which the next opening saves as a leftover.
func (s *session) handleCommit(ctx context.Context, c *client, m ClientMsg) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if !s.writable(ctx, c) {
		return
	}
	s.mu.Lock()
	predatesReset, behind := m.BaseSeq < s.resetSeq, m.BaseSeq < s.snapSeq && s.snapBy != c || s.lacksText()
	s.mu.Unlock()
	if predatesReset {
		s.log.Info("collab: dropped a commit based on state from before a reset", "doc", s.docID, "user", c.id)
		return
	}
	if m.Leftover {
		s.commitLeftover(ctx, c, m)
		return
	}
	if behind {
		s.refuseBehind(ctx, c, m)
		return
	}
	s.mu.Lock()
	s.creditLeftover()
	s.mu.Unlock()
	out, overPeer := s.saveCommit(ctx, c, m)
	if !out.Refused {
		out = s.keepSnapshot(ctx, c, m, out)
	}
	s.answerCommit(c, out, overPeer)
}

// refuseBehind answers a commit that lacks what the stored snapshot holds, or was sent before the text was in the room, so its
// text would take that out of the saved one.
// Its title is saved all the same, and it counts as saved when that snapshot holds all its author typed. If not, the author
// has every update by the time it reads this, so its next commit is behind only if yet another landed: each refusal is
// another's save, and those end with the typing.
func (s *session) refuseBehind(ctx context.Context, c *client, m ClientMsg) {
	s.log.Info("collab: refused a commit based below the stored snapshot", "doc", s.docID, "user", c.id)
	var out ServerMsg
	overPeer := false
	if body, _, err := s.writer.SavedText(ctx, s.docID); err == nil && m.Title != "" {
		m.Body = body
		out, overPeer = s.saveCommit(ctx, c, m)
	}
	s.mu.Lock()
	holds := s.snapBase >= c.typedAt && !s.lacksText()
	if holds {
		out.Seq, out.BaseSeq, out.Saved = s.snapSeq, s.snapBase, s.saved
	}
	if !holds {
		out.Refused, out.Behind, out.BaseSeq = true, true, c.typedAt
	}
	s.mu.Unlock()
	s.answerCommit(c, out, overPeer)
}

// refusal turns out into the answer to a commit whose text is not saved.
func (s *session) refusal(out ServerMsg) ServerMsg {
	s.mu.Lock()
	defer s.mu.Unlock()
	out.Refused, out.BaseSeq = true, s.seq
	return out
}

// keepSnapshot stores the snapshot of a saved commit and completes its answer. One sent before its author heard of its last
// may lack what others typed in between, so the store keeps that last one and the updates after it.
func (s *session) keepSnapshot(ctx context.Context, c *client, m ClientMsg, out ServerMsg) ServerMsg {
	seq, err := s.store.AppendUpdate(ctx, s.docID, c.id, KindSnapshot, m.Update, m.BaseSeq)
	kept := errors.Is(err, ErrSnapshotBehind)
	if err != nil && !kept {
		s.log.Warn("collab: persist snapshot failed", "doc", s.docID, "error", err)
		return s.refusal(out)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !kept {
		s.seq, s.snapSeq, s.snapBase, s.snapBy = max(s.seq, seq), seq, m.BaseSeq, c
	}
	out.Seq, out.Saved = s.snapSeq, s.saved
	return out
}

// saveCommit writes what a commit changes of the canonical title and body, and is the answer to it; overPeer is a title that
// replaced a peer's.
func (s *session) saveCommit(ctx context.Context, c *client, m ClientMsg) (out ServerMsg, overPeer bool) {
	s.mu.Lock()
	// Write only on an actual title/body change; a peer's stale mount-time title would otherwise clobber a rename.
	titleChanged := m.Title != "" && m.Title != s.lastTitle
	skip := m.Body == "" || (m.Body == s.lastBody && !titleChanged)
	overPeer = titleChanged && s.titledBy != nil && s.titledBy != c
	s.mu.Unlock()
	out.BaseSeq = m.BaseSeq
	if skip {
		return out, overPeer
	}
	titled, saved := s.writeBody(ctx, m.Title, m.Body)
	if !saved {
		out = s.refusal(out)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	// Only what was written may be skipped when it is sent again.
	if saved {
		s.lastBody = m.Body
	}
	if titleChanged && titled {
		out.Title, s.lastTitle, s.titledBy = m.Title, m.Title, c
	}
	return out, overPeer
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
		s.answerCommit(c, s.refusal(ServerMsg{Leftover: true}), false)
		return
	}
	s.nameSaved(ctx)
	s.mu.Lock()
	s.creditLeftover()
	s.lastBody = m.Body
	s.mu.Unlock()
	s.commitSitting(ctx)
	s.answerCommit(c, s.keepSnapshot(ctx, c, m, ServerMsg{Leftover: true, BaseSeq: m.BaseSeq}), false)
}

// answerCommit tells the peers of a stored commit, with the title when it was changed, and the committer its seq.
func (s *session) answerCommit(c *client, out ServerMsg, overPeer bool) {
	s.mu.Lock()
	out.Type, out.From, out.ClientID = msgCommit, c.id, c.clientID
	s.mu.Unlock()
	// Broadcast carries the rename since peers hold the title in plain component state, not the CRDT.
	s.broadcast(c, out)
	// The committer learns its snapshot's seq too, so its next commit's base is not refused as behind it (NEXUL-512).
	if out.Seq > 0 || overPeer || out.Refused {
		ack := out
		// The peer's rename may have reached the committer after its own left, so it hears that its own came last. With a
		// refusal it hears whether its title was saved, or has to go out again.
		if !overPeer && !out.Refused {
			ack.Title = ""
		}
		_ = s.send(c, ack) //nolint:errcheck // a committer gone mid-commit rejoins from init
	}
}

// nameSaved names the text just stored, which need not be the one sent: a note's is markdown.
func (s *session) nameSaved(ctx context.Context) {
	body, blank, err := s.writer.SavedText(ctx, s.docID)
	if err != nil {
		s.log.Warn("collab: read saved text failed", "doc", s.docID, "error", err)
		return
	}
	s.mu.Lock()
	s.text, s.blank, s.saved = body, blank, nameOf(body)
	s.mu.Unlock()
}

// writeBody pushes a converged state into the canonical doc, firing doc.updated per commit, not per keystroke, and reports
// whether its title and its body are stored.
func (s *session) writeBody(ctx context.Context, title, body string) (titled, saved bool) {
	titled, err := s.writer.CommitCollab(ctx, s.docID, title, body)
	if err != nil {
		s.log.Warn("collab: commit body failed", "doc", s.docID, "error", err)
		return titled, false
	}
	s.nameSaved(ctx)
	return titled, true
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
	clientID := c.clientID
	delete(s.presence, clientID)
	delete(s.clients, c)
	c.closed = true
	if s.seeder == c {
		s.seeder = nil
	}
	s.mu.Unlock()
	s.broadcast(nil, ServerMsg{Type: msgLeave, ClientID: clientID})
	s.handOffSeed()
}

// startOver empties a room whose first update could not be stored: its author joins again with what it holds.
func (s *session) startOver(c *client) {
	s.leave(c)
	c.hangUp()
	s.mu.Lock()
	s.hasState = false
	s.mu.Unlock()
	s.handOffSeed()
}

// handOffSeed tells one of the peers to seed an empty room whose seeder is gone.
func (s *session) handOffSeed() {
	s.mu.Lock()
	var next *client
	for c := range s.clients {
		if s.claimSeed(c) {
			next = c
		}
	}
	text := s.text
	s.mu.Unlock()
	if next != nil {
		_ = s.send(next, ServerMsg{Type: msgSeed, Body: text}) //nolint:errcheck // a peer gone mid-handoff leaves the next join to claim the seed
	}
}

// reset forgets the room's state after a server-side write: current participants turn stale and are told to rejoin.
func (s *session) reset(seq int64) {
	s.mu.Lock()
	s.resetSeq, s.seq, s.snapSeq, s.snapBase, s.snapBy = seq, seq, 0, 0, nil
	s.lastBody, s.lastTitle, s.titledBy = "", "", nil
	s.hasState, s.seeder, s.seedsLate, s.leftover = false, nil, 0, nil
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
