package runner

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
)

// stackLabel is on each run stack's container and says whose it is. Its name cannot: a swap of api names containers
// api-next and api-old, which other stacks may be called.
const stackLabel = "io.nexul.stack"

// ownedContainer is one of the host's containers; owner is what the label asked for says, "" without it.
type ownedContainer struct{ id, name, owner string }

func (e *ShellExecutor) ownedContainers(ctx context.Context, label string) ([]ownedContainer, error) {
	out, err := e.output(ctx, "docker", "ps", "-a", "--format", `{{.ID}} {{.Names}} {{.Label "`+label+`"}}`)
	if err != nil {
		return nil, err
	}
	var all []ownedContainer
	for line := range strings.Lines(out) {
		id, rest, _ := strings.Cut(strings.TrimSpace(line), " ")
		name, owner, _ := strings.Cut(rest, " ")
		all = append(all, ownedContainer{id: id, name: name, owner: owner})
	}
	return all, nil
}

// leftovers looks at the names a swap uses beside the stack's own: own are the ids of the containers there that a killed
// runner left, and others the names some other container has. They are removed by id, since a name can change hands.
func (e *ShellExecutor) leftovers(ctx context.Context, label, owner string, names ...string) (own, others []string, err error) {
	all, err := e.ownedContainers(ctx, label)
	own, others = split(all, owner, names...)
	return own, others, err
}

func split(all []ownedContainer, owner string, names ...string) (own, others []string) {
	for _, c := range all {
		if !slices.Contains(names, c.name) {
			continue
		}
		if c.owner == owner {
			own = append(own, c.id)
			continue
		}
		others = append(others, c.name)
	}
	return own, others
}

// anothers is an error when the container that has the stack's own name says that it is another stack's: a swap of api has
// one called api-next, which a stack may be called too. One that says nothing may be the stack's own, from a runner older
// than the label or imported, so it is replaced.
func anothers(all []ownedContainer, slug string) error {
	i := slices.IndexFunc(all, func(c ownedContainer) bool { return c.name == slug && c.owner != "" && c.owner != slug })
	if i < 0 {
		return nil
	}
	return fmt.Errorf("the container %[1]s on this machine is the stack %[2]s's by its label, so it was left alone; try again once that stack's deploy is over; if the container stays, deploy that stack again, which removes it; one that somebody renamed stays, and docker rm -f %[1]s removes it", slug, all[i].owner)
}

func sayLeftAlone(logs *logStream, others []string) {
	if len(others) > 0 {
		logs.step(LogPhaseDeploy, "left alone, not labelled as this stack's: "+strings.Join(others, ", "))
	}
}

func (e *ShellExecutor) removeRunLeftovers(ctx context.Context, slug string) error {
	own, others, err := e.leftovers(ctx, stackLabel, slug, slug+"-next", slug+"-old")
	if len(others) > 0 {
		e.log.Warn("teardown left containers alone, not labelled as this stack's", "stack", slug, "containers", others)
	}
	if err != nil || len(own) == 0 {
		return err
	}
	return e.cmd(ctx, "", discardLog, "docker", append([]string{"rm", "-f"}, own...)...)
}

// halfSwapWait is how long a half done swap must stay so before it is a dead runner's: another runner on the machine may
// be between its two renames, which take it milliseconds.
const halfSwapWait = 5 * time.Second

// halfSwap is a run stack whose name no container has, while its new container waits to take it. old is "" when the
// container it replaces does not say that it is the stack's.
type halfSwap struct{ slug, next, old string }

func (e *ShellExecutor) halfSwaps(ctx context.Context) []halfSwap {
	ctx, cancel := context.WithTimeout(ctx, swapCleanupTimeout)
	defer cancel()
	all, err := e.ownedContainers(ctx, stackLabel)
	if err != nil {
		e.log.Debug("no look for half done swaps", "error", err)
		return nil
	}
	byName := map[string]ownedContainer{}
	for _, c := range all {
		byName[c.name] = c
	}
	var halves []halfSwap
	for _, next := range all {
		_, named := byName[next.owner]
		old, retired := byName[next.owner+"-old"]
		if next.owner == "" || next.name != next.owner+"-next" || named || !retired {
			continue
		}
		if old.owner != next.owner {
			old.id = ""
		}
		halves = append(halves, halfSwap{slug: next.owner, next: next.id, old: old.id})
	}
	return halves
}

// FinishSwaps gives a run stack its name back when its runner was killed between a swap's two renames. The new container
// takes it, as it was about to: it was healthy, and it always has the label. Call it before the runner takes jobs.
func (e *ShellExecutor) FinishSwaps(ctx context.Context) {
	before := e.halfSwaps(ctx)
	if len(before) == 0 {
		return
	}
	select {
	case <-ctx.Done():
		return
	case <-time.After(halfSwapWait):
	}
	for _, s := range e.halfSwaps(ctx) {
		if !slices.Contains(before, s) {
			continue
		}
		cctx, cancel := cleanupCtx(ctx)
		err := e.cmd(cctx, "", discardLog, "docker", "rename", s.next, s.slug)
		cancel()
		if err != nil {
			e.log.Warn("half done swap not finished", "stack", s.slug, "error", err)
			continue
		}
		e.log.Info("finished the swap an earlier runner was killed in", "stack", s.slug)
		if s.old != "" {
			e.stopOld(ctx, s.old, func(line string) { e.log.Info("stop old", "stack", s.slug, "output", strings.TrimSpace(line)) })
		}
	}
}

// leftoverMargin is what a swap may take beside the wait for its new container: to start it, for the renames, and to stop the
// old one.
const leftoverMargin = 2 * time.Minute

// besideOwn are the run stacks' containers under a name of a swap while the stack's own name is taken too, by one that says
// it is the stack's.
func (e *ShellExecutor) besideOwn(ctx context.Context) []ownedContainer {
	ctx, cancel := context.WithTimeout(ctx, swapCleanupTimeout)
	defer cancel()
	all, err := e.ownedContainers(ctx, stackLabel)
	if err != nil {
		e.log.Debug("no look for what a killed swap left", "error", err)
		return nil
	}
	return slices.DeleteFunc(slices.Clone(all), func(c ownedContainer) bool {
		swaps := c.owner != "" && (c.name == c.owner+"-next" || c.name == c.owner+"-old")
		return !swaps || !slices.ContainsFunc(all, func(own ownedContainer) bool { return own.name == c.owner && own.owner == c.owner })
	})
}

// RemoveLeftovers removes what a swap left beside a run stack's container when its runner was killed: the old container, or
// the new one that had not taken over. Another runner on the machine may be in the middle of just that swap, so it goes only
// after longer than one takes. Call it once, beside the runner's jobs.
func (e *ShellExecutor) RemoveLeftovers(ctx context.Context) {
	before := e.besideOwn(ctx)
	if len(before) == 0 {
		return
	}
	select {
	case <-ctx.Done():
		return
	case <-time.After(e.healthyTimeout + leftoverMargin):
	}
	for _, c := range e.besideOwn(ctx) {
		if !slices.Contains(before, c) {
			continue
		}
		if st, err := e.containerHealth(ctx, c.owner); err != nil || st.Status != "running" {
			continue // what is beside it may be the only version that works
		}
		e.log.Info("removing what a swap left whose runner was killed", "stack", c.owner, "container", c.name)
		e.stopOld(ctx, c.id, func(line string) {
			e.log.Info("remove leftover", "stack", c.owner, "container", c.name, "output", strings.TrimSpace(line))
		})
	}
}
