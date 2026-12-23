package deploy_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/shelljob"
)

// request sends one request through the service's routes: ctx says who asks.
func request(ctx context.Context, svc *deploy.Service, method, path, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	deploy.NewHandler(svc).Routes().ServeHTTP(rec, httptest.NewRequestWithContext(ctx, method, path, strings.NewReader(body)))
	return rec
}

// refusal is a route with a request it must refuse and the status it answers.
type refusal struct {
	name, method, path, body string
	token                    bool
	want                     int
}

func refuses(t *testing.T, svc *deploy.Service, tests []refusal) {
	t.Helper()
	for _, tt := range tests {
		ctx := signedIn()
		if tt.token {
			ctx = withToken()
		}
		assert.Equal(t, tt.want, request(ctx, svc, tt.method, tt.path, tt.body).Code, tt.name)
	}
}

func TestDatabaseRoutes(t *testing.T) {
	t.Parallel()
	r := newDatabaseRig(t, "postgres")
	seedStack(t, r.store)
	base := "/api/stacks/" + r.id + "/database"
	dump := r.night().Dumps[0]
	restore := base + "/dumps/" + dump.ID + "/restore"
	r.db.steps = nil
	refuses(t, r.svc, []refusal{
		{name: "a restore by a token", method: "POST", path: restore, body: `{"confirm":"Shop DB"}`, token: true, want: http.StatusForbidden},
		{name: "a restore not confirmed", method: "POST", path: restore, body: `{"confirm":"shop"}`, want: http.StatusBadRequest},
		{name: "a restore that is no JSON", method: "POST", path: restore, body: `{`, want: http.StatusBadRequest},
		{name: "a restore of no backup", method: "POST", path: base + "/dumps/gone/restore", body: `{"confirm":"Shop DB"}`, want: http.StatusNotFound},
		{name: "the password to a token", method: "GET", path: base + "/connection", token: true, want: http.StatusForbidden},
		{name: "a leftover removed by a token", method: "DELETE", path: base + "/leftovers/nexul_replaced_ab12cd34", token: true, want: http.StatusForbidden},
		{name: "a leftover there is none of", method: "DELETE", path: base + "/leftovers/nexul_replaced_ab12cd34", want: http.StatusNotFound},
		{name: "a live database named as a leftover", method: "DELETE", path: base + "/leftovers/app", want: http.StatusNotFound},
		{name: "settings that are no JSON", method: "PATCH", path: base, body: `{`, want: http.StatusBadRequest},
		{name: "a connect that is no JSON", method: "POST", path: base + "/connect", body: `{`, want: http.StatusBadRequest},
		{name: "a connect to no stack", method: "POST", path: base + "/connect", body: `{"stack_id":"gone"}`, want: http.StatusNotFound},
	})
	assert.Empty(t, r.db.steps, "no refusal touched the database")

	rec := request(signedIn(), r.svc, "GET", "/api/stacks/svc-1/database", "")
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "null", strings.TrimSpace(rec.Body.String()), "a stack with none is no error")

	rec = request(signedIn(), r.svc, "GET", base+"/connection", "")
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"), "it holds the password")
	assert.JSONEq(t, `{"stacks":[],"more":0}`, request(signedIn(), r.svc, "GET", base+"/users", "").Body.String())
	assert.Contains(t, request(signedIn(), r.svc, "PATCH", base, `{"keep":5}`).Body.String(), `"keep":5`)

	assert.Equal(t, http.StatusAccepted, request(signedIn(), r.svc, "POST", base+"/dumps", "").Code)
	deploy.WaitForDatabases(r.svc)
	assert.Equal(t, http.StatusAccepted, request(signedIn(), r.svc, "POST", restore, `{"confirm":" Shop DB "}`).Code)
	deploy.WaitForDatabases(r.svc)
	assert.Contains(t, r.db.steps, "swap")
	assert.Equal(t, http.StatusOK, request(signedIn(), r.svc, "GET", base, "").Code)
}

func TestOnCallRoutes(t *testing.T) {
	t.Parallel()
	f := newHandoverFixture(t)
	const base = "/api/projects/" + rotationProject + "/on-call"
	const week = base + "/weeks/2026-12-28/offer"
	refuses(t, f.svc, []refusal{
		{name: "a rotation set by a token", method: "PUT", path: base, body: `{"role_id":""}`, token: true, want: http.StatusForbidden},
		{name: "a rotation that is no JSON", method: "PUT", path: base, body: `{`, want: http.StatusBadRequest},
		{name: "a role there is none of", method: "PUT", path: base, body: `{"role_id":"r-gone"}`, want: http.StatusBadRequest},
		{name: "a week offered by a token", method: "POST", path: week, body: `{"to":"carol"}`, token: true, want: http.StatusForbidden},
		{name: "an offer that is no JSON", method: "POST", path: week, body: `{`, want: http.StatusBadRequest},
		{name: "an offer of no week", method: "POST", path: base + "/weeks/next/offer", body: `{"to":"bob"}`, want: http.StatusBadRequest},
		{name: "a week answered by a token", method: "PUT", path: week, body: `{"accept":true}`, token: true, want: http.StatusForbidden},
		{name: "an answer to no week", method: "PUT", path: base + "/weeks/next/offer", body: `{"accept":true}`, want: http.StatusBadRequest},
		{name: "an answer that is no JSON", method: "PUT", path: week, body: `{`, want: http.StatusBadRequest},
		{name: "an answer that says neither", method: "PUT", path: week, body: `{}`, want: http.StatusBadRequest},
		{name: "a week taken back by a token", method: "DELETE", path: week, token: true, want: http.StatusForbidden},
		{name: "no week taken back", method: "DELETE", path: base + "/weeks/next/offer", want: http.StatusBadRequest},
		{name: "shifts without a range", method: "GET", path: "/api/workspaces/workspace-default/on-call", want: http.StatusBadRequest},
		{name: "a page taken by a token", method: "PUT", path: "/api/stacks/" + episodeStack + "/page-acknowledgement", token: true, want: http.StatusForbidden},
		{name: "a page nobody sent", method: "PUT", path: "/api/stacks/" + episodeStack + "/page-acknowledgement", want: http.StatusConflict},
	})
	assert.Contains(t, request(signedIn(), f.svc, "GET", base, "").Body.String(), `"role_id":"r-ops"`)

	const mine = base + "/weeks/2026-12-21/offer"
	as := func(login, method, path, body string) int {
		return request(person(login).Context(), f.svc, method, path, body).Code
	}
	require.Equal(t, http.StatusOK, as("alice", "POST", mine, `{"to":"bob"}`))
	require.Equal(t, http.StatusOK, as("alice", "DELETE", mine, ""))
	assert.Equal(t, "alice", who(t, f, thisWeek))
	require.Equal(t, http.StatusOK, as("alice", "POST", mine, `{"to":"bob"}`))
	require.Equal(t, http.StatusOK, as("bob", "PUT", mine, `{"accept":true}`))
	assert.Equal(t, "bob", who(t, f, thisWeek))

	shifts := request(signedIn(), f.svc, "GET", "/api/workspaces/workspace-default/on-call?from=2026-12-21T00:00:00Z&to=2026-12-22T00:00:00Z", "")
	assert.Equal(t, http.StatusOK, shifts.Code)
	assert.Contains(t, shifts.Body.String(), `"bob"`)

	f.down(t, "o-1", "api")
	f.pass(t)
	taken := request(person("bob").Context(), f.svc, "PUT", "/api/stacks/"+episodeStack+"/page-acknowledgement", "")
	assert.JSONEq(t, `{"acknowledged":1}`, taken.Body.String())
	require.Equal(t, http.StatusOK, request(signedIn(), f.svc, "PUT", base, `{"role_id":""}`).Code)
	assert.NotContains(t, request(signedIn(), f.svc, "GET", base, "").Body.String(), "r-ops")
}

func TestJobRoutes(t *testing.T) {
	t.Parallel()
	rig := newJobRig(t)
	rig.svc.SetGate(allowGate{})
	const base = "/api/stacks/svc-1/jobs"
	made := request(signedIn(), rig.svc, "POST", base, `{"cron":"* * * * *","service":"web","command":"backup.sh","enabled":true}`)
	require.Equal(t, http.StatusCreated, made.Code)
	var job deploy.StackJob
	require.NoError(t, json.Unmarshal(made.Body.Bytes(), &job))
	refuses(t, rig.svc, []refusal{
		{name: "a job that is no JSON", method: "POST", path: base, body: `{`, want: http.StatusBadRequest},
		{name: "a job with no command", method: "POST", path: base, body: `{"cron":"* * * * *","service":"web"}`, want: http.StatusBadRequest},
		{name: "a change that is no JSON", method: "PATCH", path: base + "/" + job.ID, body: `{`, want: http.StatusBadRequest},
		{name: "a schedule that never fires", method: "PATCH", path: base + "/" + job.ID, body: `{"cron":"0 0 30 2 *"}`, want: http.StatusBadRequest},
		{name: "a name too long", method: "PATCH", path: base + "/" + job.ID, body: `{"name":"` + strings.Repeat("x", 81) + `"}`, want: http.StatusBadRequest},
		{name: "a job there is none of", method: "PATCH", path: base + "/gone", body: `{}`, want: http.StatusNotFound},
		{name: "a deleted one deleted again", method: "DELETE", path: base + "/gone", want: http.StatusNotFound},
		{name: "a run there is none of", method: "GET", path: "/api/stacks/svc-1/job-runs/gone", want: http.StatusNotFound},
		{name: "the jobs of no stack", method: "GET", path: "/api/stacks/gone/jobs", want: http.StatusNotFound},
		{name: "the runs of no stack", method: "GET", path: "/api/stacks/gone/job-runs", want: http.StatusNotFound},
	})
	changed := request(signedIn(), rig.svc, "PATCH", base+"/"+job.ID, `{"command":"dump.sh"}`)
	require.Equal(t, http.StatusOK, changed.Code)
	assert.Contains(t, changed.Body.String(), `"cron":"* * * * *"`, "a field left out keeps its value")

	rig.pass(t, rig.now.Add(time.Minute))
	rig.end(time.Second, shelljob.End{Status: shelljob.Succeeded}, "done")
	assert.Equal(t, "dump.sh", rig.runner.sent[0].run.Command)
	runs := request(signedIn(), rig.svc, "GET", "/api/stacks/svc-1/job-runs?limit=1&job_id="+job.ID, "")
	assert.Contains(t, runs.Body.String(), `"total":1`)
	one := request(signedIn(), rig.svc, "GET", "/api/stacks/svc-1/job-runs/"+rig.runs(t)[0].ID, "")
	assert.Contains(t, one.Body.String(), "done")

	other := deploy.Stack{ProjectID: "project-general", Name: "blog", Machine: "10.0.0.1:22", Strategy: deploy.StrategyCompose, ComposePath: "/srv/blog/docker-compose.yml"}
	blog, err := rig.svc.CreateStack(signedIn(), other, nil)
	require.NoError(t, err)
	refuses(t, rig.svc, []refusal{
		{name: "another stack's job changed", method: "PATCH", path: "/api/stacks/" + blog.ID + "/jobs/" + job.ID, body: `{}`, want: http.StatusNotFound},
		{name: "another stack's job deleted", method: "DELETE", path: "/api/stacks/" + blog.ID + "/jobs/" + job.ID, want: http.StatusNotFound},
		{name: "another stack's run read", method: "GET", path: "/api/stacks/" + blog.ID + "/job-runs/" + rig.runs(t)[0].ID, want: http.StatusNotFound},
	})

	require.Equal(t, http.StatusNoContent, request(signedIn(), rig.svc, "DELETE", base+"/"+job.ID, "").Code)
	rig.svc.SetJobs(nil, nil)
	assert.Equal(t, http.StatusBadRequest, request(signedIn(), rig.svc, "GET", base, "").Code, "a server that runs none")
}

func TestCatalogAndCampaignRoutes(t *testing.T) {
	t.Parallel()
	r := newCampaignRig(t)
	const campaign = "/api/projects/project-general/campaigns/"
	refuses(t, r.svc, []refusal{
		{name: "a campaign that is no JSON", method: "PUT", path: campaign + "runbook", body: `{`, want: http.StatusBadRequest},
		{name: "a rule there is none of", method: "PUT", path: campaign + "has_tests", body: `{"enabled":true}`, want: http.StatusBadRequest},
		{name: "a page of a health there is none of", method: "GET", path: "/api/stacks/catalog?limit=1&health=sick", want: http.StatusBadRequest},
	})
	assert.Equal(t, http.StatusOK, request(signedIn(), r.svc, "PUT", campaign+"runbook", `{"enabled":true,"play_id":"p-fix"}`).Code)
	assert.Contains(t, request(signedIn(), r.svc, "GET", "/api/projects/project-general/campaigns", "").Body.String(), `"play":"Fix the gap","enabled":true`)

	page := request(signedIn(), r.svc, "GET", "/api/stacks/catalog?project_id=project-general&failing=crash_tickets&limit=5&offset=x", "").Body.String()
	assert.Contains(t, page, `"total":1`)
	assert.Contains(t, page, `"s-worker"`)
	var all []map[string]any
	require.NoError(t, json.Unmarshal(request(signedIn(), r.svc, "GET", "/api/stacks/catalog", "").Body.Bytes(), &all))
	assert.Len(t, all, 3, "without paging the whole list, as older clients expect")
}

func TestEpisodeRoutes(t *testing.T) {
	t.Parallel()
	f := newEpisodeFixture(t)
	f.svc.SetGate(episodeGate{})
	const open = "/api/stacks/" + episodeStack + "/episodes/o-open"
	refuses(t, f.svc, []refusal{
		{name: "taken up by a token", method: "PUT", path: open + "/acknowledgement", token: true, want: http.StatusForbidden},
		{name: "put back by a token", method: "DELETE", path: open + "/acknowledgement", token: true, want: http.StatusForbidden},
		{name: "an episode there is none of", method: "GET", path: "/api/stacks/" + episodeStack + "/episodes/gone", want: http.StatusNotFound},
		{name: "a retrospective that is no JSON", method: "POST", path: open + "/retrospective", body: `{`, want: http.StatusBadRequest},
		{name: "stats of no number", method: "GET", path: "/api/stacks/" + episodeStack + "/stats?hours=many", want: http.StatusBadRequest},
		{name: "stats of no stack", method: "GET", path: "/api/stacks/gone/stats", want: http.StatusNotFound},
	})
	assert.Equal(t, http.StatusOK, request(signedIn(), f.svc, "GET", open, "").Code)
	assert.Contains(t, request(signedIn(), f.svc, "PUT", open+"/acknowledgement", "").Body.String(), `"alice"`)
	assert.Equal(t, http.StatusOK, request(signedIn(), f.svc, "DELETE", open+"/acknowledgement", "").Code)
}

func TestStackRoutes_RefuseBeforeAnythingIsWritten(t *testing.T) {
	t.Parallel()
	rig := newSleepRig(t)
	rig.svc.SetGate(allowGate{})
	refuses(t, rig.svc, []refusal{
		{name: "an ownership that is no JSON", method: "PUT", path: "/api/stacks/svc-1/ownership", body: `{`, want: http.StatusBadRequest},
		{name: "an import that is no JSON", method: "POST", path: "/api/machines/m-1/import", body: `{`, want: http.StatusBadRequest},
		{name: "a stack that is no JSON", method: "POST", path: "/api/stacks", body: `{`, want: http.StatusBadRequest},
		{name: "a preview pass by a token", method: "POST", path: "/api/previews/c-copy/pass", body: `{}`, token: true, want: http.StatusForbidden},
		{name: "a preview pass that is no JSON", method: "POST", path: "/api/previews/c-copy/pass", body: `{`, want: http.StatusBadRequest},
		{name: "waking no stack", method: "POST", path: "/api/stacks/gone/wake", want: http.StatusNotFound},
	})
	assert.Contains(t, request(signedIn(), rig.svc, "GET", "/api/stacks/templates", "").Body.String(), "postgres")

	rig.fallAsleep(t)
	list, err := rig.svc.BranchDeploymentsWithHostnames(signedIn(), "svc-1")
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.NotNil(t, list[0].Sleep)
	assert.True(t, list[0].Sleep.Asleep, "the list says which copies sleep")
	assert.Equal(t, 30, list[0].Sleep.AfterMinutes)

	rig.svc.SetGate(episodeGate{refused: []permissions.Action{permissions.StacksWrite}})
	assert.Equal(t, http.StatusForbidden, request(signedIn(), rig.svc, "POST", "/api/stacks/copy-1/wake", "").Code)
	rig.svc.SetGate(allowGate{})
	rig.nothingAsked(t)
	rig.runner.fail <- nil
	assert.Equal(t, http.StatusAccepted, request(signedIn(), rig.svc, "POST", "/api/stacks/copy-1/wake", "").Code)
	assert.Equal(t, "wake api-x copy-1-web-1:80", <-rig.runner.asked)
	rig.svc.WaitForSleeps()
	assert.False(t, rig.sleepOf(t, "copy-1").Asleep)
}
