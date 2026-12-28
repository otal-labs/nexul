package stacksync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

var (
	errStore = errors.New("disk full")
	noon     = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
)

// compared is one result of a comparison or an apply as the row keeps it.
type compared struct {
	project     string
	differences int
	failure     string
}

// world is everything the sync reads and writes, in memory; a call named in fail answers that error.
type world struct {
	syncs    map[string]Sync
	repos    map[string]string
	file     string
	stacks   []Stack
	answers  []HostnameAnswer
	refuses  map[string]error
	inactive bool
	fail     map[string]error
	lacks    map[permissions.Action]error

	results []compared
	stopped []string
	pushed  []string
	actions []string
	saved   []Edit
	added   []HostnameAsk
	readers []string
}

func (w *world) note(ev eventbus.OutboxEvent) {
	w.actions = append(w.actions, ev.Payload.(ChangedEvent).Action)
}

func (w *world) Get(_ context.Context, projectID string) (Sync, error) {
	if w.fail["Get"] != nil {
		return Sync{}, w.fail["Get"]
	}
	sy, ok := w.syncs[projectID]
	if !ok {
		return Sync{}, apperrs.ErrNotFound
	}
	return sy, nil
}

func (w *world) Put(_ context.Context, s Sync, ev eventbus.OutboxEvent) error {
	if w.fail["Put"] != nil {
		return w.fail["Put"]
	}
	w.syncs[s.ProjectID] = s
	w.note(ev)
	return nil
}

func (w *world) Delete(_ context.Context, projectID string, ev eventbus.OutboxEvent) error {
	delete(w.syncs, projectID)
	w.note(ev)
	return nil
}

func (w *world) Pushed(_ context.Context, owner, repo, commit string) error {
	w.pushed = append(w.pushed, owner+"/"+repo+"@"+commit)
	return nil
}

func (w *world) Waiting(context.Context) ([]Sync, error) {
	out := []Sync{}
	for _, id := range []string{"pr-1", "pr-2"} {
		if sy, ok := w.syncs[id]; ok && sy.Enabled {
			out = append(out, sy)
		}
	}
	return out, w.fail["Waiting"]
}

func (w *world) Compared(_ context.Context, s Sync, _ time.Time, differences int, failure string, ev eventbus.OutboxEvent) error {
	w.results = append(w.results, compared{s.ProjectID, differences, failure})
	w.note(ev)
	return nil
}

func (w *world) Applied(ctx context.Context, s Sync, at time.Time, differences int, ev eventbus.OutboxEvent) error {
	return w.Compared(ctx, s, at, differences, "", ev)
}

func (w *world) Stop(_ context.Context, s Sync, why string, ev eventbus.OutboxEvent) error {
	w.stopped = append(w.stopped, s.ProjectID+": "+why)
	w.note(ev)
	return nil
}

func (w *world) ProjectOf(_ context.Context, owner, repo string) (string, error) {
	if w.fail["ProjectOf"] != nil {
		return "", w.fail["ProjectOf"]
	}
	if w.repos[owner+"/"+repo] == "" {
		return "", apperrs.ErrNotFound
	}
	return w.repos[owner+"/"+repo], nil
}

func (w *world) Read(ctx context.Context, _, _, _ string) ([]byte, error) {
	a, _ := identity.ActorFromCtx(ctx)
	w.readers = append(w.readers, a.ID)
	return []byte(w.file), w.fail["Read"]
}

func (w *world) Active(context.Context, string) (bool, error) { return !w.inactive, w.fail["Active"] }

func (w *world) List(context.Context, string) ([]Stack, error) {
	return slices.Clone(w.stacks), w.fail["List"]
}

func (w *world) Check(_ context.Context, _ string, e Edit) error { return w.refuses["check "+e.Name] }

func (w *world) Save(_ context.Context, _ string, e Edit) error {
	if w.refuses["save "+e.Name] != nil {
		return w.refuses["save "+e.Name]
	}
	w.saved = append(w.saved, e)
	return nil
}

func (w *world) CheckHostnames(_ context.Context, asks []HostnameAsk) ([]HostnameAnswer, error) {
	if w.answers == nil {
		return make([]HostnameAnswer, len(asks)), w.fail["CheckHostnames"]
	}
	return w.answers, w.fail["CheckHostnames"]
}

func (w *world) AddHostname(_ context.Context, ask HostnameAsk, _ string) error {
	w.added = append(w.added, ask)
	return w.refuses["add "+ask.Route.Hostname]
}

func (w *world) RequireProject(_ context.Context, _ string, a permissions.Action) error {
	return w.lacks[a]
}

// newWorld is project pr-1, compared with nexul.yml of acme/shop, holding the one stack web on m1.
func newWorld(file string) (*Service, *world) {
	w := &world{
		syncs: map[string]Sync{"pr-1": {ProjectID: "pr-1", Owner: "acme", Repo: "shop", Path: "nexul.yml", Enabled: true, EnabledBy: "u-alice"}},
		repos: map[string]string{"acme/shop": "pr-1", "acme/other": "pr-2"}, file: file,
		stacks:  []Stack{{ID: "st-1", Name: "web", Slug: "web", Machine: "m1", Strategy: "compose", Branch: "main", Services: []string{"app"}}},
		refuses: map[string]error{}, fail: map[string]error{}, lacks: map[permissions.Action]error{},
	}
	return New(Deps{Repo: w, Repos: w, Files: w, Accounts: w, Stacks: w, Gate: w, Slug: strings.ToLower, Now: func() time.Time { return noon }}), w
}

func alice(t *testing.T) context.Context {
	t.Helper()
	return identity.WithActor(t.Context(), identity.Actor{ID: "u-alice", Session: true})
}

const (
	changedBranch = goodStack + "    branch: next\n"
	routed        = goodStack + "    hostnames:\n      - {hostname: a.example.com, service: app, port: 80}\n      - {hostname: b.example.com, service: app, port: 81}\n"
)

func TestService_RefusesWhoMayNotAndTouchesNothing(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		action permissions.Action
		use    func(*Service, context.Context) error
	}{
		"get":    {permissions.StacksRead, func(s *Service, ctx context.Context) error { _, err := s.Get(ctx, "pr-1"); return err }},
		"export": {permissions.StacksRead, func(s *Service, ctx context.Context) error { _, err := s.Export(ctx, "pr-1"); return err }},
		"plan":   {permissions.StacksWrite, func(s *Service, ctx context.Context) error { _, err := s.Plan(ctx, "pr-1"); return err }},
		"apply":  {permissions.StacksWrite, func(s *Service, ctx context.Context) error { _, err := s.Apply(ctx, "pr-1", "d"); return err }},
		"save": {permissions.StacksWrite, func(s *Service, ctx context.Context) error {
			_, err := s.Save(identitytest.OwnDevice(ctx), "pr-1", "acme", "shop", "nexul.yml", true)
			return err
		}},
		"remove": {permissions.StacksWrite, func(s *Service, ctx context.Context) error { return s.Remove(identitytest.OwnDevice(ctx), "pr-1") }},
	} {
		s, w := newWorld(changedBranch)
		w.lacks[tc.action] = apperrs.ErrForbidden
		require.ErrorIs(t, tc.use(s, alice(t)), apperrs.ErrForbidden, name)
		assert.Empty(t, w.actions, name)
		assert.Empty(t, w.readers, name)
		s.d.Gate = nil
		require.ErrorIs(t, tc.use(s, alice(t)), apperrs.ErrForbidden, "%s with no gate wired", name)
	}
}

func TestSave_HoldsTheFileToARepositoryOfItsOwnProject(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		repo, path string
		fail       string
		want       error
	}{
		"another project's repository": {"other", "nexul.yml", "", apperrs.ErrInvalid},
		"a repository nobody attached": {"gone", "nexul.yml", "", apperrs.ErrInvalid},
		"a path out of the repository": {"shop", "../other/nexul.yml", "", apperrs.ErrInvalid},
		"no YAML file":                 {"shop", ".env", "", apperrs.ErrInvalid},
		"a read that failed":           {"shop", "nexul.yml", "ProjectOf", errStore},
		"a row that is not written":    {"shop", "nexul.yml", "Put", errStore},
	} {
		s, w := newWorld("")
		delete(w.syncs, "pr-1")
		w.fail[tc.fail] = errStore
		_, err := s.Save(identitytest.OwnDevice(alice(t)), "pr-1", "acme", tc.repo, tc.path, true)
		require.ErrorIs(t, err, tc.want, name)
		assert.Empty(t, w.syncs, name)
	}
	s, w := newWorld("")
	bob := identity.WithActor(t.Context(), identity.Actor{ID: "u-bob", Session: true})
	sy, err := s.Save(identitytest.OwnDevice(bob), "pr-1", " acme ", "shop", "/deploy//nexul.yml", false)
	require.NoError(t, err)
	assert.Equal(t, Sync{ProjectID: "pr-1", Owner: "acme", Repo: "shop", Path: "deploy/nexul.yml", EnabledBy: "u-bob", UpdatedAt: noon}, *sy)
	require.NoError(t, s.Remove(identitytest.OwnDevice(bob), "pr-1"))
	assert.Equal(t, []string{"saved", "removed"}, w.actions)
	sy, err = s.Get(bob, "pr-1")
	require.NoError(t, err)
	assert.Nil(t, sy, "a project with no file has no sync")
	w.fail["Get"] = errStore
	_, err = s.Get(bob, "pr-1")
	require.ErrorIs(t, err, errStore)
}

func TestPlan_RefusesWhatItCannotRead(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		set  func(*world)
		want error
		says string
	}{
		"a sync that is off":              {func(w *world) { w.syncs["pr-1"] = Sync{ProjectID: "pr-1"} }, apperrs.ErrInvalid, "a person switches that on"},
		"no sync":                         {func(w *world) { clear(w.syncs) }, apperrs.ErrInvalid, "a person switches that on"},
		"a repository moved to a project": {func(w *world) { w.repos["acme/shop"] = "pr-2" }, apperrs.ErrInvalid, "not a repository of this project"},
		"a file that is gone":             {func(w *world) { w.fail["Read"] = apperrs.ErrNotFound }, apperrs.ErrNotFound, "nexul.yml is not on the default branch of acme/shop"},
		"a host that is away":             {func(w *world) { w.fail["Read"] = apperrs.ErrRetryable }, apperrs.ErrRetryable, ""},
		"a file that is no stacks file":   {func(w *world) { w.file = "version: 2\n" }, apperrs.ErrInvalid, "nexul.yml: line 1"},
		"one stack twice":                 {func(w *world) { w.file = goodStack + "  - name: web\n    machine: m1\n" }, apperrs.ErrInvalid, "nexul.yml: line 5: this stack is on line 3"},
		"stacks that can't be read":       {func(w *world) { w.fail["List"] = errStore }, errStore, ""},
		"a check that failed":             {func(w *world) { w.refuses["check web"] = errStore }, errStore, ""},
		"a new stack's check that failed": {func(w *world) { w.stacks, w.refuses["check web"] = nil, errStore }, errStore, ""},
		"a hostname check that failed":    {func(w *world) { w.file, w.fail["CheckHostnames"] = routed, errStore }, errStore, ""},
	} {
		s, w := newWorld(changedBranch)
		tc.set(w)
		_, err := s.Plan(alice(t), "pr-1")
		require.ErrorIs(t, err, tc.want, name)
		require.ErrorContains(t, err, tc.says, name)
	}
}

func TestApply_WritesOnlyThePlanItWasGiven(t *testing.T) {
	t.Parallel()
	s, w := newWorld(changedBranch)
	p, err := s.Plan(alice(t), "pr-1")
	require.NoError(t, err)
	for name, digest := range map[string]string{"none": "", "another plan's": strings.Repeat("0", 64)} {
		_, err := s.Apply(alice(t), "pr-1", digest)
		require.ErrorIs(t, err, apperrs.ErrConflict, name)
	}
	w.stacks[0].Branch = "moved"
	_, err = s.Apply(alice(t), "pr-1", p.Digest)
	require.ErrorIs(t, err, apperrs.ErrConflict, "the stack changed since")
	w.refuses["check web"] = fmt.Errorf("%w: m1 is not yours", apperrs.ErrForbidden)
	p, err = s.Plan(alice(t), "pr-1")
	require.NoError(t, err)
	assert.True(t, p.Blocked)
	assert.Equal(t, "m1 is not yours", p.Changes[0].Blocked)
	_, err = s.Apply(alice(t), "pr-1", p.Digest)
	require.ErrorIs(t, err, apperrs.ErrConflict, "a plan that can't all be made makes nothing")
	assert.Empty(t, w.saved)
	assert.Empty(t, w.results)

	delete(w.refuses, "check web")
	p, err = s.Plan(alice(t), "pr-1")
	require.NoError(t, err)
	done, err := s.Apply(alice(t), "pr-1", p.Digest)
	require.NoError(t, err)
	assert.Empty(t, done.Error)
	require.Len(t, w.saved, 1)
	assert.Equal(t, "st-1", w.saved[0].StackID)
	assert.Equal(t, "next", *w.saved[0].Branch)
	assert.Equal(t, []compared{{project: "pr-1"}}, w.results)
	assert.Equal(t, []string{"applied"}, w.actions)
}

func TestApply_StopsAtTheFirstThatFailsAndRecordsWhatIsLeft(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		err  error
		says string
	}{
		"a refusal is told":       {fmt.Errorf("%w: a.example.com answers already", apperrs.ErrConflict), "stopped at web: a.example.com answers already"},
		"a failure of ours isn't": {errStore, "stopped at web: it failed on the server"},
	} {
		s, w := newWorld(strings.Replace(routed, "    hostnames:", "    branch: next\n    hostnames:", 1))
		w.refuses["add a.example.com"] = tc.err
		p, err := s.Plan(alice(t), "pr-1")
		require.NoError(t, err)
		require.Len(t, p.Changes, 3)
		done, err := s.Apply(alice(t), "pr-1", p.Digest)
		require.NoError(t, err)
		assert.Equal(t, tc.says, done.Error, name)
		assert.Len(t, done.Done, 1, name)
		assert.Len(t, w.added, 1, "%s: the second hostname is not tried", name)
		assert.Equal(t, []compared{{project: "pr-1", differences: 2}}, w.results, name)
		assert.Equal(t, []string{"failed"}, w.actions, name)
	}
}

func TestHandlePush_NotesOnlyTheDefaultBranch(t *testing.T) {
	t.Parallel()
	s, w := newWorld("")
	push := func(body string) error {
		return s.HandlePush(t.Context(), eventbus.Event{Topic: TopicPush, Payload: json.RawMessage(body)})
	}
	require.ErrorIs(t, push(`{"owner":`), apperrs.ErrFatal, "a retry reads the same bytes")
	for _, body := range []string{
		`{"owner":"acme","repo":"shop","branch":"next","default_branch":"main","sha":"abc"}`,
		`{"owner":"acme","repo":"shop","branch":"main","sha":"abc"}`,
		`{"owner":"acme","repo":"shop","branch":"main","default_branch":"main"}`,
	} {
		require.NoError(t, push(body))
	}
	assert.Empty(t, w.pushed)
	require.NoError(t, push(`{"owner":"acme","repo":"shop","branch":"main","default_branch":"main","sha":"abc"}`))
	assert.Equal(t, []string{"acme/shop@abc"}, w.pushed)
}

func TestCompareWaiting_ReadsAsWhoSwitchedItOnAndAppliesNothing(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		set     func(*world)
		err     error
		result  []compared
		stopped bool
		action  string
	}{
		"a difference": {func(*world) {}, nil, []compared{{project: "pr-1", differences: 1}}, false, "compared"},
		"a file it refuses": {func(w *world) { w.file = "version: 2\n" }, nil,
			[]compared{{project: "pr-1", failure: "nexul.yml: line 1: version must be 1"}}, false, "failed"},
		"a git host that is away": {func(w *world) { w.fail["Read"] = apperrs.ErrRetryable }, nil,
			[]compared{{project: "pr-1", failure: "The file could not be read from the git host. The next push tries again."}}, false, "failed"},
		"a closed account":                    {func(w *world) { w.inactive = true }, nil, nil, true, "stopped"},
		"a person without the right any more": {func(w *world) { w.lacks[permissions.StacksWrite] = apperrs.ErrForbidden }, nil, nil, true, "stopped"},
		"a check of the right that failed":    {func(w *world) { w.lacks[permissions.StacksWrite] = errStore }, errStore, nil, false, ""},
		"an account that could not be read":   {func(w *world) { w.fail["Active"] = errStore }, errStore, nil, false, ""},
		"a waiting list that can't be read":   {func(w *world) { w.fail["Waiting"] = errStore }, errStore, nil, false, ""},
	} {
		s, w := newWorld(changedBranch)
		tc.set(w)
		require.ErrorIs(t, s.CompareWaiting(t.Context()), tc.err, name)
		assert.Equal(t, tc.result, w.results, name)
		assert.Equal(t, tc.stopped, len(w.stopped) == 1, name)
		assert.Equal(t, tc.action, strings.Join(w.actions, " "), name)
		assert.Empty(t, w.saved, name)
		for _, r := range w.readers {
			assert.Equal(t, "u-alice", r, name)
		}
	}
}

func TestCompareWaiting_OneThatFailsHoldsUpNoOther(t *testing.T) {
	t.Parallel()
	s, w := newWorld(goodStack)
	w.syncs["pr-2"] = Sync{ProjectID: "pr-2", Owner: "acme", Repo: "other", Path: "nexul.yml", Enabled: true, EnabledBy: "u-bob"}
	w.repos["acme/shop"] = "pr-3"
	require.NoError(t, s.CompareWaiting(t.Context()))
	require.Len(t, w.results, 2)
	assert.Contains(t, w.results[0].failure, "not a repository of this project")
	assert.Equal(t, compared{project: "pr-2"}, w.results[1])
}

func TestRun_ComparesAfterEachCommitUntilItIsStopped(t *testing.T) {
	t.Parallel()
	s, w := newWorld(changedBranch)
	w.fail["Active"] = errStore
	ctx, stop := context.WithCancel(t.Context())
	passes := 0
	committed := make(chan struct{})
	close(committed)
	s.Run(ctx, func() <-chan struct{} {
		if passes++; passes == 2 {
			w.fail = nil
			stop()
			return nil
		}
		return committed
	}, slog.New(slog.DiscardHandler))
	assert.Equal(t, 2, passes)
	assert.Equal(t, []compared{{project: "pr-1", differences: 1}}, w.results, "a pass that failed is made up by the next")
}

func TestHandler_AnswersEachRoute(t *testing.T) {
	t.Parallel()
	s, w := newWorld(goodStack)
	send := func(who identity.Actor, method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(identity.WithActor(t.Context(), who), method, "/api/projects/pr-1/stack-sync"+path, strings.NewReader(body))
		NewHandler(s).Routes().ServeHTTP(rec, req)
		return rec
	}
	token, person := identity.Actor{ID: "u-alice"}, identity.Actor{ID: "u-alice", Session: true}
	const settings = `{"owner":"acme","repo":"shop","path":"nexul.yml","enabled":true}`
	assert.Equal(t, http.StatusForbidden, send(token, http.MethodPut, "", settings).Code, "a file is picked in the web app")
	assert.Equal(t, http.StatusForbidden, send(token, http.MethodDelete, "", "").Code)
	assert.Empty(t, w.actions)
	assert.Equal(t, http.StatusBadRequest, send(person, http.MethodPut, "", `{"`).Code)
	assert.Equal(t, http.StatusBadRequest, send(person, http.MethodPost, "/apply", `{"`).Code)
	assert.Equal(t, http.StatusConflict, send(token, http.MethodPost, "/apply", `{"digest":"old"}`).Code)

	assert.Equal(t, http.StatusOK, send(person, http.MethodPut, "", settings).Code)
	got := send(token, http.MethodGet, "", "")
	assert.Equal(t, http.StatusOK, got.Code)
	assert.Contains(t, got.Body.String(), `"path":"nexul.yml"`)
	assert.Contains(t, send(token, http.MethodGet, "/file", "").Body.String(), "name: web")
	var p Plan
	require.NoError(t, json.Unmarshal(send(token, http.MethodGet, "/plan", "").Body.Bytes(), &p))
	assert.Equal(t, http.StatusOK, send(token, http.MethodPost, "/apply", `{"digest":"`+p.Digest+`"}`).Code)
	assert.Equal(t, http.StatusNoContent, send(person, http.MethodDelete, "", "").Code)
	assert.JSONEq(t, `{"sync":null}`, send(token, http.MethodGet, "", "").Body.String())
}

func TestStackSyncTool_HasNoPlanForWhoMayNotApplyOne(t *testing.T) {
	t.Parallel()
	s, w := newWorld(changedBranch)
	call := func(args string) (any, error) { return MCPTools(s)[0].Call(alice(t), json.RawMessage(args)) }
	res, err := call(`{"project_id":"pr-1"}`)
	require.NoError(t, err)
	digest := res.(syncResult).Plan.Digest
	w.lacks[permissions.StacksWrite] = apperrs.ErrForbidden
	res, err = call(`{"project_id":"pr-1"}`)
	require.NoError(t, err)
	assert.Nil(t, res.(syncResult).Plan)
	assert.Equal(t, []string{"plan"}, res.(syncResult).Omitted)
	_, err = call(`{"project_id":"pr-1","apply":"` + digest + `"}`)
	require.ErrorIs(t, err, apperrs.ErrForbidden)
	assert.Empty(t, w.saved)
	file, err := call(`{"project_id":"pr-1","export":true}`)
	require.NoError(t, err)
	assert.Contains(t, file.(fileAnswer).File, "name: web")

	clear(w.syncs)
	res, err = call(`{"project_id":"pr-1"}`)
	require.NoError(t, err)
	assert.Equal(t, syncResult{}, res)
}
