package transcripts

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/otal-labs/nexul/internal/livekit/notetaker"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/logging"
)

// How speech is cut into the stretches that are sent, and what one call may have on its way at once.
const (
	// longestStretch is held in memory and sent as one file.
	longestStretch = 30 * time.Second
	// A pause this long ends a stretch; past roomyStretch a shorter one does.
	pauseEnds      = 1200 * time.Millisecond
	roomyStretch   = 10 * time.Second
	shortPauseEnds = 400 * time.Millisecond
	// fewestVoiced packets, 300 ms, is the least worth sending: a transcription model invents words for a cough.
	fewestVoiced = 15
	// comfortNoise is the size in bytes up to which an Opus packet holds no speech.
	comfortNoise = 3

	sendingAtOnce = 3
	mostWaiting   = 20
	// failuresEnd in a row end the notes, so a dead address is not sent speech for a whole call.
	failuresEnd = 4
	retryAfter  = 2 * time.Second
	// drainFor is how long the last stretches may take to come back once notes ended.
	drainFor = 90 * time.Second
	// emptyFor is how long a call stays empty before it is over: a LiveKit server that stops sends people out one by one,
	// the note taker perhaps last.
	emptyFor = 5 * time.Second
)

// speaker is one person in the call. Only on lets their sound in, and only include sets it.
type speaker struct {
	connection string
	// seen is the connection whose page said it shows the notice, at seenAt.
	seen   string
	seenAt time.Time
	on     bool
	out    bool
	// came says they were in the call while notes were on, and heard that they were included at some point.
	came, heard bool

	stretch     []notetaker.Packet
	startedAt   time.Time
	lastVoiced  time.Time
	voiced      int
	lastSeq     uint16
	quiet       *time.Timer
	noticeTimer *time.Timer
	// ctx ends when they leave themselves out, which takes back what is still being sent.
	ctx    context.Context
	cancel context.CancelFunc
}

// session is notes switched on in one call. All sound lives in here, in memory, and goes with it.
type session struct {
	svc     *Service
	service SpeechService
	ctx     context.Context
	cancel  context.CancelFunc
	slots   chan struct{}
	sending sync.WaitGroup

	mu       sync.Mutex
	t        Transcript
	seat     Seat
	people   map[string]*speaker
	ended    bool
	waiting  int
	missed   int
	failures int
}

func newSession(svc *Service, t Transcript) *session {
	ctx, cancel := context.WithCancel(context.Background())
	return &session{svc: svc, t: t, ctx: ctx, cancel: cancel, slots: make(chan struct{}, sendingAtOnce), people: map[string]*speaker{}}
}

// take gives the session its seat, unless it ended while the seat was being taken.
func (s *session) take(seat Seat) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ended {
		return false
	}
	s.seat = seat
	return true
}

// person is userID's entry; the caller holds mu.
func (s *session) person(userID string) *speaker {
	p, ok := s.people[userID]
	if !ok {
		p = &speaker{}
		p.ctx, p.cancel = context.WithCancel(s.ctx)
		s.people[userID] = p
	}
	return p
}

// sync takes in who is in the room now, and ends the notes when nobody is: at once when the seat came back to an empty
// room, which says nothing of the call.
func (s *session) sync() {
	s.mu.Lock()
	if s.ended || s.seat == nil {
		s.mu.Unlock()
		return
	}
	if room := s.seat.RoomSID(); s.t.ID != "" && room != "" && room != s.t.RoomSID {
		s.mu.Unlock()
		s.moved(room)
		return
	}
	s.syncLocked()
	empty, lost := s.emptyLocked(), s.seat.Lost()
	s.mu.Unlock()
	switch {
	case empty && lost:
		s.finish(EndConnection, false)
	case empty:
		time.AfterFunc(emptyFor, func() {
			defer logging.Recover(s.svc.log, "transcripts.emptied")
			s.emptied()
		})
	}
}

func (s *session) emptyLocked() bool {
	for _, p := range s.people {
		if p.connection != "" {
			return false
		}
	}
	return true
}

// emptied ends the notes of a call still empty; a seat that lost its connection meanwhile says itself what came of it.
func (s *session) emptied() {
	s.mu.Lock()
	over := !s.ended && s.emptyLocked() && !s.seat.Lost()
	s.mu.Unlock()
	if over {
		s.finish(EndCallOver, false)
	}
}

// moved ends the notes when LiveKit came back with another room, and has the call go on in that one for its opt-outs.
func (s *session) moved(room string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	s.mu.Lock()
	conversationID, from := s.t.ConversationID, s.t.RoomSID
	s.mu.Unlock()
	if err := s.svc.moveRoom(ctx, conversationID, from, room); err != nil {
		s.svc.log.Error("call notes: move a call to its new room", "transcript_id", s.id(), "error", err)
	}
	s.finish(EndConnection, false)
}

// away takes in that the note taker lost its connection for now: whoever was speaking is cut off, and the rest is missing.
func (s *session) away() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ended {
		return
	}
	for userID, p := range s.people {
		if p.on && len(p.stretch) > 0 {
			s.cutLocked(userID, p)
			s.missed++
		}
	}
}

// gone ends the notes with the seat: the call is over when its room closed, and may go on when only the seat was lost.
func (s *session) gone(over bool) {
	if over {
		s.finish(EndCallOver, false)
		return
	}
	s.finish(EndConnection, false)
}

func (s *session) syncLocked() {
	now := map[string]string{}
	for _, p := range s.seat.People() {
		now[p.UserID] = p.Connection
		s.person(p.UserID)
	}
	for userID, p := range s.people {
		if p.connection == now[userID] {
			continue
		}
		// A new connection is a new page, which has shown them no notice yet.
		s.cutLocked(userID, p)
		p.stop()
		p.connection, p.seen = now[userID], ""
		p.came = p.came || p.connection != ""
	}
}

// stop shuts the speaker's microphone out until include lets it in again.
func (p *speaker) stop() {
	p.on = false
	for _, t := range []*time.Timer{p.noticeTimer, p.quiet} {
		if t != nil {
			t.Stop()
		}
	}
}

// see records that userID's page on this connection shows the notice; their 15 seconds start now. agent is whether that
// notice says an agent gets the transcript, which a page from before an upgrade does not.
func (s *session) see(userID, connection string, agent bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ended || s.seat == nil {
		return errNotRunning
	}
	if s.t.SummaryAgent && !agent {
		return errOldNotice
	}
	s.syncLocked()
	p, ok := s.people[userID]
	if !ok || connection == "" || p.connection != connection {
		return errNotInCall
	}
	if p.out || p.seen == connection {
		return nil
	}
	p.seen, p.seenAt = connection, s.svc.now()
	p.noticeTimer = time.AfterFunc(NoticeWait, func() {
		defer logging.Recover(s.svc.log, "transcripts.include")
		s.include(userID, connection)
	})
	return nil
}

func (s *session) include(userID, connection string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.people[userID]
	if s.ended || p.out || p.connection != connection || p.seen != connection {
		return
	}
	p.on, p.heard = true, true
	s.seat.Hear(connection, true)
}

// leaveOut takes userID out at once: what is held of them is dropped and what is being sent is called back.
func (s *session) leaveOut(userID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.person(userID)
	p.out = true
	p.stop()
	p.stretch, p.voiced = nil, 0
	p.cancel()
	if s.seat != nil && !s.ended && p.connection != "" {
		s.seat.Hear(p.connection, false)
	}
}

// standing is where userID stands on this connection; a page asking about another one than the call sees has shown them
// no notice there.
func (s *session) standing(userID, connection string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.people[userID]
	switch {
	case !ok:
		return StandingUnseen
	case p.out:
		return StandingLeftOut
	case connection != "" && p.connection != connection:
		return StandingUnseen
	case p.on:
		return StandingIncluded
	case p.seen != "":
		return StandingWaiting
	}
	return StandingUnseen
}

// sound takes one packet, from included people alone.
func (s *session) sound(connection string, pkt notetaker.Packet) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ended {
		return
	}
	for userID, p := range s.people {
		if p.connection == connection && p.on {
			s.soundOf(userID, p, pkt)
			return
		}
	}
}

func (s *session) soundOf(userID string, p *speaker, pkt notetaker.Packet) {
	now, voiced := s.svc.now(), len(pkt.Opus) > comfortNoise
	if len(p.stretch) == 0 && !voiced {
		return
	}
	// ponytail: a packet that arrives after a later one is dropped, 20 ms; a jitter buffer if words go missing
	if len(p.stretch) > 0 && int16(pkt.Seq-p.lastSeq) <= 0 { //nolint:gosec // sequence numbers wrap by design
		return
	}
	if len(p.stretch) == 0 {
		p.startedAt = now
		p.quiet = time.AfterFunc(pauseEnds, func() {
			defer logging.Recover(s.svc.log, "transcripts.quiet")
			s.mu.Lock()
			defer s.mu.Unlock()
			// The timer can fire just as a packet arrives, whose stretch then goes on.
			if s.svc.now().Sub(p.lastVoiced) >= pauseEnds {
				s.cutLocked(userID, p)
			}
		})
	}
	p.stretch, p.lastSeq = append(p.stretch, pkt), pkt.Seq
	if voiced {
		p.voiced++
		p.lastVoiced = now
		p.quiet.Reset(pauseEnds)
	}
	length, pause := now.Sub(p.startedAt), now.Sub(p.lastVoiced)
	// ponytail: 30 seconds without a pause are cut mid-word
	if length >= longestStretch || (length >= roomyStretch && pause >= shortPauseEnds) {
		s.cutLocked(userID, p)
	}
}

// cutLocked ends a speaker's stretch and sends it, unless it holds next to nothing.
func (s *session) cutLocked(userID string, p *speaker) {
	stretch, voiced, at := p.stretch, p.voiced, p.startedAt
	p.stretch, p.voiced = nil, 0
	if p.quiet != nil {
		p.quiet.Stop()
	}
	if voiced < fewestVoiced || p.out {
		return
	}
	if s.waiting >= mostWaiting {
		s.missed++
		return
	}
	s.waiting++
	s.sending.Add(1)
	ctx := p.ctx
	logging.Go(s.svc.log, "transcripts.send", func() {
		defer s.sending.Done()
		s.send(ctx, userID, at, stretch)
	})
}

// send turns one stretch into a line. The sound is gone when it returns, whatever came of it.
func (s *session) send(ctx context.Context, userID string, at time.Time, stretch []notetaker.Packet) {
	text, err := s.transcribe(ctx, stretch)
	if err == nil && text != "" {
		err = s.svc.repo.AddLine(ctx, s.id(), Line{ID: ids.New(), UserID: userID, SpokenAt: at.UTC(), Text: text})
	}
	s.mu.Lock()
	s.waiting--
	// Whoever left themselves out took it back. Anyone else's speech that was cut short is missing.
	if ctx.Err() != nil {
		if !s.people[userID].out {
			s.missed++
		}
		s.mu.Unlock()
		return
	}
	if err == nil {
		s.failures = 0
		s.mu.Unlock()
		return
	}
	s.missed++
	s.failures++
	end := !s.ended && (s.failures >= failuresEnd || errors.Is(err, errSpeechRefused))
	s.mu.Unlock()
	s.svc.log.Warn("call notes: a stretch of speech was not written down", "transcript_id", s.id(), "error", err)
	if end {
		// On its own goroutine, since finish waits for this one.
		logging.Go(s.svc.log, "transcripts.finish", func() { s.finish(EndSpeech, true) })
	}
}

func (s *session) transcribe(ctx context.Context, stretch []notetaker.Packet) (string, error) {
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case s.slots <- struct{}{}:
	}
	defer func() { <-s.slots }()
	ogg, err := notetaker.Ogg(stretch)
	if err != nil {
		return "", err
	}
	text, err := s.svc.hear(ctx, s.service, ogg)
	if !errors.Is(err, apperrs.ErrRetryable) {
		return text, err
	}
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case <-time.After(retryAfter):
	}
	return s.svc.hear(ctx, s.service, ogg)
}

func (s *session) id() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.t.ID
}

// finish ends the notes once: the notice goes at once, then what is still being sent gets its time to come back, or
// none when drop says so.
func (s *session) finish(reason string, drop bool) {
	s.mu.Lock()
	if s.ended {
		s.mu.Unlock()
		if drop {
			s.cancel()
		}
		return
	}
	s.ended = true
	for userID, p := range s.people {
		if !drop {
			s.cutLocked(userID, p)
		}
		if p.voiced >= fewestVoiced && !p.out {
			s.missed++
		}
		p.stop()
		p.stretch, p.voiced = nil, 0
	}
	t, seat, leftOut := s.t, s.seat, s.leftOutLocked()
	s.mu.Unlock()
	if drop {
		s.cancel()
	}
	s.svc.forget(s)
	if seat != nil {
		seat.Close()
	}
	if t.ID == "" {
		s.cancel()
		s.svc.drained(s)
		return // it ended while it was still being switched on, so nothing was stored
	}
	// The caller's request may be over, and what it started has to be closed all the same.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ended := s.svc.now().UTC()
	if err := s.svc.repo.End(ctx, t.ID, ended, reason, leftOut, changed(t, false)); err != nil {
		s.svc.log.Error("call notes: end a transcript", "transcript_id", t.ID, "error", err)
	}
	logging.Go(s.svc.log, "transcripts.drain", func() { s.drain(t, ended) })
}

// leftOutLocked counts who was in the call with none of their words kept.
func (s *session) leftOutLocked() int {
	n := 0
	for _, p := range s.people {
		if p.came && (p.out || !p.heard) {
			n++
		}
	}
	return n
}

// abandon leaves the call as the server stops; the next start closes the transcript (Repo.CutOff).
func (s *session) abandon() {
	s.mu.Lock()
	seat := s.seat
	s.ended = true
	s.mu.Unlock()
	s.cancel()
	if seat != nil {
		seat.Close()
	}
}

func (s *session) drain(t Transcript, ended time.Time) {
	late := time.AfterFunc(drainFor, func() {
		defer logging.Recover(s.svc.log, "transcripts.late")
		s.cancel()
	})
	s.sending.Wait()
	late.Stop()
	s.cancel()
	s.mu.Lock()
	missed, leftOut := s.missed, s.leftOutLocked()
	s.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err := s.svc.repo.Ready(ctx, t.ID, s.svc.now().UTC(), missed, leftOut, func(lines int) eventbus.OutboxEvent { return ready(t, ended, lines) })
	if err != nil {
		s.svc.log.Error("call notes: close a transcript", "transcript_id", t.ID, "error", err)
	}
	s.svc.drained(s)
}

func ready(t Transcript, ended time.Time, lines int) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicNotesReady, Payload: NotesReadyEvent{
		ConversationID: t.ConversationID, TranscriptID: t.ID, MeetingID: t.MeetingID, StartedBy: t.StartedBy, StartedAt: t.StartedAt,
		EndedAt: ended, Lines: lines, MembersOnly: true,
	}}
}
