package runner

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const swapNoteText = `{"name":"api-web-1","old":"c1","new":"c2","new_name":"api-web-2"}`

// The note is what tells a dead runner's second container from one a person made, so it is there from before the first
// rename until the old container is gone, and never after a swap that ended.
func TestShellExecutor_Build_ComposeSwap_IsNotedWhileItIsUnderWay(t *testing.T) {
	for name, state := range map[string]string{"a swap that goes through": stateHealthy, "one whose new container is sick": stateUnhealthy} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				docker := swapComposeScript(composeConfig, state)
				docker.answers["docker inspect --format {{.Id}} api-web-1 api-web-2"] = []scripted{{out: "c1\nc2\n"}}
				dir, seen := t.TempDir(), 0
				e := newTestExecutor(func(ctx context.Context, wd string, logf func(string), name string, args ...string) error {
					for _, step := range []string{"inspect --format {{json .State}} api-web-2", "rename", "stop", "rm -f api-web-1-old"} {
						if strings.HasPrefix(strings.Join(args, " "), step) {
							raw, err := os.ReadFile(filepath.Join(dir, "api"))
							require.NoError(t, err, step)
							assert.JSONEq(t, swapNoteText, string(raw))
							seen++
						}
					}
					return docker.run(ctx, wd, logf, name, args...)
				})
				e.unfinishedSwaps = dir
				e.Build(t.Context(), composeSwapRequest(t), (&frameRecorder{}).send)
				assert.NotZero(t, seen)
				assert.NoFileExists(t, filepath.Join(dir, "api"))
			})
		})
	}
}

func TestShellExecutor_FinishComposeSwaps_LeavesOneContainerAndNothingAPersonChanged(t *testing.T) {
	const old, next = "docker stop c1", "docker rm -f c2"
	for name, tt := range map[string]struct {
		found scripted
		old   string // the old container's state, running when empty
		want  []string
		kept  bool
	}{
		"killed while the new container booted":      {found: scripted{out: "c1 api-web-1\nc2 api-web-2\n"}, want: []string{next}},
		"the old one has stopped since":              {found: scripted{out: "c1 api-web-1\nc2 api-web-2\n"}, old: "exited"},
		"killed between the renames":                 {found: scripted{out: "c1 api-web-1-old\nc2 api-web-2\n"}, want: []string{"docker rename c2 api-web-1", old, "docker rm -f c1"}},
		"killed before it stopped the old container": {found: scripted{out: "c1 api-web-1-old\nc2 api-web-1\n"}, want: []string{old, "docker rm -f c1"}},
		"the old one is gone already":                {found: scripted{out: "c2 api-web-1\n"}},
		"compose has replaced the old one since":     {found: scripted{out: "c5 api-web-1\nc2 api-web-2\n"}},
		"a person renamed the old one since":         {found: scripted{out: "c1 keep-this\nc2 api-web-1\n"}},
		"another container took the name since":      {found: scripted{out: "c1 api-web-1-old\nc2 api-web-2\nc5 api-web-1\n"}},
		"Docker does not answer":                     {found: scripted{err: errors.New("cannot connect to the daemon")}, kept: true},
	} {
		t.Run(name, func(t *testing.T) {
			docker := &scriptCmd{answers: map[string][]scripted{"docker ps -a": {tt.found},
				"docker inspect --format {{json .State}} c1": {{out: fmt.Sprintf(`{"Status":%q}`, cmp.Or(tt.old, "running"))}}}}
			e := newTestExecutor(docker.run)
			e.unfinishedSwaps = t.TempDir()
			note := filepath.Join(e.unfinishedSwaps, "api")
			require.NoError(t, os.WriteFile(note, []byte(swapNoteText), 0o600))
			e.FinishComposeSwaps(t.Context())
			assert.Equal(t, tt.want, docker.order("docker rename", "docker stop", "docker rm"))
			_, err := os.Stat(note)
			assert.Equal(t, tt.kept, err == nil, "a note Docker did not answer for is looked at again")
		})
	}
}
