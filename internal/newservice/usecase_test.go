package newservice

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

var (
	errStore = errors.New("disk full")
	noon     = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	aliceIs  = identity.Actor{ID: "u-alice"}
)

// world is GitHub, Nexul's builds and the stored runs in memory; a call named in fail answers that error.
type world struct {
	runs     map[string]Run
	accounts []Account
	source   Source
	held     map[string]Origin
	hostname HostnameAnswer
	unfilled int
	fail     map[string]error
	lacks    map[permissions.Action]error
	clock    time.Time

	made    []string
	actions []string
	onMake  func(string)
}

func (w *world) make(what string) error {
	if w.onMake != nil {
		w.onMake(what)
	}
	kind, _, _ := strings.Cut(what, " ")
	if w.fail[kind] != nil {
		return w.fail[kind]
	}
	w.made = append(w.made, what)
	return nil
}

func (w *world) store(r Run, ev eventbus.OutboxEvent) error {
	if w.fail["Save"] != nil {
		return w.fail["Save"]
	}
	r.Steps = append([]Step(nil), r.Steps...)
	w.runs[r.ID] = r
	w.actions = append(w.actions, ev.Payload.(ChangedEvent).Action)
	return nil
}

func (w *world) Save(_ context.Context, r Run, ev eventbus.OutboxEvent) error { return w.store(r, ev) }

func (w *world) Get(_ context.Context, id string) (Run, error) {
	r, ok := w.runs[id]
	if !ok {
		return Run{}, fmt.Errorf("new service %s: %w", id, apperrs.ErrNotFound)
	}
	r.Steps = append([]Step(nil), r.Steps...)
	return r, nil
}

func (w *world) ListUnfinished(_ context.Context, projectID, userID string, _ int) ([]Run, error) {
	out := []Run{}
	for _, r := range w.runs {
		if r.ProjectID == projectID && r.UserID == userID && !r.Finished() {
			r.Steps = append([]Step(nil), r.Steps...)
			out = append(out, r)
		}
	}
	return out, w.fail["ListUnfinished"]
}

func (w *world) Delete(_ context.Context, id string, ev eventbus.OutboxEvent) error {
	delete(w.runs, id)
	w.actions = append(w.actions, ev.Payload.(ChangedEvent).Action)
	return nil
}

func (w *world) RequireProject(_ context.Context, _ string, a permissions.Action) error {
	return w.lacks[a]
}
func (w *world) Require(_ context.Context, _ string, a permissions.Action) error { return w.lacks[a] }
func (w *world) RequireAnywhere(_ context.Context, a permissions.Action) error   { return w.lacks[a] }

// gitHub is world as GitHub, whose Create would otherwise meet the store's.
type gitHub struct{ *world }

func (g gitHub) Accounts(context.Context, string) ([]Account, error) {
	return g.accounts, g.fail["Accounts"]
}
func (g gitHub) Source(context.Context, string, string, string) (Source, error) {
	return g.source, g.fail["Source"]
}

func (g gitHub) Origin(_ context.Context, owner, name string) (Origin, error) {
	if g.fail["Origin"] != nil {
		return Origin{}, g.fail["Origin"]
	}
	o, ok := g.held[strings.ToLower(owner+"/"+name)]
	if !ok {
		return Origin{}, apperrs.ErrNotFound
	}
	return o, nil
}

func (g gitHub) Create(_ context.Context, a Answers) error { return g.make("repository " + a.repo()) }
func (g gitHub) Filled(context.Context, string, string) (bool, error) {
	g.unfilled--
	return g.unfilled < 0, g.fail["Filled"]
}

type runs struct{ *world }

func (r runs) Create(_ context.Context, run Run, ev eventbus.OutboxEvent) error {
	return r.store(run, ev)
}

func (w *world) Attach(_ context.Context, _, owner, name string) error {
	return w.make("attach " + owner + "/" + name)
}
func (w *world) CheckStack(context.Context, string, StackAsk) error { return w.fail["CheckStack"] }
func (w *world) MakeStack(_ context.Context, _ string, ask StackAsk) (string, error) {
	return "st-1", w.make("stack " + ask.Owner + "/" + ask.Repo + ":" + ask.Path)
}
func (w *world) Deploy(_ context.Context, stackID string) (string, error) {
	return "d-1", w.make("deploy " + stackID)
}
func (w *world) CheckHostname(context.Context, HostnameAsk) (HostnameAnswer, error) {
	return w.hostname, w.fail["CheckHostname"]
}
func (w *world) AddHostname(_ context.Context, ask HostnameAsk) error {
	return w.make(fmt.Sprintf("hostname %s %s %s:%d", ask.StackID, ask.Hostname, ask.Service, ask.Port))
}

// newWorld is project pr-1 of w-1, which uses the GitHub account Acme and starts services from acme/starter.
func newWorld() (*Service, *world) {
	w := &world{
		runs: map[string]Run{}, held: map[string]Origin{}, fail: map[string]error{}, lacks: map[permissions.Action]error{}, clock: noon,
		accounts: []Account{{Login: "Acme", Access: AccessReady}},
		source: Source{IsTemplate: true, Branch: "main", Candidates: []Candidate{
			{Kind: kindCompose, Path: "compose.yml", Services: []CandidateService{{Name: "web", Ports: []int{3000}}}}, {Kind: "dockerfile", Path: "Dockerfile"},
		}},
	}
	return New(Deps{
		Repo: runs{w}, GitHub: gitHub{w}, Builds: w, Gate: w, CopyWait: time.Nanosecond, Now: func() time.Time { return w.clock },
		WorkspaceOf: func(context.Context, string) (string, error) { return "w-1", w.fail["WorkspaceOf"] },
	}), w
}

func answers() Answers {
	return Answers{Template: "acme/starter", Owner: "acme", Name: "orders", Machine: "m1", Hostname: "Orders.example.com."}
}

func as(t *testing.T, a identity.Actor) context.Context {
	t.Helper()
	return identity.WithActor(t.Context(), a)
}

func started(t *testing.T, s *Service) Run {
	t.Helper()
	r, err := s.Start(as(t, aliceIs), "pr-1", answers())
	require.NoError(t, err)
	return r
}

func states(r Run) string {
	out := []string{}
	for _, st := range r.Steps {
		out = append(out, st.Kind+" "+string(st.Status))
	}
	return strings.Join(out, ", ")
}

func TestStart_TakesEveryRightItsStepsTakeBeforeAnyOfThem(t *testing.T) {
	t.Parallel()
	for _, lacks := range []permissions.Action{permissions.ProjectsWrite, permissions.StacksWrite, permissions.DeploysWrite, permissions.ProjectsCreate, permissions.DNSWrite} {
		s, w := newWorld()
		r := started(t, s)
		w.lacks[lacks] = apperrs.ErrForbidden
		_, err := s.Start(as(t, aliceIs), "pr-1", answers())
		require.ErrorIs(t, err, apperrs.ErrForbidden, lacks)
		_, err = s.Run(as(t, aliceIs), "pr-1", r.ID)
		require.ErrorIs(t, err, apperrs.ErrForbidden, "%s lost since it was started", lacks)
		assert.Empty(t, w.made, lacks)
		assert.Len(t, w.runs, 1, lacks)
	}
	s, w := newWorld()
	w.lacks[permissions.DNSWrite] = apperrs.ErrForbidden
	a := answers()
	a.Hostname = ""
	_, err := s.Start(as(t, aliceIs), "pr-1", a)
	require.NoError(t, err, "a service with no hostname needs no DNS")
	w.fail["WorkspaceOf"] = errStore
	_, err = s.Accounts(as(t, aliceIs), "pr-1")
	require.ErrorIs(t, err, errStore)
	s.d.Gate = nil
	_, err = s.Accounts(as(t, aliceIs), "pr-1")
	require.ErrorIs(t, err, apperrs.ErrForbidden, "no gate wired")
}

func TestService_ARunIsItsPersonsAlone(t *testing.T) {
	t.Parallel()
	s, w := newWorld()
	r := started(t, s)
	for name, tc := range map[string]struct {
		who  identity.Actor
		want error
	}{
		"another person":    {identity.Actor{ID: "u-bob"}, apperrs.ErrNotFound},
		"viewing as them":   {identity.Actor{ID: "u-alice", Viewer: &identity.ViewerRef{}}, apperrs.ErrNotFound},
		"their automation":  {identity.Actor{ID: "u-alice", Automation: &identity.AutomationRef{}}, apperrs.ErrForbidden},
		"their integration": {identity.Actor{ID: "u-alice", Scopes: []string{}}, apperrs.ErrForbidden},
	} {
		ctx := as(t, tc.who)
		_, err := s.Get(ctx, "pr-1", r.ID)
		require.ErrorIs(t, err, tc.want, name)
		_, err = s.Run(ctx, "pr-1", r.ID)
		require.ErrorIs(t, err, tc.want, name)
		require.ErrorIs(t, s.Dismiss(ctx, "pr-1", r.ID), tc.want, name)
		list, err := s.List(ctx, "pr-1")
		assert.Empty(t, list, name)
		if errors.Is(tc.want, apperrs.ErrForbidden) {
			require.ErrorIs(t, err, tc.want, name)
		}
		if tc.who.ID != "u-bob" {
			_, err = s.Accounts(ctx, "pr-1")
			require.ErrorIs(t, err, apperrs.ErrForbidden, "%s: no repository is made for them", name)
		}
	}
	_, err := s.Get(as(t, aliceIs), "pr-2", r.ID)
	require.ErrorIs(t, err, apperrs.ErrNotFound, "through another project")
	_, err = s.Accounts(t.Context(), "pr-1")
	require.ErrorIs(t, err, apperrs.ErrForbidden, "nobody")
	assert.Empty(t, w.made)

	list, err := s.List(as(t, aliceIs), "pr-1")
	require.NoError(t, err)
	assert.Len(t, list, 1)
	w.lacks[permissions.StacksRead] = apperrs.ErrForbidden
	_, err = s.Get(as(t, aliceIs), "pr-1", r.ID)
	require.ErrorIs(t, err, apperrs.ErrForbidden)
	_, err = s.List(as(t, aliceIs), "pr-1")
	require.ErrorIs(t, err, apperrs.ErrForbidden)
}

func TestRun_MakesEachStepOnce(t *testing.T) {
	t.Parallel()
	s, w := newWorld()
	r := started(t, s)
	w.fail["stack"] = fmt.Errorf("%w: m1 is offline", apperrs.ErrConflict)
	r, err := s.Run(as(t, aliceIs), "pr-1", r.ID)
	require.NoError(t, err, "a step that fails is told on the step")
	assert.Equal(t, "repository done, attach done, stack failed, deploy waiting, hostname waiting", states(r))
	assert.Equal(t, "m1 is offline", r.Steps[2].Error)
	assert.Equal(t, "failed", w.actions[len(w.actions)-1])

	delete(w.fail, "stack")
	r, err = s.Run(as(t, aliceIs), "pr-1", r.ID)
	require.NoError(t, err)
	assert.True(t, r.Finished())
	assert.Equal(t, []string{"repository Acme/orders", "attach Acme/orders", "stack Acme/orders:compose.yml", "deploy st-1", "hostname st-1 orders.example.com web:3000"}, w.made)
	assert.Equal(t, "finished", w.actions[len(w.actions)-1])
	assert.Equal(t, "orders.example.com", r.ref(StepHostname))
	list, err := s.List(as(t, aliceIs), "pr-1")
	require.NoError(t, err)
	assert.Empty(t, list)
	require.NoError(t, s.Dismiss(as(t, aliceIs), "pr-1", r.ID))
	assert.Empty(t, w.runs)
}

func TestRun_SaysWhyAStepFailed(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		set  func(*world)
		step int
		says string
	}{
		"a failure of ours is not told": {func(w *world) { w.fail["deploy"] = errStore }, 3, "it failed on the server"},
		"a deploy that took too long":   {func(w *world) { w.fail["deploy"] = context.DeadlineExceeded }, 3, "it took too long; carry on to try again"},
		"a hostname somebody took":      {func(w *world) { w.fail["hostname"] = fmt.Errorf("%w: taken", apperrs.ErrConflict) }, 4, "taken"},
		"a repository nobody can read":  {func(w *world) { w.fail["Filled"] = fmt.Errorf("%w: GitHub is away", apperrs.ErrRetryable) }, 0, "GitHub is away"},
		"files GitHub never copied":     {func(w *world) { w.unfilled = copyTries }, 0, "GitHub is still copying the files into it"},
		"a file gone from the template": {func(w *world) {
			w.onMake = func(what string) {
				if strings.HasPrefix(what, "attach") {
					w.source.Candidates = nil
				}
			}
		}, 2, "has no compose file or Dockerfile"},
		"an account that is gone":   {func(w *world) { w.accounts = nil }, 0, "it uses none you can see yet"},
		"accounts GitHub kept back": {func(w *world) { w.fail["Accounts"] = fmt.Errorf("%w: sign in to GitHub again", apperrs.ErrConflict) }, 0, "sign in to GitHub again"},
		"a name nobody can look up": {func(w *world) { w.fail["Origin"] = errStore }, 0, "it failed on the server"},
		"a repository the App can't open": {func(w *world) {
			w.fail["attach"], w.accounts[0].ManageURL = apperrs.ErrNotFound, "https://github.com/settings/installations/1"
		}, 1, "Add it at https://github.com/settings/installations/1, then carry on"},
		"a repository nobody finds": {func(w *world) { w.fail["attach"] = fmt.Errorf("%w: no such repository", apperrs.ErrNotFound) }, 1, "no such repository"},
	} {
		s, w := newWorld()
		r := started(t, s)
		tc.set(w)
		r, err := s.Run(as(t, aliceIs), "pr-1", r.ID)
		require.NoError(t, err, name)
		assert.Equal(t, StatusFailed, r.Steps[tc.step].Status, name)
		assert.Contains(t, r.Steps[tc.step].Error, tc.says, name)
		assert.Equal(t, r.Steps, w.runs[r.ID].Steps, "%s: the reason is kept", name)
	}
}

func TestRun_ItsReasonIsKeptWhenItsTimeIsUp(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		s, w := newWorld()
		r := started(t, s)
		s.d.CopyWait, w.unfilled = runTimeout/4, copyTries
		r, err := s.Run(as(t, aliceIs), "pr-1", r.ID)
		require.NoError(t, err)
		assert.Equal(t, "it took too long; carry on to try again", r.Steps[0].Error)
		assert.Equal(t, r.Steps, w.runs[r.ID].Steps)
		w.unfilled = 0
		r, err = s.Run(as(t, aliceIs), "pr-1", r.ID)
		require.NoError(t, err)
		assert.True(t, r.Finished())
		assert.Len(t, w.made, 5, "GitHub was asked for the repository once")
	})
}

func TestRun_NothingIsMadeThatIsNotStoredFirst(t *testing.T) {
	t.Parallel()
	s, w := newWorld()
	r := started(t, s)
	w.fail["Save"] = errStore
	_, err := s.Run(as(t, aliceIs), "pr-1", r.ID)
	require.ErrorIs(t, err, errStore)
	assert.Empty(t, w.made)
}

func TestRun_ASecondPressIsRefusedWhileItRuns(t *testing.T) {
	t.Parallel()
	s, w := newWorld()
	r := started(t, s)
	asked := 0
	w.onMake = func(string) {
		asked++
		_, err := s.Run(as(t, aliceIs), "pr-1", r.ID)
		assert.ErrorIs(t, err, apperrs.ErrConflict)
		assert.ErrorIs(t, s.Dismiss(as(t, aliceIs), "pr-1", r.ID), apperrs.ErrConflict)
		live, err := s.Get(as(t, aliceIs), "pr-1", r.ID)
		assert.NoError(t, err)
		assert.Contains(t, states(live), string(StatusRunning))
	}
	r, err := s.Run(as(t, aliceIs), "pr-1", r.ID)
	require.NoError(t, err)
	assert.True(t, r.Finished())
	assert.Equal(t, 5, asked)
}

func TestGet_AStepARestartCutShortReadsAsFailed(t *testing.T) {
	t.Parallel()
	s, w := newWorld()
	r := started(t, s)
	w.runs[r.ID].Steps[1].Status = StatusRunning
	got, err := s.Get(as(t, aliceIs), "pr-1", r.ID)
	require.NoError(t, err)
	assert.Equal(t, StatusFailed, got.Steps[1].Status)
	assert.Contains(t, got.Steps[1].Error, "interrupted")
	list, err := s.List(as(t, aliceIs), "pr-1")
	require.NoError(t, err)
	assert.Equal(t, StatusFailed, list[0].Steps[1].Status)
}

// TestRun_ATakenNameIsOursOnlyFromTheSameTemplateSinceWeAsked: an answer GitHub lost leaves a repository at the name that
// this run made, which is told from anybody else's.
func TestRun_ATakenNameIsOursOnlyFromTheSameTemplateSinceWeAsked(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		origin Origin
		later  time.Duration
		ours   bool
	}{
		"made just then":        {Origin{FullName: "Acme/orders", From: "ACME/starter", CreatedAt: noon.Add(time.Second)}, time.Minute, true},
		"by a clock behind":     {Origin{FullName: "Acme/orders", From: "acme/starter", CreatedAt: noon.Add(-time.Minute)}, time.Minute, true},
		"before it was asked":   {Origin{FullName: "Acme/orders", From: "acme/starter", CreatedAt: noon.Add(-time.Hour)}, time.Minute, false},
		"hours after":           {Origin{FullName: "Acme/orders", From: "acme/starter", CreatedAt: noon.Add(2 * time.Hour)}, 3 * time.Hour, false},
		"from another template": {Origin{FullName: "Acme/orders", From: "acme/other", CreatedAt: noon}, time.Minute, false},
		"from no template":      {Origin{FullName: "Acme/orders", CreatedAt: noon}, time.Minute, false},
	} {
		s, w := newWorld()
		r := started(t, s)
		w.fail["repository"] = apperrs.ErrRetryable
		r, err := s.Run(as(t, aliceIs), "pr-1", r.ID)
		require.NoError(t, err, name)
		require.Equal(t, StatusFailed, r.Steps[0].Status, name)
		assert.Equal(t, noon, w.runs[r.ID].AskedAt, "%s: an answer that was lost says nothing", name)

		w.fail, w.clock = map[string]error{}, noon.Add(tc.later)
		w.held["acme/orders"] = tc.origin
		r, err = s.Run(as(t, aliceIs), "pr-1", r.ID)
		require.NoError(t, err, name)
		assert.Equal(t, tc.ours, r.Finished(), "%s: %s", name, r.Steps[0].Error)
		assert.NotContains(t, w.made, "repository Acme/orders", name)
		if !tc.ours {
			assert.Contains(t, r.Steps[0].Error, "Pick another name", name)
		}
	}
}

func TestRun_WhenGitHubSaysNoItIsForgottenOnlyOnTheFirstTry(t *testing.T) {
	t.Parallel()
	s, w := newWorld()
	r := started(t, s)
	run := func() Run {
		got, err := s.Run(as(t, aliceIs), "pr-1", r.ID)
		require.NoError(t, err)
		return got
	}
	w.fail["repository"] = fmt.Errorf("%w: the name is taken", apperrs.ErrConflict)
	run()
	assert.Zero(t, w.runs[r.ID].AskedAt, "a clear no to the first try: nothing of ours is there")
	w.fail["repository"] = apperrs.ErrRetryable
	run()
	w.clock = noon.Add(time.Minute)
	w.fail["repository"] = fmt.Errorf("%w: the name is taken", apperrs.ErrConflict)
	assert.Contains(t, run().Steps[0].Error, "An earlier try may have made it")
	assert.Equal(t, noon, w.runs[r.ID].AskedAt)
	w.clock = noon.Add(2 * oursWithin)
	assert.NotContains(t, run().Steps[0].Error, "An earlier try")
	assert.Zero(t, w.runs[r.ID].AskedAt, "so long after, this try is the first again")
}

func TestHandler_AnswersEachRoute(t *testing.T) {
	t.Parallel()
	s, w := newWorld()
	send := func(method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		NewHandler(s).Routes().ServeHTTP(rec, httptest.NewRequestWithContext(as(t, aliceIs), method, "/api/projects/pr-1/new-services"+path, strings.NewReader(body)))
		return rec
	}
	body, err := json.Marshal(answers())
	require.NoError(t, err)
	for _, path := range []string{"", "/plan"} {
		assert.Equal(t, http.StatusBadRequest, send(http.MethodPost, path, `{"`).Code, path)
		assert.Equal(t, http.StatusBadRequest, send(http.MethodPost, path, `{}`).Code, path)
	}
	assert.Equal(t, http.StatusNotFound, send(http.MethodGet, "/r-gone", "").Code)
	assert.Equal(t, http.StatusNotFound, send(http.MethodPost, "/r-gone/run", "").Code)
	assert.Equal(t, http.StatusNotFound, send(http.MethodDelete, "/r-gone", "").Code)

	assert.Contains(t, send(http.MethodGet, "/accounts", "").Body.String(), `"login":"Acme"`)
	assert.Contains(t, send(http.MethodPost, "/plan", string(body)).Body.String(), `"blocked":false`)
	assert.Empty(t, w.runs, "a plan keeps nothing")
	res := send(http.MethodPost, "", string(body))
	assert.Equal(t, http.StatusCreated, res.Code)
	var r Run
	require.NoError(t, json.Unmarshal(res.Body.Bytes(), &r))
	assert.Contains(t, send(http.MethodGet, "", "").Body.String(), r.ID)
	assert.Equal(t, http.StatusOK, send(http.MethodPost, "/"+r.ID+"/run", "").Code)
	assert.Contains(t, send(http.MethodGet, "/"+r.ID, "").Body.String(), `"ref":"d-1"`)
	assert.Equal(t, http.StatusNoContent, send(http.MethodDelete, "/"+r.ID, "").Code)
	assert.Empty(t, w.runs)
}

func TestServiceCreateTool_CarriesOnWhatStoppedAndMakesNothingTwice(t *testing.T) {
	t.Parallel()
	s, w := newWorld()
	call := func(args string) (any, error) { return MCPTools(s)[0].Call(as(t, aliceIs), json.RawMessage(args)) }
	const asked = `{"project_id":"pr-1","template":"acme/starter","owner":"acme","name":"orders","machine":"m1"`
	planned, err := call(asked + `,"plan":true}`)
	require.NoError(t, err)
	assert.False(t, planned.(Plan).Blocked)
	assert.Empty(t, w.runs)

	w.fail["deploy"] = fmt.Errorf("%w: m1 is offline", apperrs.ErrConflict)
	stopped, err := call(asked + `}`)
	require.NoError(t, err)
	assert.Equal(t, "repository done, attach done, stack done, deploy failed", states(stopped.(Run)))
	listed, err := call(`{"project_id":"pr-1"}`)
	require.NoError(t, err)
	require.Len(t, listed.(runList).Items, 1)
	id := listed.(runList).Items[0].ID
	delete(w.fail, "deploy")
	done, err := call(`{"project_id":"pr-1","id":"` + id + `"}`)
	require.NoError(t, err)
	assert.True(t, done.(Run).Finished())
	assert.Len(t, w.made, 4)

	_, err = call(`{"project_id":"pr-1","dismiss":true}`)
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	_, err = call(`{"project_id":"pr-1","id":"` + id + `","dismiss":true}`)
	require.NoError(t, err)
	assert.Empty(t, w.runs)
	w.source.IsTemplate = false
	_, err = call(asked + `}`)
	require.ErrorIs(t, err, apperrs.ErrInvalid)
}
