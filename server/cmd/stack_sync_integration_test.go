package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/dns"
	"github.com/otal-labs/nexul/internal/gitprovider"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/stacksync"
	"github.com/otal-labs/nexul/internal/workspace"
)

// repoFile is the file as the default branch holds it, counting its reads.
type repoFile struct {
	text  string
	err   error
	reads int
}

func (f *repoFile) Read(context.Context, string, string, string) ([]byte, error) {
	f.reads++
	return []byte(f.text), f.err
}

// zonedRecords is plainRecords with the one zone example.com.
type zonedRecords struct{ plainRecords }

func (zonedRecords) ListZones(context.Context) ([]dns.Zone, error) {
	return []dns.Zone{{ID: "z1", Name: "example.com"}}, nil
}

// syncFixture is the machines fixture with acme/shop attached, the stack shop on m1 with a secret variable and a
// running service web, and the sync switched on by u-shipper over the real use-cases.
type syncFixture struct {
	permFixture
	sync  *stacksync.Service
	dns   *dns.Service
	file  *repoFile
	stack *deploy.Stack
}

func newSyncFixture(t *testing.T) syncFixture {
	t.Helper()
	f := syncFixture{permFixture: machinesFixture(t), file: &repoFile{}}
	ctx := t.Context()
	require.NoError(t, f.store.Projects.AddRepo(ctx, pGeneral, workspace.RepoRef{Owner: "acme", Name: "shop", FullName: "acme/shop", ConnectorID: "github", Role: workspace.RepoRoleApp}))
	f.dns = dns.NewService(dns.Config{Repo: f.store.DNS, Provider: zonedRecords{}, Containers: dnsContainerLookupAdapter{deploy: f.svc.deploySvc}})
	f.dns.SetGate(f.svc.accessSvc)
	deps := stackSyncDeps(f.store, f.svc.accessSvc, f.svc.workspaceSvc, gitProviderRouter{}, f.svc.deploySvc, f.dns)
	deps.Files = f.file
	f.sync = stacksync.New(deps)
	var err error
	f.stack, err = f.svc.deploySvc.CreateStack(as(uShipper), deploy.Stack{
		ProjectID: pGeneral, Name: "shop", Machine: "m1", Strategy: deploy.StrategyCompose, ComposePath: "compose.yml", Env: map[string]string{"DB_PASSWORD": "correct-horse"},
		BuildSource: &deploy.BuildSource{RepoOwner: "acme", RepoName: "shop", Branch: "main", ComposePath: "compose.yml"},
	}, map[string]deploy.Declared{"web": {}})
	require.NoError(t, err)
	now := time.Now().UTC()
	require.NoError(t, f.store.DNS.SaveGateway(ctx, dns.Gateway{ID: "gw-m1", Kind: dns.GatewayProxy, Machine: "m1", DockerNetwork: "edge", ServerAddress: "192.0.2.1", ZoneID: "z1", Zone: "example.com", CreatedAt: now, UpdatedAt: now}))
	_, err = f.save(t, uShipper, "acme", "shop", true)
	require.NoError(t, err)
	return f
}

func (f syncFixture) save(t *testing.T, user, owner, repo string, enabled bool) (*stacksync.Sync, error) {
	t.Helper()
	own, ok := identity.OwnDeviceFrom(signedIn(user))
	require.True(t, ok)
	return f.sync.Save(own, pGeneral, owner, repo, "nexul.yml", enabled)
}

func (f syncFixture) push(t *testing.T, e gitprovider.PushEvent) *stacksync.Sync {
	t.Helper()
	payload, err := json.Marshal(e)
	require.NoError(t, err)
	require.NoError(t, f.sync.HandlePush(t.Context(), eventbus.Event{ID: "ev-" + e.SHA, Payload: payload}))
	require.NoError(t, f.sync.CompareWaiting(t.Context()))
	sy, err := f.sync.Get(as(uOwner), pGeneral)
	require.NoError(t, err)
	return sy
}

func toMain(sha string) gitprovider.PushEvent {
	return gitprovider.PushEvent{Owner: "acme", Repo: "shop", Branch: "main", DefaultBranch: "main", SHA: sha}
}

// TestStackSync_AnExportIsTheFileThatChangesNothing: what Nexul writes reads back as no difference, and it names a
// variable without its value.
func TestStackSync_AnExportIsTheFileThatChangesNothing(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	text, err := f.sync.Export(as(uShipper), pGeneral)
	require.NoError(t, err)
	assert.Contains(t, text, "- DB_PASSWORD")
	assert.NotContains(t, text, "correct-horse")
	f.file.text = text
	p, err := f.sync.Plan(as(uShipper), pGeneral)
	require.NoError(t, err)
	assert.Empty(t, p.Changes)
	assert.Empty(t, p.Unlisted)
	assert.Empty(t, p.Notes)
}

// TestStackSync_AppliesOnlyThePlanSomeoneRead: a hand edit shows beside the file's value, an apply of a plan that moved
// is refused, and the one that lands keeps the secret's value, adds the hostname and removes nothing.
func TestStackSync_AppliesOnlyThePlanSomeoneRead(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	ctx := as(uShipper)
	other, err := f.svc.deploySvc.CreateStack(ctx, deploy.Stack{ProjectID: pGeneral, Name: "worker", Machine: "m1", Strategy: deploy.StrategyCompose}, nil)
	require.NoError(t, err)
	f.file.text = "version: 1\nstacks:\n  - name: shop\n    machine: m1\n    compose_path: deploy/compose.yml\n    env: [DB_PASSWORD, LOG_LEVEL]\n" +
		"    hostnames:\n      - {hostname: shop.example.com, service: web, port: 3000}\n      - {hostname: api.example.com, service: api, port: 80}\n" +
		"  - name: mailer\n    machine: m1\n    repository: acme/shop\n    compose_path: mailer/compose.yml\n"
	seen, err := f.sync.Plan(ctx, pGeneral)
	require.NoError(t, err)
	require.False(t, seen.Blocked, "%+v", seen.Changes)
	require.Len(t, seen.Changes, 3)
	assert.Equal(t, []stacksync.Field{{Name: "compose_path", Now: "compose.yml", File: "deploy/compose.yml"}}, seen.Changes[0].Fields)
	assert.Contains(t, seen.Unlisted, stacksync.Unlisted{Stack: "worker", Machine: "m1"})
	notes := strings.Join(seen.Notes, "\n")
	assert.Contains(t, notes, "LOG_LEVEL")
	assert.Contains(t, notes, "api.example.com waits")

	byHand := *f.stack
	byHand.ComposePath = "hand.yml"
	_, err = f.svc.deploySvc.UpdateStack(ctx, byHand)
	require.NoError(t, err)
	_, err = f.sync.Apply(ctx, pGeneral, seen.Digest)
	require.ErrorIs(t, err, apperrs.ErrConflict, "the stack changed since the plan")
	fresh, err := f.sync.Plan(ctx, pGeneral)
	require.NoError(t, err)
	assert.Equal(t, "hand.yml", fresh.Changes[0].Fields[0].Now)

	done, err := f.sync.Apply(ctx, pGeneral, fresh.Digest)
	require.NoError(t, err)
	require.Empty(t, done.Error)
	assert.Len(t, done.Done, 3)
	got, err := f.svc.deploySvc.GetStack(ctx, f.stack.ID)
	require.NoError(t, err)
	assert.Equal(t, "deploy/compose.yml", got.ComposePath)
	assert.Equal(t, "main", got.BuildSource.Branch, "a key left out keeps what Nexul has")
	assert.Equal(t, map[string]string{"DB_PASSWORD": "correct-horse"}, got.Env)
	routes, err := f.dns.StackExposures(ctx, f.stack.ID)
	require.NoError(t, err)
	require.Len(t, routes, 1)
	assert.Equal(t, "shop.example.com", routes[0].Hostname)
	_, err = f.svc.deploySvc.GetStack(ctx, other.ID)
	require.NoError(t, err, "a stack that is not in the file stays")

	f.file.text = "version: 1\nstacks: []\n"
	p, err := f.sync.Plan(ctx, pGeneral)
	require.NoError(t, err)
	assert.Empty(t, p.Changes, "an empty file asks for nothing")
	assert.GreaterOrEqual(t, len(p.Unlisted), 3)
}

// TestStackSync_AFileReachesNothingOutsideWhatTheCallerMayDo: each of these names something in another project, on
// another person's machine or already in use, and each blocks the whole plan, so the apply writes nothing.
func TestStackSync_AFileReachesNothingOutsideWhatTheCallerMayDo(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	ctx := t.Context()
	theirs, err := f.svc.workspaceSvc.Create(as(uOwner), wsDefault, "Theirs", "THR", "")
	require.NoError(t, err)
	require.NoError(t, f.store.Projects.AddRepo(ctx, theirs.ID, workspace.RepoRef{Owner: "acme", Name: "vault", FullName: "acme/vault", ConnectorID: "github", Role: workspace.RepoRoleApp}))
	hidden, err := f.svc.deploySvc.CreateStack(as(uOwner), deploy.Stack{ProjectID: theirs.ID, Name: "vault", Machine: "m1", Strategy: deploy.StrategyCompose}, map[string]deploy.Declared{"web": {}})
	require.NoError(t, err)
	services, err := f.svc.deploySvc.ListServices(as(uOwner), hidden.ID)
	require.NoError(t, err)
	_, err = f.dns.CreateExposure(as(uOwner), dns.CreateExposureInput{Hostname: "vault.example.com", ServiceID: services[0].ID, Port: 80, ZoneID: "z1", Zone: "example.com"})
	require.NoError(t, err)
	shop := "version: 1\nstacks:\n  - name: shop\n    machine: m1\n"
	for name, tc := range map[string]struct{ user, text, why string }{
		"another project's repository":     {uShipper, shop + "    repository: acme/vault\n", "is not in project"},
		"a repository nobody attached":     {uShipper, shop + "    repository: acme/unknown\n", "is not in project"},
		"another project's stack":          {uShipper, "version: 1\nstacks: [{name: vault, machine: m1}]\n", "already exists"},
		"a machine they only see":          {uShipper, "version: 1\nstacks: [{name: new, machine: m2}]\n", "machines:deploy"},
		"a machine they don't see":         {uShipper, "version: 1\nstacks: [{name: new, machine: m3}]\n", "m3"},
		"a hostname in use elsewhere":      {uShipper, shop + "    hostnames: [{hostname: vault.example.com, service: web, port: 80}]\n", "already in use"},
		"a hostname in nobody's zone":      {uShipper, shop + "    hostnames: [{hostname: shop.example.net, service: web, port: 80}]\n", "no DNS zone"},
		"a hostname without dns:write":     {uHosting, shop + "    hostnames: [{hostname: shop.example.com, service: web, port: 80}]\n", "dns:write"},
		"a run stack, whose network joins": {uShipper, "version: 1\nstacks: [{name: new, machine: m1, strategy: run}]\n", "run stack"},
	} {
		f.file.text = tc.text
		p, err := f.sync.Plan(as(tc.user), pGeneral)
		require.NoError(t, err, name)
		require.True(t, p.Blocked, name)
		assert.Contains(t, p.Changes[0].Blocked, tc.why, name)
		assert.NotContains(t, p.Changes[0].Blocked, "Theirs", name)
		before := stacksNamed(t, f.permFixture, "new")
		_, err = f.sync.Apply(as(tc.user), pGeneral, p.Digest)
		require.ErrorIs(t, err, apperrs.ErrConflict, name)
		assert.Equal(t, before, stacksNamed(t, f.permFixture, "new"), name)
	}
	repos, err := f.store.Projects.ListRepos(ctx, pGeneral)
	require.NoError(t, err)
	for _, r := range repos {
		assert.NotContains(t, []string{"vault", "unknown"}, r.Name, "a file attaches no repository")
	}
	_, err = f.sync.Plan(as(uNoDNS), pGeneral)
	require.ErrorIs(t, err, apperrs.ErrForbidden, "reading stacks is not enough")
	_, err = f.save(t, uShipper, "acme", "vault", true)
	require.ErrorIs(t, err, apperrs.ErrInvalid, "the file itself comes from the project's own repository")
}

// TestStackSync_APushComparesAndNeverApplies: only the attached repository's default branch is read, a bad file is kept
// as its line, and the stack stays as it was throughout.
func TestStackSync_APushComparesAndNeverApplies(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	f.file.text = "version: 1\nstacks:\n  - name: shop\n    machine: m1\n    compose_path: pushed.yml\n"
	require.NoError(t, f.sync.CompareWaiting(t.Context()), "switching it on compares once")
	reads := f.file.reads
	for name, e := range map[string]gitprovider.PushEvent{
		"another branch":   {Owner: "acme", Repo: "shop", Branch: "feature", DefaultBranch: "main", SHA: "s1"},
		"a fork's main":    {Owner: "mallory", Repo: "shop", Branch: "main", DefaultBranch: "main", SHA: "s2"},
		"no known default": {Owner: "acme", Repo: "shop", Branch: "main", SHA: "s3"},
	} {
		assert.Empty(t, f.push(t, e).Commit, name)
		assert.Equal(t, reads, f.file.reads, name)
	}
	sy := f.push(t, toMain("s4"))
	assert.Equal(t, "s4", sy.Commit)
	assert.Equal(t, 1, sy.Differences)
	assert.Empty(t, sy.Error)
	require.NoError(t, f.sync.CompareWaiting(t.Context()))
	assert.Equal(t, reads+1, f.file.reads, "one push is one read")

	f.file.text += "    mounts: [\"/:/host\"]\n"
	sy = f.push(t, toMain("s5"))
	assert.Contains(t, sy.Error, "nexul.yml: ")
	assert.Contains(t, sy.Error, "line 6")
	assert.True(t, sy.Enabled, "a bad file waits for a good one")
	got, err := f.svc.deploySvc.GetStack(as(uOwner), f.stack.ID)
	require.NoError(t, err)
	assert.Equal(t, "compose.yml", got.ComposePath)
}

// TestStackSync_StopsWhenWhoSwitchedItOnMayNoLonger: a role taken or an account closed ends it at the next push, with why
// on the row and the file unread.
func TestStackSync_StopsWhenWhoSwitchedItOnMayNoLonger(t *testing.T) {
	t.Parallel()
	for name, end := range map[string]func(t *testing.T, f syncFixture){
		"stacks:write denied": func(t *testing.T, f syncFixture) {
			require.NoError(t, f.svc.accessSvc.SetRules(as(uOwner), uOwner, "project", []string{pGeneral}, access.Targets{RoleIDs: []string{"role-shipper"}}, []permissions.Action{permissions.StacksWrite}, access.StateDeny))
		},
		"account disabled": func(t *testing.T, f syncFixture) {
			_, err := f.db.Exec(`UPDATE users SET account_status = ? WHERE id = ?`, auth.AccountDisabled, uShipper)
			require.NoError(t, err)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newSyncFixture(t)
			require.NoError(t, f.sync.CompareWaiting(t.Context()))
			reads := f.file.reads
			end(t, f)
			sy := f.push(t, toMain("s1"))
			assert.False(t, sy.Enabled)
			assert.Contains(t, sy.Error, "may no longer change")
			assert.Equal(t, reads, f.file.reads)
			_, err := f.sync.Plan(as(uOwner), pGeneral)
			require.ErrorIs(t, err, apperrs.ErrInvalid, "off until someone switches it on again")
		})
	}
}
