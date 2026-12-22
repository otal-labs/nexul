package runner

import (
	"fmt"
	"strings"
	"testing"
	"testing/synctest"

	"pgregory.net/rapid"
)

// comesUp is one container as docker reports it look after look, and whether it ends up doing its job.
type comesUp struct {
	looks []string
	up    bool
}

// drawContainer draws how a container goes once started: it may have a healthcheck or none, run, keep restarting, or
// have exited; without a healthcheck, one that exited with 0 is a job that finished.
func drawContainer(t *rapid.T, label string) comesUp {
	status := rapid.SampledFrom([]string{"running", "running", "running", "restarting", "restarting", "exited", "exited", "dead"}).Draw(t, label+" status")
	exit := 0
	if status != "running" {
		exit = rapid.SampledFrom([]int{0, 1, 137}).Draw(t, label+" exit code")
	}
	state := func(health string) string {
		if health == "" {
			return fmt.Sprintf(`{"Status":%q,"ExitCode":%d}`, status, exit)
		}
		return fmt.Sprintf(`{"Status":%q,"ExitCode":%d,"Health":{"Status":%q,"Log":[]}}`, status, exit, health)
	}
	verdict := rapid.SampledFrom([]string{"", "", "", "", "healthy", "healthy", "unhealthy", "starting"}).Draw(t, label+" healthcheck")
	if verdict == "" {
		return comesUp{looks: []string{state("")}, up: status == "running" || status == "exited" && exit == 0}
	}
	c := comesUp{up: status == "running" && verdict == "healthy"}
	for range rapid.IntRange(0, 3).Draw(t, label+" looks before its verdict") {
		c.looks = append(c.looks, state("starting"))
	}
	c.looks = append(c.looks, state(verdict))
	return c
}

// A deploy reads healthy exactly when every container it started is up or, for a job, finished cleanly: Rollback goes
// back to the last healthy deploy, so a wrong "healthy" hands it a broken image.
func TestDeployVerdict_IsHealthyExactlyWhenEveryContainerCameUp(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		compose := rapid.Bool().Draw(rt, "compose")
		count := 1
		if compose {
			count = rapid.IntRange(1, 3).Draw(rt, "containers")
		}
		cmd := &scriptCmd{answers: map[string][]scripted{}}
		want := DeployStatusHealthy
		var ps strings.Builder
		for i := range count {
			name := "api"
			if compose {
				name = fmt.Sprintf("api-s%d-1", i)
				fmt.Fprintf(&ps, `{"Name":%q,"Service":"s%d"}`+"\n", name, i)
			}
			c := drawContainer(rt, name)
			looks := make([]scripted, 0, len(c.looks))
			for _, l := range c.looks {
				looks = append(looks, scripted{out: l})
			}
			cmd.answers["docker inspect --format {{json .State}} "+name] = looks
			if !c.up {
				want = DeployStatusFailed
			}
		}
		cmd.answers[composeProjectPS] = []scripted{{out: ps.String()}}
		rec := &frameRecorder{}
		synctest.Test(t, func(t *testing.T) {
			e := newTestExecutor(cmd.run)
			if compose {
				req := composeSwapRequest(t)
				req.SwapServices = nil
				e.Build(t.Context(), req, rec.send)
				return
			}
			req := swapRunRequest()
			req.SwapServices = nil
			e.Deploy(t.Context(), req, rec.send)
		})
		if got := rec.last(); got.Status != want {
			rt.Fatalf("the deploy reads %s (%s), its containers make it %s", got.Status, got.Error, want)
		}
	})
}
