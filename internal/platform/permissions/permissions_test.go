package permissions

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCatalog_GridShape(t *testing.T) {
	catalog := Catalog()
	require.Len(t, catalog, 112)
	assert.Equal(t, Info{Value: "docs:read", Label: "Read docs", Domain: "docs", Action: "read", Area: AreaProject}, catalog[0])
	assert.Equal(t, Info{Value: "docs:write", Label: "Create and update docs", Domain: "docs", Action: "write", Area: AreaProject}, catalog[1])
	assert.Equal(t, Info{Value: "docs:delete", Label: "Delete docs", Domain: "docs", Action: "delete", Area: AreaProject}, catalog[2])
	assert.Equal(t, Info{Value: "docs:thread", Label: "See doc threads", Domain: "docs", Action: "thread", Area: AreaProject}, catalog[3])
	assert.Equal(t, Action("templates:write"), catalog[len(catalog)-1].Value)

	seen := map[Action]bool{}
	domains := map[string]bool{}
	for _, info := range catalog {
		assert.False(t, seen[info.Value], "catalog repeats %q", info.Value)
		seen[info.Value] = true
		domains[info.Domain] = true
		assert.Equal(t, Action(info.Domain+":"+info.Action), info.Value)
	}
	assert.Len(t, domains, 38)
	assert.Equal(t, AllActions(), func() []Action {
		out := make([]Action, 0, len(catalog))
		for _, info := range catalog {
			out = append(out, info.Value)
		}
		return out
	}())
}

// The area decides what counts only inside a project (ADR 0148), so the rows that sit on a non-obvious side are pinned.
func TestAreaOf(t *testing.T) {
	tests := []struct {
		action Action
		want   Area
	}{
		{Member, AreaWorkspace},
		{"bogus:read", AreaWorkspace},
		{PermissionsWrite, AreaProject},
		{ProjectsWrite, AreaProject},
		{ProjectsAccess, AreaProject},
		{ProjectsOpen, AreaProject},
		{ProjectsCreate, AreaWorkspace},
		{MemoriesWrite, AreaProject},
		{MemoriesTemplate, AreaWorkspace},
		{"attachments:read", AreaProject},
		{"repositories:write", AreaProject},
		{PlaysRun, AreaWorkspace},
		{MembersWrite, AreaWorkspace},
		{WorkspacesCreate, AreaWorkspace},
		{AutomationsRead, AreaWorkspace},
		{"events:read", AreaInstance},
		{TopologyRead, AreaInstance},
	}
	for _, tt := range tests {
		assert.Equal(t, tt.want, AreaOf(tt.action), string(tt.action))
	}
	for _, info := range Catalog() {
		assert.Equal(t, AreaOf(info.Value), info.Area, "the catalog serves the area the resolver uses for %s", info.Value)
	}
}

func TestCatalog_DomainDeclaredVerbs(t *testing.T) {
	catalog := Catalog()
	byValue := make(map[Action]Info, len(catalog))
	for _, info := range catalog {
		byValue[info.Value] = info
	}

	tests := []struct {
		value  Action
		label  string
		domain string
		action string
	}{
		{PlaysRead, "Read plays", "plays", "read"},
		{PlaysWrite, "Create and update plays", "plays", "write"},
		{PlaysDelete, "Delete plays", "plays", "delete"},
		{PlaysRun, "Run plays", "plays", "run"},
		{MemoriesRead, "Read memories and interview", "memories", "read"},
		{MemoriesWrite, "Create and update memories", "memories", "write"},
		{MemoriesDelete, "Delete memories", "memories", "delete"},
		{MemoriesClone, "Clone memories to another project", "memories", "clone"},
		{MemoriesTemplate, "Edit the workspace Interview template", "memories", "template"},
		{MemoriesPublish, "Publish memories to agents", "memories", "publish"},
		{DocsThread, "See doc threads", "docs", "thread"},
		{DocsClone, "Clone docs into another project", "docs", "clone"},
		{DocsLock, "Lock and unlock docs", "docs", "lock"},
		{StacksLogs, "Read container logs", "stacks", "logs"},
		{RolesClone, "Clone roles to another workspace", "roles", "clone"},
		{WorkspacesCreate, "Create workspaces", "workspaces", "create"},
		{ProjectsCreate, "Create projects", "projects", "create"},
		{ProjectsAccess, "Manage this project's access", "projects", "access"},
	}
	for _, tt := range tests {
		t.Run(string(tt.value), func(t *testing.T) {
			info, ok := byValue[tt.value]
			require.True(t, ok, "catalog is missing %q", tt.value)
			info.Area = ""
			assert.Equal(t, Info{Value: tt.value, Label: tt.label, Domain: tt.domain, Action: tt.action}, info)
		})
	}
}

func TestParseAction(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want Action
		ok   bool
	}{
		{"docs read", "docs:read", DocsRead, true},
		{"trimmed", "  roles:write ", RolesWrite, true},
		{"delete on a read-only domain", "events:delete", "", false},
		{"write on a read-only domain", "audit:write", "", false},
		{"legacy name", "manage_roles", "", false},
		{"legacy automation name", "automation.read", "", false},
		{"no row for auth", "auth:read", "", false},
		{"unknown", "comment", "", false},
		{"empty", "", "", false},
		{"plays run", "plays:run", PlaysRun, true},
		{"memories clone", "memories:clone", MemoriesClone, true},
		{"roles clone", "roles:clone", RolesClone, true},
		{"docs thread", "docs:thread", DocsThread, true},
		{"docs lock", "docs:lock", DocsLock, true},
		{"a verb only docs declared", "tickets:lock", "", false},
		{"stacks logs", "stacks:logs", StacksLogs, true},
		{"a verb only stacks declared", "deploys:logs", "", false},
		{"channels write", "channels:write", ChannelsWrite, true},
		{"channels delete", "channels:delete", ChannelsDelete, true},
		{"a verb channels didn't declare", "channels:clone", "", false},
		{"a verb another domain didn't declare", "plays:clone", "", false},
		{"In this project, which only a rule holds", "projects:open", "", false},
		{"See on a machine, which only a rule holds", "machines:see", "", false},
		{"Manage a machine", "machines:write", MachinesWrite, true},
		{"Deploy to a machine", "machines:deploy", MachinesDeploy, true},
		{"Add machines", "machines:create", MachinesCreate, true},
		{"a verb tickets didn't declare", "tickets:run", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := ParseAction(tt.in)
			assert.Equal(t, tt.want, got)
			assert.Equal(t, tt.ok, ok)
		})
	}
}

func TestCatalog_MachineActionsAreLabelledForTheirOnScreenNames(t *testing.T) {
	labels := map[Action]string{}
	for _, info := range Catalog() {
		labels[info.Value] = info.Label
	}
	assert.Equal(t, "Deploy to machines", labels[MachinesDeploy])
	assert.Equal(t, "Manage machines", labels[MachinesWrite])
	assert.Equal(t, "Delete machines", labels[MachinesDelete])
	assert.Equal(t, "Add machines", labels[MachinesCreate])
	assert.NotContains(t, labels, MachinesSee, "See is held only through a machine's rules")
}

func TestParseRuleAction_AlsoTakesWhatOnlyARuleHolds(t *testing.T) {
	got, ok := ParseRuleAction(" projects:open ")
	assert.True(t, ok)
	assert.Equal(t, ProjectsOpen, got)
	got, ok = ParseRuleAction("docs:read")
	assert.True(t, ok)
	assert.Equal(t, DocsRead, got)
	got, ok = ParseRuleAction("machines:see")
	assert.True(t, ok)
	assert.Equal(t, MachinesSee, got)
	_, ok = ParseRuleAction("projects:run")
	assert.False(t, ok)
}

func TestSet_HasWithWithout(t *testing.T) {
	t.Run("creator grant covers docs and sharing, no lock, nothing workspace-wide", func(t *testing.T) {
		for _, a := range []Action{DocsRead, DocsWrite, DocsDelete, PermissionsWrite} {
			assert.True(t, CreatorGrant.Has(a))
		}
		assert.False(t, CreatorGrant.Has(DocsLock), "locking comes from the creator's roles")
		assert.False(t, CreatorGrant.Has(MembersWrite))
		assert.False(t, CreatorGrant.Has(RolesWrite))
		assert.False(t, CreatorGrant.Has("permissions:read"))
	})
	t.Run("empty set has none", func(t *testing.T) {
		for _, a := range AllActions() {
			assert.False(t, Set(nil).Has(a))
		}
	})
	t.Run("with adds, without removes, neither mutates the receiver", func(t *testing.T) {
		base := SetOf(DocsRead)
		s := base.With(DocsWrite)
		assert.True(t, s.Has(DocsRead))
		assert.True(t, s.Has(DocsWrite))
		assert.False(t, base.Has(DocsWrite))
		s2 := s.Without(DocsRead)
		assert.False(t, s2.Has(DocsRead))
		assert.True(t, s2.Has(DocsWrite))
		assert.True(t, s.Has(DocsRead))
	})
	t.Run("without on an absent action is a no-op", func(t *testing.T) {
		assert.Equal(t, SetOf(DocsRead), SetOf(DocsRead).Without(DocsDelete))
	})
}

func TestSetOf_NormalizesAndStrings(t *testing.T) {
	s := SetOf(DocsWrite, DocsRead, DocsWrite)
	assert.Equal(t, []Action{DocsRead, DocsWrite}, s.Actions())
	assert.Equal(t, "docs:read,docs:write", s.String())
	assert.Equal(t, "", SetOf().String())
}

func TestSet_JSON(t *testing.T) {
	tests := []struct {
		name string
		in   Set
		want string
	}{
		{"nil is an empty array", nil, `[]`},
		{"empty is an empty array", SetOf(), `[]`},
		{"values are a string array", SetOf(DocsWrite, DocsRead), `["docs:read","docs:write"]`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := json.Marshal(tt.in)
			require.NoError(t, err)
			assert.Equal(t, tt.want, string(got))
		})
	}
	t.Run("unmarshal normalizes", func(t *testing.T) {
		var s Set
		require.NoError(t, json.Unmarshal([]byte(`["docs:write","docs:read","docs:write"]`), &s))
		assert.Equal(t, SetOf(DocsRead, DocsWrite), s)
	})
	t.Run("unmarshal rejects non-arrays", func(t *testing.T) {
		var s Set
		require.Error(t, json.Unmarshal([]byte(`7`), &s))
	})
	t.Run("struct field round trip", func(t *testing.T) {
		type holder struct {
			Permissions Set `json:"permissions"`
		}
		b, err := json.Marshal(holder{})
		require.NoError(t, err)
		assert.Equal(t, `{"permissions":[]}`, string(b))
	})
}

// TestInstanceAreas_EveryInstanceActionHasAnEntity: an instance-area action no area lists could never carry a rule, so
// adding one to the catalog fails here until an area names it, except the actions a machine's own rules carry.
func TestInstanceAreas_EveryInstanceActionHasAnEntity(t *testing.T) {
	listed := map[Action]bool{}
	for _, a := range append(InstanceAreas(), ConnectorArea("github", "GitHub")) {
		for _, action := range a.Actions {
			assert.Equal(t, AreaInstance, AreaOf(action), "%s on %s is not an instance-area action", action, a.Key)
			listed[action] = true
		}
	}
	for _, info := range Catalog() {
		// A machine's rules carry its own actions, so no area lists them.
		if info.Area == AreaInstance && !slices.Contains(MachineActions, info.Value) {
			assert.True(t, listed[info.Value], "%s belongs to no instance area", info.Value)
		}
	}
}

func TestInstanceAreaOf(t *testing.T) {
	assert.Equal(t, "instance", InstanceAreaOf(InstanceWrite), "the instance's own, sign-in providers naming theirs")
	assert.Equal(t, "dns", InstanceAreaOf(DNSDelete))
	assert.Equal(t, "machines", InstanceAreaOf(MachinesCreate))
	assert.Empty(t, InstanceAreaOf(ConnectorsRead), "each connector's check names its own")
	assert.Empty(t, InstanceAreaOf(StacksRead))
	assert.Equal(t, "connector:github", ConnectorArea("github", "GitHub").Key)
}
