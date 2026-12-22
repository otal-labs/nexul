package t3clientv2

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/otal-labs/nexul/internal/harness"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/t3rpc"
)

const (
	// The pause between two tries to reach a turn's thread.
	takeBackPause = time.Second
	takeBackMax   = 15 * time.Second
	// overtakenWithin is how long a prompt may still be on its way to a thread that has run others.
	overtakenWithin = 2 * time.Second
)

// TakeBack implements harness.Client: it waits on the thread for the run that carries the turn's message.
func (h *Harness) TakeBack(ctx context.Context, target harness.Target) (string, error) {
	if target.SessionID == "" || target.TurnID == "" {
		return "", fmt.Errorf("%w: no turn to take back", apperrs.ErrInvalid)
	}
	t := &turn{h: h, target: target, threadID: target.SessionID, messageID: nexulMessagePrefix + target.TurnID}
	defer t.close()
	for pause := takeBackPause; ; pause = min(2*pause, takeBackMax) {
		marker, err := t.stopOwn(ctx)
		if err == nil {
			return marker, nil
		}
		if errors.Is(err, harness.ErrSessionGone) {
			return "", err
		}
		select {
		case <-ctx.Done():
			return "", fmt.Errorf("take back the T3 turn: %w", err)
		case <-time.After(pause):
		}
	}
}

// stopOwn waits for the message's own run, stops that one and no other, and stays until T3 has it over, so nobody takes
// its last moments for news.
func (t *turn) stopOwn(ctx context.Context) (string, error) {
	src, err := t.open(ctx, 0)
	if err != nil {
		return "", err
	}
	defer src.Close()
	w := newWatch(t.messageID)
	if err := t.awaitOwn(ctx, src, w); err != nil {
		return "", err
	}
	if t.messageID != w.messageID {
		return t.stopOwn(ctx)
	}
	if !slices.Contains(liveRuns, w.run.Status) {
		return t.markerPast(w), nil
	}
	c, err := t.live(ctx)
	if err != nil {
		return "", err
	}
	p, err := readProjection(ctx, c, t.threadID)
	if err != nil {
		return "", err
	}
	err = stopRun(ctx, c, t.threadID, p.Runs, t.messageID, true)
	if err != nil && !errors.Is(err, errNothingToStop) {
		return "", err
	}
	bounded, cancel := context.WithTimeout(ctx, cancelWithin)
	defer cancel()
	if err := t.readUntil(bounded, src, w, func() bool { return terminal(w.run.Status) != nil }); err != nil {
		t.h.log().Warn("t3clientv2: a turn taken back was not seen to end", "thread", t.threadID, "error", err)
	}
	return t.markerPast(w), nil
}

// awaitOwn reads until the thread shows the message's own run; errNeverPrompted once it can't be on its way any more:
// soon on a thread that has run others, so the look never outlasts someone's own work there.
func (t *turn) awaitOwn(ctx context.Context, src source, w *watch) error {
	if err := t.readUntil(ctx, src, w, func() bool { return w.synced }); err != nil {
		return err
	}
	// Its latest words left no turn of their own: a question answered in T3 Code, or a steer. What still runs of the same
	// work is what they went to. OfUntil is read after the runs, so a turn the run went on with is never among them.
	wide := t.target.Of != "" && !closed(t.target.OfUntil) && !slices.Contains(liveRuns, w.run.Status)
	for _, r := range w.runs {
		if wide && slices.Contains(liveRuns, r.Status) && t.snapshot.workOf(r, t.target.Of) {
			t.messageID = r.UserMessageID
			return nil
		}
	}
	bounded, cancel := context.WithTimeout(ctx, t.arrivesWithin())
	defer cancel()
	err := t.readUntil(bounded, src, w, func() bool { return w.run.ID != "" || len(w.runs) > 0 })
	if err == nil && w.run.ID == "" {
		var overtaken context.CancelFunc
		bounded, overtaken = context.WithTimeout(bounded, overtakenWithin)
		defer overtaken()
		err = t.readUntil(bounded, src, w, func() bool { return w.run.ID != "" })
	}
	if err != nil && bounded.Err() != nil && ctx.Err() == nil {
		return errNeverPrompted
	}
	return err
}

// markerPast is the turn's run as the thread's seen marker, "" when the marker the target came with is past it already.
func (t *turn) markerPast(w *watch) string {
	if seen, ok := w.runs[t.target.Since]; ok && seen.Ordinal > w.run.Ordinal {
		return ""
	}
	return w.run.ID
}

// readUntil folds the thread's stream into w until done, errThreadGone once the thread is deleted.
func (t *turn) readUntil(ctx context.Context, src source, w *watch, done func() bool) error {
	for !done() {
		values, err := src.Next(ctx)
		var exit *t3rpc.ExitError
		// A thread launched with a worktree is there only once T3 got to it.
		if errors.As(err, &exit) && exit.Failed(missingThread) && !t.target.Worktree {
			return errThreadGone
		}
		if err != nil {
			return err
		}
		for _, raw := range values {
			item := decodeItem(t.h.log(), raw)
			if item.Kind == "snapshot" {
				t.snapshot = item.Projection
			}
			w.apply(item)
		}
		if w.thread.DeletedAt != nil {
			return errThreadGone
		}
	}
	return nil
}
