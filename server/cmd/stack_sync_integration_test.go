package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/stacksync"
	"github.com/otal-labs/nexul/internal/workspace"
)

// repoFile is the file as the default branch holds it, counting its reads.
type repoFile struct {
	text  string
	err   error
	reads int
	// during runs inside a read, for what lands while a plan is made.
	during func()
}

func (f *repoFile) Read(context.Context, string, string, string) ([]byte, error) {
	f.reads++
	if f.during != nil {
		f.during()
	}
	return []byte(f.text), f.err
}

// cloudflareState is Cloudflare as the instance's token sees it: the zone example.com, its records and one tunnel's live rules.
type cloudflareState struct {
	plainRecords
	dns.TunnelProvider
	records    []dns.Record
	recordsErr error
	routes     []dns.TunnelRoute
	routesErr  error
}

func (*cloudflareState) ListZones(context.Context) ([]dns.Zone, error) {
	return []dns.Zone{{ID: "z1", Name: "example.com"}}, nil
}

func (c *cloudflareState) ListRecords(context.Context, string) ([]dns.Record, error) {
	return c.records, c.recordsErr
}

func (c *cloudflareState) ListTunnelHostnames(context.Context, string) ([]dns.TunnelRoute, error) {
	return c.routes, c.routesErr
}

func (c *cloudflareState) RouteTunnelHostname(_ context.Context, _ string, r dns.TunnelRoute) error {
	c.routes = append(c.routes, r)
	return nil
}

// syncFixture is the machines fixture with acme/shop attached, the stack shop on m1 with a secret variable and a
// running service web, and the sync switched on by u-shipper over the real use-cases.
type syncFixture struct {
	permFixture
	sync  *stacksync.Service
	dns   *dns.Service
	file  *repoFile
	cf    *cloudflareState
	stack *deploy.Stack
}

func newSyncFixture(t *testing.T) syncFixture {
	t.Helper()
	return syncOver(t, machinesFixture(t))
}

func syncOver(t *testing.T, over permFixture) syncFixture {
	t.Helper()
	f := syncFixture{permFixture: over, file: &repoFile{}, cf: &cloudflareState{}}
	ctx := t.Context()
	require.NoError(t, f.store.Projects.AddRepo(ctx, pGeneral, workspace.RepoRef{Owner: "acme", Name: "shop", FullName: "acme/shop", ConnectorID: "github", Role: workspace.RepoRoleApp}))
	_, err := f.svc.authSvc.UpdateInstanceURL(identitytest.OwnDevice(signedIn(uOwner)), uOwner, "https://nexul.example.com")
	require.NoError(t, err)
	f.dns = dns.NewService(dns.Config{Repo: f.store.DNS, Provider: f.cf, TunnelProvider: f.cf, Containers: dnsContainerLookupAdapter{deploy: f.svc.deploySvc},
		Provisioner: dnsProvisioner{deploy: f.svc.deploySvc}, Settings: dnsSettingsAdapter{f.store.Settings}})
	f.dns.SetGate(f.svc.accessSvc)
	deps := stackSyncDeps(f.store, f.svc.accessSvc, f.svc.workspaceSvc, gitProviderRouter{}, f.svc.deploySvc, f.dns)
	deps.Files = f.file
	f.sync = stacksync.New(deps)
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

// TestStackSync_AnArchiveDoesNotSwitchItOff: nobody holds anything in an archived workspace, which is no reason to end the
// sync; the push waits, and is compared once the workspace is back.
func TestStackSync_AnArchiveDoesNotSwitchItOff(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	require.NoError(t, f.sync.CompareWaiting(t.Context()))
	reads, now := f.file.reads, time.Now()
	payload, err := json.Marshal(toMain("s1"))
	require.NoError(t, err)

	require.NoError(t, f.store.Workspaces.SetArchived(t.Context(), wsDefault, &now, now))
	require.NoError(t, f.sync.HandlePush(t.Context(), eventbus.Event{ID: "ev-s1", Payload: payload}))
	require.NoError(t, f.sync.CompareWaiting(t.Context()))
	assert.Equal(t, reads, f.file.reads, "nothing is read while it is archived")

	require.NoError(t, f.store.Workspaces.SetArchived(t.Context(), wsDefault, nil, now))
	require.NoError(t, f.sync.CompareWaiting(t.Context()))
	sy, err := f.sync.Get(as(uOwner), pGeneral)
	require.NoError(t, err)
	assert.True(t, sy.Enabled)
	assert.Equal(t, reads+1, f.file.reads, "the push that waited is compared")
}

const shopFile = "version: 1\nstacks:\n  - name: shop\n    machine: m1\n"

func (f syncFixture) plan(t *testing.T, user, text string) stacksync.Plan {
	t.Helper()
	f.file.text = text
	p, err := f.sync.Plan(as(user), pGeneral)
	require.NoError(t, err)
	return p
}

func onHostname(hostname string) string {
	return "    hostnames: [{hostname: " + hostname + ", service: web, port: 3000}]\n"
}

// TestStackSync_ARenamedStackIsFoundByItsNameWhateverTheOrder: a stack keeps its first slug when renamed, so a new entry of
// its old name must not take it over: the plan says the name is held, as creating it by hand does, and nothing is written.
func TestStackSync_ARenamedStackIsFoundByItsNameWhateverTheOrder(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	renamed := *f.stack
	renamed.Name = "portal"
	_, err := f.svc.deploySvc.UpdateStack(as(uShipper), renamed)
	require.NoError(t, err)
	shop, portal := "  - name: shop\n    machine: m1\n    compose_path: new.yml\n", "  - name: portal\n    machine: m1\n    compose_path: compose.yml\n"
	for _, text := range []string{shop + portal, portal + shop} {
		p := f.plan(t, uShipper, "version: 1\nstacks:\n"+text)
		require.Len(t, p.Changes, 1)
		assert.Equal(t, stacksync.KindCreate, p.Changes[0].Kind)
		assert.Contains(t, p.Changes[0].Blocked, "already exists")
		_, err = f.sync.Apply(as(uShipper), pGeneral, p.Digest)
		require.ErrorIs(t, err, apperrs.ErrConflict)
	}
	got, err := f.svc.deploySvc.GetStack(as(uShipper), f.stack.ID)
	require.NoError(t, err)
	assert.Equal(t, "portal", got.Name)

	p := f.plan(t, uShipper, "version: 1\nstacks:\n"+shop)
	require.Len(t, p.Changes, 1)
	assert.Contains(t, p.Changes[0].Fields, stacksync.Field{Name: "name", Now: "portal", File: "shop"}, "alone, the old name asks for the stack back")

	_, err = f.db.Exec(`UPDATE stacks SET name = 'twin' WHERE id = ?`, f.stack.ID)
	require.NoError(t, err)
	twin, err := f.svc.deploySvc.CreateStack(as(uShipper), deploy.Stack{ProjectID: pGeneral, Name: "twin", Machine: "m1", Strategy: deploy.StrategyCompose}, nil)
	require.NoError(t, err)
	p = f.plan(t, uShipper, "version: 1\nstacks: [{name: twin, machine: m1, compose_path: x.yml}]\n")
	require.True(t, p.Blocked, "two stacks answer to the name, %s and %s", f.stack.ID, twin.ID)
}

// TestStackSync_AStackTheCallerMayNotChangeTakesNoHostname: a rule on the one stack beats the project's, and a template's
// stack is left alone, its hostnames too, so both are said in the plan and nothing before them is written.
func TestStackSync_AStackTheCallerMayNotChangeTakesNoHostname(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	text := "version: 1\nstacks:\n  - name: first\n    machine: m1\n  - name: shop\n    machine: m1\n" + onHostname("shop.example.com")
	require.NoError(t, f.svc.accessSvc.SetRules(as(uOwner), uOwner, "stack", []string{f.stack.ID}, access.Targets{RoleIDs: []string{"role-shipper"}}, []permissions.Action{permissions.StacksWrite}, access.StateDeny))
	p := f.plan(t, uShipper, text)
	require.Len(t, p.Changes, 2)
	assert.Contains(t, p.Changes[1].Blocked, "stacks:write")
	_, err := f.sync.Apply(as(uShipper), pGeneral, p.Digest)
	require.ErrorIs(t, err, apperrs.ErrConflict)
	assert.Zero(t, stacksNamed(t, f.permFixture, "first"))

	_, err = f.db.Exec(`UPDATE stacks SET template = 'postgres' WHERE id = ?`, f.stack.ID)
	require.NoError(t, err)
	p = f.plan(t, uOwner, text)
	require.Len(t, p.Changes, 2)
	assert.Contains(t, p.Changes[1].Blocked, "template")
}

// onTunnel puts m1 behind the tunnel t-1 in place of its proxy.
func (f syncFixture) onTunnel(t *testing.T, hostname string) {
	t.Helper()
	ctx, now := t.Context(), time.Now().UTC()
	require.NoError(t, f.store.DNS.DeleteGateway(ctx, "gw-m1"))
	require.NoError(t, f.store.DNS.SaveTunnel(ctx, dns.Tunnel{ID: "t-1", Name: "edge", Hostname: hostname, CreatedAt: now, UpdatedAt: now}))
	require.NoError(t, f.store.DNS.SaveGateway(ctx, dns.Gateway{ID: "gw-t", Kind: dns.GatewayTunnel, Machine: "m1", DockerNetwork: "edge", TunnelID: "t-1", ZoneID: "z1", Zone: "example.com", CreatedAt: now, UpdatedAt: now}))
}

// TestStackSync_AHostnameSomethingAlreadyAnswersAtIsNotTaken: a route or a record made outside Nexul's exposures is a live
// site an apply would move, and what can't be read is not guessed at.
func TestStackSync_AHostnameSomethingAlreadyAnswersAtIsNotTaken(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		set func(f syncFixture)
		why string
	}{
		"a tunnel's own hostname": {func(syncFixture) {}, "already in use"},
		"a route made at Cloudflare": {func(f syncFixture) {
			f.cf.routes = []dns.TunnelRoute{{Hostname: "LIVE.example.com", Service: "http://site:80"}}
		}, "already in use"},
		"live routes that can't be read": {func(f syncFixture) { f.cf.routesErr = errors.New("502 from the host") }, "can't be read"},
		"a record made at Cloudflare": {func(f syncFixture) {
			f.cf.records = []dns.Record{{ID: "r", Name: "live.example.com", Type: dns.RecordA, Content: "198.51.100.7"}}
		}, "already in use"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newSyncFixture(t)
			own := "elsewhere.example.com"
			if name == "a tunnel's own hostname" {
				own = "live.example.com"
			}
			f.onTunnel(t, own)
			tc.set(f)
			before := len(f.cf.routes)
			p := f.plan(t, uShipper, shopFile+onHostname("live.example.com"))
			require.Len(t, p.Changes, 1)
			assert.Contains(t, p.Changes[0].Blocked, tc.why)
			_, err := f.sync.Apply(as(uShipper), pGeneral, p.Digest)
			require.ErrorIs(t, err, apperrs.ErrConflict)
			assert.Len(t, f.cf.routes, before)
		})
	}

	f := newSyncFixture(t)
	f.onTunnel(t, "")
	f.cf.routes = []dns.TunnelRoute{{Hostname: "live.example.com", Service: "http://shop-web-1:3000"}}
	assert.False(t, f.plan(t, uShipper, shopFile+onHostname("live.example.com")).Blocked, "an apply that stopped after the route carries on")
	f.cf.routes = []dns.TunnelRoute{{Hostname: "*.example.com", Service: "http://site:80"}}
	p := f.plan(t, uShipper, shopFile+onHostname("live.example.com"))
	require.False(t, p.Blocked)
	assert.Equal(t, "whatever *.example.com does", p.Changes[0].Fields[0].Now, "a wildcard's site is said to move")
}

// TestStackSync_AGatewayAnApplyDeploysIsInThePlan: a hostname on a machine with no gateway starts one, so the plan says so,
// and refuses whoever could not start it before anything is written.
func TestStackSync_AGatewayAnApplyDeploysIsInThePlan(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	require.NoError(t, f.store.DNS.DeleteGateway(t.Context(), "gw-m1"))
	text := shopFile + "    hostnames:\n      - {hostname: a.example.com, service: web, port: 3000}\n      - {hostname: b.example.com, service: web, port: 3000}\n"
	said := func(p stacksync.Plan) string {
		b, err := json.Marshal(p.Changes)
		require.NoError(t, err)
		return string(b)
	}
	p := f.plan(t, uOwner, text)
	require.False(t, p.Blocked, said(p))
	assert.Equal(t, 1, strings.Count(said(p), "Traefik"), "the second hostname uses the first one's")

	require.NoError(t, f.store.DNS.SaveTrialSettings(t.Context(), dns.TrialSettings{Enabled: true, WindowSeconds: 60, UpdatedAt: time.Now()}))
	p = f.plan(t, uOwner, text)
	require.Len(t, p.Changes, 1, "no second hostname lands on a gateway that is on trial")
	assert.Contains(t, strings.Join(p.Notes, " "), "b.example.com waits")
	done, err := f.sync.Apply(as(uOwner), pGeneral, p.Digest)
	require.NoError(t, err)
	assert.Empty(t, done.Error)
	gateways, err := f.store.DNS.ListGatewaysByMachine(t.Context(), "m1")
	require.NoError(t, err)
	assert.Len(t, gateways, 1)
}

// TestStackSync_AGatewayTheCallerCouldNotDeployBlocksThePlan: deploying one takes deploys:write beside dns:write.
func TestStackSync_AGatewayTheCallerCouldNotDeployBlocksThePlan(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	require.NoError(t, f.store.DNS.DeleteGateway(t.Context(), "gw-m1"))
	role, err := f.store.Roles.Get(t.Context(), "role-shipper")
	require.NoError(t, err)
	role.Permissions = grant("stacks:read", "stacks:write", "deploys:read", "dns:read", "dns:write")
	require.NoError(t, f.store.Roles.Update(t.Context(), role))
	p := f.plan(t, uShipper, shopFile+onHostname("shop.example.com"))
	require.True(t, p.Blocked)
	assert.Contains(t, p.Changes[0].Blocked, "deploys:write")
}

// TestStackSync_APushDuringAnApplyIsStillCompared: the apply's result is of the file it read, not of the push that landed
// meanwhile.
func TestStackSync_APushDuringAnApplyIsStillCompared(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	require.NoError(t, f.sync.CompareWaiting(t.Context()))
	p := f.plan(t, uShipper, shopFile+"    compose_path: applied.yml\n")
	f.file.during = func() {
		f.file.during = nil
		payload, err := json.Marshal(toMain("newer"))
		require.NoError(t, err)
		require.NoError(t, f.sync.HandlePush(t.Context(), eventbus.Event{ID: "ev-newer", Payload: payload}))
	}
	_, err := f.sync.Apply(as(uShipper), pGeneral, p.Digest)
	require.NoError(t, err)
	reads := f.file.reads
	require.NoError(t, f.sync.CompareWaiting(t.Context()))
	assert.Equal(t, reads+1, f.file.reads, "the push that landed during the apply is compared after it")
}

// TestStackSync_WhatTheStacksOwnUpdateRefusesIsInThePlan: a branch rule whose network lost its gateway refuses every save
// of the stack, and a first repository makes an imported stack Nexul's to redeploy and remove.
func TestStackSync_WhatTheStacksOwnUpdateRefusesIsInThePlan(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	f.svc.deploySvc.SetGatewayLookup(deployGatewayLookupAdapter{dns: f.dns})
	withRule := *f.stack
	withRule.BranchDeployRules = []deploy.BranchDeployRule{{Pattern: "feature/*", DockerNetwork: "edge", HostnameTemplate: "{branch}.example.com", Port: 3000}}
	_, err := f.svc.deploySvc.UpdateStack(as(uShipper), withRule)
	require.NoError(t, err)
	require.NoError(t, f.store.DNS.DeleteGateway(t.Context(), "gw-m1"))
	p := f.plan(t, uShipper, shopFile+"    compose_path: other.yml\n")
	require.True(t, p.Blocked)
	assert.Contains(t, p.Changes[0].Blocked, "no gateway")

	_, err = f.db.Exec(`UPDATE stacks SET managed = 0, build_repo_owner = '', build_repo_name = '', branch_deploy_rules = '[]' WHERE id = ?`, f.stack.ID)
	require.NoError(t, err)
	p = f.plan(t, uShipper, shopFile+"    repository: acme/shop\n")
	assert.Contains(t, strings.Join(p.Notes, " "), "started outside Nexul")
}

// TestStackSync_AnImageOnlySourceStaysOne: a source with no compose path redeploys its last image on a push, which another
// change in the file must not turn into a build.
func TestStackSync_AnImageOnlySourceStaysOne(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	image := *f.stack
	image.BuildSource = &deploy.BuildSource{RepoOwner: "acme", RepoName: "shop", Branch: "main"}
	_, err := f.svc.deploySvc.UpdateStack(as(uShipper), image)
	require.NoError(t, err)
	p := f.plan(t, uShipper, shopFile+"    compose_path: compose.yml\n    branch: release\n")
	done, err := f.sync.Apply(as(uShipper), pGeneral, p.Digest)
	require.NoError(t, err)
	require.Empty(t, done.Error)
	got, err := f.svc.deploySvc.GetStack(as(uShipper), f.stack.ID)
	require.NoError(t, err)
	assert.Equal(t, "release", got.BuildSource.Branch)
	assert.False(t, got.BuildSource.Buildable())
}

// TestStackSync_APlanReadsNoMoreForAnotherProjectsStacks: the read-cost test has no git host to read a file from, so the
// plan and the export are counted here. Stacks, hostnames and tunnels elsewhere add no statement and no row; the
// project's own add rows and no statement.
func TestStackSync_APlanReadsNoMoreForAnotherProjectsStacks(t *testing.T) {
	t.Parallel()
	perm, st := newCountedFixture(t)
	f := syncOver(t, withMachines(t, perm))
	theirs, err := f.svc.workspaceSvc.Create(as(uOwner), wsDefault, "Theirs", "THR", "")
	require.NoError(t, err)
	made := 0
	add := func(projectID string, n int) {
		now := time.Now().UTC()
		for range n {
			made++
			name := fmt.Sprintf("more-%d", made)
			require.NoError(t, f.store.Stacks.Create(t.Context(), &deploy.Stack{ID: name, ProjectID: projectID, Name: name, Slug: name, Machine: "m1", Strategy: deploy.StrategyCompose, CreatedAt: now, UpdatedAt: now}))
			require.NoError(t, f.store.Services.Create(t.Context(), &deploy.Container{ID: "ctr-" + name, StackID: name, Name: "web"}))
			require.NoError(t, f.store.DNS.SaveExposure(t.Context(), dns.Exposure{ID: "exp-" + name, GatewayID: "gw-m1", Hostname: name + ".example.com", ServiceID: "ctr-" + name, Port: 80, CreatedAt: now, UpdatedAt: now}))
			require.NoError(t, f.store.DNS.SaveTunnel(t.Context(), dns.Tunnel{ID: "t-" + name, Name: name, Hostname: "own-" + name + ".example.com", CreatedAt: now, UpdatedAt: now}))
		}
	}
	cost := func() (statements, rows int64) {
		f.file.text = shopFile + onHostname("shop.example.com")
		st.Reset()
		p, err := f.sync.Plan(as(uShipper), pGeneral)
		require.NoError(t, err)
		require.False(t, p.Blocked, "%+v", p.Changes)
		_, err = f.sync.Export(as(uShipper), pGeneral)
		require.NoError(t, err)
		return st.Count(), st.Rows()
	}
	add(theirs.ID, 2)
	add(pGeneral, 2)
	statements, rows := cost()
	add(theirs.ID, 20)
	s, r := cost()
	assert.Equal(t, statements, s, "another project's stacks add no statement")
	assert.Equal(t, rows, r, "nor a row")
	add(pGeneral, 20)
	s, _ = cost()
	assert.Equal(t, statements, s, "the project's own stacks are read together")
}

// TestStackSync_NoGitHostIsNotAMissingFile: with GitHub not connected the plan says that, not that the file is gone.
func TestStackSync_NoGitHostIsNotAMissingFile(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	_, err := f.svc.stackSyncSvc.Plan(as(uShipper), pGeneral)
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	assert.Contains(t, err.Error(), "connect GitHub")
}

// TestStackSyncTool_AReaderSeesTheSyncWithoutItsPlan: the web's card shows a reader which file it is and how many
// differences there are, so the tool does too; what stands in the file's way is still said to who may change the stacks.
func TestStackSyncTool_AReaderSeesTheSyncWithoutItsPlan(t *testing.T) {
	t.Parallel()
	f := newSyncFixture(t)
	call := func(user string) (string, error) {
		out, err := tool(t, stacksync.MCPTools(f.sync), "stack_sync").Call(as(user), json.RawMessage(`{"project_id":"`+pGeneral+`"}`))
		raw, merr := json.Marshal(out)
		require.NoError(t, merr)
		return string(raw), err
	}
	got, err := call(uReader)
	require.NoError(t, err)
	assert.Contains(t, got, `"path":"nexul.yml"`)
	assert.Contains(t, got, `"plan":null,"omitted":["plan"]`)

	f.file.text = "nonsense: true"
	_, err = call(uShipper)
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	_, err = call(uPlain)
	require.ErrorIs(t, err, apperrs.ErrForbidden)
}
