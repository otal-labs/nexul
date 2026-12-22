package main

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/pairing"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// doorPair is a read tool and the routes that show a person the same thing. The first route decides whether they may open
// it at all; one of the others they may not read is only left out. {project} is the project's id for a route, and for the
// tool its id or its key.
type doorPair struct {
	tool, args string
	routes     []string
}

func doorPairs(w *offeredWorld) []doorPair {
	stackPage := []string{"/api/stacks/" + w.stack.ID, "/api/stacks/" + w.stack.ID + "/services", "/api/stacks/" + w.stack.ID + "/deploys"}
	return []doorPair{
		{"project_list", `{"workspace_id":"workspace-default"}`, []string{"/api/projects?workspace_id=workspace-default"}},
		{"project_get", `{"id":"{project}"}`, []string{"/api/projects/{project}", "/api/projects/{project}/detail"}},
		{"stack_list", `{"project_id":"{project}"}`, []string{"/api/stacks?project_id={project}"}},
		{"stack_get", `{"id":"` + w.stack.ID + `"}`, stackPage},
		{"stack_get", `{"id":"` + w.stack.ID + `","runbooks":true}`, stackPage},
		{"deploy_list", `{"stack_id":"` + w.stack.ID + `"}`, []string{"/api/stacks/" + w.stack.ID + "/deploys"}},
		{"deploy_list", `{"id":"` + w.pendingDeploy + `"}`, []string{"/api/deploys/" + w.pendingDeploy}},
		{"doc_list", `{"project_id":"{project}"}`, []string{"/api/docs?project_id={project}"}},
		{"doc_list", `{"project_id":"{project}","trash":true}`, []string{"/api/docs/trash?project_id={project}"}},
		{"doc_get", `{"id":"` + w.doc + `"}`, []string{"/api/docs/" + w.doc}},
		{"ticket_list", `{"project_id":"{project}"}`, []string{"/api/tickets?project_id={project}"}},
		{"ticket_get", `{"id":"` + w.ticket.ID + `"}`, []string{"/api/tickets/" + w.ticket.ID}},
		{"memory_list", `{"project_id":"{project}"}`, []string{"/api/memories?project_id={project}"}},
		{"machine_list", `{}`, []string{"/api/machines", "/api/runners", "/api/runners/queue", "/api/runners/enrollments"}},
		{"conversation_list", `{"workspace_id":"workspace-default"}`, []string{"/api/chat/conversations?workspace_id=workspace-default"}},
		{"message_list", `{"conversation_id":"` + w.channel.ID + `"}`, []string{"/api/chat/conversations/" + w.channel.ID + "/messages"}},
		{"play_list", `{"workspace_id":"workspace-default"}`, []string{"/api/workspaces/workspace-default/plays"}},
		{"play_list", `{"workspace_id":"workspace-default","id":"` + w.play.ID + `"}`, []string{"/api/workspaces/workspace-default/plays/" + w.play.ID}},
		{"topology_get", `{"workspace_id":"workspace-default"}`, []string{"/api/topology?workspace_id=workspace-default"}},
		{"mention_search", `{"query":"log","workspace_id":"workspace-default"}`, []string{"/api/search?q=log&workspace_id=workspace-default"}},
		{"gateway_list", `{}`, []string{"/api/dns/gateways"}},
		{"notification_list", `{}`, []string{"/api/notifications"}},
		{"pull_request_list", `{"owner":"acme","repo":"app"}`, []string{"/api/repos/acme/app/prs"}},
		{"computer_list", `{}`, []string{"/api/pairing/computers"}},
		{"computer_list", `{"project_id":"{project}"}`, []string{"/api/pairing/projects/{project}/placement"}},
	}
}

// things are the plain values of everything an answer names by id, by id and key.
func things(t *rapid.T, raw string) map[string]map[string]any {
	var v any
	require.NoError(t, json.Unmarshal([]byte(raw), &v), raw)
	out := map[string]map[string]any{}
	var walk func(v any)
	walk = func(v any) {
		if list, ok := v.([]any); ok {
			for _, e := range list {
				walk(e)
			}
		}
		obj, ok := v.(map[string]any)
		if !ok {
			return
		}
		for _, key := range []string{"id", "computer_id"} {
			id, _ := obj[key].(string)
			if id != "" && out[id] == nil {
				out[id] = map[string]any{}
			}
			for k, e := range obj {
				if _, seen := out[id][k]; id == "" || seen {
					continue
				}
				switch e.(type) {
				case string, bool, float64:
					out[id][k] = e
				}
			}
		}
		for _, k := range slices.Sorted(maps.Keys(obj)) {
			walk(obj[k])
		}
	}
	walk(v)
	return out
}

// shownOtherwise are the values the two give in their own way.
var shownOtherwise = map[string]string{
	"doc_get body":       "markdown for an agent, the editor's JSON for the page",
	"ticket_get status":  "the column's name for an agent, its id for the board",
	"ticket_list status": "the column's name for an agent, its id for the board",
}

// Whoever asks, a read tool answers an agent what the browser's routes answer that person: opened or refused alike, the same
// things in it, with the same values. A project's key does for its id wherever a tool takes one.
func TestReads_AnAgentIsShownWhatThePersonIs(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		w := newOfferedWorld(t)
		h, _, svc := routerOver(t, w.db)
		_, err := w.db.Exec(`UPDATE projects SET prefix = 'GEN' WHERE id = ?`, pGeneral)
		require.NoError(t, err)
		now := time.Now().UTC()
		require.NoError(t, w.store.Pairing.CreateComputer(t.Context(), pairing.Computer{ID: "c-laptop", UserID: uShipper, Name: "laptop", Kind: harness.KindT3Code, ServerURL: "https://example.com", CreatedAt: now, UpdatedAt: now}))
		_, err = w.svc.memoriesSvc.Create(as(uOwner), pGeneral, "Checkout runbook", "When checkout breaks", "Restart it.", false, "")
		require.NoError(t, err)
		token, _, err := svc.authSvc.MintPAT(context.Background(), uShipper, "reads")
		require.NoError(t, err)
		pairs := doorPairs(w)
		rapid.Check(virtual{t}, func(rt *rapid.T) {
			w.drawRules(rt)
			project := rapid.SampledFrom([]string{pGeneral, "GEN"}).Draw(rt, "project by")
			for _, n := range rapid.SliceOfNDistinct(rapid.IntRange(0, len(pairs)-1), 6, 6, rapid.ID[int]).Draw(rt, "reads") {
				pair := pairs[n]
				// One person's tool calls are rated.
				time.Sleep(time.Second)
				args := strings.ReplaceAll(pair.args, "{project}", project)
				answer, refused := toolText(t, h, token, pair.tool, args)
				open, onWeb := webShows(rt, t, h, token, pair)
				if project == "GEN" && strings.Contains(pair.args, "{project}") {
					// A key names only a project its caller may open.
					open = open && callAPI(t, h, http.MethodGet, "/api/projects/"+pGeneral, token, "").Code == http.StatusOK
				}
				if open == refused {
					rt.Fatalf("%s %s: open on the web %v, for an agent %v: %.300s", pair.tool, args, open, !refused, answer)
				}
				if refused {
					continue
				}
				forAgent := things(rt, answer)
				if web, agent := slices.Sorted(maps.Keys(onWeb)), slices.Sorted(maps.Keys(forAgent)); !slices.Equal(web, agent) {
					rt.Fatalf("%s %s: the web shows %v, an agent %v", pair.tool, args, web, agent)
				}
				for id, values := range forAgent {
					for key, value := range values {
						if web, both := onWeb[id][key]; both && web != value && shownOtherwise[pair.tool+" "+key] == "" {
							rt.Fatalf("%s %s: the %s of %s is %v on the web, %v for an agent", pair.tool, args, key, id, web, value)
						}
					}
				}
			}
		})
	})
}

// webShows is whether the person may open what the pair's first route shows, and everything its routes name.
func webShows(rt *rapid.T, t *testing.T, h http.Handler, token string, pair doorPair) (open bool, shown map[string]map[string]any) {
	shown = map[string]map[string]any{}
	for i, route := range pair.routes {
		rec := callAPI(t, h, http.MethodGet, strings.ReplaceAll(route, "{project}", pGeneral), token, "")
		if rec.Code != http.StatusOK {
			continue
		}
		open = open || i == 0
		for id, values := range things(rt, rec.Body.String()) {
			if shown[id] == nil {
				shown[id] = values
			}
		}
	}
	return open, shown
}

// virtual hides Deadline, which rapid asks for and a synctest bubble refuses.
type virtual struct{ rapid.TB }

// Found by the property above: the stack's page opens for such a person, without the deploys.
func TestStackGet_WithoutDeploysRead_LeavesThemOutAndSaysSo(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	require.NoError(t, f.svc.accessSvc.SetRules(as(uOwner), uOwner, "stack", []string{f.stack}, access.Targets{UserIDs: []string{uReader}}, []permissions.Action{permissions.DeploysRead}, access.StateDeny))
	require.NoError(t, f.store.Deploys.KeepPush(t.Context(), deploy.WaitingPush{StackID: f.stack, Ref: "fa31c2e", RuleName: "push:acme/web@main"}))
	out, err := tool(t, deploy.MCPTools(f.svc.deploySvc), "stack_get").Call(as(uReader), json.RawMessage(`{"id":"`+f.stack+`"}`))
	require.NoError(t, err)
	raw, err := json.Marshal(out)
	require.NoError(t, err)
	var detail struct {
		Name          string   `json:"name"`
		RecentDeploys []any    `json:"recent_deploys"`
		Omitted       []string `json:"omitted"`
	}
	require.NoError(t, json.Unmarshal(raw, &detail))
	require.NotContains(t, string(raw), "fa31c2e", "the commit that waits is a deploy's too")
	require.Equal(t, "web", detail.Name)
	require.Empty(t, detail.RecentDeploys)
	require.Equal(t, []string{"recent_deploys"}, detail.Omitted)
}
