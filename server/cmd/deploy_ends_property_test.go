//go:build !race || go1.27

// Left to the merge gate, which runs without -race: until Go 1.27, two goroutines of a synctest bubble that each find a timer
// channel already due can crash the race detector (golang/go#78156), and the runner's own wait for a healthy container does.

package main

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"

	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/runner"
)

// deployStory is what befalls one deploy.
type deployStory struct {
	build, swap  bool
	runners      int
	commands     []time.Duration
	hangs        string // the docker command, or its first word, that never answers the first time; "" for none
	diesAt       string // the docker command every runner is killed at as it starts; "" for none
	neighbour    string // the container name another stack on the machine has; "" for no such stack
	doneAnyway   bool
	healthyAfter time.Duration
	sick         bool
	token        string // what GitHub answers when a build asks for its clone token
	tokenTakes   time.Duration
	tokenFor     time.Duration   // how long it goes on answering that
	handover     string          // what happens as the job is given to a runner
	impatient    bool            // two cancels come soon after Docker hangs, instead of none for hours
	hurried      bool            // a deleted stack's name is used again at once
	then         deploy.Strategy // the kind of the stack that uses it again
	deletionLag  time.Duration   // how long a deletion takes to reach its handler
	lag          time.Duration   // how long an event takes to reach its handler
	happens      []deployHap
}

// deployHap is one thing that happens so long after the deploy was asked for.
type deployHap struct {
	at    time.Duration
	what  string
	who   int // which runner, for what befalls one; -1 for both
	lasts time.Duration
}

func oneOf[T any](t *rapid.T, label string, from ...T) T { return evenly(t, label, from) }

// drawDeployStory draws one story. Its theme narrows some of the draws: what goes wrong needs two or three things at once,
// which wide draws seldom bring together.
func drawDeployStory(t *rapid.T) deployStory {
	seconds := func(label string, from ...int) time.Duration {
		return time.Duration(oneOf(t, label, from...)) * time.Second
	}
	theme := oneOf(t, "theme", "the switch", "the switch", "the switch", "the switch", "deletion", "deletion", "deletion", "deletion", "deletion",
		"GitHub", "GitHub", "GitHub", "cancels", "cancels", "cancels", "anything")
	s := deployStory{
		build: rapid.Bool().Draw(t, "a build"), swap: rapid.Bool().Draw(t, "routed"), runners: oneOf(t, "runners", 1, 2),
		doneAnyway: rapid.Bool().Draw(t, "docker finishes what is killed"), healthyAfter: seconds("healthy after", 0, 20, 90, 90, 270, 400),
		sick: oneOf(t, "sick", false, false, false, true), token: "ok", lag: seconds("handlers lag", 0, 0, 10, 40),
		hurried:   oneOf(t, "the name is used again at once", true, true, false),
		neighbour: oneOf(t, "a neighbour has the name", "", "", "", "api-next", "api-old"),
		then:      oneOf(t, "by a stack of this kind", deploy.StrategyRun, deploy.StrategyCompose),
	}
	// Two minutes are enough for the new stack's deploy to be over before the deletion is handled.
	s.deletionLag = oneOf(t, "the deletion is handled after", 300*time.Millisecond, 300*time.Millisecond, 2*time.Minute)
	for i := range 5 {
		s.commands = append(s.commands, seconds(fmt.Sprint("command ", i), 0, 2, 20, 20)+time.Duration(i+1)*7*time.Millisecond)
	}
	// Most deploys are over within a minute or two.
	when := []int{1, 3, 8, 15, 25, 40, 55, 70}
	happenings, kinds := []int{0, 1, 2, 3}, []string{"cancel", "server restarts", "line cut", "line dead", "runner away", "stack deleted"}
	switch theme {
	case "GitHub":
		s.build, s.runners = true, 1
		happenings, kinds = []int{0, 1}, []string{"cancel"}
	case "deletion":
		s.lag = seconds("handlers lag", 0, 0, 0, 10)
		s.healthyAfter, s.hangs = seconds("healthy after", 0, 0, 20), oneOf(t, "hangs", "", "", teardownOfAPI)
		happenings, kinds = []int{1, 2, 2, 3}, []string{"stack deleted", "stack deleted", "server restarts", "runner away", "runner away"}
	case "the switch":
		s.sick, s.swap = false, oneOf(t, "routed", true, true, false)
		s.hangs, s.impatient = oneOf(t, "hangs", "", "run"), oneOf(t, "impatient", true, true, false)
		if s.swap {
			s.hangs, s.diesAt = oneOf(t, "hangs", "", "", "run", "rename", "stop", "inspect", "ps", "image", "network"), drawDeath(t)
		}
		happenings, kinds = []int{0, 1, 2, 3}, []string{"cancel", "line cut", "runner away", "runner away", "server restarts"}
	case "cancels":
		s.handover, s.lag = oneOf(t, "as it is handed over", "", "cut", "cancel"), seconds("handlers lag", 0, 10, 40, 40)
		happenings, kinds = []int{1, 2, 3}, []string{"cancel", "cancel", "cancel", "line dead"}
		if s.handover != "" {
			happenings = []int{0, 0, 1} // more would mostly end it before it is handed over
		}
	default:
		when = append(when, 110, 180, 300)
		s.hangs, s.impatient = oneOf(t, "hangs", "", "", "", "pull", "build", "run", "rm"), oneOf(t, "impatient", true, true, false)
	}
	if s.build {
		s.tokenTakes = seconds("the token takes", 0, 5, 40, 40)
		if theme == "GitHub" || theme == "anything" {
			s.token = oneOf(t, "GitHub", "refused", "down", "down", "limited", "limited in steps", "limited in steps")
			minutes := []int{5, 40, 40, 40}
			if s.token == "limited" {
				minutes, happenings = []int{40, 600, 600, 600}, []int{0}
			}
			s.tokenFor = time.Duration(oneOf(t, "for minutes", minutes...)) * time.Minute
		}
	}
	if theme == "deletion" && s.swap {
		s.diesAt = drawDeath(t)
	}
	for i := range oneOf(t, "happenings", happenings...) {
		s.happens = append(s.happens, deployHap{
			// No two at once, and none in the same instant as a command's end.
			at:    seconds(fmt.Sprint("when ", i), when...) + time.Duration(i+1)*3*time.Millisecond,
			what:  oneOf(t, fmt.Sprint("what ", i), kinds...),
			who:   oneOf(t, fmt.Sprint("who ", i), 0, 1, -1) % s.runners,
			lasts: seconds(fmt.Sprint("lasts ", i), 1, 20, 200),
		})
	}
	slices.SortStableFunc(s.happens, func(a, b deployHap) int { return int(a.at - b.at) })
	return s
}

// drawDeath is the step of a swap its runner is killed at.
func drawDeath(t *rapid.T) string {
	return oneOf(t, "the runner dies at", "", "", "", "inspect --format {{json .State}} api-next", "rename api api-old", "rename api-next api", "stop api-old", "rm -f api-old")
}

// limit is how long after the last happening the deploy may take to end: what its commands need, and whatever this story has
// that takes longer.
func (s deployStory) limit() time.Duration {
	limit := 30 * time.Minute
	if s.hangs != "" && !s.impatient {
		limit += 3*time.Hour + 10*time.Minute
	}
	if strings.HasPrefix(s.token, "limited") {
		limit += min(s.tokenFor, 6*time.Hour)
	}
	return limit
}

// undisturbed says that nothing stands in the deploy's way for longer than it may wait.
func (s deployStory) undisturbed() bool {
	patience := 10 * time.Minute
	if strings.HasPrefix(s.token, "limited") {
		patience = 5 * time.Hour
	}
	return len(s.happens) == 0 && s.handover == "" && s.hangs == "" && s.diesAt == "" && !s.sick && s.healthyAfter < 5*time.Minute && s.token != "refused" && (s.token == "ok" || s.tokenFor <= patience)
}

// wrong says why a deploy the story left alone should not have failed.
func (s deployStory) wrong(status deploy.Status, why string) string {
	if s.undisturbed() && status != deploy.StatusHealthy {
		return "nothing was in its way"
	}
	if s.tokenFor <= 5*time.Hour && strings.Contains(why, "asked to wait") {
		return "GitHub asked it to wait " + s.tokenFor.String()
	}
	return ""
}

// fate is what a story did to its deploy.
type fate struct {
	stackID, deployID string
	cancelled         time.Time // when a cancel was first taken
	deleted           bool
}

// awaitDeath kills the runners at the step the story names, if the deploy comes to it.
func (w *deployWorld) awaitDeath() {
	if w.story.diesAt == "" {
		return
	}
	select {
	case <-w.docker.begun:
		for _, r := range w.runners {
			w.sendAway(r, 20*time.Second)
		}
	case <-time.After(10 * time.Minute): // the deploy does not come to it
	}
}

// happen plays what befalls the deploy.
func (w *deployWorld) happen(f *fate) {
	w.awaitDeath()
	for _, h := range w.story.happens {
		time.Sleep(time.Until(w.asked.Add(h.at)))
		switch h.what {
		case "cancel":
			_ = w.cancel(f) //nolint:errcheck // refused once the deploy has ended
		case "server restarts":
			w.die()
			time.Sleep(h.lasts)
			w.boot()
		case "line cut":
			w.wire.cut()
		case "line dead":
			w.wire.die()
		case "runner away":
			for i, r := range w.runners {
				if h.who == i || h.who < 0 {
					w.sendAway(r, h.lasts)
				}
			}
		case "stack deleted":
			if !f.deleted {
				require.NoError(w.t, w.svc.DeleteStack(context.Background(), f.stackID))
			}
			f.deleted = true
			if w.story.hurried {
				w.back.Wait()
				return
			}
		}
	}
	w.back.Wait()
}

const oldImage, newImage, nextImage = "acme/api:old", "acme/api:new", "acme/api:next"

// live plays the story and says what is wrong with how it ended, "" for nothing.
func (w *deployWorld) live() string {
	ctx := context.Background()
	w.boot()
	w.enrol(w.story.runners)
	defer func() {
		w.die()
		for _, r := range w.runners {
			w.killRunner(r)
		}
	}()
	stack := w.createStack(deploy.StrategyRun)
	first, err := w.svc.Deploy(ctx, deploy.DeployRequest{StackID: stack.ID, Image: oldImage})
	require.NoError(w.t, err)
	status, why := w.settled(first.ID, 10*time.Minute)
	require.Equal(w.t, deploy.StatusHealthy, status, why)

	w.docker.begin()
	w.asked = time.Now()
	request, image := deploy.DeployRequest{StackID: stack.ID, Image: newImage}, newImage
	if w.story.build {
		request = deploy.DeployRequest{StackID: stack.ID, Ref: "main"}
	}
	d, err := w.svc.Deploy(ctx, request)
	require.NoError(w.t, err)
	if w.story.build {
		image = "api:" + d.ID
	}
	f := &fate{stackID: stack.ID, deployID: d.ID}
	w.handOver(f)
	w.happen(f)

	return w.judge(f, stack, image)
}

// judge waits for the deploy's end, holds it against what the machine runs, and sees to it that the next one can go.
func (w *deployWorld) judge(f *fate, stack *deploy.Stack, image string) string {
	atOnce := f.deleted && w.story.hurried && !w.wire.died()
	if atOnce {
		if wrong := w.next(f, stack); wrong != "" {
			return wrong
		}
	}
	status, why, wrong := w.end(f)
	if wrong != "" {
		return wrong
	}
	if atOnce {
		return w.endedOnce(f)
	}
	// By then what is still under way on the machine is done, a runner that came back has removed what a swap left, and a dead
	// line has been noticed: three beats, and the way back.
	time.Sleep(10 * time.Minute)
	if w.wire.died() {
		time.Sleep(6 * deployBeat)
	}
	for _, wrong := range []string{w.docker.wrong(status, why, image, f), w.story.wrong(status, why)} {
		if wrong != "" {
			return fmt.Sprintf("%s (recorded %s %q)", wrong, status, why)
		}
	}
	if wrong := w.next(f, stack); wrong != "" {
		return wrong
	}
	if w.story.token != "ok" {
		time.Sleep(15 * time.Minute) // as long as a deploy that came back would wait for its token
	}
	return w.endedOnce(f)
}

// end waits for the deploy's end, and says so when it does not come in time.
func (w *deployWorld) end(f *fate) (status deploy.Status, why, wrong string) {
	status, why = w.settled(f.deployID, w.story.limit())
	if status == "" && w.story.hangs != "" {
		// Before the switch a build may take any time, so there only a person can say that Docker hangs; after it they say it twice.
		if err := w.cancel(f); err != nil {
			return "", "", fmt.Sprintf("Docker hangs and Cancel is refused: %v", err)
		}
		if w.story.impatient {
			time.Sleep(3 * time.Second)
			_ = w.cancel(f) //nolint:errcheck // the first may have ended it
		}
		status, why = w.settled(f.deployID, 5*time.Minute)
	}
	if status == "" {
		return "", "", "the deploy never ended"
	}
	return status, why, ""
}

// endedOnce says so when the deploy ended more than once, however late.
func (w *deployWorld) endedOnce(f *fate) string {
	w.mu.Lock()
	defer w.mu.Unlock()
	if ends := w.ends[f.deployID]; len(ends) > 1 {
		return fmt.Sprintf("the deploy ended more than once: %q", ends)
	}
	return ""
}

// next makes sure that the stack, or a new one of its name, can be deployed, and that nothing left over takes that away.
func (w *deployWorld) next(f *fate, stack *deploy.Stack) string {
	w.docker.goOn(f.deleted && w.story.hurried)
	defer w.docker.goOn(false)
	w.wire.mu.Lock()
	w.wire.handover = nil
	w.wire.mu.Unlock()
	request, container := deploy.DeployRequest{Image: nextImage}, "api"
	if f.deleted {
		stack = w.createStack(w.story.then)
	}
	if stack.Strategy == deploy.StrategyCompose {
		request, container = deploy.DeployRequest{Ref: "main"}, composeContainer
	}
	request.StackID = stack.ID
	next, err := w.svc.Deploy(context.Background(), request)
	if err != nil {
		return fmt.Sprintf("the stack takes no other deploy: %v", err)
	}
	if status, why := w.settled(next.ID, 10*time.Minute); status != deploy.StatusHealthy {
		return fmt.Sprintf("the next deploy ends %q: %s", status, why)
	}
	// Whatever is still kept for the machine goes to the runners as they connect again.
	w.wire.cut()
	time.Sleep(5*time.Minute + w.story.deletionLag)
	if got := w.docker.serves(container); got != nextImage {
		return fmt.Sprintf("the next deploy is recorded healthy and %q serves", got)
	}
	w.docker.mu.Lock()
	robbed := w.docker.robbed()
	w.docker.mu.Unlock()
	if robbed != "" {
		return robbed
	}
	if left := w.docker.left(container); f.deleted && left != "" {
		return left
	}
	for _, r := range w.runners {
		stored, err := w.store.Runners.GetByID(context.Background(), r.id)
		require.NoError(w.t, err)
		if !stored.Connected {
			return "a runner is connected and reads as offline"
		}
	}
	return ""
}

// wrong compares what the record says with what the host runs, minutes after the deploy ended.
func (h *dockerHost) wrong(status deploy.Status, why, image string, f *fate) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	_, ran := h.ran[image]
	if ran && !f.cancelled.IsZero() && h.touched.After(f.cancelled.Add(2*time.Second)) {
		return "it was cancelled before any runner had it, and ran"
	}
	if robbed := h.robbed(); robbed != "" {
		return robbed
	}
	// A teardown that fails is not tried again (ADR 0158).
	if up := h.ofStack(); f.deleted && len(up) > 0 && h.hung != teardownOfAPI {
		return fmt.Sprintf("the stack is deleted and %v runs", up)
	}
	if f.deleted {
		return ""
	}
	return h.wrongVersion(status, why, image)
}

// wrongVersion is wrong for a stack that is still there. Callers hold h.mu.
func (h *dockerHost) wrongVersion(status deploy.Status, why, image string) string {
	serving := h.up["api"].image
	// Beside a neighbour that has a name the swap needs it restarts in place, where Docker can hang with nothing up.
	if h.story.swap && h.story.neighbour == "" && serving == "" {
		return fmt.Sprintf("nothing has the name its hostname leads to, and %v runs", h.up)
	}
	// A second container stays only when its removal is what hangs; the next deploy removes it.
	if len(h.ofStack()) > 1 && !strings.HasPrefix(h.hung, "rm ") {
		return fmt.Sprintf("one version should run, and %v do", h.up)
	}
	if status == deploy.StatusHealthy && serving != image {
		return fmt.Sprintf("the new version should serve, and %v runs", h.up)
	}
	kept := why == runner.DeployErrorCancelled || strings.Contains(why, "the old one goes on serving")
	if status == deploy.StatusFailed && kept && serving != oldImage {
		return fmt.Sprintf("the old version should serve, and %v runs", h.up)
	}
	return ""
}

// deployStories counts the worlds, whose machines and addresses differ.
var deployStories atomic.Int64

// tellDeploys plays the stories out side by side on one virtual clock, each on a database of its own, and says what is wrong
// with how they ended, "" for nothing.
func tellDeploys(t *testing.T, databases []*deployDatabase, stories ...deployStory) string {
	wrong := make([]string, len(stories))
	synctest.Test(t, func(t *testing.T) {
		var told sync.WaitGroup
		for i, s := range stories {
			told.Go(func() {
				machine := fmt.Sprint("m", deployStories.Add(1))
				w := &deployWorld{
					t: t, story: s, database: databases[i], machine: machine, address: machine + ".deploys.test", ends: map[string][]string{},
					docker: &dockerHost{up: map[string]hostContainer{}, ran: map[string]time.Time{}, story: s, begun: make(chan struct{}), calm: true},
				}
				if s.neighbour != "" {
					w.docker.up[s.neighbour] = neighbour(s.neighbour)
				}
				if why := w.live(); why != "" {
					wrong[i] = fmt.Sprintf("%s\n%+v\n", why, s)
				}
			})
		}
		told.Wait()
	})
	return strings.Join(wrong, "")
}

// TestDeploy_WhateverHappensToIt_ReachesItsTrueEnd: a deploy always ends, as what its machine then serves, and leaves its
// stack free for the next one, whether it is cancelled once or more, its stack is deleted, its runner or connection goes
// away and comes back, GitHub gives no token, Docker hangs, or the server is killed at any point.
func TestDeploy_WhateverHappensToIt_ReachesItsTrueEnd(t *testing.T) {
	t.Parallel()
	databases := make([]*deployDatabase, 2)
	for i := range databases {
		databases[i] = openDeployDatabase(t)
	}
	rapid.Check(t, func(rt *rapid.T) {
		stories := make([]deployStory, len(databases))
		for i := range stories {
			stories[i] = drawDeployStory(rt)
		}
		if wrong := tellDeploys(t, databases, stories...); wrong != "" {
			rt.Fatal(wrong)
		}
	})
}

// TestDeploy_StoriesThatOnceEndedWrong are cases the property above found.
func TestDeploy_StoriesThatOnceEndedWrong(t *testing.T) {
	t.Parallel()
	databases := []*deployDatabase{openDeployDatabase(t)}
	deleted := func(at time.Duration) []deployHap { return []deployHap{{at: at, what: "stack deleted"}} }
	quick, slow := []time.Duration{time.Second}, []time.Duration{20 * time.Second}
	for name, s := range map[string]deployStory{
		"stopping the old container takes the time its removal had": {runners: 1, commands: slow, swap: true},
		"a deleted stack's teardown stops the deploy of the new stack that has its name": {
			runners: 1, commands: quick, hurried: true, happens: deleted(time.Minute),
		},
		"a deleted stack's deploy goes on beside the one of the new stack that has its name": {
			runners: 2, commands: []time.Duration{0, 20 * time.Second, 2 * time.Second, 20 * time.Second, 0}, hurried: true, happens: deleted(8 * time.Second),
		},
		"a deleted stack's build gets its token after the new stack's deploy": {
			build: true, runners: 2, commands: quick, hurried: true, tokenTakes: 5 * time.Second, deletionLag: 2 * time.Minute, happens: deleted(3 * time.Second),
		},
		"a deletion handled late takes the new stack's container": {
			runners: 1, commands: quick, hurried: true, deletionLag: 2 * time.Minute, happens: deleted(time.Minute),
		},
		"a deletion handled between the end of the new stack's deploy and its record takes the new stack's container": {
			runners: 1, commands: quick, hurried: true, lag: 90 * time.Second, deletionLag: 170 * time.Second, happens: deleted(5 * time.Minute),
		},
		"a deleted stack's container stays when a compose stack has the name": {
			runners: 1, commands: quick, hurried: true, then: deploy.StrategyCompose, deletionLag: 2 * time.Minute, happens: deleted(time.Minute),
		},
		"a runner killed while the new container boots leaves it to a deleted stack": {
			runners: 1, commands: quick, swap: true, healthyAfter: 20 * time.Second, diesAt: "inspect --format {{json .State}} api-next", happens: deleted(time.Second),
		},
		"a runner killed before it removes the old container leaves it to a deleted stack": {
			runners: 1, commands: quick, swap: true, diesAt: "stop api-old", happens: deleted(time.Second),
		},
		"a runner killed between the two renames leaves nothing under the stack's name": {
			runners: 1, commands: quick, swap: true, diesAt: "rename api-next api",
		},
		"a runner stopped during a teardown answers that it failed, and nobody tries again": {
			runners: 1, commands: slow, happens: []deployHap{{at: 3 * time.Second, what: "stack deleted"}, {at: 15 * time.Second, what: "runner away", lasts: 20 * time.Second}},
		},
		"a runner killed before it removes the old container leaves it running": {runners: 1, commands: quick, swap: true, diesAt: "stop api-old"},
		"a runner killed while the new container boots leaves it running": {
			runners: 1, commands: quick, swap: true, healthyAfter: 20 * time.Second, diesAt: "inspect --format {{json .State}} api-next",
		},
		"a deploy removes the neighbour that has the name of its new container": {runners: 1, commands: quick, swap: true, neighbour: "api-next"},
		"a deploy removes the neighbour that has the name of its old container": {runners: 1, commands: quick, swap: true, neighbour: "api-old"},
	} {
		s.token = "ok"
		if s.then == "" {
			s.then = deploy.StrategyRun
		}
		if s.deletionLag == 0 {
			s.deletionLag = 300 * time.Millisecond
		}
		assert.Empty(t, tellDeploys(t, databases, s), name)
	}
}
