package runner

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

// When Cancel is pressed, relative to the command it meets.
const (
	killedBefore = "before it did anything"
	killedAfter  = "after Docker did it"
	returned     = "just after it returned"
)

// box is one container: the image it runs and the service it belongs to.
type box struct{ image, service string }

// boxes is one host's containers. press is called around command number at.
type boxes struct {
	up     map[string]box
	images map[string]string // what a compose service's config names now
	n, at  int
	mode   string
	press  func()
	log    []string
	hit    string
}

func (d *boxes) run(ctx context.Context, _ string, logf func(string), name string, args ...string) error {
	line := name + " " + strings.Join(args, " ")
	if ctx.Err() != nil {
		return ctx.Err()
	}
	d.n++
	hit := d.n == d.at
	if hit {
		d.hit = line
	}
	if hit && d.mode == killedBefore {
		d.press()
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
	d.log = append(d.log, line)
	out, err := d.do(args)
	if hit && d.mode != killedBefore {
		d.press()
		if d.mode == killedAfter && ctx.Err() != nil {
			return ctx.Err()
		}
	}
	if err == nil && out != "" {
		logf(out)
	}
	return err
}

// do is what Docker does with one command: the few that change containers, and the ones a deploy reads them with.
func (d *boxes) do(a []string) (string, error) {
	last := a[len(a)-1]
	switch a[0] {
	case "run":
		return "", d.start(a[slices.Index(a, "--name")+1], last)
	case "rm":
		for _, n := range a[2:] {
			delete(d.up, n)
		}
	case "rename":
		return "", d.rename(a[1], a[2])
	case "image":
		if strings.Contains(a[3], "Healthcheck") {
			return `{"Test":["CMD","true"]}`, nil
		}
		return "sha-" + last, nil
	case "inspect":
		return d.inspect(a[2], last)
	case "ps":
		var out []string
		for n, b := range d.up {
			if a[1] == "-a" { // every container is of the one stack p, and its name does for its id
				out = append(out, n+" "+n+" p")
			}
			if slices.Contains(a, "label=com.docker.compose.service="+b.service) {
				out = append(out, n)
			}
		}
		sort.Strings(out)
		return strings.Join(out, "\n"), nil
	case "compose":
		return d.compose(a[3:]), nil
	}
	return "", nil
}

func (d *boxes) start(name, image string) error {
	if _, taken := d.up[name]; taken {
		return errors.New("name in use")
	}
	d.up[name] = box{image, strings.TrimSuffix(name, "-next")}
	return nil
}

func (d *boxes) rename(from, to string) error {
	b, ok := d.up[from]
	if !ok {
		return errors.New("No such container")
	}
	if _, taken := d.up[to]; taken {
		return errors.New("name in use")
	}
	delete(d.up, from)
	d.up[to] = b
	return nil
}

func (d *boxes) inspect(format, name string) (string, error) {
	b, ok := d.up[name]
	if !ok {
		return "", errors.New("No such container")
	}
	switch format {
	case "{{.State.Status}}":
		return "running", nil
	case "{{json .State}}":
		return healthyState, nil
	case "{{json .}}":
		return `{"Config":{"Image":"` + b.image + `"},"State":{"Status":"running"}}`, nil
	}
	return "hash-" + b.image + " sha-" + b.image, nil
}

// compose answers one compose command, its project flags cut off.
func (d *boxes) compose(a []string) string {
	last := a[len(a)-1]
	var out []string
	switch {
	case a[0] == "config" && last == "json":
		for s, img := range d.images {
			out = append(out, fmt.Sprintf(`"%s":{"image":"%s"}`, s, img))
		}
		return `{"services":{` + strings.Join(out, ",") + `}}`
	case a[0] == "config":
		return last + " hash-" + d.images[last]
	case a[0] == "ps":
		for n, b := range d.up {
			out = append(out, fmt.Sprintf(`{"Name":"%s","Service":"%s"}`, n, b.service))
		}
		return strings.Join(out, "\n")
	case slices.Contains(a, "--scale"):
		d.up["p-"+last+"-2"] = box{d.images[last], last}
	case a[0] == "up":
		for s, img := range d.images {
			if !slices.Contains(a, "--no-deps") || slices.Contains(a, s) {
				d.recreate(s, img)
			}
		}
	}
	return ""
}

// recreate gives the service's containers the image, or starts its first one.
func (d *boxes) recreate(service, image string) {
	found := false
	for n, b := range d.up {
		if b.service == service {
			found = true
			d.up[n] = box{image, service}
		}
	}
	if !found {
		d.up["p-"+service+"-1"] = box{image, service}
	}
}

// serving is the image each service's containers run.
func (d *boxes) serving() string {
	var out []string
	for _, b := range d.up {
		out = append(out, b.service+"="+b.image)
	}
	sort.Strings(out)
	return strings.Join(out, " ")
}

// cancelledAt deploys req over up with Cancel pressed around Docker command number at, and returns what the deploy's record
// says and the host afterwards. A second press comes long enough after the first to count.
func cancelledAt(t *testing.T, req DeployRequestedEvent, up map[string]box, images map[string]string, mode string, at, presses int) (Frame, *boxes) {
	t.Helper()
	ctx, stop := withJobStop(t.Context())
	press := func() {
		for range presses {
			stop.stop()
			stop.mu.Lock()
			if !stop.late.IsZero() {
				stop.late = stop.late.Add(-cancelAgain)
			}
			stop.mu.Unlock()
		}
	}
	d := &boxes{up: maps.Clone(up), images: images, at: at, mode: mode, press: press}
	e := NewShellExecutor(d.run, ExecutorConfig{}, testLogger())
	e.healthyPoll = time.Millisecond
	var end Frame
	logs := newLogStream(req.ID, func(Frame) {})
	e.deployBuilt(ctx, req, req.Image, t.TempDir(), func(f Frame) {
		if f.Type == FrameDeployResult {
			out := stop.answer(f)
			end = out[len(out)-1]
		}
	}, logs)
	logs.close()
	return end, d
}

// Cancel is pressed once, or twice, at every Docker command of every kind of deploy: before it did anything, after Docker did
// it but before it could say so, and just after. The record always says what serves, or that nobody knows.
func TestCancel_AtEveryStep_TheRecordSaysWhatServes(t *testing.T) {
	stacks := map[string]struct {
		req      DeployRequestedEvent
		up       map[string]box
		images   map[string]string
		old, new string
	}{
		"run in place":             {DeployRequestedEvent{ID: "d", Strategy: "run", StackSlug: "p", Image: "v2"}, map[string]box{"p": {"v1", "p"}}, nil, "p=v1", "p=v2"},
		"run swap":                 {DeployRequestedEvent{ID: "d", Strategy: "run", StackSlug: "p", Image: "v2", SwapServices: []string{"p"}}, map[string]box{"p": {"v1", "p"}}, nil, "p=v1", "p=v2"},
		"run, then its old images": {DeployRequestedEvent{ID: "d", Strategy: "run", StackSlug: "p", Image: "v2", StackID: "s", KeepImages: []string{"c"}}, map[string]box{"p": {"v1", "p"}}, nil, "p=v1", "p=v2"},
		"compose in place": {DeployRequestedEvent{ID: "d", Strategy: "compose", StackSlug: "p"},
			map[string]box{"p-web-1": {"v1", "web"}, "p-db-1": {"v1", "db"}}, map[string]string{"web": "v2", "db": "v2"}, "db=v1 web=v1", "db=v2 web=v2"},
		"compose swap": {DeployRequestedEvent{ID: "d", Strategy: "compose", StackSlug: "p", SwapServices: []string{"web", "api"}},
			map[string]box{"p-web-1": {"v1", "web"}, "p-api-1": {"v1", "api"}}, map[string]string{"web": "v2", "api": "v2"}, "api=v1 web=v1", "api=v2 web=v2"},
		"compose swap and rest": {DeployRequestedEvent{ID: "d", Strategy: "compose", StackSlug: "p", SwapServices: []string{"web"}},
			map[string]box{"p-web-1": {"v1", "web"}, "p-db-1": {"v1", "db"}}, map[string]string{"web": "v2", "db": "v2"}, "db=v1 web=v1", "db=v2 web=v2"},
	}
	for name, st := range stacks {
		for _, mode := range []string{killedBefore, killedAfter, returned} {
			for _, presses := range []int{1, 2} {
				for at := 1; ; at++ {
					end, d := cancelledAt(t, st.req, st.up, st.images, mode, at, presses)
					if d.hit == "" {
						break
					}
					where := fmt.Sprintf("%s, %d cancels %s at step %d, %s: recorded %s %q, after %q", name, presses, mode, at, d.hit, end.Status, end.Error, d.log[max(0, len(d.log)-4):])
					if end.OldServes || end.Error == DeployErrorCancelled {
						assert.True(t, end.OldServes, where)
						assert.Equal(t, st.old, d.serving(), where)
					}
					if end.Status == DeployStatusHealthy {
						assert.False(t, end.OldServes, where)
						assert.Equal(t, st.new, d.serving(), where)
						assert.Len(t, end.Services, len(st.up), where)
						continue
					}
					if end.Error != endedLate {
						assert.Equal(t, st.old, d.serving(), where)
						continue
					}
					assert.Equal(t, 2, presses, where)
					for container := range d.up {
						assert.NotRegexp(t, "-(old|next)$", container, "the next deploy would be the first to remove it: "+where)
					}
					if st.req.SwapServices != nil && !strings.Contains(d.hit, " up ") {
						for container := range st.up {
							assert.Contains(t, d.up, container, "the gateway sends to this name: "+where)
						}
					}
				}
			}
		}
	}
}
