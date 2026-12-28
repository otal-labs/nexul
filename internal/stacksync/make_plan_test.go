package stacksync

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

const twoStacks = "version: 1\nstacks:\n  - name: web\n    machine: m1\n    branch: next\n    ports: [\"8080:80\"]\n    env: [DB_NAME, NEW_ONE]\n" +
	"  - name: api\n    machine: m2\n    repository: acme/api\n    env: [API_NAME]\n    hostnames:\n      - {hostname: api.example.com, service: app, port: 80}\n"

func TestPlan_ListsEachDifferenceAndRemovesNothing(t *testing.T) {
	t.Parallel()
	s, w := newWorld(twoStacks)
	w.stacks[0].Env, w.stacks[0].Ports = []string{"DB_NAME", "OLD_ONE"}, []string{"80:80"}
	w.stacks[0].Routes = []Route{{Hostname: "web.example.com", Service: "app", Port: 80}}
	w.stacks = append(w.stacks, Stack{ID: "st-2", Name: "worker", Machine: "m1"}, Stack{ID: "st-3", Name: "postgres", Machine: "m1", Template: "postgres"})
	p, err := s.Plan(alice(t), "pr-1")
	require.NoError(t, err)
	require.Len(t, p.Changes, 2)
	assert.Equal(t, KindChange, p.Changes[0].Kind)
	assert.Equal(t, []Field{{"branch", "main", "next"}, {"ports", "80:80", "8080:80"}}, p.Changes[0].Fields)
	assert.Equal(t, KindCreate, p.Changes[1].Kind)
	assert.Equal(t, []Field{{"repository", "", "acme/api"}, {"compose_path", "", "docker-compose.yml"}}, p.Changes[1].Fields)
	assert.Equal(t, []Unlisted{{Stack: "web", Machine: "m1", Hostname: "web.example.com"}, {Stack: "worker", Machine: "m1"}}, p.Unlisted, "a template's stack is none of the file's")
	assert.Equal(t, []string{
		"web has no NEW_ONE yet: set its value in the app.", "web has OLD_ONE, which the file doesn't name; it stays.",
		"api has no API_NAME yet: set its value in the app.", "api.example.com waits: deploy api once it is created, then compare again.",
	}, p.Notes)
	assert.False(t, p.Blocked)
	again, err := s.Plan(alice(t), "pr-1")
	require.NoError(t, err)
	assert.Equal(t, p.Digest, again.Digest)
	w.file += "# a comment\n"
	again, err = s.Plan(alice(t), "pr-1")
	require.NoError(t, err)
	assert.NotEqual(t, p.Digest, again.Digest, "a digest names the text that was read")
}

func TestPlan_BlocksWhatAFileHasNoSayIn(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		file string
		set  func(*world)
		says string
	}{
		"two stacks of one name": {goodStack, func(w *world) { w.stacks = append(w.stacks, Stack{ID: "st-2", Name: "web", Machine: "m1"}) }, "two stacks have this name"},
		"a template's stack":     {goodStack, func(w *world) { w.stacks[0].Template = "postgres" }, "service template"},
		"another strategy":       {goodStack + "    strategy: run\n", func(*world) {}, "make a new stack, move the hostnames to it, then delete this one"},
		"a new run stack":        {goodStack + "    strategy: run\n", func(w *world) { w.stacks = nil }, "a run stack is created in the app"},
		"a stack they may not make": {goodStack, func(w *world) {
			w.stacks, w.refuses["check web"] = nil, fmt.Errorf("%w: m1 is not yours", apperrs.ErrForbidden)
		}, "m1 is not yours"},
		"a hostname that moves": {routed, func(w *world) {
			w.stacks[0].Routes = []Route{{Hostname: "a.example.com", Service: "app", Port: 8080}, {Hostname: "b.example.com", Port: 81}}
		}, "moving a hostname takes it down first"},
		"a hostname it may not take":     {routed, func(w *world) { w.answers = []HostnameAnswer{{Refused: "taken"}, {}} }, "taken"},
		"hostnames nobody may add there": {routed, func(w *world) { w.fail["CheckHostnames"] = fmt.Errorf("%w: no DNS", apperrs.ErrForbidden) }, "no DNS"},
	} {
		s, w := newWorld(tc.file)
		tc.set(w)
		p, err := s.Plan(alice(t), "pr-1")
		require.NoError(t, err, name)
		assert.True(t, p.Blocked, name)
		require.NotEmpty(t, p.Changes, name)
		assert.Contains(t, p.Changes[0].Blocked, tc.says, name)
	}
}

func TestPlan_AHostnameSaysWhatItStartsAndWaitsFor(t *testing.T) {
	t.Parallel()
	s, w := newWorld(routed)
	w.answers = []HostnameAnswer{{Starts: "the gateway of m1", Replaces: "*.example.com"}, {Waits: "the gateway has to run first."}}
	p, err := s.Plan(alice(t), "pr-1")
	require.NoError(t, err)
	require.Len(t, p.Changes, 1)
	assert.Equal(t, "a.example.com", p.Changes[0].Hostname)
	assert.Equal(t, "the gateway of m1", p.Changes[0].Starts)
	assert.Equal(t, []Field{{"goes to", "whatever *.example.com does", "app:80"}}, p.Changes[0].Fields)
	assert.Equal(t, []string{"b.example.com waits: the gateway has to run first."}, p.Notes)

	w.stacks[0].Services, w.stacks[0].Imported = nil, true
	w.file = routed + "    repository: acme/shop\n"
	p, err = s.Plan(alice(t), "pr-1")
	require.NoError(t, err)
	require.Len(t, p.Changes, 1, "a service nobody has seen takes no hostname yet")
	require.Len(t, p.Notes, 3)
	assert.Contains(t, p.Notes[0], "started outside Nexul")
	assert.Contains(t, p.Notes[1], "a.example.com waits: web has no service called app yet")
}

func TestExport_IsTheFileThatChangesNothing(t *testing.T) {
	t.Parallel()
	s, w := newWorld("")
	w.stacks[0].Repository, w.stacks[0].Compose, w.stacks[0].Ports, w.stacks[0].Env = "acme/shop", "docker-compose.yml", []string{"8080:80"}, []string{"DB_NAME"}
	w.stacks[0].Routes = []Route{{Hostname: "web.example.com", Service: "app", Port: 80}, {Hostname: "old.example.com", Port: 80}}
	w.stacks = append(w.stacks, Stack{ID: "st-2", Name: "postgres", Machine: "m1", Template: "postgres"})
	text, err := s.Export(alice(t), "pr-1")
	require.NoError(t, err)
	assert.Contains(t, text, "# Left out: postgres on m1, made from a service template.")
	assert.NotContains(t, text, "old.example.com", "a hostname whose service nobody knows can't be written")
	w.file = text
	p, err := s.Plan(alice(t), "pr-1")
	require.NoError(t, err)
	assert.Empty(t, p.Changes)
	assert.Empty(t, p.Notes)
	w.file = strings.Replace(text, "acme/shop", "Acme/Shop", 1)
	p, err = s.Plan(alice(t), "pr-1")
	require.NoError(t, err)
	assert.Empty(t, p.Changes, "a repository's capitals are its host's")
	w.fail["List"] = errStore
	_, err = s.Export(alice(t), "pr-1")
	require.ErrorIs(t, err, errStore)
}

// TestExport_LeavesOutWhatAFileCannotSay: one value the reader refuses would refuse the whole file Nexul just wrote.
func TestExport_LeavesOutWhatAFileCannotSay(t *testing.T) {
	t.Parallel()
	for name, set := range map[string]func(*Stack){
		"variables with dots and hyphens": func(st *Stack) { st.Env = []string{"discovery.type", "my-flag"} },
		"a variable with a space":         func(st *Stack) { st.Env = []string{"DB_NAME", "TWO WORDS"} },
		"a wildcard hostname": func(st *Stack) {
			st.Routes = []Route{{Hostname: "*.example.com", Service: "app", Port: 80}, {Hostname: "web.example.com", Service: "app", Port: 80}}
		},
		"a branch with other signs": func(st *Stack) { st.Repository, st.Branch = "acme/shop", "release@2 é" },
		"paths outside a checkout":  func(st *Stack) { st.Compose, st.Dockerfile = "/srv/web/compose.yml", "../Dockerfile" },
		"a port range by name":      func(st *Stack) { st.Ports = []string{"${PORT}:80"} },
		"a long name in Japanese":   func(st *Stack) { st.Name = strings.Repeat("店", 100) },
		"a name of two lines":       func(st *Stack) { st.Name = "web\nshop" },
	} {
		s, w := newWorld("")
		w.stacks[0].Services = []string{"app"}
		set(&w.stacks[0])
		text, err := s.Export(alice(t), "pr-1")
		require.NoError(t, err, name)
		w.file = text
		p, err := s.Plan(alice(t), "pr-1")
		require.NoError(t, err, name+"\n"+text)
		assert.Empty(t, p.Changes, name)
	}
}
