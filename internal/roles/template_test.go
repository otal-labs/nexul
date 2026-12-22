package roles

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

func TestParseTemplate_RefusesWhatNoRoleCouldHold(t *testing.T) {
	for name, body := range map[string]string{
		"not JSON":                      `Support`,
		"a misspelt field":              `{"name":"Support","permission":["tickets:read"]}`,
		"no name":                       `{"name":"  ","permissions":[],"welcome_steps":[]}`,
		"an action off the catalog":     `{"name":"Support","permissions":["tickets:fly"]}`,
		"an action only a rule can set": `{"name":"Support","permissions":["projects:open"]}`,
		"a step the wizard lacks":       `{"name":"Support","welcome_steps":["profile"]}`,
		"a description past the cap":    `{"name":"Support","description":"` + strings.Repeat("a", 141) + `"}`,
	} {
		assert.ErrorIs(t, CheckTemplate(body), apperrs.ErrInvalid, name)
	}

	got, err := ParseTemplate(`{"name":" Support ","description":" Answers questions. ","permissions":["tickets:write","tickets:read","tickets:read"],"welcome_steps":["projects","github"],"show_locked_actions":true}`)
	require.NoError(t, err)
	assert.Equal(t, TemplateBody{Name: "Support", Description: "Answers questions.", Permissions: permissions.SetOf("tickets:read", "tickets:write"), WelcomeSteps: []string{"github", "projects"}, ShowLockedActions: true}, got)
}

type fakeTemplateRoles struct {
	bodies []string
	err    error
}

func (f fakeTemplateRoles) Bodies(context.Context, string) ([]string, error) { return f.bodies, f.err }

func TestSeedTemplateRoles(t *testing.T) {
	support := TemplateBody{Name: "Support", Permissions: permissions.SetOf("tickets:read"), WelcomeSteps: []string{"projects"}}.JSON()

	t.Run("a retried seed adds nothing twice, and a name the workspace has is left as it is", func(t *testing.T) {
		repo := newFakeRepo()
		require.NoError(t, repo.Create(context.Background(), &Role{ID: "own-client", WorkspaceID: "ws-1", Name: "client", CreatedAt: fixedNow}))
		s := newTestService(repo, newFakeMemberGate())
		s.SetTemplateRoles(fakeTemplateRoles{bodies: []string{TemplateBody{Name: "Client"}.JSON(), support}})

		require.NoError(t, s.SeedTemplateRoles(context.Background(), "ws-1"))
		require.NoError(t, s.SeedTemplateRoles(context.Background(), "ws-1"))
		rs, err := repo.List(context.Background(), "ws-1")
		require.NoError(t, err)
		var names []string
		for _, r := range rs {
			names = append(names, r.Name)
		}
		assert.ElementsMatch(t, []string{"client", "Support"}, names)
	})

	boom := errors.New("disk")
	for name, tc := range map[string]struct {
		templates fakeTemplateRoles
		repo      func(*fakeRepo)
	}{
		"the templates can't be read": {fakeTemplateRoles{err: boom}, func(*fakeRepo) {}},
		"the roles can't be listed":   {fakeTemplateRoles{bodies: []string{support}}, func(r *fakeRepo) { r.listErr = boom }},
		"a role can't be created":     {fakeTemplateRoles{bodies: []string{support}}, func(r *fakeRepo) { r.createErr = boom }},
	} {
		t.Run(name, func(t *testing.T) {
			repo := newFakeRepo()
			tc.repo(repo)
			s := newTestService(repo, newFakeMemberGate())
			s.SetTemplateRoles(tc.templates)
			assert.ErrorIs(t, s.SeedTemplateRoles(context.Background(), "ws-1"), boom)
		})
	}
	s := newTestService(newFakeRepo(), newFakeMemberGate())
	s.SetTemplateRoles(fakeTemplateRoles{bodies: []string{`{"name":""}`}})
	assert.ErrorIs(t, s.SeedTemplateRoles(context.Background(), "ws-1"), apperrs.ErrInvalid, "a stored body that no longer parses")
}

// TestShippedTemplates_NameOnlyActionsTheCatalogHas: a template naming an action the catalog dropped would fail every
// new workspace's seed, so each shipped template must parse back through the catalog.
func TestShippedTemplates_NameOnlyActionsTheCatalogHas(t *testing.T) {
	for _, shipped := range ShippedTemplates() {
		_, err := ParseTemplate(shipped.Body.JSON())
		assert.NoError(t, err, shipped.Key)
	}
}

// TestShippedTemplates_HoldNoInstanceArea: every workspace gets a copy, so an instance area on one would reach whoever
// any workspace gives it; topology's role bits reach only the workspace's own canvas.
func TestShippedTemplates_HoldNoInstanceArea(t *testing.T) {
	for _, area := range permissions.InstanceAreas() {
		if area.Key == "topology" {
			continue
		}
		for _, shipped := range ShippedTemplates() {
			for _, action := range area.Actions {
				assert.NotContains(t, shipped.Body.Permissions, action, "%s holds %s", shipped.Key, area.Key)
			}
		}
	}
}

// TestShippedTemplates_LeaveOwnerOnlyActionsToTheOwner: an export carries a whole project out and a publish puts a
// folder on the internet, so no template, the Administrator's included, holds either until an Owner grants it.
func TestShippedTemplates_LeaveOwnerOnlyActionsToTheOwner(t *testing.T) {
	for _, shipped := range ShippedTemplates() {
		for _, action := range []permissions.Action{permissions.WorkspacesExport, permissions.WorkspacesDelete, permissions.WorkspacesCreate, permissions.DocsPublish, permissions.StacksPublish, permissions.RepositoriesScan, permissions.RepositoriesFindings, permissions.ReposCode, permissions.TicketsPublish} {
			assert.NotContains(t, shipped.Body.Permissions, action, "%s holds %s", shipped.Key, action)
		}
	}
}

// TestShippedTemplates_PostInTheChannelsTheyRead: posting took only reading until ADR 0150, which kept it for every role
// there was, so a new workspace's roles hold it too.
func TestShippedTemplates_PostInTheChannelsTheyRead(t *testing.T) {
	for _, shipped := range ShippedTemplates() {
		assert.True(t, shipped.Body.Permissions.Has(permissions.ChannelsPost), shipped.Key)
	}
}

// TestShippedTemplates_KeepReadingRolesAndMembers: every member read the workspace's roles and members before
// roles:read and members:read were checked, so each shipped template holds both and a workspace started from them
// sees what it saw.
func TestShippedTemplates_KeepReadingRolesAndMembers(t *testing.T) {
	for _, tmpl := range ShippedTemplates() {
		for _, a := range []permissions.Action{permissions.RolesRead, permissions.MembersRead} {
			assert.True(t, tmpl.Body.Permissions.Has(a), "%s holds %s", tmpl.Key, a)
		}
	}
}
