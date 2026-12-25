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

// NameLookup says which stack has a name on a machine now, nil for none. The EnvLookup answers it where stacks are stored;
// without one only a stack whose deploy is running is known.
type NameLookup interface {
	NameHolder(ctx context.Context, machine, slug string) (*NameHolder, error)
}

// NameHolder is the stack that has a name now, as far as its containers go.
type NameHolder struct {
	Strategy string
	// LastDeploy is the id of its newest deploy, and Deployed is that one of its deploys has ended.
	LastDeploy string
	Deployed   bool
	// Containers are the names of its containers on the machine.
	Containers []string
}

// clearedBy reports whether a teardown of the deleted stack is not needed after n's deploy, or would remove n's own
// containers: a deploy replaces what has its stack's name in Docker, which a compose project and a single container do
// not share unless the compose file names a container so.
func (e StackDeletedEvent) clearedBy(n *NameHolder) bool {
	return sameKind(e.Strategy, n.Strategy) || slices.Contains(n.Containers, e.Slug)
}

func sameKind(a, b string) bool { return (a == "compose") == (b == "compose") }

// handleStackDeleted is the service.deleted consumer: a deleted stack's deploy ends, and a managed stack's containers go
// with it. An unmanaged stack's were started by someone else, so they stay.
func (h *Handler) handleStackDeleted(ctx context.Context, ev eventbus.Event) error {
	var e StackDeletedEvent
	if err := json.Unmarshal(ev.Payload, &e); err != nil {
		return apperrs.Fatal(fmt.Errorf("parse %s: %w", TopicStackDeleted, err))
	}
	h.mu.Lock()
	e.Machine = h.nameNow(e.Machine)
	h.mu.Unlock()
	defer h.letGo(teardownKey{e.Machine, e.Slug})
	ran, holder, err := h.cancelDeploysOf(ctx, e)
	if err != nil {
		return err
	}
	if !e.Managed || e.Machine == "" {
		return nil
	}
	deploying := holder != nil
	if !deploying {
		holder, err = h.deployedUnder(ctx, e)
	}
	if err != nil {
		return err
	}
	if holder != nil && e.clearedBy(holder) {
		h.log.Info("stack teardown skipped: a new stack of that name has been deployed; if containers of the deleted one are left, deploy the new stack again, or delete it, to remove them", "machine", e.Machine, "slug", e.Slug)
		return nil
	}
	f := Frame{Type: FrameStackTeardown, StackSlug: e.Slug, Strategy: e.Strategy, OwnContainers: e.OwnContainers}
	if err := f.Validate(); err != nil {
		h.log.Warn("stack teardown skipped", "machine", e.Machine, "slug", e.Slug, "error", err)
		return nil
	}
	if deploying && !ran.answersCancel {
		// A runner that old would stop the new stack's deploy. It updates itself, and gets the teardown as it comes back.
		h.log.Info("stack teardown waits until its runner connects again", "machine", e.Machine, "slug", e.Slug)
		h.saveTeardown(ctx, e.Machine, f)
		h.mu.Lock()
		h.markUnsent(teardownKey{e.Machine, e.Slug})
		h.mu.Unlock()
		return nil
	}
	h.teardown(ctx, ran, e.Machine, f)
	return nil
}

// cancelDeploysOf ends the deleted stack's deploys the handler holds, before its teardown goes out, and returns the
// runner that has one. A deploy under the same slug whose stack is still there belongs to a new stack: when a runner has it
// already, that runner and the new stack are returned. No runner is given another one until letGo.
func (h *Handler) cancelDeploysOf(ctx context.Context, e StackDeletedEvent) (ran *runnerConn, holder *NameHolder, err error) {
	h.mu.Lock()
	h.deleting[teardownKey{e.Machine, e.Slug}] = true
	held := slices.Clone(h.pending)
	on := make([]*runnerConn, len(held))
	for _, c := range h.conns {
		if job := c.jobSnapshot(); job != nil {
			held, on = append(held, *job), append(on, c)
		}
	}
	h.mu.Unlock()
	var ends []string
	for i, req := range held {
		if req.StackSlug != e.Slug || req.Target != e.Machine {
			continue
		}
		_, err := h.resolveEnv(ctx, req)
		if h.cfg.Envs == nil || errors.Is(err, apperrs.ErrNotFound) {
			ends = append(ends, req.ID)
			continue
		}
		if on[i] == nil {
			continue
		}
		if err != nil {
			// Whose deploy it is decides whether a teardown may go out. Nothing is cancelled yet, so the event can come again.
			return nil, nil, err
		}
		ran, holder = on[i], &NameHolder{Strategy: req.Strategy}
	}
	for _, id := range ends {
		if c := h.cancel(ctx, id); c != nil {
			ran = c
		}
	}
	return ran, holder, nil
}

// deployedUnder is the new stack whose containers may have the deleted one's name, although no runner has a deploy of it
// now: its event can be handled minutes late, and again after a restart. Nil when there is none.
func (h *Handler) deployedUnder(ctx context.Context, e StackDeletedEvent) (*NameHolder, error) {
	names, ok := h.cfg.Envs.(NameLookup)
	if !ok {
		return nil, nil
	}
	holder, err := names.NameHolder(ctx, e.Machine, e.Slug)
	if err != nil {
		return nil, fmt.Errorf("find who has the name %s on %s: %w", e.Slug, e.Machine, err)
	}
	if holder == nil {
		return nil, nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	// The end may still be on its way to the store, minutes after the containers were replaced.
	if _, ended := h.ended[holder.LastDeploy]; !holder.Deployed && !ended {
		return nil, nil
	}
	return holder, nil
}

// letGo lets the slug be deployed again, as far as its teardown does.
func (h *Handler) letGo(key teardownKey) {
	h.mu.Lock()
	delete(h.deleting, key)
	key.machine = h.nameNow(key.machine)
	delete(h.deleting, key)
	h.mu.Unlock()
	h.wakeIdle(key.machine)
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

// holds reports whether the deploy must wait for another runner's work on its name: a teardown, one about to go out, or the
// deploy of a stack that had the name before. Callers hold h.mu.
func (h *Handler) holds(c *runnerConn, req DeployRequestedEvent) bool {
	key := teardownKey{c.on(), req.StackSlug}
	return h.deleting[key] || h.teardowns[key].heldFrom(c, h.cfg.Now()) || h.nameInWork(key, req.ID)
}

// nameInWork reports whether a runner on the machine deploys the slug for another deploy than id. A stack has one deploy at
// a time, so that one is of a stack deleted since, whose end has not got here yet. Callers hold h.mu.
func (h *Handler) nameInWork(key teardownKey, id string) bool {
	for _, c := range h.conns {
		if job := c.jobSnapshot(); key.slug != "" && c.on() == key.machine && job != nil && job.StackSlug == key.slug && job.ID != id {
			return true
		}
	}
	return false
}

// sayHeld writes in the log of each deploy that waits for another runner's teardown of its name what it waits for: its page
// would say that it waits for a runner, and c is one.
func (h *Handler) sayHeld(ctx context.Context, c *runnerConn) {
	var held []DeployRequestedEvent
	h.mu.Lock()
	for _, req := range h.pending {
		if !c.personal && req.Target == c.on() && h.teardowns[teardownKey{c.on(), req.StackSlug}].heldFrom(c, h.cfg.Now()) {
			held = append(held, req)
		}
	}
	h.mu.Unlock()
	for _, req := range held {
		h.sayWaiting(ctx, req, "Waiting until the containers of the deleted stack of this name are removed. This can take a few minutes when their runner is away.")
	}
}

// teardown sends f to ran, the runner that may still be stopping the stack's deploy, or has a new stack's, else to the one that has the slug's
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
	if c == nil {
		h.markUnsent(key)
	}
	h.mu.Unlock()
	if c == nil {
		h.log.Info("stack teardown waits for a runner", "machine", machine, "slug", f.StackSlug)
		return
	}
	h.sendTeardown(ctx, c, f)
}

// markUnsent notes a kept teardown as never sent, so flushTeardowns does not take it for one a runner may still be at.
// Callers hold h.mu.
func (h *Handler) markUnsent(key teardownKey) {
	if h.teardowns[key] == nil {
		h.teardowns[key] = &heldTeardown{}
	}
}

// sendTeardown gives c the teardown and holds the slug for c. The hold stays when the send fails: the frame may have
// arrived, and c gets it again when it reconnects.
func (h *Handler) sendTeardown(ctx context.Context, c *runnerConn, f Frame) bool {
	f.StackRoot = h.stackRootOf(ctx, c)
	key, now := teardownKey{c.on(), f.StackSlug}, h.cfg.Now()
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
		h.log.Warn("stack teardown send failed, kept for the next connect", "machine", c.on(), "slug", f.StackSlug, "error", err)
		return false
	}
	return true
}

// teardownAnswered lets the slug go once c has answered every teardown of it, however they went.
func (h *Handler) teardownAnswered(ctx context.Context, c *runnerConn, slug string) {
	key := teardownKey{c.on(), slug}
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
	if err := h.dropTeardown(ctx, c.on(), slug); err != nil {
		h.log.Error("answered stack teardown stays kept", "machine", c.on(), "slug", slug, "error", err)
	}
	h.wakeIdle(c.on())
}

// dropTeardown forgets a kept teardown that is done.
func (h *Handler) dropTeardown(ctx context.Context, machine, slug string) error {
	if h.cfg.Teardowns == nil || machine == "" || slug == "" {
		return nil
	}
	if err := h.cfg.Teardowns.Delete(ctx, machine, slug); err != nil {
		return fmt.Errorf("drop the last teardown of %s: %w", slug, err)
	}
	return nil
}

// dropReplaced forgets a kept teardown whose containers the deploy about to start replaces: sent again, it would remove the
// new ones. One of another kind of stack stays kept, for the runner that connects next.
func (h *Handler) dropReplaced(ctx context.Context, machine string, req DeployRequestedEvent) error {
	if h.cfg.Teardowns == nil || machine == "" || req.StackSlug == "" {
		return nil
	}
	kept, err := h.cfg.Teardowns.List(ctx, machine)
	if err != nil {
		return fmt.Errorf("look for a teardown of %s: %w", req.StackSlug, err)
	}
	if !slices.ContainsFunc(kept, func(k KeptTeardown) bool { return k.Slug == req.StackSlug && sameKind(k.Strategy, req.Strategy) }) {
		return nil
	}
	return h.dropTeardown(ctx, machine, req.StackSlug)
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
	if c.personal || c.on() == "" || h.cfg.Teardowns == nil {
		return
	}
	kept, err := h.cfg.Teardowns.List(ctx, c.on())
	if err != nil {
		h.log.Error("kept stack teardowns could not be read", "machine", c.on(), "error", err)
		return
	}
	for _, k := range kept {
		key := teardownKey{c.on(), k.Slug}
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
		// What was the stack's own is not kept, so only what shows that it was goes: a container left running can still be removed.
		if !h.sendTeardown(ctx, c, Frame{Type: FrameStackTeardown, StackSlug: k.Slug, Strategy: k.Strategy, OwnContainers: []string{}}) {
			return
		}
	}
}

// Teardown implements Executor.Teardown: a compose stack's project comes down with its orphans, a run stack's container
// is force-removed, with what an unfinished swap left beside it. Volumes and the checkout stay,
// without the .env a compose stack's variables are in.
func (e *ShellExecutor) Teardown(ctx context.Context, req Frame, send func(Frame)) {
	slug, strategy := req.StackSlug, req.Strategy
	result := Frame{Type: FrameStackTeardownResult, StackSlug: slug, Status: BuildStatusSuccess}
	left, err := e.teardownStack(ctx, slug, strategy, req.OwnContainers)
	if len(left) > 0 {
		result.Log = "left alone, since nothing shows that they are the stack's: " + strings.Join(left, ", ")
		e.log.Warn("stack_teardown left containers alone, not known as the stack's", "slug", slug, "containers", left)
	}
	if e.fingerprints != nil && !e.otherKindRuns(ctx, slug, strategy) {
		e.dropFingerprints(slug)
	}
	if strategy == "compose" {
		e.removeEnvFiles(req.StackRoot, slug)
	}
	if err != nil {
		e.log.Warn("stack_teardown failed", "slug", slug, "error", err)
		result.Status = BuildStatusFailed
		result.Error = err.Error()
	}
	send(result)
}

// dropFingerprints removes a deleted stack's secret check record, whether or not its containers came down.
func (e *ShellExecutor) dropFingerprints(slug string) {
	if err := e.fingerprints.remove(slug); err != nil {
		e.log.Warn("secret check record not removed", "slug", slug, "error", err)
	}
}

// otherKindRuns reports whether a new stack of the other kind has the torn down one's slug: the secret check record is kept by
// slug, and is then the new stack's.
func (e *ShellExecutor) otherKindRuns(ctx context.Context, slug, strategy string) bool {
	if strategy == "compose" {
		_, err := e.output(ctx, "docker", "inspect", "--format", "{{.Id}}", slug)
		return err == nil
	}
	out, err := e.output(ctx, "docker", "ps", "-aq", "--filter", "label=com.docker.compose.project="+slug)
	return err == nil && out != ""
}

// teardownStack also names the containers it left because nothing shows that they are the stack's.
func (e *ShellExecutor) teardownStack(ctx context.Context, slug, strategy string, claimed []string) (left []string, err error) {
	if strategy == "compose" {
		theirs, err := e.strangersProject(ctx, slug, claimed)
		if err != nil || len(theirs) > 0 {
			return names(theirs), err
		}
		if err := e.cmd(ctx, "", discardLog, "docker", "compose", "-p", slug, "down", "--remove-orphans"); err != nil {
			return nil, err
		}
		e.removeProjectNetworks(ctx, slug)
		return nil, nil
	}
	// A swap its runner died in leaves a second container, which runs on with the stack's environment.
	swept := e.removeRunLeftovers(ctx, slug)
	all, err := e.ownedContainers(ctx, stackLabel)
	if err != nil && claimed != nil && !slices.Contains(claimed, slug) {
		return nil, errors.Join(swept, err)
	}
	if err == nil && (anothers(all, slug) != nil || stranger(all, slug, claimed) != nil) {
		return []string{slug}, swept
	}
	err = e.cmd(ctx, "", discardLog, "docker", "rm", "-f", slug)
	if err != nil && strings.Contains(err.Error(), "No such container") {
		err = nil
	}
	return nil, errors.Join(swept, err)
}

// removeProjectNetworks removes the networks compose left because a gateway is on them: Docker has some thirty to give, so
// they would run out as branch copies come and go. One that another stack's container uses, running or not, stays.
func (e *ShellExecutor) removeProjectNetworks(ctx context.Context, slug string) {
	out, err := e.output(ctx, "docker", "network", "ls", "--filter", "label="+composeProjectLabel+"="+slug, "--format", "{{.Name}}")
	if err != nil {
		e.log.Warn("networks of a deleted stack not looked for", "stack", slug, "error", err)
		return
	}
	for _, network := range strings.Fields(out) {
		if err := e.removeGatewayNetwork(ctx, network); err != nil {
			e.log.Warn("network of a deleted stack not removed", "stack", slug, "network", network, "error", err)
		}
	}
}

func (e *ShellExecutor) removeGatewayNetwork(ctx context.Context, network string) error {
	out, err := e.output(ctx, "docker", "ps", "-a", "--filter", "network="+network, "--format", "{{.Names}} {{.Image}}")
	if err != nil {
		return err
	}
	var gateways []string
	for line := range strings.Lines(out) {
		name, image, _ := strings.Cut(strings.TrimSpace(line), " ")
		if !oneOf(imageName(image), gatewayImageRepo, tunnelImageRepo) {
			return nil
		}
		gateways = append(gateways, name)
	}
	for _, g := range gateways {
		if err := e.cmd(ctx, "", discardLog, "docker", "network", "disconnect", network, g); err != nil {
			return err
		}
	}
	return e.cmd(ctx, "", discardLog, "docker", "network", "rm", network)
}
