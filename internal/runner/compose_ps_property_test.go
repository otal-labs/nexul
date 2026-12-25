package runner

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

// TestContainerRefs_ReadEveryComposePSShape renders the same containers the ways compose versions print them: an
// object per line, one array, one array per line, indented objects, blank lines and CRLF. Each must list them all, but for the
// commands `docker compose run` started, which carry their service's name and serve nothing.
func TestContainerRefs_ReadEveryComposePSShape(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		replicas := rapid.SliceOfN(rapid.IntRange(1, 3), 1, 5).Draw(rt, "replicas")
		var want []containerRef
		entries := make([]composePSEntry, len(replicas))
		for i := range entries {
			svc := fmt.Sprintf("svc%d", i)
			name := fmt.Sprintf("x-%s-%d", svc, replicas[i])
			entries[i] = composePSEntry{Name: name, Service: svc, Labels: json.RawMessage(`"com.docker.compose.oneoff=False,com.docker.compose.project=x"`)}
			if i > 0 && rapid.Bool().Draw(rt, "a one-off") {
				entries[i].Labels = json.RawMessage(`"com.docker.compose.project=x,com.docker.compose.oneoff=True"`)
				continue
			}
			want = append(want, containerRef{name: svc, containerName: name})
		}
		line := func(v any) string {
			b, _ := json.Marshal(v) //nolint:errcheck // marshalling plain test values cannot fail
			return string(b)
		}
		var objects []string
		var indented []string
		for _, e := range entries {
			objects = append(objects, line(e))
			b, _ := json.MarshalIndent(e, "", "  ") //nolint:errcheck // marshalling plain test values cannot fail
			indented = append(indented, string(b))
		}
		var arrays []string
		for _, e := range entries {
			arrays = append(arrays, line([]composePSEntry{e}))
		}
		shapes := map[string]string{
			"object per line":       strings.Join(objects, "\n") + "\n",
			"crlf and blank lines":  strings.Join(objects, "\r\n\r\n") + "\r\n",
			"one array":             line(entries),
			"array per line":        strings.Join(arrays, "\n"),
			"indented objects":      strings.Join(indented, "\n"),
			"array then objects":    line(entries[:1]) + "\n" + strings.Join(objects[1:], "\n"),
			"padded single array":   "\n  " + line(entries) + "  \n",
			"objects with no break": strings.Join(objects, ""),
		}
		for name, out := range shapes {
			cmd := &fakeCmd{composePSOut: out}
			got, whole := newTestExecutor(cmd.run).containerRefs(t.Context(), DeployRequestedEvent{StackSlug: "x", Strategy: "compose"})
			if !whole || fmt.Sprint(got) != fmt.Sprint(want) {
				rt.Fatalf("%s: %q read as %v, want %v", name, out, got, want)
			}
		}
	})
}
