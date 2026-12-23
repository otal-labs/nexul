package transcripts

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/livekit/notetaker"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/modelservice"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/secretref"
)

// room is a pretend LiveKit call: it delivers only the microphones it was told to, as LiveKit does, unless leaky.
type room struct {
	mu      sync.Mutex
	people  map[string]string
	hearing map[string]bool
	ev      notetaker.Events
	closed  bool
	// leaky delivers everyone's sound, as in the moment before LiveKit hears of an unsubscribe.
	leaky bool
	seq   uint16
	sid   string
	// lost says the seat came back and has seen nobody since.
	lost bool
	// joining, when set, runs while the seat is being taken.
	joining func()
}

func (r *room) RoomSID() string { r.mu.Lock(); defer r.mu.Unlock(); return cmp.Or(r.sid, "RM_1") }
func (r *room) Lost() bool      { r.mu.Lock(); defer r.mu.Unlock(); return r.lost }
func (r *room) Close()          { r.mu.Lock(); r.closed = true; r.mu.Unlock() }
func (r *room) People() (out []notetaker.Person) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, c := range r.people {
		out = append(out, notetaker.Person{UserID: id, Connection: c})
	}
	return out
}
func (r *room) Hear(c string, on bool) { r.mu.Lock(); r.hearing[c] = on; r.mu.Unlock() }

func (r *room) move(userID, connection string) {
	r.mu.Lock()
	r.people[userID] = connection
	if connection == "" {
		delete(r.people, userID)
	}
	r.mu.Unlock()
	r.ev.People()
}

// wait moves the test bubble's own clock (testing/synctest); every test here runs in one.
func wait(d time.Duration) { <-time.After(d) }

// talk sends a second of speech and the pause that ends it.
func (r *room) talk(userID string) {
	r.mu.Lock()
	c := r.people[userID]
	send := r.hearing[c] || r.leaky
	r.mu.Unlock()
	for range 50 {
		r.seq++
		if send {
			r.ev.Sound(c, notetaker.Packet{Seq: r.seq, Opus: []byte(userID + " speaks")})
		}
		wait(20 * time.Millisecond)
	}
	wait(2 * pauseEnds)
}

func (r *room) Join(_ context.Context, _, _ string, ev notetaker.Events) (Seat, error) {
	r.ev = ev
	r.closed, r.lost = false, false
	if r.joining != nil {
		r.joining()
	}
	return r, nil
}

// memory is a Repo that refuses a line the way the SQL does.
type memory struct {
	Repo
	mu    sync.Mutex
	st    SpeechService
	t     map[string]Transcript
	lines []Line
	// of is the transcript a line belongs to; out is who opted out, by room.
	of     map[string]string
	out    map[[2]string]time.Time
	events []string
}

func (m *memory) SpeechService(context.Context) (SpeechService, error) { return m.st, nil }
func (m *memory) SetSpeechService(_ context.Context, s SpeechService, _ ...eventbus.OutboxEvent) error {
	m.st = s
	return nil
}
func (m *memory) Insert(_ context.Context, t Transcript, _ ...eventbus.OutboxEvent) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.t[t.ID] = t
	return nil
}
func (m *memory) Get(_ context.Context, id string) (Transcript, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.t[id]
	if !ok {
		return t, apperrs.ErrNotFound
	}
	return t, nil
}
func (m *memory) Newest(context.Context, string) (newest Transcript, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	err = apperrs.ErrNotFound
	for _, t := range m.t {
		if t.StartedAt.After(newest.StartedAt) {
			newest, err = t, nil
		}
	}
	return newest, err
}
func (m *memory) End(_ context.Context, id string, at time.Time, reason string, leftOut int, _ ...eventbus.OutboxEvent) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if t, ok := m.t[id]; ok {
		t.EndedAt, t.EndReason, t.LeftOut = &at, reason, leftOut
		m.t[id] = t
	}
	return nil
}
func (m *memory) Ready(_ context.Context, id string, at time.Time, missed, leftOut int, ready func(int) eventbus.OutboxEvent) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if t, ok := m.t[id]; ok {
		t.ReadyAt, t.Missed, t.LeftOut = &at, missed, leftOut
		m.t[id] = t
		m.events = append(m.events, ready(len(m.lines)).Topic)
	}
	return nil
}
func (m *memory) OfMeeting(context.Context, string, paging.Window) ([]Transcript, int, error) {
	return nil, 0, nil
}
func (m *memory) Delete(_ context.Context, id string, _ ...eventbus.OutboxEvent) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if t := m.t[id]; t.EndedAt != nil && t.EndReason != EndCallOver {
		for o, at := range m.out {
			if o[0] == t.RoomSID && at.Before(*t.EndedAt) {
				m.out[o] = *t.EndedAt
			}
		}
	}
	delete(m.t, id)
	m.lines = nil
	return nil
}
func (m *memory) AddLine(_ context.Context, id string, l Line) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if t, ok := m.t[id]; ok && m.out[[2]string{t.RoomSID, l.UserID}].IsZero() {
		m.lines, m.of[l.ID] = append(m.lines, l), id
	}
	return nil
}
func (m *memory) Lines(context.Context, string, paging.Window) ([]Line, int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]Line{}, m.lines...), len(m.lines), nil
}
func (m *memory) OptOut(_ context.Context, _, room, userID string, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.out[[2]string{room, userID}] = at
	kept := m.lines[:0]
	for _, l := range m.lines {
		if l.UserID != userID || m.t[m.of[l.ID]].RoomSID != room {
			kept = append(kept, l)
		}
	}
	m.lines = kept
	return nil
}
func (m *memory) MoveRoom(_ context.Context, _, from, to string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, t := range m.t {
		if t.RoomSID == from {
			t.RoomSID = to
			m.t[id] = t
		}
	}
	for o, at := range maps.Clone(m.out) {
		if o[0] == from {
			delete(m.out, o)
			m.out[[2]string{to, o[1]}] = at
		}
	}
	return nil
}
func (m *memory) NewestOptOut(context.Context, string) (room string, newest time.Time, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	err = apperrs.ErrNotFound
	over := map[string]bool{}
	for _, t := range m.t {
		over[t.RoomSID] = over[t.RoomSID] || t.EndReason == EndCallOver
	}
	for o, at := range m.out {
		if at.After(newest) && !over[o[0]] {
			room, newest, err = o[0], at, nil
		}
	}
	return room, newest, err
}
func (m *memory) OptedOut(_ context.Context, room string) (ids []string, _ error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for o := range m.out {
		if o[0] == room {
			ids = append(ids, o[1])
		}
	}
	return ids, nil
}

func (m *memory) said() map[string]int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := map[string]int{}
	for _, l := range m.lines {
		n[l.UserID]++
	}
	return n
}

// ear is the speech address: it records whose sound reached it, from the packets in the file.
type ear struct {
	mu    sync.Mutex
	heard map[string]int
	takes time.Duration
	err   error
	calls int
	key   string
	// refuses is a key it no longer takes.
	refuses string
	// stopped counts the requests called back before they were answered.
	stopped int
}

func (e *ear) Transcribe(ctx context.Context, s SpeechService, ogg []byte) (string, error) {
	e.mu.Lock()
	e.calls++
	e.key = s.Key
	for _, who := range []string{"alice", "bob", "carol"} {
		if strings.Contains(string(ogg), who) {
			e.heard[who]++
		}
	}
	err, takes := e.err, e.takes
	if s.Key != "" && s.Key == e.refuses {
		err = fmt.Errorf("%w: %w", errSpeechRefused, &modelservice.Failure{Status: http.StatusUnauthorized})
	}
	e.mu.Unlock()
	select {
	case <-ctx.Done():
		e.mu.Lock()
		e.stopped++
		e.mu.Unlock()
		return "", ctx.Err()
	case <-time.After(takes):
	}
	return "words", err
}

func (e *ear) asked() int { e.mu.Lock(); defer e.mu.Unlock(); return e.calls }

func (e *ear) of(who string) int { e.mu.Lock(); defer e.mu.Unlock(); return e.heard[who] }

// world answers every other seam: everyone but mallory reads the conversation; the meeting is alice's and bob's.
type world struct{ meeting string }

func (world) Reads(ctx context.Context, _ string) error {
	if actorID(ctx) == "mallory" {
		return apperrs.ErrNotFound
	}
	return nil
}
func (w world) OfCall(context.Context, string) (string, error) { return w.meeting, nil }
func (world) Open(ctx context.Context, _ string) (Meeting, error) {
	if id := actorID(ctx); id != "alice" && id != "bob" {
		return Meeting{}, apperrs.ErrNotFound
	}
	return Meeting{OrganiserID: "alice"}, nil
}
func (world) DisplayName(_ context.Context, id string) (string, error) { return id, nil }
func (world) IsInstanceOwner(_ context.Context, id string) (bool, error) {
	return id == "owner", nil
}

// mine is id at their own browser.
func mine(id string) identity.OwnDevice {
	return identitytest.OwnDevice(identity.WithActor(context.Background(), identity.Actor{ID: id, Session: true}))
}

// vault is a secrets manager that knows one key.
type vault struct{}

func (vault) Refresh(_ context.Context, stale string) (string, bool) {
	return "changed in the vault", stale == "from the vault"
}

func (vault) Read(_ context.Context, stored string) (string, error) {
	switch {
	case stored == "op://team/speech/key":
		return "from the vault", nil
	case strings.HasPrefix(stored, "op://"):
		return "", apperrs.ErrNotFound
	}
	return stored, nil
}
func (v vault) Value(ctx context.Context, stored string) (string, error) { return v.Read(ctx, stored) }

type rig struct {
	*Service
	room *room
	repo *memory
	ear  *ear
}

func newRig(meeting string) *rig {
	r := &rig{
		room: &room{people: map[string]string{"alice": "c-alice", "bob": "c-bob"}, hearing: map[string]bool{}},
		repo: &memory{st: SpeechService{Settings: modelservice.Settings{URL: "https://speech.example.com/v1", Model: "m"}}, t: map[string]Transcript{}, of: map[string]string{}, out: map[[2]string]time.Time{}},
		ear:  &ear{heard: map[string]int{}},
	}
	w := world{meeting: meeting}
	r.Service = NewService(Config{Repo: r.repo, Calls: r.room, Threads: w, Meetings: w, Users: w, Owners: w, Speech: r.ear, Secrets: vault{}, Log: slog.New(slog.DiscardHandler)})
	return r
}

func as(id string) context.Context {
	return identity.WithActor(context.Background(), identity.Actor{ID: id})
}

func (r *rig) start(t *testing.T, who string) string {
	t.Helper()
	st, err := r.Start(mine(who), "call")
	require.NoError(t, err)
	require.NotNil(t, st.Running)
	return st.Running.TranscriptID
}

func (r *rig) see(t *testing.T, id, who, connection string) {
	t.Helper()
	_, err := r.Seen(mine(who), "call", id, connection)
	require.NoError(t, err)
}

func (r *rig) stop(t *testing.T) {
	t.Helper()
	require.NoError(t, r.Stop(mine("alice"), "call"))
	wait(drainFor)
	synctest.Wait()
}

// Whoever has not said they see the notice is never heard, although LiveKit sends their sound; whoever has is heard
// from 15 seconds after, and a page that reconnects starts over.
func TestConsent_NothingIsSentBeforeTheNoticeWasSeenFor15Seconds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig("")
		r.room.leaky = true
		id := r.start(t, "alice")
		r.see(t, id, "alice", "c-alice")
		r.room.talk("alice")
		r.room.talk("bob")
		assert.Zero(t, r.ear.of("alice"), "inside the 15 seconds")
		time.Sleep(NoticeWait)
		r.room.talk("alice")
		r.room.talk("bob")
		assert.Equal(t, 1, r.ear.of("alice"))

		r.room.move("alice", "c-alice-2")
		r.room.talk("alice")
		assert.Equal(t, 1, r.ear.of("alice"), "a new page has shown no notice yet")
		r.see(t, id, "alice", "c-alice-2")
		r.room.talk("alice")
		assert.Equal(t, 1, r.ear.of("alice"), "nor waited 15 seconds")

		r.room.move("carol", "c-carol")
		time.Sleep(NoticeWait)
		r.room.talk("carol")
		assert.Zero(t, r.ear.of("carol"), "a late joiner who never saw it")
		assert.Zero(t, r.ear.of("bob"), "an old page or the phone")

		r.stop(t)
		got, err := r.Read(as("bob"), id, paging.Window{})
		require.NoError(t, err)
		assert.Equal(t, 2, got.LeftOut, "bob and carol, unnamed")
		assert.Equal(t, map[string]int{"alice": 1}, r.repo.said())
		assert.True(t, r.room.closed)
		assert.Equal(t, []string{TopicNotesReady}, r.repo.events)
	})
}

// Opting out holds from the click: what is held, being sent, already written and said later is gone, also once notes are
// switched off and on again in the same call.
func TestConsent_OptingOutTakesBackEverythingAndHoldsForTheCall(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig("")
		r.room.leaky = true
		id := r.start(t, "alice")
		r.see(t, id, "alice", "c-alice")
		r.see(t, id, "bob", "c-bob")
		time.Sleep(NoticeWait + time.Second)
		r.room.talk("bob")
		require.Equal(t, 1, r.repo.said()["bob"])
		r.ear.takes = 5 * time.Second
		r.room.talk("bob")
		require.Equal(t, 2, r.ear.of("bob"), "on its way")

		st, err := r.OptOut(mine("bob"), "call")
		require.NoError(t, err)
		assert.Equal(t, StandingLeftOut, st.Running.Standing)
		time.Sleep(10 * time.Second)
		r.room.talk("bob")
		r.see(t, id, "bob", "c-bob")
		time.Sleep(NoticeWait + time.Second)
		r.room.talk("bob")
		assert.Equal(t, 2, r.ear.of("bob"))
		assert.Zero(t, r.repo.said()["bob"])
		r.stop(t)

		again := r.start(t, "alice")
		r.see(t, again, "bob", "c-bob")
		time.Sleep(NoticeWait + time.Second)
		r.room.talk("bob")
		assert.Equal(t, 2, r.ear.of("bob"), "the same call")
		r.stop(t)
		assert.Equal(t, 0, r.repo.t[id].Missed, "a taken-back stretch is no failure")
	})
}

// An opt-out reaches speech still being sent after notes ended, and a click that crossed their end counts.
func TestConsent_OptingOutReachesNotesThatJustEnded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig("")
		id := r.start(t, "alice")
		r.see(t, id, "bob", "c-bob")
		wait(NoticeWait + time.Second)
		r.ear.takes = 20 * time.Second
		r.room.talk("bob")
		require.NoError(t, r.Stop(mine("alice"), "call"))
		again := r.start(t, "alice")
		_, err := r.OptOut(mine("bob"), "call")
		require.NoError(t, err)
		synctest.Wait()
		assert.Equal(t, 1, r.ear.stopped, "the request on its way is called back")
		r.stop(t)
		assert.Zero(t, r.repo.said()["bob"])
		assert.Zero(t, r.repo.t[id].Missed)
		assert.Equal(t, []int{2, 2}, []int{r.repo.t[id].LeftOut, r.repo.t[again].LeftOut}, "with alice, whose page never said so")

		r.repo.out = map[[2]string]time.Time{}
		_, err = r.OptOut(mine("bob"), "call")
		require.NoError(t, err)
		assert.NotZero(t, r.repo.out[[2]string{"RM_1", "bob"}], "just after the notes ended")
		wait(lateOptOut)
		_, err = r.OptOut(mine("bob"), "call")
		require.ErrorIs(t, err, apperrs.ErrConflict)
	})
}

// A note taker that loses the call says so instead of calling it over, and what was cut short counts as missing.
func TestEnd_ALostConnectionIsNotTheCallsEnd(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig("")
		id := r.start(t, "alice")
		r.see(t, id, "alice", "c-alice")
		r.see(t, id, "bob", "c-bob")
		wait(NoticeWait + time.Second)
		r.room.ev.Sound("c-alice", notetaker.Packet{Seq: 1, Opus: []byte("alice speaks")})
		r.room.ev.Away()
		r.room.ev.People()
		assert.NotNil(t, r.session("call"), "back again")
		r.ear.takes = 10 * drainFor
		r.room.talk("alice")
		r.room.ev.Gone(false)
		wait(2 * drainFor)
		synctest.Wait()
		assert.Equal(t, EndConnection, r.repo.t[id].EndReason)
		assert.Equal(t, 2, r.repo.t[id].Missed, "alice cut off as it went away, not bob who was silent, and what never came back")
	})
}

// A LiveKit server that restarts has the call go on in another room, which nobody is in yet as the seat gets there.
func TestConsent_OptingOutHoldsWhenLiveKitComesBackWithAnotherRoom(t *testing.T) {
	for name, lose := range map[string]func(*rig){
		"the seat came back to it": func(r *rig) {
			r.room.people = map[string]string{}
			r.room.sid = "RM_2"
			r.room.ev.People()
		},
		"the seat was lost for good": func(r *rig) {
			r.room.ev.Gone(false)
			r.room.sid = "RM_2"
		},
		"the seat came back to it empty and under its old id, and it was closed": func(r *rig) {
			r.room.people, r.room.lost = map[string]string{}, true
			r.room.ev.People()
			r.room.sid = "RM_2"
		},
		"everyone was sent out before the seat": func(r *rig) {
			r.room.move("alice", "")
			r.room.move("bob", "")
			wait(time.Second)
			r.room.lost = true
			r.room.ev.Away()
			wait(2 * emptyFor)
			r.room.ev.Gone(false)
			r.room.sid = "RM_2"
		},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := newRig("")
				r.room.leaky = true
				first := r.start(t, "alice")
				r.see(t, first, "alice", "c-alice")
				wait(NoticeWait + time.Second)
				r.room.talk("alice")
				_, err := r.OptOut(mine("bob"), "call")
				require.NoError(t, err)

				lose(r)
				synctest.Wait()
				assert.Equal(t, EndConnection, r.repo.t[first].EndReason, "not the end of the call")

				r.room.people = map[string]string{"alice": "c-alice-2", "bob": "c-bob-2"}
				second := r.start(t, "alice")
				st, err := r.State(as("bob"), "call", "c-bob-2")
				require.NoError(t, err)
				assert.Equal(t, StandingLeftOut, st.Running.Standing)
				r.see(t, second, "bob", "c-bob-2")
				wait(NoticeWait + time.Second)
				r.room.talk("bob")
				assert.Zero(t, r.ear.of("bob"), "left out before the restart")

				require.Equal(t, 1, r.repo.said()["alice"])
				_, err = r.OptOut(mine("alice"), "call")
				require.NoError(t, err)
				assert.Zero(t, r.repo.said()["alice"], "what was written before the restart goes as well")
				r.stop(t)
			})
		})
	}
}

func TestConsent_OptingOutOutlivesTheTranscriptItWasMadeIn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig("")
		id := r.start(t, "alice")
		_, err := r.OptOut(mine("bob"), "call")
		require.NoError(t, err)
		wait(2 * lateOptOut)
		r.room.ev.Gone(false)
		synctest.Wait()
		require.NoError(t, r.Delete(mine("alice"), id))
		r.room.sid = "RM_2"
		r.start(t, "alice")
		st, err := r.State(as("bob"), "call", "c-bob")
		require.NoError(t, err)
		assert.Equal(t, StandingLeftOut, st.Running.Standing)
		r.stop(t)
	})
}

func TestConsent_OptingOutEndsWithTheCall(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig("")
		first := r.start(t, "alice")
		_, err := r.OptOut(mine("bob"), "call")
		require.NoError(t, err)
		r.room.ev.Gone(true)
		wait(drainFor)
		r.room.sid = "RM_2"
		r.start(t, "alice")
		st, err := r.State(as("bob"), "call", "c-bob")
		require.NoError(t, err)
		assert.Equal(t, StandingUnseen, st.Running.Standing)
		require.NoError(t, r.Stop(mine("alice"), "call"))
		r.start(t, "alice")
		st, err = r.State(as("bob"), "call", "c-bob")
		require.NoError(t, err)
		assert.Equal(t, StandingUnseen, st.Running.Standing, "the next call's notes switched off and on")
		assert.Equal(t, "RM_1", r.repo.t[first].RoomSID, "the call that was over keeps its own room")
		r.stop(t)
	})
}

func TestStart_AnAddressChangedWhileJoiningLeavesNoSeatBehind(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig("")
		r.room.joining = func() { r.stopAll(EndSettings) }
		_, err := r.Start(mine("alice"), "call")
		require.ErrorIs(t, err, apperrs.ErrConflict)
		assert.True(t, r.room.closed)
		assert.Empty(t, r.sessions())
	})
}

func TestStart_TwoPeopleAtOnceShareOneTranscript(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig("")
		id := r.start(t, "alice")
		assert.Equal(t, id, r.start(t, "bob"))
		assert.Len(t, r.repo.t, 1)
		r.stop(t)
	})
}

func TestStart_Refusals(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig("")
		_, err := r.Start(mine("carol"), "call")
		require.ErrorIs(t, err, apperrs.ErrInvalid, "not in the call")
		assert.True(t, r.room.closed)
		_, err = r.Start(mine("mallory"), "call")
		require.ErrorIs(t, err, apperrs.ErrNotFound)
		r.repo.st = SpeechService{}
		_, err = r.Start(mine("alice"), "call")
		require.ErrorIs(t, err, apperrs.ErrInvalid, "no address")
		assert.Empty(t, r.repo.t)
		st, err := r.State(as("alice"), "call", "")
		require.NoError(t, err)
		assert.Equal(t, State{}, st)
	})
}

// A dead address ends the notes instead of being sent a whole call, and the call's end ends them too.
func TestEnd_AnAddressThatFailsAndACallThatEmpties(t *testing.T) {
	for _, tc := range []struct {
		name  string
		err   error
		talks int
		calls int
	}{
		{"refuses", errSpeechRefused, 1, 1},
		{"is away", apperrs.Retryable(errors.New("503")), failuresEnd, 2 * failuresEnd},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := newRig("")
				id := r.start(t, "alice")
				r.see(t, id, "alice", "c-alice")
				time.Sleep(NoticeWait + time.Second)
				r.ear.err = tc.err
				for range tc.talks {
					r.room.talk("alice")
					time.Sleep(2 * retryAfter)
				}
				synctest.Wait()
				assert.Equal(t, tc.calls, r.ear.calls)
				assert.Equal(t, EndSpeech, r.repo.t[id].EndReason)
				assert.Equal(t, tc.talks, r.repo.t[id].Missed)
				assert.Empty(t, r.sessions(), "no sound is held after it")
			})
		})
	}
	synctest.Test(t, func(t *testing.T) {
		r := newRig("")
		id := r.start(t, "alice")
		r.room.move("alice", "")
		r.room.move("bob", "")
		wait(emptyFor / 2)
		r.room.move("bob", "c-bob-2")
		wait(emptyFor)
		assert.Nil(t, r.repo.t[id].EndedAt, "bob came back")
		r.room.move("bob", "")
		wait(emptyFor)
		synctest.Wait()
		assert.Equal(t, EndCallOver, r.repo.t[id].EndReason)
	})
}

func TestRead_AMeetingsTranscriptIsItsPeoplesAlone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig("meeting-1")
		id := r.start(t, "bob")
		r.stop(t)
		for who, want := range map[string]error{"alice": nil, "bob": nil, "carol": apperrs.ErrNotFound, "owner": apperrs.ErrNotFound, "mallory": apperrs.ErrNotFound} {
			_, err := r.Read(as(who), id, paging.Window{})
			require.ErrorIs(t, err, want, who)
			_, _, err = r.List(as(who), "", "meeting-1", paging.Window{})
			if want != nil {
				require.ErrorIs(t, err, want, who)
				require.ErrorIs(t, r.Delete(mine(who), id), want, who)
			}
		}
		require.NoError(t, r.Delete(mine("alice"), id), "the organiser")
	})
	synctest.Test(t, func(t *testing.T) {
		r := newRig("")
		id := r.start(t, "alice")
		require.ErrorIs(t, r.Delete(mine("bob"), id), apperrs.ErrForbidden)
		require.NoError(t, r.Delete(mine("owner"), id))
		synctest.Wait()
		assert.Empty(t, r.sessions(), "deleting ends the notes that write it")
	})
}

func TestSpeechSetting_IsTheOwnersAndSavedOnlyOnceItAnswers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := newRig("")
		owner := mine("owner")
		at := func(url, key string) modelservice.Patch {
			model := "whisper-1"
			return modelservice.Patch{URL: &url, Model: &model, Key: &key}
		}
		_, err := r.SetSpeech(mine("alice"), at("https://evil.example.com", ""))
		require.ErrorIs(t, err, apperrs.ErrForbidden)
		_, err = r.TestSpeech(mine("alice"), at("https://evil.example.com", ""))
		require.ErrorIs(t, err, apperrs.ErrForbidden)
		_, err = r.Speech(as("alice"))
		require.ErrorIs(t, err, apperrs.ErrForbidden)
		assert.Zero(t, r.ear.calls)

		id := r.start(t, "alice")
		r.ear.err = errSpeechRefused
		_, err = r.SetSpeech(owner, at("https://other.example.com/v1", ""))
		require.ErrorIs(t, err, apperrs.ErrInvalid)
		r.ear.err = nil
		_, err = r.SetSpeech(owner, at("https://other.example.com/v1", "op://team/gone/key"))
		require.ErrorIs(t, err, apperrs.ErrInvalid)
		assert.Equal(t, "https://speech.example.com/v1", r.repo.st.URL)
		assert.Nil(t, r.repo.t[id].EndedAt, "nothing was saved, so notes go on")

		v, err := r.SetSpeech(owner, at("https://other.example.com/v1", "op://team/speech/key"))
		require.NoError(t, err)
		assert.Equal(t, SpeechView{URL: "https://other.example.com/v1", Model: "whisper-1", KeySet: true}, v)
		assert.Equal(t, "from the vault", r.ear.key)
		assert.Equal(t, "op://team/speech/key", r.repo.st.Key, "the reference is kept, not what it stands for")
		synctest.Wait()
		assert.Equal(t, EndSettings, r.repo.t[id].EndReason, "the notice named the old address")

		id = r.start(t, "alice")
		r.see(t, id, "alice", "c-alice")
		wait(NoticeWait + time.Second)
		r.ear.key = ""
		r.room.talk("alice")
		assert.Equal(t, "from the vault", r.ear.key)
		r.ear.refuses = "from the vault"
		r.room.talk("alice")
		assert.Equal(t, "changed in the vault", r.ear.key)
		assert.Equal(t, 2, r.repo.said()["alice"])
		r.stop(t)
		require.NoError(t, r.RemoveSpeech(owner))
		assert.False(t, r.repo.st.Set())
	})
}

// manager is a secrets manager whose one key changed since it was last read, and which answers the second read once it is let go.
type manager struct {
	secretref.Source
	keys []string
	let  chan struct{}
}

func (m *manager) Registry() secretref.Registry { return secretref.NewRegistry(m) }
func (m *manager) Scheme() string               { return "op" }
func (m *manager) ResolveAll(context.Context, []string) ([]secretref.Result, error) {
	key := m.keys[0]
	if key == "new" {
		<-m.let
	}
	m.keys = m.keys[1:]
	return []secretref.Result{{Value: key}}, nil
}

func TestSpeech_AChangedKeyIsFoundByEveryStretchOnItsWay(t *testing.T) {
	r := newRig("")
	r.ear.refuses = "old"
	m := &manager{keys: []string{"old", "new"}, let: make(chan struct{})}
	r.secrets = secretref.NewCache(m, nil)
	st := SpeechService{Settings: modelservice.Settings{Key: "op://team/speech/key"}}
	_, err := r.secrets.Value(t.Context(), st.Key)
	require.NoError(t, err)
	errs := make(chan error)
	for range 3 {
		go func() { _, err := r.hear(context.Background(), st, []byte("OggS")); errs <- err }()
	}
	require.Eventually(t, func() bool { return r.ear.asked() == 3 }, time.Second, time.Millisecond)
	close(m.let)
	for range 3 {
		assert.NoError(t, <-errs)
	}
}

func TestSpeechSetting_RemovingItWaitsForASaveStillTesting(t *testing.T) {
	r := newRig("")
	r.ear.takes = 100 * time.Millisecond
	url, saved := "https://other.example.com/v1", make(chan error)
	go func() {
		_, err := r.SetSpeech(mine("owner"), modelservice.Patch{URL: &url})
		saved <- err
	}()
	require.Eventually(t, func() bool { return r.ear.asked() > 0 }, time.Second, time.Millisecond)
	removed := make(chan error)
	go func() { removed <- r.RemoveSpeech(mine("owner")) }()
	require.NoError(t, <-saved)
	require.NoError(t, <-removed)
	assert.False(t, r.repo.st.Set())
}

func TestSpeechClient_SendsTheOpenAIFormatAndNeverQuotesAnAnswer(t *testing.T) {
	status, body := http.StatusOK, `{"text":" Hello\u202e there "}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/v1/audio/transcriptions", r.URL.Path)
		assert.Equal(t, "Bearer k", r.Header.Get("Authorization"))
		_, h, err := r.FormFile("file")
		assert.NoError(t, err)
		assert.Equal(t, "speech.ogg", h.Filename)
		assert.Equal(t, "m", r.FormValue("model"))
		w.WriteHeader(status)
		_, err = w.Write([]byte(body))
		assert.NoError(t, err)
	}))
	defer srv.Close()
	call := func(url string) (string, error) {
		return NewSpeechClient().Transcribe(context.Background(), SpeechService{Settings: modelservice.Settings{URL: url + "/v1", Model: "m", Key: "k"}}, []byte("OggS"))
	}
	text, err := call(srv.URL)
	require.NoError(t, err)
	assert.Equal(t, "Hello there", strings.TrimSpace(text))

	body = `{"error":{"message":"alice said something"}}`
	for code, want := range map[int]error{200: nil, 302: errSpeechRefused, 401: errSpeechRefused, 429: apperrs.ErrRetryable, 500: apperrs.ErrRetryable, 400: nil} {
		status = code
		_, err = call(srv.URL)
		require.Error(t, err, code)
		assert.NotContains(t, err.Error(), "alice")
		assert.Equal(t, errors.Is(want, errSpeechRefused), errors.Is(err, errSpeechRefused), code)
		assert.Equal(t, errors.Is(want, apperrs.ErrRetryable), errors.Is(err, apperrs.ErrRetryable), code)
	}
	srv.Close()
	_, err = call(srv.URL)
	require.ErrorIs(t, err, apperrs.ErrRetryable, "nobody answers")
}
