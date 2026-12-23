package searchindex

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/otal-labs/nexul/internal/platform/meaning"
	"github.com/otal-labs/nexul/internal/platform/modelservice"
	"github.com/otal-labs/nexul/internal/platform/wake"
)

const (
	// minPause keeps a fill to a few requests a second, however fast the service answers.
	minPause = 200 * time.Millisecond
	// firstRetry and lastRetry bound the wait after a failure, which doubles in between.
	firstRetry = 5 * time.Second
	lastRetry  = 5 * time.Minute
	// frameEvery is how often a fill tells open settings pages how far it is.
	frameEvery = 5 * time.Second
)

// progress is what the indexer remembers between passes; only its loop touches it.
type progress struct {
	fails    int
	reported time.Time
	// told is the state the last frame gave, so an edit or two while ready sends none.
	told string
	// generation is the setting told is about; a new one starts filling.
	generation string
}

// Run sends every text that waits until ctx ends. Idle, it sleeps until committed says a commit touched the queue, or a
// search found the address away.
func (s *Service) Run(ctx context.Context, committed func() <-chan struct{}) {
	for ctx.Err() == nil {
		saved, commit := s.saved.Next(), committed()
		wait := s.pass(ctx)
		if wait < 0 {
			select {
			case <-ctx.Done():
			case <-commit:
			case <-saved:
			}
			continue
		}
		// A commit cuts no pause short: the pause is the pacing, or the wait of an address that failed.
		wake.Sleep(ctx, wait, saved)
	}
}

// pass sends one batch and returns the wait before the next; negative means until something is queued.
func (s *Service) pass(ctx context.Context) time.Duration {
	st, err := s.cfg.Repo.Settings(ctx)
	if err != nil {
		return s.retry(ctx, err)
	}
	if !st.On() || st.KeyLost {
		return -1
	}
	if st.Generation != s.idx.generation {
		s.idx = progress{told: StateFilling, generation: st.Generation}
	}
	c, err := s.cfg.Repo.Counts(ctx)
	if err != nil {
		return s.retry(ctx, err)
	}
	items, err := s.cfg.Repo.Due(ctx, s.now(), c.full(), batchItems)
	if err != nil {
		return s.retry(ctx, err)
	}
	// With nothing to send, an address that failed is still asked, or it would read as failing until the next edit.
	if doubted := s.doubted.Swap(false) || st.Problem != ""; len(items) == 0 && !doubted {
		s.report(ctx)
		return s.untilDue(ctx, c.full())
	}
	start := s.now()
	if err := s.send(ctx, st, c.fitted(items)); err != nil {
		return s.failed(ctx, st, err)
	}
	s.idx.fails = 0
	if st.Problem != "" {
		if _, err := s.cfg.Repo.SetProblem(ctx, st.Generation, ""); err != nil {
			return s.retry(ctx, err)
		}
	}
	s.report(ctx)
	// Resting as long as the batch took leaves an own service half its time for searches.
	return max(minPause, s.now().Sub(start))
}

func (s *Service) untilDue(ctx context.Context, full bool) time.Duration {
	at, ok, err := s.cfg.Repo.NextDue(ctx, full)
	if err != nil {
		return s.retry(ctx, err)
	}
	if !ok {
		return -1
	}
	return max(minPause, at.Sub(s.now()))
}

// send makes and stores the vectors of items. When the service turns the batch's text down, each goes alone, and one it
// still turns down is set aside, unless the service turns down everything. Without items it asks whether the address answers.
func (s *Service) send(ctx context.Context, st Settings, items []Item) error {
	if len(items) == 0 {
		_, err := s.vectorOf(ctx, st, probeText)
		return err
	}
	service, err := s.resolved(ctx, st)
	if err != nil {
		return err
	}
	err = s.vectors(ctx, st, service, items)
	if err == nil {
		return s.cfg.Repo.Store(ctx, st.Generation, items)
	}
	if !textRefused(err) {
		return err
	}
	if len(items) == 1 {
		if _, probe := s.vectorOf(ctx, st, probeText); probe != nil {
			return probe
		}
		return s.cfg.Repo.Refuse(ctx, st.Generation, items[0], err.Error())
	}
	for i := range items {
		if err := s.send(ctx, st, items[i:i+1]); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) vectors(ctx context.Context, st Settings, service modelservice.Settings, items []Item) error {
	var texts []string
	for i := range items {
		parts := items[i].texts()
		items[i].Parts, items[i].Vectors = len(parts), nil
		texts = append(texts, parts...)
	}
	got := make([][]float32, 0, len(texts))
	for call := range slices.Chunk(texts, callTexts) {
		answer, err := s.embed(ctx, service, call)
		if err != nil {
			return err
		}
		got = append(got, answer...)
	}
	for i := range items {
		for _, e := range got[:items[i].Parts] {
			if len(e) != st.Dims {
				return fmt.Errorf("the model now answers with %d numbers where it answered with %d; save the setting again to start over", len(e), st.Dims)
			}
			v, err := meaning.Pack(e)
			if err != nil {
				return err
			}
			items[i].Vectors = append(items[i].Vectors, v...)
		}
		got = got[items[i].Parts:]
	}
	return nil
}

// failed records why the address failed and returns how long to leave it alone.
func (s *Service) failed(ctx context.Context, st Settings, cause error) time.Duration {
	if ctx.Err() != nil {
		return 0
	}
	fresh, err := s.cfg.Repo.SetProblem(ctx, st.Generation, cause.Error())
	if err != nil {
		return s.retry(ctx, err)
	}
	if fresh {
		s.cfg.Log.Warn("search by meaning is waiting for its address", "error", cause)
		s.report(ctx)
	}
	wait := s.backoff()
	var f *modelservice.Failure
	if errors.As(cause, &f) {
		wait = max(wait, f.RetryAfter)
	}
	return wait
}

// retry waits after Nexul's own database failed; there is no row to record it on.
func (s *Service) retry(ctx context.Context, err error) time.Duration {
	if ctx.Err() == nil {
		s.cfg.Log.Warn("search by meaning could not read or write its index", "error", err)
	}
	return s.backoff()
}

func (s *Service) backoff() time.Duration {
	wait := min(firstRetry<<min(s.idx.fails, 10), lastRetry)
	s.idx.fails++
	return wait
}

// report tells open settings pages where the index stands: at each change of state, and every few seconds of a fill.
func (s *Service) report(ctx context.Context) {
	v, err := s.view(ctx)
	if err != nil {
		return
	}
	filling := v.State == StateFilling
	if filling && v.Waiting <= batchItems && s.idx.told != StateFilling {
		return
	}
	if v.State == s.idx.told && (!filling || s.now().Sub(s.idx.reported) < frameEvery) {
		return
	}
	if err := s.cfg.Repo.Emit(ctx, changed(ChangedEvent{State: v.State})); err != nil {
		return
	}
	s.idx.told, s.idx.reported = v.State, s.now()
}
