package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

// stackTeardownTimeout bounds one teardown; `docker compose down` waits up to ten seconds per container to stop it.
const stackTeardownTimeout = 2 * time.Minute

// handleStackDeleted is the service.deleted consumer: a deleted stack's deploy ends, and a managed stack's containers go
// with it. An unmanaged stack's were started by someone else, so they stay.
func (h *Handler) handleStackDeleted(ctx context.Context, ev eventbus.Event) error {
	var e StackDeletedEvent
	if err := json.Unmarshal(ev.Payload, &e); err != nil {
		return apperrs.Fatal(fmt.Errorf("parse %s: %w", TopicStackDeleted, err))
	}
	ran := h.cancelDeploysOf(ctx, e)
	if !e.Managed || e.Machine == "" {
		return nil
	}
	f := Frame{Type: FrameStackTeardown, StackSlug: e.Slug, Strategy: e.Strategy}
	if err := f.Validate(); err != nil {
		h.log.Warn("stack teardown skipped", "machine", e.Machine, "slug", e.Slug, "error", err)
		return nil
	}
	h.teardown(ctx, ran, e.Machine, f)
	return nil
}

// cancelDeploysOf ends the deleted stack's deploys the handler holds, before its teardown goes out, and returns the
// runner that was running one. A deploy under the same slug whose stack is still there belongs to a new stack.
func (h *Handler) cancelDeploysOf(ctx context.Context, e StackDeletedEvent) *runnerConn {
	h.mu.Lock()
	held := slices.Clone(h.pending)
	for _, c := range h.conns {
		if job := c.jobSnapshot(); job != nil {
			held = append(held, *job)
		}
	}
	h.mu.Unlock()
	var ran *runnerConn
	for _, req := range held {
		if req.StackSlug != e.Slug || req.Target != e.Machine {
			continue
		}
		if _, err := h.resolveEnv(ctx, req); h.cfg.Envs != nil && !errors.Is(err, apperrs.ErrNotFound) {
			continue
		}
		if c := h.cancel(ctx, req.ID); c != nil {
			ran = c
		}
	}
	return ran
}

// teardownHold is how long a slug stays with the runner tearing it down when no answer comes: the time that runner's
// cancelled job may take to stop, and the teardown's own limit.
const teardownHold = stackTeardownTimeout + time.Minute

// heldTeardown is a teardown not answered yet. Until then a deploy that reuses the slug goes only to the runner that has
// it, which starts nothing before the teardown is done; the container of any other runner would be the one removed.
type heldTeardown struct {
	conn  *runnerConn
	until time.Time
	// asked counts the teardowns sent on conn and not answered: a stack may be deleted, made again and deleted again.
	asked int
	// others is until when another runner may be at it too, so that until then nobody may deploy the slug.
	others time.Time
}

type teardownKey struct{ machine, slug string }

// heldFrom reports whether the slug's teardown is, or may be, with another runner than c.
func (t *heldTeardown) heldFrom(c *runnerConn, now time.Time) bool {
	return t != nil && (now.Before(t.others) || t.with(now) != "" && t.with(now) != c.id)
}

// with is the runner that has the teardown, or "" when none has it or its time is over.
func (t *heldTeardown) with(now time.Time) string {
	if t == nil || t.conn == nil || !now.Before(t.until) {
		return ""
	}
	return t.conn.id
}

// holds reports whether the deploy must wait for another runner's teardown. Callers hold h.mu.
func (h *Handler) holds(c *runnerConn, req DeployRequestedEvent) bool {
	return h.teardowns[teardownKey{c.machine, req.StackSlug}].heldFrom(c, h.cfg.Now())
}

// teardown sends f to ran, the runner that may still be stopping the stack's deploy, else to the one that has the slug's
// last teardown, else to a connected runner on machine. The store has it until it is answered, for the next that connects.
func (h *Handler) teardown(ctx context.Context, ran *runnerConn, machine string, f Frame) {
	h.saveTeardown(ctx, machine, f)
	key := teardownKey{machine, f.StackSlug}
	h.mu.Lock()
	c := ran
	if c == nil || h.conns[c.id] != c {
		c = h.conns[h.teardowns[key].with(h.cfg.Now())]
	}
	if c == nil {
		c = h.machineConnLocked(machine)
	}
	if c == nil && h.teardowns[key] == nil {
		// Never sent, so flushTeardowns need not take it for one a runner may still be at.
		h.teardowns[key] = &heldTeardown{}
	}
	h.mu.Unlock()
	if c == nil {
		h.log.Info("stack teardown waits for a runner", "machine", machine, "slug", f.StackSlug)
		return
	}
	h.sendTeardown(ctx, c, f)
}

// sendTeardown gives c the teardown and holds the slug for c. The hold stays when the send fails: the frame may have
// arrived, and c gets it again when it reconnects.
func (h *Handler) sendTeardown(ctx context.Context, c *runnerConn, f Frame) bool {
	key, now := teardownKey{c.machine, f.StackSlug}, h.cfg.Now()
	h.mu.Lock()
	next := &heldTeardown{conn: c, until: now.Add(teardownHold), asked: 1}
	if last := h.teardowns[key]; last != nil {
		next.others = last.others
		if last.conn == c {
			next.asked += last.asked
		}
		if other := last.with(now); other != "" && other != c.id && last.until.After(next.others) {
			next.others = last.until
		}
	}
	h.teardowns[key] = next
	h.mu.Unlock()
	if err := h.sendFrame(ctx, c, f); err != nil {
		h.log.Warn("stack teardown send failed, kept for the next connect", "machine", c.machine, "slug", f.StackSlug, "error", err)
		return false
	}
	return true
}

// teardownAnswered lets the slug go once c has answered every teardown of it, however they went.
func (h *Handler) teardownAnswered(ctx context.Context, c *runnerConn, slug string) {
	key := teardownKey{c.machine, slug}
	h.mu.Lock()
	t := h.teardowns[key]
	if t == nil || t.conn != c {
		h.mu.Unlock()
		return
	}
	t.asked--
	done := t.asked <= 0
	if done {
		h.teardowns[key] = &heldTeardown{others: t.others}
	}
	if done && !h.cfg.Now().Before(t.others) {
		delete(h.teardowns, key)
	}
	h.mu.Unlock()
	if !done {
		return
	}
	if err := h.dropTeardown(ctx, c.machine, slug); err != nil {
		h.log.Error("answered stack teardown stays kept", "machine", c.machine, "slug", slug, "error", err)
	}
	h.wakeIdle(c.machine)
}

// dropTeardown forgets a kept teardown: it is done, or a deploy is about to reuse the slug, whose containers it would
// remove when sent again.
func (h *Handler) dropTeardown(ctx context.Context, machine, slug string) error {
	if h.cfg.Teardowns == nil || machine == "" || slug == "" {
		return nil
	}
	if err := h.cfg.Teardowns.Delete(ctx, machine, slug); err != nil {
		return fmt.Errorf("drop the last teardown of %s: %w", slug, err)
	}
	return nil
}

func (h *Handler) saveTeardown(ctx context.Context, machine string, f Frame) {
	if h.cfg.Teardowns == nil {
		h.log.Warn("no store to keep a stack teardown", "machine", machine, "slug", f.StackSlug)
		return
	}
	if err := h.cfg.Teardowns.Save(ctx, machine, f); err != nil {
		h.log.Error("stack teardown could not be kept", "machine", machine, "slug", f.StackSlug, "error", err)
	}
}

// flushTeardowns sends c the teardowns kept for its machine, save those another runner has; it runs before queued deploys
// so a slug reused since is cleared before it is deployed again. A failed send leaves the ones after it for the next connect.
func (h *Handler) flushTeardowns(ctx context.Context, c *runnerConn) {
	if c.personal || c.machine == "" || h.cfg.Teardowns == nil {
		return
	}
	kept, err := h.cfg.Teardowns.List(ctx, c.machine)
	if err != nil {
		h.log.Error("kept stack teardowns could not be read", "machine", c.machine, "error", err)
		return
	}
	for _, k := range kept {
		key := teardownKey{c.machine, k.Slug}
		h.mu.Lock()
		if h.teardowns[key] == nil {
			// Kept from before this server started, which may have sent it to another runner.
			h.teardowns[key] = &heldTeardown{others: k.SavedAt.Add(teardownHold)}
		}
		with := h.teardowns[key].with(h.cfg.Now())
		h.mu.Unlock()
		if with != "" && with != c.id {
			continue
		}
		if !h.sendTeardown(ctx, c, Frame{Type: FrameStackTeardown, StackSlug: k.Slug, Strategy: k.Strategy}) {
			return
		}
	}
}

// Teardown implements Executor.Teardown: a compose stack's project comes down with its orphans, a run stack's container
// is force-removed. Volumes, networks and the checkout stay.
func (e *ShellExecutor) Teardown(ctx context.Context, slug, strategy string, send func(Frame)) {
	result := Frame{Type: FrameStackTeardownResult, StackSlug: slug, Status: BuildStatusSuccess}
	e.dropFingerprints(slug)
	if err := e.teardownStack(ctx, slug, strategy); err != nil {
		e.log.Warn("stack_teardown failed", "slug", slug, "error", err)
		result.Status = BuildStatusFailed
		result.Error = err.Error()
	}
	send(result)
}

// dropFingerprints removes a deleted stack's secret check record, whether or not its containers came down.
func (e *ShellExecutor) dropFingerprints(slug string) {
	if e.fingerprints == nil {
		return
	}
	if err := e.fingerprints.remove(slug); err != nil {
		e.log.Warn("secret check record not removed", "slug", slug, "error", err)
	}
}

func (e *ShellExecutor) teardownStack(ctx context.Context, slug, strategy string) error {
	if strategy == "compose" {
		return e.cmd(ctx, "", discardLog, "docker", "compose", "-p", slug, "down", "--remove-orphans")
	}
	err := e.cmd(ctx, "", discardLog, "docker", "rm", "-f", slug)
	if err != nil && strings.Contains(err.Error(), "No such container") {
		return nil
	}
	return err
}
