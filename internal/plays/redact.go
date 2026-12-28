package plays

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sync"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/redact"
)

// redactedTrails hides personal access tokens in every trail and run event before they are saved, whichever turn wrote them.
type redactedTrails struct {
	TrailRepo
	steps *maskedSteps
}

func newRedactedTrails(repo TrailRepo) redactedTrails {
	return redactedTrails{TrailRepo: repo, steps: &maskedSteps{runs: map[string]maskedRun{}}}
}

func (r redactedTrails) CreateTrail(ctx context.Context, t *Trail, evts ...eventbus.OutboxEvent) error {
	saved, evts, err := r.redactTrail(t, evts)
	if err != nil {
		return err
	}
	if err := r.TrailRepo.CreateTrail(ctx, saved, evts...); err != nil {
		r.steps.drop(t.ID)
		return err
	}
	return nil
}

func (r redactedTrails) UpdateTrail(ctx context.Context, t *Trail, evts ...eventbus.OutboxEvent) error {
	saved, evts, err := r.redactTrail(t, evts)
	if err != nil {
		return err
	}
	return r.TrailRepo.UpdateTrail(ctx, saved, evts...)
}

// redactTrail returns redacted copies only where a token was found, leaving the caller's trail as the live run knows it.
func (r redactedTrails) redactTrail(t *Trail, evts []eventbus.OutboxEvent) (*Trail, []eventbus.OutboxEvent, error) {
	out := make([]eventbus.OutboxEvent, 0, len(evts))
	for _, e := range evts {
		payload, found, err := redact.JSON(e.Payload)
		if err != nil {
			return nil, nil, err
		}
		if found {
			e.Payload = payload
		}
		out = append(out, e)
	}
	steps, stepFound, err := r.steps.of(t)
	if err != nil {
		return nil, nil, err
	}
	rest := *t
	rest.Activity = nil
	raw, found, err := redact.JSON(&rest)
	if err != nil {
		return nil, nil, err
	}
	if !found && !stepFound {
		return t, out, nil
	}
	if !found {
		rest.Activity = steps
		return &rest, out, nil
	}
	var saved Trail
	if err := json.Unmarshal(raw, &saved); err != nil {
		return nil, nil, fmt.Errorf("unmarshal redacted trail %s: %w", t.ID, err)
	}
	saved.Activity = steps
	// What JSON leaves out holds no text of the run, and the save needs it.
	saved.HarnessProjectID, saved.Worktree, saved.RoomFor, saved.RefuseStranger = t.HarnessProjectID, t.Worktree, t.RoomFor, t.RefuseStranger
	saved.HeldTo, saved.Turns = t.HeldTo, t.Turns
	return &saved, out, nil
}

// maskedSteps keeps the masked steps of the runs going on, since a run saves all of its steps again on each new one.
type maskedSteps struct {
	mu   sync.Mutex
	runs map[string]maskedRun
}

// maskedRun is a run's steps as they came and as they were masked, under one generation of the known secrets.
type maskedRun struct {
	generation uint64
	from, to   []ActivityEntry
}

// of returns t's steps masked and whether any held a secret, masking only those that are new or changed since t's last
// save, or all of them once another secret is known. Only a run that is going keeps them: one that waits on a person may
// wait for good, and its next save masks its steps anew.
func (m *maskedSteps) of(t *Trail) (steps []ActivityEntry, found bool, err error) {
	// The generation is read before anything is masked, so a secret learned meanwhile has the next save mask it all again.
	run := maskedRun{generation: redact.Generation(), from: slices.Clone(t.Activity), to: make([]ActivityEntry, len(t.Activity))}
	m.mu.Lock()
	last := m.runs[t.ID]
	m.mu.Unlock()
	if last.generation != run.generation {
		last = maskedRun{}
	}
	// A run at its cap has lost its oldest steps, so what is left sits further on in the last save.
	lost := 0
	for lost < len(last.from) && len(run.from) > 0 && last.from[lost] != run.from[0] {
		lost++
	}
	for i, step := range run.from {
		if run.to[i], err = last.mask(i+lost, step); err != nil {
			return nil, false, err
		}
		found = found || run.to[i] != step
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.runs, t.ID)
	if t.State == TrailStarting || t.State == TrailRunning {
		m.runs[t.ID] = run
	}
	return run.to, found, nil
}

func (m *maskedSteps) drop(trailID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.runs, trailID)
}

// mask returns step masked: as it was at position at of the run's last save when it is the same one, else anew.
func (r maskedRun) mask(at int, step ActivityEntry) (ActivityEntry, error) {
	if at < len(r.from) && r.from[at] == step {
		return r.to[at], nil
	}
	return maskStep(step)
}

func maskStep(step ActivityEntry) (ActivityEntry, error) {
	raw, found, err := redact.JSON(step)
	if err != nil || !found {
		return step, err
	}
	var masked ActivityEntry
	if err := json.Unmarshal(raw, &masked); err != nil {
		return step, fmt.Errorf("unmarshal a redacted step: %w", err)
	}
	return masked, nil
}

// redactedAnswers masks an interview round before it is saved, since it is copied from the run's question and answer.
type redactedAnswers struct {
	InterviewAnswers
}

func (r redactedAnswers) RecordRound(ctx context.Context, projectID, answeredBy string, followUps []FollowUp) error {
	raw, found, err := redact.JSON(followUps)
	if err != nil {
		return err
	}
	if found {
		if err := json.Unmarshal(raw, &followUps); err != nil {
			return fmt.Errorf("unmarshal redacted round: %w", err)
		}
	}
	return r.InterviewAnswers.RecordRound(ctx, projectID, answeredBy, followUps)
}

// redactedThreads hides personal access tokens in the run's thread messages before chat saves them.
type redactedThreads struct {
	Threads
}

func (r redactedThreads) PostMessage(ctx context.Context, conversationID, authorID, body string) (string, error) {
	return r.Threads.PostMessage(ctx, conversationID, authorID, redact.Tokens(body))
}

func (r redactedThreads) PostSteerMessage(ctx context.Context, conversationID, authorID, body string) error {
	return r.Threads.PostSteerMessage(ctx, conversationID, authorID, redact.Tokens(body))
}

func (r redactedThreads) PostSystemMessage(ctx context.Context, conversationID, viaUserID, body string) error {
	return r.Threads.PostSystemMessage(ctx, conversationID, viaUserID, redact.Tokens(body))
}
