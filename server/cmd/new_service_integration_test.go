package main

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/connectors"
	"github.com/otal-labs/nexul/internal/dns"
	"github.com/otal-labs/nexul/internal/newservice"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/repository"
	"github.com/otal-labs/nexul/internal/roles"
	"github.com/otal-labs/nexul/internal/tenancy"
	"github.com/otal-labs/nexul/internal/workspace"
)

const starterCompose = "services:\n  web:\n    build: .\n    ports: [\"8080:3000\"]\n  worker:\n    image: acme/worker\n"

// acmeOnGitHub is GitHub with the App installed on acme, whose starter is a template, and what was made there since.
type acmeOnGitHub struct {
	mu sync.Mutex
	// repos are acme's by name, each with its JSON.
	repos map[string]string
	// asked are the makes GitHub was asked for; anything else that could change a repository fails the test.
	asked []string
	// appAsks and granted are whether the App asks for Administration, and whether acme accepted it.
	appAsks, granted bool
	// cut makes a repository and answers 502, as a connection lost on the way back; refuse answers why it won't.
	cut    bool
	refuse string
	// copying is how many looks at a new repository find no files yet.
	copying int
	env     string
	// hidden are repositories the App can't open, since acme picks which it sees.
	hidden map[string]bool
	// late keeps what is made since out of GitHub's answers, as GitHub can for a while, though its name is taken.
	late map[string]bool
	// arrived and answer hold a make open, for a second press while the first runs.
	arrived, answer chan struct{}
}

func (g *acmeOnGitHub) handler(t *testing.T) http.Handler {
	perms := func(on bool) string {
		if on {
			return `{"contents":"read","administration":"write","issues":"write","checks":"read"}`
		}
		return `{"contents":"read","issues":"write","checks":"read"}`
	}
	install := func() string {
		return fmt.Sprintf(`{"id":1,"account":{"id":11,"login":"acme","type":"Organization"},"repository_selection":"selected","html_url":"https://github.com/organizations/acme/settings/installations/1","permissions":%s}`, perms(g.granted))
	}
	mux := http.NewServeMux()
	reply := func(pattern string, body func(r *http.Request) (int, string)) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			g.mu.Lock()
			defer g.mu.Unlock()
			code, text := body(r)
			w.WriteHeader(code)
			_, _ = fmt.Fprint(w, text) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
		})
	}
	reply("GET /user/installations", func(*http.Request) (int, string) {
		return githubOK(`{"total_count":2,"installations":[%s,{"id":2,"account":{"id":22,"login":"globex"},"repository_selection":"all","permissions":%s}]}`, install(), perms(true))
	})
	reply("GET /user/installations/{id}/repositories", func(r *http.Request) (int, string) {
		if r.PathValue("id") != "1" {
			return githubOK(`{"total_count":0,"repositories":[]}`)
		}
		var seen []string
		for name, repo := range g.repos {
			if !g.hidden[name] {
				seen = append(seen, repo)
			}
		}
		return githubOK(`{"total_count":%d,"repositories":[%s]}`, len(seen), strings.Join(seen, ","))
	})
	reply("GET /app", func(*http.Request) (int, string) {
		return githubOK(`{"slug":"nexul-acme","html_url":"https://github.com/apps/nexul-acme","owner":{"login":"acme","type":"Organization"},"permissions":%s}`, perms(g.appAsks))
	})
	reply("GET /app/installations", func(*http.Request) (int, string) { return githubOK(`[%s]`, install()) })
	reply("GET /repos/{owner}/{repo}/installation", func(*http.Request) (int, string) { return githubOK("%s", install()) })
	reply("POST /app/installations/{id}/access_tokens", func(*http.Request) (int, string) {
		return http.StatusCreated, `{"token":"ghs_app","expires_at":"2099-01-01T00:00:00Z","permissions":{"contents":"read"}}`
	})
	g.repositories(t, reply)
	return mux
}

type githubReply = func(pattern string, body func(r *http.Request) (int, string))

func githubOK(format string, args ...any) (int, string) {
	return http.StatusOK, fmt.Sprintf(format, args...)
}

func githubMissing() (int, string) { return http.StatusNotFound, `{"message":"Not Found"}` }

// repositories answers for acme's repositories, and makes one.
func (g *acmeOnGitHub) repositories(t *testing.T, reply githubReply) {
	reply("GET /repos/{owner}/{repo}", func(r *http.Request) (int, string) {
		if repo, found := g.repos[r.PathValue("repo")]; found && !g.late[r.PathValue("repo")] && r.PathValue("owner") == "acme" {
			return githubOK("%s", repo)
		}
		return githubMissing()
	})
	reply("GET /repos/acme/{repo}/git/trees/main", func(r *http.Request) (int, string) {
		if g.repos[r.PathValue("repo")] == "" {
			return githubMissing()
		}
		if r.PathValue("repo") != "starter" && g.copying > 0 {
			g.copying--
			return http.StatusConflict, `{"message":"Git Repository is empty."}`
		}
		env := ""
		if g.env != "" {
			env = `,{"path":".env.example","type":"blob"}`
		}
		return githubOK(`{"sha":"s","tree":[{"path":"compose.yml","type":"blob"}%s]}`, env)
	})
	reply("GET /repos/acme/{repo}/contents/{path}", func(r *http.Request) (int, string) {
		text := starterCompose
		if r.PathValue("path") == ".env.example" {
			text = g.env
		}
		return githubOK(`{"type":"file","encoding":"base64","content":%q}`, base64.StdEncoding.EncodeToString([]byte(text)))
	})
	reply("POST /repos/acme/starter/generate", func(r *http.Request) (int, string) {
		var in struct {
			Owner, Name string
			Private     bool
		}
		assert.NoError(t, json.NewDecoder(r.Body).Decode(&in))
		assert.Equal(t, "Bearer ghu_alice", r.Header.Get("Authorization"), "made with the person's own sign-in")
		g.asked = append(g.asked, fmt.Sprintf("%s/%s private=%t", in.Owner, in.Name, in.Private))
		if g.arrived != nil {
			close(g.arrived)
			<-g.answer
			g.arrived = nil
		}
		if g.refuse != "" {
			return http.StatusForbidden, fmt.Sprintf(`{"message":%q}`, g.refuse)
		}
		if g.repos[in.Name] != "" {
			return http.StatusUnprocessableEntity, `{"message":"Name already exists on this account"}`
		}
		g.repos[in.Name] = madeFrom(in.Name, "acme/starter", time.Now())
		if g.cut {
			g.cut = false
			return http.StatusBadGateway, `{"message":"Bad Gateway"}`
		}
		return http.StatusCreated, g.repos[in.Name]
	})
	reply("GET /repos/{owner}/{repo}/hooks", func(*http.Request) (int, string) { return githubOK(`[]`) })
	reply("POST /repos/{owner}/{repo}/hooks", func(*http.Request) (int, string) { return http.StatusCreated, `{"id":1}` })
	reply("GET /repos/{owner}/{repo}/pulls", func(*http.Request) (int, string) { return githubOK(`[]`) })
	reply("DELETE /", func(r *http.Request) (int, string) {
		t.Errorf("asked GitHub to delete %s", r.URL.Path)
		return http.StatusNoContent, ""
	})
}

func madeFrom(name, template string, at time.Time) string {
	from := "null"
	if template != "" {
		from = fmt.Sprintf(`{"full_name":%q}`, template)
	}
	return fmt.Sprintf(`{"id":%d,"name":%q,"full_name":"acme/%s","default_branch":"main","owner":{"login":"acme","id":11},"is_template":%t,"created_at":%q,"template_repository":%s}`,
		len(name)+100, name, name, name == "starter", at.UTC().Format(time.RFC3339), from)
}

// newServiceFixture is the machines fixture reading a fake GitHub, with alice holding every right the form takes on m1
// and a workspace whose project has acme/shop attached.
type newServiceFixture struct {
	permFixture
	gh  *acmeOnGitHub
	cf  *cloudflareState
	new *newservice.Service
}

const uAlice = "u-alice"

var starterRights = []string{"projects:create", "projects:write", "stacks:read", "stacks:write", "deploys:read", "deploys:write", "dns:read", "dns:write"}

func newNewServiceFixture(t *testing.T) newServiceFixture {
	t.Helper()
	f := newServiceFixture{permFixture: machinesFixture(t), cf: &cloudflareState{}}
	f.gh = &acmeOnGitHub{appAsks: true, granted: true, repos: map[string]string{"starter": madeFrom("starter", "", time.Now()), "shop": madeFrom("shop", "", time.Now())}}
	srv := httptest.NewServer(f.gh.handler(t))
	t.Cleanup(srv.Close)
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	ctx := t.Context()
	app := connectors.AppConfig{ConnectorID: "github", ClientID: "Iv1.acme", ClientSecret: "s", AppSlug: "nexul-acme",
		PrivateKey: string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}))}
	require.NoError(t, f.store.ConnectorAppConfig.SetAppConfig(ctx, app))
	f.store.ConnectorAppConfig.StubAPI = srv.URL
	require.NoError(t, f.store.ConnectorAppConfig.SetPrivateKey(ctx, "github", app.PrivateKey))
	f.person(t, uAlice, starterRights...)
	require.NoError(t, f.store.Projects.AddRepo(ctx, pGeneral, workspace.RepoRef{Owner: "acme", Name: "shop", FullName: "acme/shop", ConnectorID: "github", Role: workspace.RepoRoleApp}))
	_, err = f.store.GitHubInstallations.AssignInstallation(ctx, repository.Assignment{AccountID: 11, AccountLogin: "acme", WorkspaceID: wsDefault})
	require.NoError(t, err)
	_, err = f.svc.authSvc.UpdateInstanceURL(identitytest.OwnDevice(signedIn(uOwner)), uOwner, "https://nexul.example.com")
	require.NoError(t, err)
	n := dns.NewService(dns.Config{Repo: f.store.DNS, Provider: f.cf, TunnelProvider: f.cf, Containers: dnsContainerLookupAdapter{deploy: f.svc.deploySvc},
		Provisioner: dnsProvisioner{deploy: f.svc.deploySvc}, Settings: dnsSettingsAdapter{f.store.Settings}})
	n.SetGate(f.svc.accessSvc)
	now := time.Now().UTC()
	require.NoError(t, f.store.DNS.SaveGateway(ctx, dns.Gateway{ID: "gw-m1", Kind: dns.GatewayProxy, Machine: "m1", DockerNetwork: "edge", ServerAddress: "192.0.2.1", ZoneID: "z1", Zone: "example.com", CreatedAt: now, UpdatedAt: now}))
	people := newGitHubPeople(f.svc.authSvc, f.store.ConnectorAppConfig)
	deps := newServiceDeps(f.store, f.svc.accessSvc, f.svc.workspaceSvc, f.svc.repositorySvc, people, f.svc.gitRouter, f.svc.deploySvc, n)
	deps.CopyWait = time.Millisecond
	f.new = newservice.New(deps)
	return f
}

// person is a member with these rights, Deploy to on m1 and alice's GitHub sign-in.
func (f newServiceFixture) person(t *testing.T, id string, rights ...string) {
	t.Helper()
	ctx, now := t.Context(), time.Now()
	role := "role-" + id
	require.NoError(t, f.store.Roles.Create(ctx, &roles.Role{ID: role, WorkspaceID: wsDefault, Name: role, Permissions: grant(rights...), CreatedAt: now, UpdatedAt: now}))
	_, _, err := f.store.Users.UpsertUser(ctx, &auth.Identity{UserID: id, Provider: auth.ProviderGitHub, ProviderUserID: id, Login: id})
	require.NoError(t, err)
	require.NoError(t, f.store.WorkspaceMembers.AddMember(ctx, &tenancy.Member{UserID: id, WorkspaceID: wsDefault, RoleID: role, CreatedAt: now}))
	listRolesIn(t, f.db, pGeneral)
	require.NoError(t, f.svc.accessSvc.SetRules(as(uOwner), uOwner, "machine", []string{machineM1}, access.Targets{RoleIDs: []string{role}},
		[]permissions.Action{permissions.MachinesSee, permissions.MachinesDeploy}, access.StateAllow))
	require.NoError(t, f.store.GitHubUserLinks.SaveGitHubLink(ctx, auth.GitHubLink{UserID: id, AccessToken: "ghu_alice", ConnectedAt: now}))
}

func orders() newservice.Answers {
	return newservice.Answers{Template: "acme/starter", Owner: "Acme", Name: "orders", Machine: "m1", Hostname: "orders.example.com"}
}

func (f newServiceFixture) start(t *testing.T, a newservice.Answers) newservice.Run {
	t.Helper()
	r, err := f.new.Start(as(uAlice), pGeneral, a)
	require.NoError(t, err)
	return r
}

func (f newServiceFixture) carryOn(t *testing.T, id string) newservice.Run {
	t.Helper()
	r, err := f.new.Run(as(uAlice), pGeneral, id)
	require.NoError(t, err)
	return r
}

func steps(r newservice.Run) string {
	out := make([]string, len(r.Steps))
	for i, s := range r.Steps {
		out[i] = s.Kind + " " + string(s.Status)
	}
	return strings.Join(out, ", ")
}

// TestNewService_AFailedStepIsTriedAgainAndNothingIsMadeTwice is the ticket's own check: the hostname's DNS refuses, the
// rest stands, and once it answers the same press adds the hostname to the one repository and the one stack.
func TestNewService_AFailedStepIsTriedAgainAndNothingIsMadeTwice(t *testing.T) {
	t.Parallel()
	f := newNewServiceFixture(t)
	f.gh.copying = 2
	down := errors.New("cloudflare: 502")
	f.cf.recordsErr = down

	p, err := f.new.Plan(as(uAlice), pGeneral, orders())
	require.NoError(t, err)
	require.False(t, p.Blocked, "%+v", p.Steps)
	assert.Equal(t, []string{"acme/orders, private, from acme/starter", "acme/orders in this project", "orders on m1, from compose.yml", "its first deploy, from main", "orders.example.com, to web:3000"},
		[]string{p.Steps[0].Makes, p.Steps[1].Makes, p.Steps[2].Makes, p.Steps[3].Makes, p.Steps[4].Makes})
	assert.Contains(t, strings.Join(p.Notes, " "), "orders.example.com may fail")
	assert.Empty(t, f.gh.asked, "a plan makes nothing")

	r := f.carryOn(t, f.start(t, orders()).ID)
	assert.Equal(t, "repository done, attach done, stack done, deploy done, hostname failed", steps(r))
	assert.Contains(t, r.Steps[4].Error, "can't be read now")
	stackID, deployID := r.Steps[2].Ref, r.Steps[3].Ref

	f.cf.recordsErr = nil
	r = f.carryOn(t, r.ID)
	assert.Equal(t, "repository done, attach done, stack done, deploy done, hostname done", steps(r))
	assert.Equal(t, []string{"acme/orders private=true"}, f.gh.asked)
	assert.Equal(t, 1, stacksNamed(t, f.permFixture, "orders"))
	assert.Equal(t, stackID, r.Steps[2].Ref)
	assert.Equal(t, deployID, r.Steps[3].Ref)
	st, err := f.svc.deploySvc.GetStack(as(uAlice), stackID)
	require.NoError(t, err)
	assert.Equal(t, "acme/orders@main compose.yml", st.BuildSource.RepoOwner+"/"+st.BuildSource.RepoName+"@"+st.BuildSource.Branch+" "+st.BuildSource.ComposePath)

	// Every step again, as after a restart that lost what was recorded: each finds what is there.
	_, err = f.db.Exec(`UPDATE new_services SET steps = replace(steps, '"done"', '"running"')`)
	require.NoError(t, err)
	r = f.carryOn(t, r.ID)
	assert.Equal(t, "repository done, attach done, stack done, deploy done, hostname done", steps(r))
	assert.Len(t, f.gh.asked, 1)
	assert.Equal(t, 1, stacksNamed(t, f.permFixture, "orders"))
	assert.Equal(t, deployID, r.Steps[3].Ref)
}

// TestNewService_NothingIsMadeWithoutEveryRight: the last step's right is asked before the first step, and named.
func TestNewService_NothingIsMadeWithoutEveryRight(t *testing.T) {
	t.Parallel()
	f := newNewServiceFixture(t)
	r := f.start(t, orders())
	for i, lacks := range []string{"projects:create", "projects:write", "stacks:write", "deploys:write", "dns:write"} {
		user := fmt.Sprintf("u-lacks-%d", i)
		f.person(t, user, slices.DeleteFunc(slices.Clone(starterRights), func(s string) bool { return s == lacks })...)
		_, err := f.new.Plan(as(user), pGeneral, orders())
		require.ErrorIs(t, err, apperrs.ErrForbidden, lacks)
		assert.ErrorContains(t, err, lacks)
		_, err = f.new.Start(as(user), pGeneral, orders())
		require.ErrorIs(t, err, apperrs.ErrForbidden, lacks)
		// Taken after the start, it stops the run before its first step too.
		_, err = f.db.Exec(`UPDATE new_services SET user_id = ? WHERE id = ?`, user, r.ID)
		require.NoError(t, err)
		_, err = f.new.Run(as(user), pGeneral, r.ID)
		require.ErrorIs(t, err, apperrs.ErrForbidden, lacks)
	}
	elsewhere := orders()
	elsewhere.Machine = "m2"
	_, err := f.new.Start(as(uAlice), pGeneral, elsewhere)
	require.ErrorContains(t, err, "m2", "a machine she has no Deploy to on")
	_, err = f.new.Start(as(uShipper), pGeneral, orders())
	require.ErrorIs(t, err, apperrs.ErrForbidden)

	bot := identity.WithActor(context.Background(), identity.Actor{ID: uAlice, Automation: &identity.AutomationRef{ID: "a1"}})
	_, err = f.new.Start(withTestMemo(bot), pGeneral, orders())
	require.ErrorIs(t, err, apperrs.ErrForbidden, "an automation is not its author's GitHub sign-in")
	mine := f.start(t, orders())
	token := identity.WithActor(context.Background(), identity.Actor{ID: uAlice, Scopes: []string{"stacks:read"}})
	for name, ctx := range map[string]context.Context{"her automation": bot, "her integration": token} {
		_, err = f.new.List(withTestMemo(ctx), pGeneral)
		require.ErrorIs(t, err, apperrs.ErrForbidden, name)
		_, err = f.new.Get(withTestMemo(ctx), pGeneral, mine.ID)
		require.ErrorIs(t, err, apperrs.ErrForbidden, name)
		require.ErrorIs(t, f.new.Dismiss(withTestMemo(ctx), pGeneral, mine.ID), apperrs.ErrForbidden, name)
	}
	assert.Empty(t, f.gh.asked)
	assert.Equal(t, 0, stacksNamed(t, f.permFixture, "orders"))
}

// TestNewService_SaysWhoGivesThePermission: an App or an account without it is told who gives it and where, nothing is
// asked of GitHub, and what already worked goes on working.
func TestNewService_SaysWhoGivesThePermission(t *testing.T) {
	t.Parallel()
	f := newNewServiceFixture(t)
	for _, tt := range []struct {
		appAsks, granted bool
		access           newservice.Access
		url              string
	}{
		{false, false, newservice.AccessApp, "https://github.com/organizations/acme/settings/apps/nexul-acme/permissions"},
		{true, false, newservice.AccessAccount, "https://github.com/organizations/acme/settings/installations/1"},
		{true, true, newservice.AccessReady, ""},
	} {
		f.gh.mu.Lock()
		f.gh.appAsks, f.gh.granted = tt.appAsks, tt.granted
		f.gh.mu.Unlock()
		accounts, err := f.new.Accounts(as(uAlice), pGeneral)
		require.NoError(t, err)
		require.Len(t, accounts, 1, "globex is installed, and no project here uses it")
		assert.Equal(t, tt.access, accounts[0].Access)
		assert.Equal(t, tt.url, accounts[0].URL)
		p, err := f.new.Plan(as(uAlice), pGeneral, orders())
		require.NoError(t, err)
		assert.Equal(t, tt.access != newservice.AccessReady, p.Blocked)
		assert.Contains(t, p.Steps[0].Blocked, tt.url)
		repos, err := f.svc.repositorySvc.ListRepos(as(uAlice), wsDefault, "", "", true)
		require.NoError(t, err)
		assert.Len(t, repos, 2, "listing repositories needs none of it")
		if p.Blocked {
			_, err = f.new.Start(as(uAlice), pGeneral, orders())
			require.ErrorIs(t, err, apperrs.ErrConflict)
		}
	}
	r := f.start(t, orders())
	f.gh.mu.Lock()
	f.gh.granted = false
	f.gh.mu.Unlock()
	r = f.carryOn(t, r.ID)
	assert.Contains(t, r.Steps[0].Error, "has not accepted", "taken back since the plan")
	theirs := orders()
	theirs.Owner = "globex"
	p, err := f.new.Plan(as(uAlice), pGeneral, theirs)
	require.NoError(t, err)
	assert.Contains(t, p.Steps[0].Blocked, "it uses acme")
	require.NoError(t, f.store.ConnectorAppConfig.SetPrivateKey(t.Context(), "github", ""))
	accounts, err := f.new.Accounts(as(uAlice), pGeneral)
	require.NoError(t, err)
	assert.Equal(t, newservice.AccessKey, accounts[0].Access, "without a key, runners clone with a sign-in that would carry it")
	assert.Empty(t, f.gh.asked)
}

// TestNewService_ATakenNameIsNeverTakenOver: only the repository an earlier try asked for, whose answer was lost, is
// carried on with.
func TestNewService_ATakenNameIsNeverTakenOver(t *testing.T) {
	t.Parallel()
	f := newNewServiceFixture(t)
	taken := orders()
	taken.Name = "shop"
	p, err := f.new.Plan(as(uAlice), pGeneral, taken)
	require.NoError(t, err)
	assert.Contains(t, p.Steps[0].Blocked, "acme/shop is on GitHub already")

	r := f.start(t, orders())
	f.gh.cut = true
	r = f.carryOn(t, r.ID)
	assert.Equal(t, newservice.StatusFailed, r.Steps[0].Status)
	r = f.carryOn(t, r.ID)
	assert.Equal(t, newservice.StatusDone, r.Steps[4].Status, "%+v", r.Steps)
	assert.Len(t, f.gh.asked, 1, "the repository GitHub made without saying so is the one carried on with")

	for name, repo := range map[string]string{
		"from another template":           madeFrom("billing", "acme/other", time.Now()),
		"from before the try":             madeFrom("billing", "acme/starter", time.Now().Add(-time.Hour)),
		"from over an hour after the try": madeFrom("billing", "acme/starter", time.Now().Add(61*time.Minute)),
	} {
		a := orders()
		a.Name, a.Hostname = "billing", ""
		r := f.start(t, a)
		_, err := f.db.Exec(`UPDATE new_services SET asked_at = ? WHERE id = ?`, time.Now().UnixMilli(), r.ID)
		require.NoError(t, err)
		f.gh.mu.Lock()
		f.gh.repos["billing"] = repo
		f.gh.mu.Unlock()
		r = f.carryOn(t, r.ID)
		assert.Contains(t, r.Steps[0].Error, "is on GitHub already", name)
		f.gh.mu.Lock()
		delete(f.gh.repos, "billing")
		f.gh.mu.Unlock()
	}

	refused := orders()
	refused.Name, refused.Hostname = "payments", ""
	r = f.start(t, refused)
	f.gh.refuse = "You need admin access to the organization before adding a repository to it."
	r = f.carryOn(t, r.ID)
	assert.Contains(t, r.Steps[0].Error, "You need admin access to the organization")
}

// TestNewService_WhatItCantFinishAloneIsSaid: variables the template names hold the deploy back, and an account that
// picks its repositories is named with where to add the new one.
func TestNewService_WhatItCantFinishAloneIsSaid(t *testing.T) {
	t.Parallel()
	f := newNewServiceFixture(t)
	f.gh.env = "DATABASE_URL=\n"
	f.gh.hidden = map[string]bool{"orders": true}
	p, err := f.new.Plan(as(uAlice), pGeneral, orders())
	require.NoError(t, err)
	assert.Contains(t, strings.Join(p.Notes, " "), "DATABASE_URL")
	r := f.carryOn(t, f.start(t, orders()).ID)
	assert.Equal(t, "repository done, attach failed, stack waiting, hostname waiting", steps(r))
	assert.Contains(t, r.Steps[1].Error, "https://github.com/organizations/acme/settings/installations/1")
	f.gh.mu.Lock()
	f.gh.hidden = nil
	f.gh.mu.Unlock()
	r = f.carryOn(t, r.ID)
	assert.Equal(t, "repository done, attach done, stack done, hostname done", steps(r))

	_, err = f.new.Get(as(uOwner), pGeneral, r.ID)
	require.ErrorIs(t, err, apperrs.ErrNotFound, "a run is its person's alone")
	require.NoError(t, f.new.Dismiss(as(uAlice), pGeneral, r.ID))
	assert.Equal(t, 1, stacksNamed(t, f.permFixture, "orders"), "forgetting it removes nothing")
	runs, err := f.new.List(as(uAlice), pGeneral)
	require.NoError(t, err)
	assert.Empty(t, runs)
}

// TestNewService_ASecondPressIsRefusedWhileTheFirstRuns: a double click, or a person and their agent at once, asks GitHub
// once, and the run goes on when whoever pressed has gone.
func TestNewService_ASecondPressIsRefusedWhileTheFirstRuns(t *testing.T) {
	t.Parallel()
	f := newNewServiceFixture(t)
	arrived, answer := make(chan struct{}), make(chan struct{})
	f.gh.arrived, f.gh.answer = arrived, answer
	r := f.start(t, orders())
	pressed, leave := context.WithCancel(as(uAlice))
	first := make(chan newservice.Run, 1)
	go func() {
		done, err := f.new.Run(pressed, pGeneral, r.ID)
		assert.NoError(t, err)
		first <- done
	}()
	<-arrived
	_, err := f.new.Run(as(uAlice), pGeneral, r.ID)
	require.ErrorIs(t, err, apperrs.ErrConflict)
	require.ErrorIs(t, f.new.Dismiss(as(uAlice), pGeneral, r.ID), apperrs.ErrConflict)
	leave()
	close(answer)
	assert.Equal(t, "repository done, attach done, stack done, deploy done, hostname done", steps(<-first))
	assert.Len(t, f.gh.asked, 1)
}

// TestNewService_ALostAnswerIsStillOursAfterAnEagerRetry: GitHub made it, said nothing and doesn't show it yet, so the
// next try is told the name is taken. The one after finds the first try's repository, not a stranger's.
func TestNewService_ALostAnswerIsStillOursAfterAnEagerRetry(t *testing.T) {
	t.Parallel()
	f := newNewServiceFixture(t)
	r := f.start(t, orders())
	f.gh.cut, f.gh.late = true, map[string]bool{"orders": true}
	r = f.carryOn(t, r.ID)
	require.Equal(t, newservice.StatusFailed, r.Steps[0].Status)
	long := time.Now().Add(-10 * time.Minute)
	_, err := f.db.Exec(`UPDATE new_services SET asked_at = ? WHERE id = ?`, long.UnixMilli(), r.ID)
	require.NoError(t, err)
	f.gh.mu.Lock()
	f.gh.repos["orders"] = madeFrom("orders", "acme/starter", long)
	f.gh.mu.Unlock()

	r = f.carryOn(t, r.ID)
	assert.Contains(t, r.Steps[0].Error, "carry on in a minute")
	f.gh.mu.Lock()
	f.gh.late = nil
	f.gh.mu.Unlock()
	r = f.carryOn(t, r.ID)
	assert.Equal(t, "repository done, attach done, stack done, deploy done, hostname done", steps(r))
}

// TestNewService_AFinishedOneMakesRoom: only unfinished ones list, and starting another drops the finished, so nobody has
// to clear them away for a stopped one to stay in sight.
func TestNewService_AFinishedOneMakesRoom(t *testing.T) {
	t.Parallel()
	f := newNewServiceFixture(t)
	named := func(name string) newservice.Answers {
		a := orders()
		a.Name, a.Hostname = name, ""
		return a
	}
	stopped := f.start(t, named("stopped"))
	made := f.carryOn(t, f.start(t, named("made")).ID)
	require.True(t, made.Finished())
	_, err := f.new.Get(as(uAlice), pGeneral, made.ID)
	require.NoError(t, err, "its page still opens")
	next := f.start(t, named("next"))
	runs, err := f.new.List(as(uAlice), pGeneral)
	require.NoError(t, err)
	require.Len(t, runs, 2)
	assert.Equal(t, []string{next.ID, stopped.ID}, []string{runs[0].ID, runs[1].ID})
	_, err = f.new.Get(as(uAlice), pGeneral, made.ID)
	require.ErrorIs(t, err, apperrs.ErrNotFound)
}

// TestNewService_AStackCutShortGetsItsServices: the server stopped between the stack and its services, and nothing is
// deployed that would name them.
func TestNewService_AStackCutShortGetsItsServices(t *testing.T) {
	t.Parallel()
	f := newNewServiceFixture(t)
	f.gh.env, f.cf.recordsErr = "DATABASE_URL=\n", errors.New("cloudflare: 502")
	r := f.carryOn(t, f.start(t, orders()).ID)
	require.Equal(t, "repository done, attach done, stack done, hostname failed", steps(r))
	_, err := f.db.Exec(`DELETE FROM services WHERE stack_id = ?`, r.Steps[2].Ref)
	require.NoError(t, err)
	_, err = f.db.Exec(`UPDATE new_services SET steps = replace(steps, '"kind":"stack","status":"done"', '"kind":"stack","status":"running"')`)
	require.NoError(t, err)
	f.cf.recordsErr = nil
	r = f.carryOn(t, r.ID)
	assert.Equal(t, "repository done, attach done, stack done, hostname done", steps(r))
	services, err := f.svc.deploySvc.ListServices(as(uAlice), r.Steps[2].Ref)
	require.NoError(t, err)
	assert.Len(t, services, 2)
}

// TestNewService_ATryHoursAfterALostOneStartsAfresh: the first made nothing, or it would show by now, so what the later try
// makes is its own though that answer is lost as well.
func TestNewService_ATryHoursAfterALostOneStartsAfresh(t *testing.T) {
	t.Parallel()
	f := newNewServiceFixture(t)
	r := f.start(t, orders())
	_, err := f.db.Exec(`UPDATE new_services SET asked_at = ? WHERE id = ?`, time.Now().Add(-3*time.Hour).UnixMilli(), r.ID)
	require.NoError(t, err)
	f.gh.cut = true
	r = f.carryOn(t, r.ID)
	require.Equal(t, newservice.StatusFailed, r.Steps[0].Status)
	r = f.carryOn(t, r.ID)
	assert.Equal(t, "repository done, attach done, stack done, deploy done, hostname done", steps(r))
	assert.Len(t, f.gh.asked, 1)
}

// TestNewService_AStackPointedAtAnotherFileKeepsItsOwnServices: carrying on names no service of the file it was made from.
func TestNewService_AStackPointedAtAnotherFileKeepsItsOwnServices(t *testing.T) {
	t.Parallel()
	for name, edit := range map[string]string{
		"another compose file": `UPDATE stacks SET compose_path = 'other.yml' WHERE id = ?`,
		"a Dockerfile":         `UPDATE stacks SET build_dockerfile = 'Dockerfile' WHERE id = ?`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newNewServiceFixture(t)
			f.gh.env = "DATABASE_URL=\n"
			a := orders()
			a.Hostname = ""
			r := f.carryOn(t, f.start(t, a).ID)
			require.True(t, r.Finished())
			for _, q := range []string{edit, `DELETE FROM services WHERE stack_id = ?`} {
				_, err := f.db.Exec(q, r.Steps[2].Ref)
				require.NoError(t, err)
			}
			_, err := f.db.Exec(`UPDATE new_services SET finished = 0, steps = replace(steps, '"kind":"stack","status":"done"', '"kind":"stack","status":"running"')`)
			require.NoError(t, err)
			require.True(t, f.carryOn(t, r.ID).Finished())
			services, err := f.svc.deploySvc.ListServices(as(uAlice), r.Steps[2].Ref)
			require.NoError(t, err)
			assert.Empty(t, services)
		})
	}
}
