package deploy

import (
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	"pgregory.net/rapid"
)

// outageStory is what befalls one container, each part as the events Docker sends for it, and whether the service is
// down by itself once they are over. A stop someone asked for is not an outage; a memory kill of a child process leaves
// the container up.
var outageStory = map[string]struct {
	needsUp bool
	events  []containerEvent
}{
	"crashes":                      {true, []containerEvent{dockerEvent(containerDie, 1)}},
	"runs out of memory":           {true, []containerEvent{dockerEvent(containerOOM, 0), dockerEvent(containerDie, 137)}},
	"loses a child to memory":      {true, []containerEvent{dockerEvent(containerOOM, 0)}},
	"runs to its end as a job":     {true, []containerEvent{jobDone()}},
	"finishes":                     {true, []containerEvent{dockerEvent(containerDie, 0)}},
	"is stopped by someone":        {true, []containerEvent{dockerEvent(containerKill, 0), dockerEvent(containerDie, 143), dockerEvent(containerStop, 0)}},
	"is stopped and has to be cut": {true, []containerEvent{dockerEvent(containerKill, 0), dockerEvent(containerKill, 0), dockerEvent(containerDie, 137), dockerEvent(containerStop, 0)}},
	"starts":                       {false, []containerEvent{dockerEvent(containerStart, 0)}},
}

// A service reads as down from a crash until it has stayed up for the steady time, or as a job has run to its end, and never because someone stopped
// it, it finished, or it lived through a memory kill.
func TestOutage_IsOpenExactlyWhileTheServiceIsDownByItself(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		type step struct {
			what string
			wait time.Duration
		}
		var steps []step
		up := true
		for range rapid.IntRange(1, 12).Draw(rt, "steps") {
			var can []string
			for _, what := range []string{"crashes", "runs out of memory", "loses a child to memory", "finishes", "runs to its end as a job", "is stopped by someone", "is stopped and has to be cut", "starts"} {
				if outageStory[what].needsUp == up {
					can = append(can, what)
				}
			}
			what := rapid.SampledFrom(can).Draw(rt, "what")
			if what != "loses a child to memory" {
				up = what == "starts"
			}
			steps = append(steps, step{what, time.Duration(rapid.SampledFrom([]int{1, 5, 20, 59, 61, 300}).Draw(rt, "seconds after")) * time.Second})
		}
		// Reported outside the clock's own goroutine, where rapid can shrink the story.
		wrong := ""
		synctest.Test(t, func(t *testing.T) {
			env := newOutageEnv(t)
			env.svc.now = time.Now
			down, sinceStart := false, time.Duration(-1)
			for i, s := range steps {
				for _, ev := range outageStory[s.what].events {
					env.handle(t, ev)
				}
				switch s.what {
				case "crashes", "runs out of memory":
					down, sinceStart = true, -1
				case "starts":
					sinceStart = 0
				case "runs to its end as a job":
					down, sinceStart = false, -1
				case "loses a child to memory":
				default:
					sinceStart = -1
				}
				time.Sleep(s.wait)
				synctest.Wait()
				if sinceStart >= 0 {
					sinceStart += s.wait
				}
				if sinceStart >= outageSteady {
					down = false
				}
				if open := env.repo.openCount(outageStack) == 1; open != down {
					wrong = fmt.Sprintf("after step %d (%s, then %s) the service reads down=%v, and is %v", i+1, s.what, s.wait, open, down)
					return
				}
			}
		})
		if wrong != "" {
			rt.Fatal(wrong)
		}
	})
}
