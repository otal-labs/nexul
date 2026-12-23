package transcripts

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/otal-labs/nexul/internal/livekit/notetaker"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/paging"
)

// Seat is the note taker's place in one call, which hears nobody it was not told to.
type Seat interface {
	RoomSID() string
	// Lost says the seat's connection dropped and it has seen nobody in the room since.
	Lost() bool
	People() []notetaker.Person
	Hear(connection string, on bool)
	Close()
}

// Calls seats the note taker in a conversation's call.
type Calls interface {
	// Join refuses with ErrInvalid when userID is not in the call.
	Join(ctx context.Context, conversationID, userID string, ev notetaker.Events) (Seat, error)
}

// Threads is chat's own read rule: an error when the caller may not read the conversation.
type Threads interface {
	Reads(ctx context.Context, conversationID string) error
}

// Meeting is what a transcript's readers follow from the meeting it belongs to.
type Meeting struct {
	OrganiserID string
	Repeating   bool
}

// Meetings is the calendar's side of a call.
type Meetings interface {
	// OfCall is the caller's own meeting under way in a voice channel, "" when they have none there.
	OfCall(ctx context.Context, conversationID string) (string, error)
	// Open returns a meeting the caller organises or is invited to, or ErrNotFound.
	Open(ctx context.Context, id string) (Meeting, error)
	// AddNotes puts text in the meeting's call notes as the caller, in place of before where that still stands.
	// edited is whether people had changed before, so it was left standing beside the new one.
	AddNotes(ctx context.Context, id, before, text string) (edited bool, err error)
	// DropNotes takes text out of the meeting's call notes as the server; edited is whether people had changed it, so it
	// may stand there still.
	DropNotes(ctx context.Context, id, text string) (edited bool, err error)
}

// UserNames resolves a display name.
type UserNames interface {
	DisplayName(ctx context.Context, userID string) (string, error)
}

// InstanceOwners says whether a person holds the instance's Owner role.
type InstanceOwners interface {
	IsInstanceOwner(ctx context.Context, userID string) (bool, error)
}

// Speech turns one Ogg Opus file into text.
type Speech interface {
	Transcribe(ctx context.Context, s SpeechService, ogg []byte) (string, error)
}

// Secrets reads a key that is a secret reference, and answers any other as it is.
type Secrets interface {
	// Read asks the manager now, for a key being saved or tested.
	Read(ctx context.Context, stored string) (string, error)
	// Value may answer from a recent read.
	Value(ctx context.Context, stored string) (string, error)
	// Refresh reads the value a service refused again; false when there is no other.
	Refresh(ctx context.Context, stale string) (string, bool)
}

// Config wires the domain's seams (ADR 0017).
type Config struct {
	Repo     Repo
	Calls    Calls
	Threads  Threads
	Meetings Meetings
	Users    UserNames
	Owners   InstanceOwners
	Speech   Speech
	Secrets  Secrets
	// Summaries writes summaries; nil writes none.
	Summaries Summaries
	Log       *slog.Logger
}

// Service is the use-case layer of call notes: one session per call that has them on, and the transcripts left behind.
type Service struct {
	repo     Repo
	calls    Calls
	threads  Threads
	meetings Meetings
	users    UserNames
	owners   InstanceOwners
	speech   Speech
	secrets  Secrets
	sums     Summaries
	log      *slog.Logger
	now      func() time.Time

	mu sync.Mutex
	// running is by conversation; draining is the ones that ended and still wait for text.
	running  map[string]*session
	draining map[*session]struct{}
	// optOuts orders someone leaving themselves out against their call moving to another room.
	optOuts sync.Mutex
	// savingSpeech holds one save of the speech address at a time, so two never mix one address with the other's key.
	savingSpeech sync.Mutex
	// refreshing has one stretch at a time ask for a changed key; the next then gets the one it read.
	refreshing sync.Mutex
	// writing holds what stops each summary being written, by transcript.
	writing map[string]context.CancelCauseFunc
	// summaryNotes orders a finished summary going into call notes against an opt-out taking it out.
	summaryNotes sync.Mutex
}

// NewService wires the use-cases over the given seams.
func NewService(cfg Config) *Service {
	log := cfg.Log
	if log == nil {
		log = slog.Default()
	}
	return &Service{
		repo: cfg.Repo, calls: cfg.Calls, threads: cfg.Threads, meetings: cfg.Meetings, users: cfg.Users, owners: cfg.Owners,
		speech: cfg.Speech, secrets: cfg.Secrets, sums: cfg.Summaries, log: log, now: time.Now, running: map[string]*session{}, draining: map[*session]struct{}{}, writing: map[string]context.CancelCauseFunc{},
	}
}

var (
	errNotRunning = fmt.Errorf("%w: notes are not on in this call", apperrs.ErrConflict)
	errChanged    = fmt.Errorf("%w: the call or the speech address changed meanwhile; try again", apperrs.ErrConflict)
	errOldNotice  = fmt.Errorf("%w: reload the page; its notice does not say that an agent gets this call's transcript", apperrs.ErrConflict)
	errNotInCall  = fmt.Errorf("%w: only someone in the call can do that; join it first", apperrs.ErrInvalid)
)

// State says whether notes are on in a conversation's call, and where the caller stands in them on the given connection,
// or on whichever they are in the call with when it is "".
func (s *Service) State(ctx context.Context, conversationID, connection string) (State, error) {
	if err := s.threads.Reads(ctx, conversationID); err != nil {
		return State{}, err
	}
	st, err := s.repo.SpeechService(ctx)
	if err != nil {
		return State{}, err
	}
	out := State{Available: st.Set()}
	ses := s.session(conversationID)
	if ses == nil {
		return out, nil
	}
	ses.mu.Lock()
	t := ses.t
	ses.mu.Unlock()
	if t.ID == "" {
		return out, nil // still being switched on
	}
	out.Running = &Running{
		TranscriptID: t.ID, StartedBy: t.StartedBy, StartedByName: s.name(ctx, t.StartedBy), StartedAt: t.StartedAt, SentTo: t.SentTo,
		Readers: ReadersConversation, SummaryAgent: t.SummaryAgent, Standing: ses.standing(actorID(ctx), connection),
	}
	if t.MeetingID != "" {
		out.Running.Readers = ReadersMeeting
	}
	return out, nil
}

// Start switches notes on in a call its caller is in. A second person switching on at once gets the notes already on.
func (s *Service) Start(own identity.OwnDevice, conversationID string) (State, error) {
	ctx := own.Context()
	if err := s.threads.Reads(ctx, conversationID); err != nil {
		return State{}, err
	}
	ses := newSession(s, Transcript{ConversationID: conversationID})
	s.mu.Lock()
	if _, on := s.running[conversationID]; on {
		s.mu.Unlock()
		return s.State(ctx, conversationID, "")
	}
	s.running[conversationID] = ses
	s.mu.Unlock()
	if err := s.open(ctx, ses, conversationID); err != nil {
		ses.finish(EndSwitchedOff, true)
		return State{}, err
	}
	return s.State(ctx, conversationID, "")
}

// open seats the note taker and stores the transcript. The setting is read after ses is registered, so an address
// changed meanwhile ends ses instead of being missed.
func (s *Service) open(ctx context.Context, ses *session, conversationID string) error {
	st, err := s.repo.SpeechService(ctx)
	if err != nil {
		return err
	}
	if !st.Set() {
		return fmt.Errorf("%w: call notes need the address of a speech service, which the Owner sets in the instance settings", apperrs.ErrInvalid)
	}
	ses.service = st
	userID := actorID(ctx)
	seat, err := s.calls.Join(ctx, conversationID, userID, notetaker.Events{
		People: ses.sync, Sound: ses.sound, Away: ses.away, Gone: ses.gone,
	})
	if err != nil {
		return err
	}
	if !ses.take(seat) {
		seat.Close()
		return errChanged
	}
	if !slices.ContainsFunc(seat.People(), func(p notetaker.Person) bool { return p.UserID == userID }) {
		return errNotInCall
	}
	meetingID, err := s.meetings.OfCall(ctx, conversationID)
	if err != nil {
		return err
	}
	room := seat.RoomSID()
	if err := s.goOn(ctx, conversationID, room); err != nil {
		return err
	}
	out, err := s.repo.OptedOut(ctx, room)
	if err != nil {
		return err
	}
	for _, id := range out {
		ses.leaveOut(id)
	}
	t := Transcript{
		ID: ids.New(), ConversationID: conversationID, MeetingID: meetingID, RoomSID: room, SentTo: st.Host(),
		StartedBy: userID, StartedAt: s.now().UTC(), SummaryAgent: s.mayRunSummary(ctx, conversationID),
	}
	ses.mu.Lock()
	defer ses.mu.Unlock()
	if ses.ended || seat.RoomSID() != room {
		return errChanged
	}
	if err := s.repo.Insert(ctx, t, changed(t, true)); err != nil {
		return err
	}
	ses.t = t
	ses.syncLocked()
	return nil
}

// Seen is a page saying it shows the notice to its person, on the connection they are in the call with. Nothing of
// theirs is heard before it, and only from 15 seconds after it.
func (s *Service) Seen(own identity.OwnDevice, conversationID string, req SeenRequest) (State, error) {
	ctx := own.Context()
	ses, err := s.reach(ctx, conversationID)
	if err != nil {
		return State{}, err
	}
	if ses.id() != req.TranscriptID {
		return State{}, errNotRunning
	}
	if err := ses.see(actorID(ctx), req.Connection, req.SummaryAgent); err != nil {
		return State{}, err
	}
	return s.State(ctx, conversationID, req.Connection)
}

// lateOptOut is how long after notes ended a click on their notice still counts, for one that crossed their end.
const lateOptOut = 10 * time.Minute

// OptOut leaves the caller out for the rest of the call and drops what its transcripts already hold of them. It is stored
// first, so notes being switched on meanwhile read it, and then reaches every session of the call, one still sending the
// last of its speech too. A store that fails still shuts them out of those.
func (s *Service) OptOut(own identity.OwnDevice, conversationID string) (State, error) {
	ctx := own.Context()
	if err := s.threads.Reads(ctx, conversationID); err != nil {
		return State{}, err
	}
	s.optOuts.Lock()
	defer s.optOuts.Unlock()
	rooms, err := s.roomsOf(ctx, conversationID)
	if err != nil {
		return State{}, err
	}
	mayRemain, err := s.leaveOut(ctx, conversationID, rooms)
	if err != nil {
		return State{}, err
	}
	st, err := s.State(ctx, conversationID, "")
	st.MayRemain = mayRemain
	return st, err
}

func (s *Service) leaveOut(ctx context.Context, conversationID string, rooms []string) (mayRemain bool, err error) {
	// Someone who closes the page right after the click is left out all the same.
	stored := context.WithoutCancel(ctx)
	s.summaryNotes.Lock()
	defer s.summaryNotes.Unlock()
	var clearing []Transcript
	var errs []error
	for _, room := range rooms {
		ts, err := s.repo.OptOut(stored, conversationID, room, actorID(ctx), s.now().UTC())
		clearing, errs = append(clearing, ts...), append(errs, err)
	}
	for _, ses := range s.sessionsOf(conversationID) {
		ses.leaveOut(actorID(ctx))
	}
	for _, t := range clearing {
		s.stopSummary(t.ID)
		edited, err := s.clearSummary(stored, t)
		mayRemain, errs = mayRemain || edited, append(errs, err)
	}
	return mayRemain, errors.Join(errs...)
}

// goOn has notes switched on in room keep the opt-outs of the notes just before them when those ended while the call went
// on: a LiveKit server that restarted has the same call in another room, and a seat it lost never saw that one. A deleted
// transcript leaves its opt-outs, whose time then says when its notes ended.
func (s *Service) goOn(ctx context.Context, conversationID, room string) error {
	t, err := s.repo.Newest(ctx, conversationID)
	if err != nil && !errors.Is(err, apperrs.ErrNotFound) {
		return err
	}
	out, at, err := s.repo.NewestOptOut(ctx, conversationID)
	if err != nil && !errors.Is(err, apperrs.ErrNotFound) {
		return err
	}
	if t.RoomSID != "" && t.EndReason != EndCallOver && (t.EndedAt == nil || s.now().Sub(*t.EndedAt) <= lateOptOut) {
		if err := s.moveRoom(ctx, conversationID, t.RoomSID, room); err != nil {
			return err
		}
	}
	if out == "" || s.now().Sub(at) > lateOptOut {
		return nil
	}
	return s.moveRoom(ctx, conversationID, out, room)
}

// moveRoom has everything of a call's room follow it to another: its opt-outs hold there, and one made there reaches the
// transcripts from before.
func (s *Service) moveRoom(ctx context.Context, conversationID, from, to string) error {
	if from == to {
		return nil
	}
	s.optOuts.Lock()
	defer s.optOuts.Unlock()
	if err := s.repo.MoveRoom(ctx, conversationID, from, to); err != nil {
		return err
	}
	for _, ses := range s.sessionsOf(conversationID) {
		ses.mu.Lock()
		if ses.t.RoomSID == from {
			ses.t.RoomSID = to
		}
		ses.mu.Unlock()
	}
	return nil
}

// roomsOf is the LiveKit rooms a conversation's notes run in or have just run in; errNotRunning when there are none.
func (s *Service) roomsOf(ctx context.Context, conversationID string) ([]string, error) {
	var rooms []string
	for _, ses := range s.sessionsOf(conversationID) {
		ses.mu.Lock()
		if room := ses.t.RoomSID; room != "" && !slices.Contains(rooms, room) {
			rooms = append(rooms, room)
		}
		ses.mu.Unlock()
	}
	if len(rooms) > 0 {
		return rooms, nil
	}
	t, err := s.repo.Newest(ctx, conversationID)
	if errors.Is(err, apperrs.ErrNotFound) || (err == nil && t.EndedAt != nil && s.now().Sub(*t.EndedAt) > lateOptOut) {
		return nil, errNotRunning
	}
	if err != nil {
		return nil, err
	}
	return []string{t.RoomSID}, nil
}

// Stop switches notes off. Anyone in the call may, as may whoever switched them on.
func (s *Service) Stop(own identity.OwnDevice, conversationID string) error {
	ctx := own.Context()
	ses, err := s.reach(ctx, conversationID)
	if err != nil {
		return err
	}
	ses.mu.Lock()
	p := ses.people[actorID(ctx)]
	may := ses.t.StartedBy == actorID(ctx) || (p != nil && p.connection != "")
	ses.mu.Unlock()
	if !may {
		return errNotInCall
	}
	ses.finish(EndSwitchedOff, false)
	return nil
}

// reach is the session running in a conversation the caller reads.
func (s *Service) reach(ctx context.Context, conversationID string) (*session, error) {
	if err := s.threads.Reads(ctx, conversationID); err != nil {
		return nil, err
	}
	ses := s.session(conversationID)
	if ses == nil || ses.id() == "" {
		return nil, errNotRunning
	}
	return ses, nil
}

// List pages the transcripts of a conversation, or of a meeting, to whoever reads those.
func (s *Service) List(ctx context.Context, conversationID, meetingID string, w paging.Window) ([]Transcript, int, error) {
	conversationID, meetingID = strings.TrimSpace(conversationID), strings.TrimSpace(meetingID)
	if (conversationID == "") == (meetingID == "") {
		return nil, 0, fmt.Errorf("%w: name a conversation or a meeting, one of them", apperrs.ErrInvalid)
	}
	if meetingID != "" {
		if err := s.requireMeeting(ctx, Transcript{MeetingID: meetingID}); err != nil {
			return nil, 0, err
		}
		return withoutText(s.repo.OfMeeting(ctx, meetingID, w.Clamped()))
	}
	if err := s.threads.Reads(ctx, conversationID); err != nil {
		return nil, 0, err
	}
	return withoutText(s.repo.OfConversation(ctx, conversationID, w.Clamped()))
}

// withoutText leaves the summaries' text to reading one transcript.
func withoutText(ts []Transcript, total int, err error) ([]Transcript, int, error) {
	for i := range ts {
		if ts[i].Summary = ts[i].Summary.shownTo(""); ts[i].Summary != nil {
			ts[i].Summary.Text = ""
		}
	}
	return ts, total, err
}

// shownTo is the summary as userID reads it: why it failed, which can name a computer, is for the person whose computer it
// is, and one an opt-out took away shows nobody its text, also while it is still being taken out of the call notes.
func (sum *Summary) shownTo(userID string) *Summary {
	if sum == nil {
		return nil
	}
	out := *sum
	if out.By != userID {
		out.Error = ""
	}
	if out.State == SummaryClearing {
		out.State, out.Text = SummaryCleared, ""
	}
	return &out
}

// Read returns a transcript with one window of its lines.
func (s *Service) Read(ctx context.Context, id string, w paging.Window) (Reading, error) {
	t, err := s.get(ctx, id)
	if err != nil {
		return Reading{}, err
	}
	lines, total, err := s.repo.Lines(ctx, t.ID, w.Clamped())
	if err != nil {
		return Reading{}, err
	}
	names := map[string]string{}
	for i, l := range lines {
		if _, ok := names[l.UserID]; !ok {
			names[l.UserID] = s.name(ctx, l.UserID)
		}
		lines[i].Name = names[l.UserID]
	}
	may, err := s.mayDelete(ctx, t)
	return Reading{Transcript: t, Lines: lines, Total: total, CanDelete: may, CanSummarise: s.canSummarise(ctx, t)}, err
}

// Delete removes a transcript for good, and ends its notes first when they are still on.
func (s *Service) Delete(own identity.OwnDevice, id string) error {
	ctx := own.Context()
	t, err := s.get(ctx, id)
	if err != nil {
		return err
	}
	may, err := s.mayDelete(ctx, t)
	if err != nil {
		return err
	}
	if !may {
		return fmt.Errorf("%w: a transcript is deleted by whoever switched the notes on, the meeting's organiser or the Owner", apperrs.ErrForbidden)
	}
	for _, ses := range s.sessions() {
		if ses.id() == t.ID {
			ses.finish(EndSwitchedOff, true)
		}
	}
	s.stopSummary(t.ID)
	return s.repo.Delete(ctx, t.ID, changed(t, false))
}

// get reads a transcript as the caller: a meeting's people read the meeting's, a conversation's readers the others.
func (s *Service) get(ctx context.Context, id string) (Transcript, error) {
	t, err := s.repo.Get(ctx, strings.TrimSpace(id))
	if err != nil {
		return Transcript{}, err
	}
	t.Summary = t.Summary.shownTo(actorID(ctx))
	if t.MeetingID != "" {
		return t, s.requireMeeting(ctx, t)
	}
	return t, s.threads.Reads(ctx, t.ConversationID)
}

// requireMeeting lets in the meeting's people. A meeting made to repeat since is another circle of people, whose call
// notes moved off it (ADR 0232), so only its organiser and whoever switched the notes on still read this one.
func (s *Service) requireMeeting(ctx context.Context, t Transcript) error {
	m, err := s.meetings.Open(ctx, t.MeetingID)
	if err != nil {
		return err
	}
	if actor := actorID(ctx); m.Repeating && actor != m.OrganiserID && actor != t.StartedBy {
		return fmt.Errorf("transcript of meeting %s: %w", t.MeetingID, apperrs.ErrNotFound)
	}
	return nil
}

func (s *Service) mayDelete(ctx context.Context, t Transcript) (bool, error) {
	actor := actorID(ctx)
	if actor == t.StartedBy {
		return true, nil
	}
	if t.MeetingID != "" {
		m, err := s.meetings.Open(ctx, t.MeetingID)
		if err != nil || m.OrganiserID == actor {
			return err == nil, err
		}
	}
	return s.owners.IsInstanceOwner(ctx, actor)
}

// Run closes what a stopped server left open, then keeps to the retention until ctx ends, and leaves every call then.
func (s *Service) Run(ctx context.Context) {
	defer func() {
		for _, ses := range s.sessions() {
			ses.abandon()
		}
		s.stopSummaries()
	}()
	err := s.repo.CutOff(ctx, s.now().UTC(), EndRestart, func(t Transcript) []eventbus.OutboxEvent {
		return []eventbus.OutboxEvent{changed(t, false)}
	})
	if err != nil {
		s.log.Error("call notes: close the transcripts a restart cut off", "error", err)
	}
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		s.finishClearing(ctx)
		n, err := s.Purge(ctx)
		if err != nil && ctx.Err() == nil {
			s.log.Warn("call notes: delete old transcripts", "error", err)
		}
		if n > 0 {
			s.log.Info("call notes: deleted old transcripts", "deleted", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Purge deletes the transcripts past their 90 days, and says how many.
func (s *Service) Purge(ctx context.Context) (int64, error) {
	return s.repo.Purge(ctx, s.now().Add(-Retention))
}

func (s *Service) session(conversationID string) *session {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running[conversationID]
}

// sessions is every session with sound in memory, running or draining.
func (s *Service) sessions() []*session {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append(slices.Collect(maps.Values(s.running)), slices.Collect(maps.Keys(s.draining))...)
}

// sessionsOf is a conversation's sessions: the one running or being switched on, and those that ended and still send.
func (s *Service) sessionsOf(conversationID string) []*session {
	return slices.DeleteFunc(s.sessions(), func(ses *session) bool {
		ses.mu.Lock()
		defer ses.mu.Unlock()
		return ses.t.ConversationID != conversationID
	})
}

func (s *Service) stopAll(reason string) {
	for _, ses := range s.sessions() {
		ses.finish(reason, true)
	}
}

// forget takes a session that ended off its call, so notes can be switched on again; it drains apart.
func (s *Service) forget(ses *session) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for conversationID, r := range s.running {
		if r == ses {
			delete(s.running, conversationID)
			s.draining[ses] = struct{}{}
		}
	}
}

func (s *Service) drained(ses *session) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.draining, ses)
}

// name falls back to a word a transcript can carry when the account is gone.
func (s *Service) name(ctx context.Context, userID string) string {
	name, err := s.users.DisplayName(ctx, userID)
	if err != nil {
		if !errors.Is(err, apperrs.ErrNotFound) {
			s.log.Warn("call notes: read a speaker's name", "error", err)
		}
		return "Someone"
	}
	return name
}

func actorID(ctx context.Context) string {
	a, _ := identity.ActorFromCtx(ctx)
	return a.ID
}
