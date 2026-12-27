package main

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/automations"
	"github.com/otal-labs/nexul/internal/tenancy"
	"github.com/otal-labs/nexul/internal/workspace"
)

// defaultTokens seeds the shipped defaults, switches them all on and returns, by automation id, the token the instance's
// automations host is handed to run each with.
func defaultTokens(t *testing.T, c privacyCast) map[string]string {
	t.Helper()
	require.NoError(t, c.svc.automationSeeder.Seed(t.Context()))
	_, err := c.db.Exec(`UPDATE automations SET enabled = 1 WHERE kind = 'default'`)
	require.NoError(t, err)
	_, err = c.store.Settings.Set(t.Context(), "https://nexul.example.com")
	require.NoError(t, err)
	enrollment, err := c.svc.automationHostsSvc.CreateEnrollment(as("u-bob"), automations.InstanceHostName, "")
	require.NoError(t, err)
	host, err := c.svc.automationHostsSvc.Enroll(t.Context(), automations.HostEnrollRequest{Code: enrollment.Code, Name: automations.InstanceHostName, Machine: "edge-box"})
	require.NoError(t, err)
	rec := callAPI(t, c.h, http.MethodGet, "/api/automation-hosts/self/assignments?version=v1", host.Credential, "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	tokens := map[string]string{}
	for _, a := range decodeBody[automations.Assignments](t, rec).Automations {
		tokens[a.ID] = a.Token
	}
	return tokens
}

// TestDefaultAutomations_MoveATicketWithTheirOwnToken makes each request the board pair makes, in order, through the real
// router: nobody created them, so a route that asks for a person refuses them.
func TestDefaultAutomations_MoveATicketWithTheirOwnToken(t *testing.T) {
	t.Parallel()
	c, _ := newPrivacyCast(t)
	tokens := defaultTokens(t, c)
	project := toolJSON(t, c.h, c.owner, "project_create", `{"workspace_id":"workspace-default","name":"Storefront","prefix":"STO"}`)["id"].(string)
	for id, kind := range map[string]workspace.StatusKind{"default-pr-opened": workspace.StatusKindReview, "default-ticket-finished": workspace.StatusKindDone} {
		require.NotEmpty(t, tokens[id], id)
		ticket := "/api/tickets/" + toolJSON(t, c.h, c.owner, "ticket_create", `{"project_id":"`+project+`","title":"Fix the cart"}`)["id"].(string)

		rec := callAPI(t, c.h, http.MethodGet, ticket, tokens[id], "")
		require.Equal(t, http.StatusOK, rec.Code, "%s reads the ticket: %s", id, rec.Body.String())
		rec = callAPI(t, c.h, http.MethodGet, "/api/statuses?project_id="+project, tokens[id], "")
		require.Equal(t, http.StatusOK, rec.Code, "%s reads the board's statuses: %s", id, rec.Body.String())
		target := ""
		for _, st := range decodeBody[[]workspace.Status](t, rec) {
			if st.Kind == kind {
				target = st.ID
				break
			}
		}
		require.NotEmpty(t, target, "the board has a %s status", kind)
		rec = callAPI(t, c.h, http.MethodPatch, ticket+"/status", tokens[id], `{"status":"`+target+`"}`)
		require.Equal(t, http.StatusOK, rec.Code, "%s moves the ticket: %s", id, rec.Body.String())
		assert.Contains(t, callAPI(t, c.h, http.MethodGet, ticket, c.owner, "").Body.String(), `"status":"`+target+`"`)
	}
}

// TestStatuses_AnAutomationReadsOnlyItsOwnReach: the status list takes the scope, the automation's workspace and, when a
// person made it, their projects; the routes beside it still take a person.
func TestStatuses_AnAutomationReadsOnlyItsOwnReach(t *testing.T) {
	t.Parallel()
	c, _ := newPrivacyCast(t)
	now := time.Now()
	require.NoError(t, c.store.Workspaces.Create(t.Context(), &tenancy.Workspace{ID: "workspace-other", Name: "Other", Slug: "other", CreatedAt: now, UpdatedAt: now}))
	require.NoError(t, c.store.Projects.Create(t.Context(), &workspace.Project{ID: "project-other", Name: "Other", Prefix: "OTH", WorkspaceID: "workspace-other", CreatedAt: now, UpdatedAt: now}))
	tokens := defaultTokens(t, c)
	hidden := toolJSON(t, c.h, c.owner, "project_create", `{"workspace_id":"workspace-default","name":"Acquisition","prefix":"ACQ"}`)["id"].(string)
	made, carols, err := c.svc.automationsSvc.Create(as("u-carol"), "u-carol", "workspace-default", "Nightly", []string{"projects:read"})
	require.NoError(t, err)
	_, err = c.svc.automationsSvc.SetEnabled(as("u-carol"), "u-carol", made.ID, true)
	require.NoError(t, err)
	statuses, err := c.svc.workspaceSvc.ListStatusesByProject(as("u-bob"), hidden)
	require.NoError(t, err)
	require.NotEmpty(t, statuses)

	shipped := tokens["default-pr-opened"]
	for _, tc := range []struct {
		name, token, method, path string
		want                      int
	}{
		{"a default, of its workspace", shipped, http.MethodGet, "/api/statuses?project_id=" + hidden, http.StatusOK},
		{"a default, of another workspace", shipped, http.MethodGet, "/api/statuses?project_id=project-other", http.StatusNotFound},
		{"another workspace's default", tokens["default-pr-opened-workspace-other"], http.MethodGet, "/api/statuses?project_id=" + hidden, http.StatusNotFound},
		{"a default, of no project", shipped, http.MethodGet, "/api/statuses?project_id=project-gone", http.StatusNotFound},
		{"a default, naming no project", shipped, http.MethodGet, "/api/statuses", http.StatusBadRequest},
		{"a default without the scope", tokens["default-crash-intake"], http.MethodGet, "/api/statuses?project_id=" + hidden, http.StatusForbidden},
		{"a person's, of a project they are not in", carols, http.MethodGet, "/api/statuses?project_id=" + hidden, http.StatusNotFound},
		{"no credential", "", http.MethodGet, "/api/statuses?project_id=" + hidden, http.StatusUnauthorized},
		{"a default, adding a status", shipped, http.MethodPost, "/api/statuses", http.StatusForbidden},
		{"a default, one status", shipped, http.MethodGet, "/api/statuses/" + statuses[0].ID, http.StatusUnauthorized},
		{"a default, the projects", shipped, http.MethodGet, "/api/projects?workspace_id=workspace-default", http.StatusUnauthorized},
		{"a default, one project", shipped, http.MethodGet, "/api/projects/" + hidden, http.StatusUnauthorized},
		{"a default, a project's detail", shipped, http.MethodGet, "/api/projects/" + hidden + "/detail", http.StatusUnauthorized},
		{"a default, the categories", shipped, http.MethodGet, "/api/categories?project_id=" + hidden, http.StatusUnauthorized},
		{"a default, the ticket types", shipped, http.MethodGet, "/api/ticket-types?project_id=" + hidden, http.StatusUnauthorized},
	} {
		if tc.name != "no credential" {
			require.NotEmpty(t, tc.token, tc.name)
		}
		rec := callAPI(t, c.h, tc.method, tc.path, tc.token, "")
		assert.Equal(t, tc.want, rec.Code, "%s: %s", tc.name, rec.Body.String())
	}
}
