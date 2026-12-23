package searchindex

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/meaning"
	"github.com/otal-labs/nexul/internal/platform/modelservice"
	"github.com/otal-labs/nexul/internal/platform/redact"
)

const (
	// quickWait is the most a search waits for its own vector when nothing says the address is slow.
	quickWait = time.Second
	// patientWait is the most a search waits whose word matches are on the screen already.
	patientWait = 5 * time.Second
	// downFor is how long after a failure no search asks the address.
	downFor = 30 * time.Second
	// maxAsking bounds the searches waiting on the address at once; more are answered by their words.
	maxAsking = 8
	// keptQueries is how many searches' vectors stay in memory, for the next page and the next person.
	keptQueries = 256
	queryRunes  = 300
)

// ticketKey is a search for one ticket by its key, which has no meaning to look up.
var ticketKey = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]{1,4}-\d+$`)

// asked is what searches know about the address: vectors it gave, calls still out, and whether waiting on it is worth it.
type asked struct {
	mu   sync.Mutex
	kept map[string]*meaning.Query
	out  map[string]*asking
	// slow is set by a search that waited in vain and cleared by a quick answer, so one search pays for a slow address.
	slow bool
	down time.Time
}

// asking is one call other searches for the same text wait on too.
type asking struct {
	done  chan struct{}
	query *meaning.Query
}

func newAsked() asked {
	return asked{kept: map[string]*meaning.Query{}, out: map[string]*asking{}}
}

// Near returns what to compare stored vectors with for a search, nil to answer by words alone: search by meaning is off,
// the address is down, or it did not answer within patience. later says a patient search could still add matches.
func (s *Service) Near(ctx context.Context, text string, patience meaning.Patience) (near *meaning.Query, later bool) {
	until := s.now().Add(waitOf(patience))
	text = searched(text)
	if text == "" {
		return nil, false
	}
	st, err := s.cfg.Repo.Settings(ctx)
	if err != nil || !st.On() || st.KeyLost {
		return nil, false
	}
	a, slow := s.ask(st, text)
	if a == nil {
		return nil, false
	}
	if patience == meaning.Later {
		return nil, true
	}
	select {
	case <-a.done:
		return a.near(until), false
	default:
	}
	if slow && patience == meaning.Quick {
		return nil, true
	}
	return s.await(ctx, a, patience, until)
}

func waitOf(patience meaning.Patience) time.Duration {
	if patience == meaning.Patient {
		return patientWait
	}
	return quickWait
}

// near is the answered call's vector for one search, which waits for a turn to compare it until until.
func (a *asking) near(until time.Time) *meaning.Query {
	if a.query == nil {
		return nil
	}
	return &meaning.Query{Generation: a.query.Generation, Vector: a.query.Vector, Until: until}
}

// await gives the call as long as patience has.
func (s *Service) await(ctx context.Context, a *asking, patience meaning.Patience, until time.Time) (near *meaning.Query, later bool) {
	timer := time.NewTimer(until.Sub(s.now()))
	defer timer.Stop()
	select {
	case <-a.done:
		return a.near(until), false
	case <-ctx.Done():
		return nil, false
	case <-timer.C:
	}
	if patience == meaning.Patient {
		return nil, false
	}
	s.asked.mu.Lock()
	defer s.asked.mu.Unlock()
	s.asked.slow = true
	return nil, true
}

// ask returns the call for text, already done when its vector is kept, starting one when nobody has; nil while the
// address is down or has too many calls out.
func (s *Service) ask(st Settings, text string) (a *asking, slow bool) {
	q := &s.asked
	key := st.Generation + "\x00" + text
	q.mu.Lock()
	defer q.mu.Unlock()
	if kept := q.kept[key]; kept != nil {
		done := make(chan struct{})
		close(done)
		return &asking{done: done, query: kept}, q.slow
	}
	if a := q.out[key]; a != nil {
		return a, q.slow
	}
	if s.now().Before(q.down) || len(q.out) >= maxAsking {
		return nil, q.slow
	}
	a = &asking{done: make(chan struct{})}
	q.out[key] = a
	logging.Go(s.cfg.Log, "search by meaning query", func() { s.answer(st, key, text, a) })
	return a, q.slow
}

// answer outlives the search that asked, so a slow address still answers the next search for the same text.
func (s *Service) answer(st Settings, key, text string, a *asking) {
	defer close(a.done)
	start := s.now()
	query, err := s.vectorOf(st, text)
	q := &s.asked
	q.mu.Lock()
	defer q.mu.Unlock()
	delete(q.out, key)
	if err != nil {
		var f *modelservice.Failure
		if !errors.As(err, &f) || !f.TextRefused() {
			q.down = s.now().Add(downFor)
		}
		return
	}
	if len(q.kept) >= keptQueries {
		clear(q.kept)
	}
	q.kept[key], a.query, q.slow = query, query, s.now().Sub(start) > quickWait
}

func (s *Service) vectorOf(st Settings, text string) (*meaning.Query, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	service, err := s.resolved(ctx, st)
	if err != nil {
		return nil, err
	}
	got, err := s.embed(ctx, service, []string{text})
	if err != nil {
		return nil, err
	}
	v, err := meaning.Pack(got[0])
	if err != nil {
		return nil, err
	}
	return &meaning.Query{Generation: st.Generation, Vector: v}, nil
}

// searched is the text a search sends, its secrets masked, empty when it holds nothing to look up by meaning.
func searched(text string) string {
	text, _ = redact.Secrets(text)
	text = strings.Join(strings.Fields(text), " ")
	letters := 0
	for _, r := range text {
		if unicode.IsLetter(r) {
			letters++
		}
	}
	if letters < 3 || ticketKey.MatchString(text) {
		return ""
	}
	runes := []rune(text)
	return string(runes[:min(len(runes), queryRunes)])
}
