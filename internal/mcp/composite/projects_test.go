package composite

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/docs"
	"github.com/otal-labs/nexul/internal/issuesync"
	"github.com/otal-labs/nexul/internal/platform/colors"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/workspace"
)

func TestProjectGet_Errors(t *testing.T) {
	for name, tt := range map[string]struct {
		args    string
		wantErr error
		hint    string
	}{
		"missing id is invalid":          {`{}`, apperrs.ErrInvalid, ""},
		"a missing project is not found": {`{"id":"nope"}`, apperrs.ErrNotFound, "project_list"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := call(t, t.Context(), newFixture(t).projectTools(), "project_get", tt.args)
			require.ErrorIs(t, err, tt.wantErr)
			assert.Contains(t, err.Error(), tt.hint)
		})
	}
}

func TestProjectGet(t *testing.T) {
	f := newFixture(t)
	f.w.repos["p-1"] = []workspace.RepoRef{{Owner: "otal-labs", Name: "nexul", FullName: "otal-labs/nexul", ConnectorID: "github", Role: workspace.RepoRoleApp}}
	f.w.labelColor["p-1/urgent"] = colors.Orange

	got, err := call(t, t.Context(), f.projectTools(), "project_get", `{"id":"p-1"}`)
	require.NoError(t, err)
	d := got.(ProjectDetail)
	assert.Equal(t, "REF", d.Prefix)
	assert.Equal(t, workspace.TestsLocationSame, d.TestsLocation)
	assert.Equal(t, []statusResult{
		{ID: "st-todo", Name: "Todo", Stage: workspace.StatusKindBacklog, Icon: workspace.StatusIconTodo},
		{ID: "st-doing", Name: "Doing", Stage: workspace.StatusKindProgress},
		{ID: "st-done", Name: "Shipped", Stage: workspace.StatusKindDone},
	}, d.Statuses)
	assert.Equal(t, []categoryResult{{ID: "c-1", Name: "Sprint 1", Color: colors.Lime}}, d.Categories)
	assert.Equal(t, "## What needs doing\n", d.TicketTypes[0].BodyTemplate)
	assert.Equal(t, []labelResult{{Name: "urgent", Color: colors.Orange}}, d.Labels)
	assert.Equal(t, "otal-labs/nexul", d.Repositories[0].FullName)
	assert.Equal(t, workspace.DeleteImpact{Tickets: 2, Repos: 1, RestrictedMembers: []workspace.RestrictedMember{}}, d.DeleteImpact)
}

func TestProjectGet_SetupServiceIsFilledOnlyForAReaderOfStacks(t *testing.T) {
	for name, tt := range map[string]struct {
		denied permissions.Action
		want   workspace.ProjectSetup
	}{
		"without stacks:read the service id and key names are left out": {permissions.StacksRead, workspace.ProjectSetup{Steps: map[workspace.SetupStep]workspace.SetupMark{"service": workspace.SetupDone}}},
		"with stacks:read the setup shows them":                         {"", workspace.ProjectSetup{StackID: "stack-1", EnvKeys: []string{"STRIPE_SECRET_KEY"}, Steps: map[workspace.SetupStep]workspace.SetupMark{"service": workspace.SetupDone}}},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			must(t, f.w.projects.put(&workspace.Project{ID: "p-1", Name: "Backend", Prefix: "REF", WorkspaceID: "ws-1", Setup: workspace.ProjectSetup{
				StackID: "stack-1", EnvKeys: []string{"STRIPE_SECRET_KEY"}, Steps: map[workspace.SetupStep]workspace.SetupMark{"service": workspace.SetupDone},
			}}))
			f.w.denied = tt.denied

			got, err := call(t, t.Context(), f.projectTools(), "project_get", `{"id":"p-1"}`)
			require.NoError(t, err)
			assert.Equal(t, tt.want, got.(ProjectDetail).Setup)
		})
	}
}

func TestProjectUpdate_Errors(t *testing.T) {
	tests := []struct {
		name    string
		ctx     func(context.Context) context.Context
		owner   bool
		args    string
		wantErr error
	}{
		{"no caller is unauthorized", anonymous, true, `{"id":"p-1","name":"New"}`, apperrs.ErrUnauthorized},
		{"a caller who is not an owner is forbidden", asUser, false, `{"id":"p-1","name":"New"}`, apperrs.ErrForbidden},
		{"a missing project is not found", asUser, true, `{"id":"nope","name":"New"}`, apperrs.ErrNotFound},
		{"a blank name is invalid", asUser, true, `{"id":"p-1","name":" "}`, apperrs.ErrInvalid},
		{"a prefix on a project that has one is a conflict", asUser, true, `{"id":"p-1","prefix":"NEW"}`, apperrs.ErrConflict},
		{"another project's column is invalid", asUser, true, `{"id":"p-1","statuses":{"update":[{"id":"st-web","name":"x"}]}}`, apperrs.ErrInvalid},
		{"a missing column is not found", asUser, true, `{"id":"p-1","statuses":{"delete":["st-nope"]}}`, apperrs.ErrNotFound},
		{"a column holding tickets is a conflict", asUser, true, `{"id":"p-1","statuses":{"delete":["st-todo"]}}`, apperrs.ErrConflict},
		{"a bogus stage is invalid", asUser, true, `{"id":"p-1","statuses":{"create":[{"name":"QA","stage":"qa"}]}}`, apperrs.ErrInvalid},
		{"another project's category is invalid", asUser, true, `{"id":"p-2","categories":{"delete":["c-1"]}}`, apperrs.ErrInvalid},
		{"a bogus color is invalid", asUser, true, `{"id":"p-1","categories":{"update":[{"id":"c-1","color":"teal"}]}}`, apperrs.ErrInvalid},
		{"a ticket type in use is a conflict", asUser, true, `{"id":"p-1","ticket_types":{"delete":["tt-task"]}}`, apperrs.ErrConflict},
		{"a repository of another project is invalid", asUser, true, `{"id":"p-2","remove_repos":[{"owner":"otal-labs","name":"nexul"}]}`, apperrs.ErrInvalid},
		{"an unknown tests location is invalid", asUser, true, `{"id":"p-1","tests_location":"elsewhere"}`, apperrs.ErrInvalid},
		{"a bogus label color is invalid", asUser, true, `{"id":"p-1","label_colors":[{"label":"urgent","color":"teal"}]}`, apperrs.ErrInvalid},
		{"issue sync for a repository the project lacks is invalid", asUser, true, `{"id":"p-1","github_issue_sync":{"repository":"otal-labs/other","enabled":true}}`, apperrs.ErrInvalid},
		{"issue sync for a repository that is not owner/name is invalid", asUser, true, `{"id":"p-1","github_issue_sync":{"repository":"nexul","enabled":true}}`, apperrs.ErrInvalid},
		{"issue sync takes an owner", asUser, false, `{"id":"p-1","github_issue_sync":{"repository":"otal-labs/nexul","enabled":true}}`, apperrs.ErrForbidden},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t)
			f.w.owner = tt.owner
			f.w.repos["p-1"] = []workspace.RepoRef{{Owner: "otal-labs", Name: "nexul"}}
			_, err := call(t, tt.ctx(t.Context()), f.projectTools(), "project_update", tt.args)
			require.ErrorIs(t, err, tt.wantErr)
			p, _ := f.w.projects.get("p-1") //nolint:errcheck // the in-memory fake never fails
			assert.Equal(t, "Backend", p.Name)
			assert.Len(t, f.w.statuses.items, 4)
			assert.Len(t, f.w.repos["p-1"], 1)
		})
	}
}

func TestProjectUpdate_StopsAtTheFirstFailureAndSaysWhatApplied(t *testing.T) {
	f := newFixture(t)
	_, err := call(t, asUser(t.Context()), f.projectTools(), "project_update",
		`{"id":"p-1","name":"Core","statuses":{"create":[{"name":"QA","stage":"testing"},{"name":"Bad","stage":"qa"},{"name":"Never"}]}}`)
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	assert.Contains(t, err.Error(), "statuses.create[1]: ")
	assert.Contains(t, err.Error(), "already applied: name, statuses.create[0]")
	p, _ := f.w.projects.get("p-1") //nolint:errcheck // the in-memory fake never fails
	assert.Equal(t, "Core", p.Name)
	assert.Len(t, f.w.statuses.items, 5, "QA was created, nothing after the failure was")
}

// One entry may take several saves, so an agent that hears "nothing was changed" of a half-made one makes it twice.
func TestProjectUpdate_AnEntryThatFailsHalfwaySaysWhatItSaved(t *testing.T) {
	long := `["` + strings.Repeat("x", 1000) + `"]`
	for args, want := range map[string]string{
		`"doc_folders":{"update":[{"id":"f-main","name":"Episodes","parent_id":"f-none"}]}`:         "doc_folders.update[0].name",
		`"ticket_types":{"update":[{"id":"tt-task","name":"chore","done_checklist":` + long + `}]}`: "ticket_types.update[0].name or color",
	} {
		f := newFixture(t)
		_, err := call(t, asUser(t.Context()), f.projectTools(), "project_update", `{"id":"p-1",`+args+`}`)
		require.Error(t, err, args)
		assert.Contains(t, err.Error(), "already applied: "+want)
		assert.NotContains(t, err.Error(), "nothing was changed")
	}
}

func TestProjectUpdate_AnOmittedFieldKeepsItsValue(t *testing.T) {
	f := newFixture(t)
	got, err := call(t, asUser(t.Context()), f.projectTools(), "project_update", `{"id":"p-1",
		"name":"Core",
		"statuses":{"update":[{"id":"st-todo","name":"Backlog"}]},
		"categories":{"update":[{"id":"c-1","name":"Sprint 2"}]},
		"ticket_types":{"update":[{"id":"tt-task","name":"chore"}]}}`)
	require.NoError(t, err)
	d := got.(projectUpdateResult).Project
	assert.Equal(t, "Core", d.Name)
	assert.Equal(t, workspace.ProjectIconServer, d.Icon, "the icon survives a rename")
	assert.Equal(t, "REF", d.Prefix)
	assert.Equal(t, workspace.TestsLocationSame, d.TestsLocation)
	assert.Equal(t, statusResult{ID: "st-todo", Name: "Backlog", Stage: workspace.StatusKindBacklog, Icon: workspace.StatusIconTodo}, d.Statuses[0])
	assert.Equal(t, categoryResult{ID: "c-1", Name: "Sprint 2", Color: colors.Lime}, d.Categories[0])
	assert.Equal(t, ticketTypeResult{ID: "tt-task", Name: "chore", Color: colors.Cyan, BodyTemplate: "## What needs doing\n"}, d.TicketTypes[0])
}

// Someone renames the thing after the tool read it: the tool names only another part, so the new name stays.
func TestProjectUpdate_AnOmittedFieldKeepsWhatWasSavedMeanwhile(t *testing.T) {
	f := newFixture(t)
	f.w.between = func() {
		p, err := f.w.projects.get("p-1")
		require.NoError(t, err)
		c, err := f.w.categories.get("c-1")
		require.NoError(t, err)
		tt, err := f.w.types.get("tt-task")
		require.NoError(t, err)
		p.Name, c.Name, tt.Name = "New", "New", "New"
		require.NoError(t, f.w.projects.put(p))
		require.NoError(t, f.w.categories.put(c))
		require.NoError(t, f.w.types.put(tt))
	}
	_, err := call(t, asUser(t.Context()), f.projectTools(), "project_update", `{"id":"p-1","icon":"Globe","categories":{"update":[{"id":"c-1","color":"#123456"}]},"ticket_types":{"update":[{"id":"tt-task","color":"#123456"}]}}`)
	require.NoError(t, err)
	p, err := f.w.projects.get("p-1")
	require.NoError(t, err)
	c, err := f.w.categories.get("c-1")
	require.NoError(t, err)
	tt, err := f.w.types.get("tt-task")
	require.NoError(t, err)
	assert.Equal(t, []string{"New", "New", "New"}, []string{p.Name, c.Name, tt.Name})
	assert.Equal(t, "#123456", string(c.Color))
}

func TestProjectUpdate_SetsAndClearsATypesDefinitionOfDone(t *testing.T) {
	f := newFixture(t)
	got, err := call(t, asUser(t.Context()), f.projectTools(), "project_update", `{"id":"p-1",
		"ticket_types":{"update":[{"id":"tt-task","done_checklist":["- [ ] Tests added","Docs updated"]}]}}`)
	require.NoError(t, err)
	d := got.(projectUpdateResult).Project
	assert.Equal(t, []string{"Tests added", "Docs updated"}, d.TicketTypes[0].DoneChecklist)
	assert.Equal(t, "## What needs doing\n", d.TicketTypes[0].BodyTemplate, "the template is left alone")
	got, err = call(t, asUser(t.Context()), f.projectTools(), "project_update", `{"id":"p-1","ticket_types":{"update":[{"id":"tt-task","done_checklist":[]}]}}`)
	require.NoError(t, err)
	assert.Empty(t, got.(projectUpdateResult).Project.TicketTypes[0].DoneChecklist)
}

func TestProjectUpdate_EveryField(t *testing.T) {
	f := newFixture(t)
	must(t, f.w.projects.put(&workspace.Project{ID: "p-3", Name: "Ops", WorkspaceID: "ws-1"}))
	f.w.repos["p-3"] = []workspace.RepoRef{{Owner: "otal-labs", Name: "old"}}
	got, err := call(t, asUser(t.Context()), f.projectTools(), "project_update", `{"id":"p-3",
		"icon":"Cloud","prefix":"ops","position":0,"tests_location":"",
		"add_repos":[{"owner":"otal-labs","name":"e2e","role":"tests"}],"remove_repos":[{"owner":"OTAL-LABS","name":"old"}],
		"statuses":{"create":[{"name":"Todo"},{"name":"Done","stage":"done","icon":"CircleCheckBig"}]},
		"categories":{"create":[{"name":"Now","color":"cyan"}]},
		"ticket_types":{"create":[{"name":"spike","color":"orange","body_template":"## Question\n"}]},
		"label_colors":[{"label":"urgent","color":"fuchsia"}]}`)
	require.NoError(t, err)
	res := got.(projectUpdateResult)
	assert.Equal(t, []string{"icon", "prefix", "position", "tests_location", "add_repos[0]", "remove_repos[0]",
		"statuses.create[0]", "statuses.create[1]", "categories.create[0]", "ticket_types.create[0]", "label_colors[0]"}, res.Applied)
	d := res.Project
	assert.Equal(t, "Ops", d.Name)
	assert.Equal(t, workspace.ProjectIconCloud, d.Icon)
	assert.Equal(t, "OPS", d.Prefix)
	assert.Equal(t, workspace.TestsLocationSeparate, d.TestsLocation, "attaching a tests repository answers the tests location")
	assert.Equal(t, []workspace.RepoRef{{Owner: "otal-labs", Name: "e2e", FullName: "otal-labs/e2e", ConnectorID: "github", Role: workspace.RepoRoleTests}}, d.Repositories)
	require.Len(t, d.Statuses, 2)
	assert.Equal(t, workspace.StatusKindBacklog, d.Statuses[0].Stage, "the stage defaults to backlog")
	assert.Equal(t, workspace.StatusIconDone, d.Statuses[1].Icon)
	assert.Equal(t, colors.Cyan, d.Categories[0].Color)
	assert.Equal(t, "## Question\n", d.TicketTypes[0].BodyTemplate)
	assert.Equal(t, []labelResult{{Name: "urgent", Color: colors.Fuchsia}}, d.Labels, "a colored label is the project's before any ticket carries it")
	assert.Equal(t, "p-3", f.w.projects.items[0].ID, "position 0 moves the project first")

	todo, done := d.Statuses[0].ID, d.Statuses[1].ID
	got, err = call(t, asUser(t.Context()), f.projectTools(), "project_update", `{"id":"p-3",
		"statuses":{"update":[{"id":"`+done+`","position":0,"stage":"testing","icon":""}],"delete":["`+todo+`"]},
		"categories":{"update":[{"id":"`+d.Categories[0].ID+`","color":""}],"delete":["`+d.Categories[0].ID+`"]},
		"ticket_types":{"update":[{"id":"`+d.TicketTypes[0].ID+`","body_template":"","position":0}],"delete":["`+d.TicketTypes[0].ID+`"]},
		"remove_labels":["urgent"]}`)
	require.NoError(t, err)
	d = got.(projectUpdateResult).Project
	assert.Empty(t, d.Labels)
	require.Len(t, d.Statuses, 1)
	assert.Equal(t, done, d.Statuses[0].ID)
	assert.Equal(t, workspace.StatusKindTesting, d.Statuses[0].Stage)
	assert.Empty(t, d.Statuses[0].Icon, "an empty icon clears it")
	assert.Empty(t, d.Categories)
	assert.Empty(t, d.TicketTypes)
}

func TestProjectUpdate_GitHubIssueSync(t *testing.T) {
	f := newFixture(t)
	f.w.repos["p-1"] = []workspace.RepoRef{{Owner: "otal-labs", Name: "nexul"}}
	got, err := call(t, asUser(t.Context()), f.projectTools(), "project_update", `{"id":"p-1","github_issue_sync":{"repository":"otal-labs/nexul","enabled":true}}`)
	require.NoError(t, err)
	res := got.(projectUpdateResult)
	assert.Equal(t, []string{"github_issue_sync"}, res.Applied)
	assert.Equal(t, []issueSyncResult{{Repository: "otal-labs/nexul", Label: "nexul", Mode: issuesync.ModeLabel, Enabled: true}}, res.Project.IssueSyncs)

	_, err = call(t, asUser(t.Context()), f.projectTools(), "project_update", `{"id":"p-1","github_issue_sync":{"repository":"otal-labs/nexul","mode":"all"}}`)
	require.NoError(t, err)
	view, err := call(t, t.Context(), f.projectTools(), "project_get", `{"id":"p-1"}`)
	require.NoError(t, err)
	assert.Equal(t, []issueSyncResult{{Repository: "otal-labs/nexul", Label: "nexul", Mode: issuesync.ModeAll, Enabled: true}}, view.(ProjectDetail).IssueSyncs, "an omitted field keeps its value")
}

func TestProjectUpdate_FinishesSetup(t *testing.T) {
	f := newFixture(t)
	f.w.stacks["stack-1"] = "p-3"
	must(t, f.w.projects.put(&workspace.Project{ID: "p-3", Name: "Ops", WorkspaceID: "ws-1", Setup: workspace.NewSetup(false)}))

	_, err := call(t, asUser(t.Context()), f.projectTools(), "project_update", `{"id":"p-3","setup":{"steps":{"deploy":"done"}}}`)
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	got, err := call(t, asUser(t.Context()), f.projectTools(), "project_update", `{"id":"p-3","setup":{"finished":true,"steps":{"reach":"skipped"},"stack_id":"stack-1","env_keys":["PORT"]}}`)
	require.NoError(t, err)

	res := got.(projectUpdateResult)
	assert.Equal(t, []string{"setup"}, res.Applied)
	assert.Equal(t, workspace.ProjectSetup{Finished: true, StackID: "stack-1", EnvKeys: []string{"PORT"}, Steps: map[workspace.SetupStep]workspace.SetupMark{"project": workspace.SetupDone, "reach": workspace.SetupSkipped}}, res.Project.Setup)
}

func TestProjectUpdate_ReordersWithinTheProject(t *testing.T) {
	f := newFixture(t)
	must(t, f.w.categories.put(&workspace.Category{ID: "c-2", ProjectID: "p-1", Name: "Sprint 2"}))
	must(t, f.w.types.put(&workspace.TicketType{ID: "tt-feature", ProjectID: "p-1", Name: "feature"}))
	got, err := call(t, asUser(t.Context()), f.projectTools(), "project_update", `{"id":"p-1",
		"statuses":{"update":[{"id":"st-done","position":0}]},
		"categories":{"update":[{"id":"c-2","position":0}]},
		"ticket_types":{"update":[{"id":"tt-feature","position":99}]}}`)
	require.NoError(t, err)
	d := got.(projectUpdateResult).Project
	assert.Equal(t, []string{"st-done", "st-todo", "st-doing"}, idsOf(d.Statuses, func(s statusResult) string { return s.ID }))
	assert.Equal(t, []string{"c-2", "c-1"}, idsOf(d.Categories, func(c categoryResult) string { return c.ID }))
	assert.Equal(t, []string{"tt-task", "tt-bug", "tt-feature"}, idsOf(d.TicketTypes, func(tt ticketTypeResult) string { return tt.ID }), "a position past the end is last")
}

// TestProjectUpdate_ListedValuesAreAccepted keeps the literal value lists in the parameter descriptions true.
func TestProjectUpdate_ListedValuesAreAccepted(t *testing.T) {
	update := newFixture(t).projectTools()[1]
	schema := update.InputSchema
	listed := func(desc string) []string {
		_, rest, _ := strings.Cut(desc, "icon: ")
		rest, _, _ = strings.Cut(rest, ".")
		return strings.Fields(strings.NewReplacer(",", "", " or ", " ").Replace(rest))
	}
	statuses := schema.Properties["statuses"].Properties["create"].Items
	for _, c := range []colors.Color{colors.Cyan, colors.Emerald, colors.Orange, colors.Fuchsia, colors.Lime} {
		assert.Contains(t, update.Description, string(c), "the tool lists the colors every color field takes")
	}
	for _, k := range workspace.StatusKinds {
		assert.Contains(t, statuses.Properties["stage"].Description, string(k))
	}
	for _, icon := range listed(schema.Properties["icon"].Description) {
		f := newFixture(t)
		_, err := call(t, asUser(t.Context()), f.projectTools(), "project_update", `{"id":"p-1","icon":"`+icon+`"}`)
		assert.NoError(t, err, icon)
	}
	for _, icon := range listed(statuses.Properties["icon"].Description) {
		f := newFixture(t)
		_, err := call(t, asUser(t.Context()), f.projectTools(), "project_update", `{"id":"p-1","statuses":{"create":[{"name":"x","icon":"`+icon+`"}]}}`)
		assert.NoError(t, err, icon)
	}
}

func TestProjectTools_DocFolders(t *testing.T) {
	f := newFixture(t)
	got, err := call(t, asUser(t.Context()), f.projectTools(), "project_update", `{"id":"p-1",
		"doc_folders":{"create":[{"name":"GetSource"},{"name":"Scratch"}],"update":[{"id":"f-main","name":"Episodes"}],"delete":["f-scratch"]}}`)
	require.NoError(t, err)
	res := got.(projectUpdateResult)
	assert.Equal(t, []string{"doc_folders.create[0]", "doc_folders.create[1]", "doc_folders.update[0]", "doc_folders.delete[0]"}, res.Applied)
	assert.Equal(t, []docFolderResult{
		{ID: "f-main", Name: "Episodes", IsDefault: true},
		{ID: "f-getsource", Name: "GetSource"},
	}, res.Project.DocFolders, "project_get's view lists them, the default first")

	_, err = call(t, asUser(t.Context()), f.projectTools(), "project_update", `{"id":"p-1","doc_folders":{"update":[{"id":"f-web","name":"x"}]}}`)
	require.ErrorIs(t, err, apperrs.ErrInvalid, "another project's folder is refused")
	_, err = call(t, asUser(t.Context()), f.projectTools(), "project_update", `{"id":"p-1","doc_folders":{"delete":["f-web"]}}`)
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	assert.Contains(t, err.Error(), "project_get lists the project's doc folders", "the error says where valid folder ids come from")
	web, _ := f.folders.ListFolders(t.Context(), "p-2") //nolint:errcheck // the in-memory fake never fails
	assert.Equal(t, "Main", web[0].Name)
}

func TestProjectTools_DocFolders_NestAndMove(t *testing.T) {
	f := newFixture(t)
	got, err := call(t, asUser(t.Context()), f.projectTools(), "project_update", `{"id":"p-1",
		"doc_folders":{"create":[{"name":"Clients"},{"name":"Acme","parent_id":"f-clients"}]}}`)
	require.NoError(t, err)
	assert.Contains(t, got.(projectUpdateResult).Project.DocFolders, docFolderResult{ID: "f-acme", Name: "Acme", ParentID: "f-clients"})

	got, err = call(t, asUser(t.Context()), f.projectTools(), "project_update", `{"id":"p-1","doc_folders":{"update":[{"id":"f-acme","parent_id":""}]}}`)
	require.NoError(t, err)
	assert.Contains(t, got.(projectUpdateResult).Project.DocFolders, docFolderResult{ID: "f-acme", Name: "Acme"}, "an empty parent_id moves it to the top, an omitted name keeps it")
}

// public on a folder update publishes it, with indexing only when asked, and false takes the site down.
func TestProjectTools_DocFolders_PublishAndUnpublish(t *testing.T) {
	f := newFixture(t)
	_, err := call(t, asUser(t.Context()), f.projectTools(), "project_update", `{"id":"p-1","doc_folders":{"create":[{"name":"Guides"}]}}`)
	require.NoError(t, err)

	got, err := call(t, asUser(t.Context()), f.projectTools(), "project_update", `{"id":"p-1","doc_folders":{"update":[{"id":"f-guides","public":true}]}}`)
	require.NoError(t, err)
	assert.Contains(t, got.(projectUpdateResult).Project.DocFolders, docFolderResult{ID: "f-guides", Name: "Guides", Public: &docs.Publication{Site: "site-f-guides"}})

	got, err = call(t, asUser(t.Context()), f.projectTools(), "project_update", `{"id":"p-1","doc_folders":{"update":[{"id":"f-guides","public":false}]}}`)
	require.NoError(t, err)
	assert.Contains(t, got.(projectUpdateResult).Project.DocFolders, docFolderResult{ID: "f-guides", Name: "Guides"}, "false unpublishes it")
}

// TestProjectUpdate_MakesACategoryACycleThatProjectGetReads sets a cycle around today through project_update, then
// reads it back as the current one with its progress; a plain category carries neither.
func TestProjectUpdate_MakesACategoryACycleThatProjectGetReads(t *testing.T) {
	f := newFixture(t)
	f.w.usage = workspace.TicketUsage{ByCategory: map[string]int{"c-1": 3}, DoneByCategory: map[string]int{"c-1": 1}}
	today := time.Now().UTC()
	day := func(offset int) string { return today.AddDate(0, 0, offset).Format(time.DateOnly) }
	args := fmt.Sprintf(`{"id":"p-1","categories":{"update":[{"id":"c-1","starts_on":%q,"ends_on":%q}],"create":[{"name":"Next","starts_on":%q,"ends_on":%q}]}}`,
		day(-3), day(3), day(4), day(10))
	_, err := call(t, asUser(t.Context()), f.projectTools(), "project_update", args)
	require.NoError(t, err)

	got, err := call(t, t.Context(), f.projectTools(), "project_get", `{"id":"p-1"}`)
	require.NoError(t, err)
	cats := got.(ProjectDetail).Categories
	require.Len(t, cats, 2)
	one, three := 1, 3
	assert.Equal(t, categoryResult{ID: "c-1", Name: "Sprint 1", Color: colors.Lime, StartsOn: day(-3), EndsOn: day(3), Current: true, Done: &one, Total: &three}, cats[0])
	assert.False(t, cats[1].Current, "the next cycle has not started")

	_, err = call(t, asUser(t.Context()), f.projectTools(), "project_update", `{"id":"p-1","categories":{"update":[{"id":"c-1","starts_on":"","ends_on":""}]}}`)
	require.NoError(t, err)
	got, err = call(t, t.Context(), f.projectTools(), "project_get", `{"id":"p-1"}`)
	require.NoError(t, err)
	assert.Equal(t, categoryResult{ID: "c-1", Name: "Sprint 1", Color: colors.Lime}, got.(ProjectDetail).Categories[0], "cleared days leave a plain category")
}
