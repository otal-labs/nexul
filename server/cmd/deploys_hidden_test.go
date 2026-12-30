//go:build !race

// Left to the merge gate like the read costs, whose server it asks: one request at a time.

package main

import (
	"cmp"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// deploysOnTickets are the reads that name the deploy a ticket was tested on: a record of the ticket, for its readers.
var deploysOnTickets = []string{"GET /api/tickets/{id}/evidence", "GET /api/tickets/{id}/visual", "tool ticket_get"}

// deploysOnStacks are the reads that show a stack's deploys to whoever may read them.
var deploysOnStacks = []string{
	"GET /api/deploys", "GET /api/deploys/{id}", "GET /api/projects/{id}/shipped", "GET /api/stacks", "GET /api/stacks/catalog", "GET /api/stacks/{id}/deploys",
	"GET /api/stacks/{id}/episodes/{episode_id}", "GET /api/stacks/{id}/errors", "GET /api/stacks/{id}/nexul-access", "GET /api/stacks/{id}/stats",
	"tool deploy_list:id", "tool deploy_list:stack", "tool error_group_list", "tool stack_get", "tool stack_get:episode", "tool stack_list",
}

// TestReads_AStacksDeploysOnlyShowToWhoeverMayReadThem asks every GET route and read-only tool as two people who hold
// the same role, one denied "read deploys" on the stack: nothing the denied one is answered names a deploy of it. The
// other one's answers hold the walk to the places that do, so a new one is noticed.
func TestReads_AStacksDeploysOnlyShowToWhoeverMayReadThem(t *testing.T) {
	t.Parallel()
	const ref, commit = "leaky-ref", "1eaca11c0ff1ce"
	p := costedServer(t)
	ctx, f := t.Context(), p.f
	reader, err := f.store.Roles.Get(ctx, "role-reader")
	require.NoError(t, err)
	reader.Permissions = permissions.SetOf(permissions.AllActions()...)
	require.NoError(t, f.store.Roles.Update(ctx, reader))
	_, err = f.db.ExecContext(ctx, `UPDATE member_roles SET role_id = 'role-reader' WHERE user_id = ?`, uManager)
	require.NoError(t, err)
	p.rule("stack", f.stack, person(uReader), permissions.DeploysRead, access.StateDeny)()

	start := time.Now().UTC().Add(-20 * time.Minute)
	require.NoError(t, f.store.Outages.Open(ctx, &deploy.Outage{ID: "o-hidden", StackID: f.stack, Service: "web", Container: "web", StartedAt: start, ExitCode: 1}))
	for id, at := range map[string]time.Time{"d-hidden-before": start.Add(-time.Hour), "d-hidden-during": start.Add(time.Minute)} {
		require.NoError(t, f.store.Deploys.Create(ctx, &deploy.Deploy{ID: id, StackID: f.stack, Service: "web", Status: deploy.StatusHealthy, Ref: ref, Commit: commit, CreatedAt: at, UpdatedAt: at}))
	}
	_, err = f.db.ExecContext(ctx, `UPDATE deploys SET ref = ?, commit_sha = ? WHERE stack_id = ?`, ref, commit, f.stack)
	require.NoError(t, err)
	_, err = f.db.ExecContext(ctx, `UPDATE error_groups SET status = 'open', last_seen = ?, first_deploy_id = 'd-hidden-before', first_commit = ?, regressed_deploy_id = 'd-hidden-during', regressed_commit = ? WHERE stack_id = ?`,
		time.Now().Unix(), commit, commit, f.stack)
	require.NoError(t, err)

	listed := readCostLines(t)
	reads := slices.DeleteFunc(append(parityRoutes(t, http.MethodGet), readOnlyTools(t, p.h, p.tokens[uManager])...), func(read string) bool { return listed[read].cost == "uncalled" })
	args := map[string]string{
		"tool stack_get:episode": `{"id":"` + f.stack + `","episode":{"id":"o-hidden"}}`,
		"tool deploy_list:stack": `{"stack_id":"` + f.stack + `"}`,
	}
	reads = append(append(reads, toolVariants()...), "tool stack_get:episode", "tool deploy_list:stack")
	answer := func(read, user string) string {
		kind, name, _ := strings.Cut(read, " ")
		if kind != "tool" {
			path := strings.ReplaceAll(p.g.request(name), "/episodes/"+p.g.key("episodes"), "/episodes/o-hidden")
			return callAPI(t, p.h, kind, path, p.tokens[user], "").Body.String()
		}
		require.NoError(t, p.calls[user].Wait(ctx))
		tool, _, _ := strings.Cut(name, ":")
		return callMCP(t, p.h, p.tokens[user], "tools/call", tool, cmp.Or(args[read], p.g.fill(cmp.Or(toolArgs[name], "{}")))).Body.String()
	}
	names := func(body string) bool {
		if strings.Contains(body, "deploys:read required") {
			return false // a refusal says back the id that was asked for
		}
		return strings.Contains(body, `"last_deploy":{`) || strings.Contains(body, ref) || strings.Contains(body, commit) || strings.Contains(body, "d-hidden") || strings.Contains(body, f.deploy)
	}
	var shows []string
	for _, read := range reads {
		if names(answer(read, uManager)) {
			shows = append(shows, read)
		}
		if slices.Contains(deploysOnTickets, read) {
			continue
		}
		body := answer(read, uReader)
		assert.Falsef(t, names(body), "%s names a deploy to someone who may not read the stack's deploys: ask deploys:read, leave it out and say deploys_hidden\n%s", read, body)
	}
	for _, read := range slices.Concat(deploysOnStacks, deploysOnTickets) {
		assert.Containsf(t, shows, read, "the walk no longer reaches the deploys %s shows", read)
	}
	for _, read := range []string{"tool stack_get:episode", "GET /api/stacks/{id}/episodes/{episode_id}", "GET /api/stacks/{id}/stats", "GET /api/stacks/{id}/errors", "GET /api/stacks/{id}/nexul-access", "tool error_group_list"} {
		assert.Contains(t, answer(read, uReader), "deploys_hidden", read)
	}
	assert.Contains(t, answer("GET /api/stacks/catalog", uReader), `"last_deploy_hidden":true`)
	assert.Contains(t, answer("GET /api/stacks/{id}/episodes/{episode_id}", uReader), "went down", "the rest of the page still shows")
}
