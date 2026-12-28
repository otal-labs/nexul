package main

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/platform/eventbus/inprocess"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/opensocket"
	"github.com/otal-labs/nexul/internal/platform/opensocket/opensockettest"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/runner"
)

// socketCast is the privacy cast served over real sockets, with a project everyone holding a role is in.
type socketCast struct {
	privacyCast
	url     string
	project string
}

func newSocketCast(t *testing.T) socketCast {
	t.Helper()
	c, _ := newPrivacyCast(t)
	srv := httptest.NewServer(c.h)
	t.Cleanup(srv.Close)
	project := toolJSON(t, c.h, c.owner, "project_create", `{"workspace_id":"workspace-default","name":"Storefront","prefix":"STO"}`)["id"].(string)
	callTool(t, c.h, c.owner, "permission_overwrite_update", `{"resource_type":"project","resource_ids":["`+project+`"],"role_ids":["role-everything"],"actions":["projects:open"],"state":"allow"}`)
	return socketCast{privacyCast: c, url: "ws" + strings.TrimPrefix(srv.URL, "http"), project: project}
}

func (c socketCast) dial(t *testing.T, path, token string) *websocket.Conn {
	t.Helper()
	conn, _, err := websocket.Dial(t.Context(), c.url+path+"token="+token, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.CloseNow() }) //nolint:errcheck // a close error says nothing about what the test checks
	return conn
}

// readsUntil reads conn until a message holds want, and reports false once the socket closed instead.
func readsUntil(t *testing.T, conn *websocket.Conn, want string) bool {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), loopWait)
	defer cancel()
	for {
		_, data, err := conn.Read(ctx)
		require.NoError(t, ctx.Err(), "neither %q nor the socket's close came", want)
		if err != nil {
			return false
		}
		if strings.Contains(string(data), want) {
			return true
		}
	}
}

// commit is an editor's save of a body reading text.
func commit(text string) []byte {
	return []byte(`{"type":"commit","update":"AQID","base_seq":99,"title":"Pricing","body":"{\"type\":\"doc\",\"content\":[{\"type\":\"paragraph\",\"content\":[{\"type\":\"text\",\"text\":\"` + text + `\"}]}]}"}`)
}

// TestOpenEditor_EndsWithItsPersonsAccess: once a request for the doc is refused, the editor that person has open takes
// and sends nothing more, whichever way they lost it, while everyone else in the room keeps typing.
func TestOpenEditor_EndsWithItsPersonsAccess(t *testing.T) {
	t.Parallel()
	for name, lose := range map[string]func(*testing.T, socketCast, string){
		"a rule denies them the doc": func(t *testing.T, c socketCast, doc string) {
			callTool(t, c.h, c.owner, "permission_overwrite_update", `{"resource_type":"doc","resource_ids":["`+doc+`"],"user_ids":["u-carol"],"actions":["docs:read"],"state":"deny"}`)
		},
		"they leave the workspace": func(t *testing.T, c socketCast, _ string) {
			require.NoError(t, c.svc.tenancySvc.RemoveMember(as("u-bob"), "u-bob", wsDefault, "u-carol"))
		},
		"their role loses docs:write": func(t *testing.T, c socketCast, _ string) {
			role, err := c.store.Roles.Get(t.Context(), "role-everything")
			require.NoError(t, err)
			role.Permissions = grant("docs:read")
			require.NoError(t, c.store.Roles.Update(t.Context(), role))
		},
		"their account is disabled": func(t *testing.T, c socketCast, _ string) {
			require.NoError(t, c.svc.authSvc.DisableAccount(as("u-bob"), "u-bob", "u-carol"))
		},
		// Restoring the account brings back no sign-in, so doing both before anything asks changes nothing.
		"their account is removed and restored at once": func(t *testing.T, c socketCast, _ string) {
			require.NoError(t, c.store.Users.SetAccountStatus(t.Context(), "u-carol", auth.AccountRemoved))
			require.NoError(t, c.store.Users.SetAccountStatus(t.Context(), "u-carol", auth.AccountActive))
		},
		"their token is held to another project": func(t *testing.T, c socketCast, _ string) {
			other := toolJSON(t, c.h, c.everyBits, "project_create", `{"workspace_id":"workspace-default","name":"Other","prefix":"OTH"}`)["id"].(string)
			pats, err := c.svc.authSvc.ListPATs(t.Context(), "u-carol")
			require.NoError(t, err)
			session, err := c.svc.authSvc.CreateSession(t.Context(), "u-carol")
			require.NoError(t, err)
			rec := callAPI(t, c.h, http.MethodPatch, "/api/auth/tokens/"+pats[0].ID, session, `{"project_ids":["`+other+`"]}`)
			require.Less(t, rec.Code, 300, rec.Body.String())
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := newSocketCast(t)
			doc := toolJSON(t, c.h, c.owner, "doc_create", `{"project_id":"`+c.project+`","title":"Pricing","body":"draft"}`)["id"].(string)
			carol := c.dial(t, "/ws/collab/"+doc+"?mode=edit&", c.everyBits)
			require.True(t, readsUntil(t, carol, `"init"`))
			bob := c.dial(t, "/ws/collab/"+doc+"?mode=edit&", c.owner)
			require.True(t, readsUntil(t, bob, `"init"`))
			// The first to open it loads its text, and until then the room takes nothing from anyone.
			require.NoError(t, carol.Write(t.Context(), websocket.MessageText, []byte(`{"type":"update","update":"AQID"}`)))
			require.True(t, readsUntil(t, bob, `"update"`))

			lose(t, c, doc)

			_ = carol.Write(t.Context(), websocket.MessageText, commit("TAKEN OVER")) //nolint:errcheck // the socket may have closed already
			require.NoError(t, bob.Write(t.Context(), websocket.MessageText, commit("still typing")))
			assert.False(t, readsUntil(t, carol, `"commit"`), "she still receives the doc's edits")
			assert.True(t, readsUntil(t, bob, `"commit"`), "his editor stays open")
			body := toolJSON(t, c.h, c.owner, "doc_get", `{"id":"`+doc+`"}`)["body"]
			assert.Contains(t, body, "still typing")
		})
	}
}

// TestOpenEditor_EndsWhenAMovePutsItUnderAnotherRule: moving a doc or a ticket takes it from people without writing one
// rule, so the move itself asks.
func TestOpenEditor_EndsWhenAMovePutsItUnderAnotherRule(t *testing.T) {
	t.Parallel()
	c := newSocketCast(t)
	shut := toolJSON(t, c.h, c.owner, "project_create", `{"workspace_id":"workspace-default","name":"Payroll","prefix":"PAY"}`)["id"].(string)
	doc := toolJSON(t, c.h, c.owner, "doc_create", `{"project_id":"`+c.project+`","title":"Pricing","body":"draft"}`)["id"].(string)
	ticket, err := c.svc.ticketsSvc.Create(as("u-bob"), c.project, "Raise", "", "", "")
	require.NoError(t, err)
	folder, err := c.svc.docsSvc.CreateFolder(as("u-bob"), c.project, "", "Board only")
	require.NoError(t, err)
	callTool(t, c.h, c.owner, "permission_overwrite_update", `{"resource_type":"folder","resource_ids":["`+folder.ID+`"],"user_ids":["u-carol"],"actions":["docs:read"],"state":"deny"}`)
	onDoc, onTicket := c.dial(t, "/ws/collab/"+doc+"?mode=view&", c.everyBits), c.dial(t, "/ws/collab/tickets/"+ticket.ID+"?mode=view&", c.everyBits)
	require.True(t, readsUntil(t, onDoc, `"init"`))
	require.True(t, readsUntil(t, onTicket, `"init"`))

	callTool(t, c.h, c.owner, "doc_update", `{"id":"`+doc+`","folder_id":"`+folder.ID+`"}`)
	assert.False(t, readsUntil(t, onDoc, "nothing else is sent"))
	callTool(t, c.h, c.owner, "ticket_update", `{"id":"`+ticket.ID+`","project_id":"`+shut+`"}`)
	assert.False(t, readsUntil(t, onTicket, "nothing else is sent"))
}

// TestOpenTerminal_ClosesWhenItsPersonLosesRunCommands: a machine's shell is root on Linux (ADR 0209), so a revoke must
// reach the one already open.
func TestOpenTerminal_ClosesWhenItsPersonLosesRunCommands(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("the terminal's shell is bash")
	}
	c := newSocketCast(t)
	runnerID, machineID := connectShellRunner(t, c)
	carol := access.Targets{UserIDs: []string{"u-carol"}}
	shell := []permissions.Action{permissions.MachinesSee, permissions.MachinesShell}
	require.NoError(t, c.svc.accessSvc.SetRules(as("u-bob"), "u-bob", "machine", []string{machineID}, carol, shell, "allow"))
	rec := callAPI(t, c.h, http.MethodPost, "/api/runners/"+runnerID+"/terminals", c.everyBits, `{"cols":80,"rows":24}`)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var job struct{ ID string }
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &job))
	conn := c.dial(t, "/ws/runners/terminals/"+job.ID+"?", c.everyBits)
	require.NoError(t, conn.Write(t.Context(), websocket.MessageBinary, []byte("echo before-$((40+2))\r")))
	require.True(t, readsUntil(t, conn, "before-42"))

	require.NoError(t, c.svc.accessSvc.SetRules(as("u-bob"), "u-bob", "machine", []string{machineID}, carol, shell, "deny"))

	_ = conn.Write(t.Context(), websocket.MessageBinary, []byte("echo after-$((40+3))\r")) //nolint:errcheck // the socket may have closed already
	assert.False(t, readsUntil(t, conn, "after-43"), "a command ran on a machine its person can no longer see")
	require.Eventually(t, func() bool {
		ended, err := c.store.ShellJobs.GetShellJob(t.Context(), job.ID)
		return err == nil && ended.Error == "access revoked"
	}, loopWait, 20*time.Millisecond)
}

// connectShellRunner enrolls runner edge on machine prod with commands on, and keeps it connected.
func connectShellRunner(t *testing.T, c socketCast) (runnerID, machineID string) {
	t.Helper()
	_, err := c.svc.authSvc.UpdateInstanceURL(identitytest.OwnDevice(signedIn("u-bob")), "u-bob", "https://nexul.example.com")
	require.NoError(t, err)
	rec := callAPI(t, c.h, http.MethodPost, "/api/runners/enrollments", c.owner, `{"name":"edge","machine":"prod"}`)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var code struct{ Code string }
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &code))
	rec = callAPI(t, c.h, http.MethodPost, "/api/runners/enroll", "", `{"code":"`+code.Code+`","name":"edge","machine":"prod","os":"linux","arch":"amd64"}`)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var enrolled struct{ ID, Credential string }
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &enrolled))
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	edge := runner.NewClient(runner.ClientConfig{URL: c.url + "/ws/runner", StreamURL: c.url + "/api/runners/streams", Credential: enrolled.Credential, Name: "edge",
		Version: "v0.3.125-beta", Logger: logger, Executor: runner.NewShellExecutor(nil, runner.ExecutorConfig{}, logger), ShellEnabled: true})
	ctx, stop := context.WithCancel(context.Background())
	stopped := make(chan error, 1)
	go func() { stopped <- edge.Run(ctx) }()
	t.Cleanup(func() {
		stop()
		assert.NoError(t, <-stopped)
	})
	require.Eventually(t, func() bool {
		rn, err := c.store.Runners.GetByID(t.Context(), enrolled.ID)
		return err == nil && rn.Connected
	}, loopWait, 20*time.Millisecond)
	m, err := c.store.Machines.GetByName(t.Context(), "prod")
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, callAPI(t, c.h, http.MethodPut, "/api/machines/"+m.ID+"/shell", c.owner, `{"enabled":true}`).Code)
	return enrolled.ID, m.ID
}

// TestOpenLogTail_EndsWhenItsViewerLosesTheLogs: the tail carries production logs, and its runner stops streaming too,
// whether a rule takes them or the stack moves to a project its viewer is not in.
func TestOpenLogTail_EndsWhenItsViewerLosesTheLogs(t *testing.T) {
	t.Parallel()
	for name, lose := range map[string]func(t *testing.T, f permFixture, stack deploy.Stack, shut string){
		"a rule denies them": func(t *testing.T, f permFixture, stack deploy.Stack, _ string) {
			require.NoError(t, f.store.Access.Set(t.Context(), "stack", stack.ID, uReader, nil, grant("stacks:logs")))
		},
		"the stack moves": func(t *testing.T, f permFixture, stack deploy.Stack, shut string) {
			stack.ProjectID = shut
			_, err := f.svc.deploySvc.UpdateStack(as(uOwner), stack)
			require.NoError(t, err)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newPermFixture(t)
			ctx, now := t.Context(), time.Now()
			stack := deploy.Stack{ID: "stack-shop", ProjectID: pGeneral, Name: "shop", Slug: "shop", Machine: "m1", Strategy: deploy.StrategyRun, DockerNetwork: "web", CreatedAt: now, UpdatedAt: now}
			require.NoError(t, f.store.Stacks.Create(ctx, &stack))
			require.NoError(t, f.store.Services.Create(ctx, &deploy.Container{ID: "ctr-web", StackID: stack.ID, Name: "web", ContainerName: "shop-web-1", Status: deploy.ServiceStatusRunning}))
			require.NoError(t, f.store.Access.Set(ctx, "stack", stack.ID, uReader, grant("stacks:logs"), nil))
			// Made before the socket opens: a new project writes its creator's rule, which would ask by itself.
			shut, err := f.svc.workspaceSvc.Create(as(uOwner), wsDefault, "Payroll", "PAY", "")
			require.NoError(t, err)
			logger := slog.New(slog.NewTextHandler(io.Discard, nil))
			runners := runner.NewHandler(runner.HandlerConfig{Bus: logsBus{}, Repo: f.store.Runners, Machines: f.store.Machines, Logger: logger})
			f.svc.deploySvc.SetLogSource(deployLogSourceAdapter{handler: runners})
			fake := connectFakeRunner(t, f.store, runners)
			bus := inprocess.New(inprocess.Options{Logger: logger})
			t.Cleanup(func() { _ = bus.Close() }) //nolint:errcheck // a close error says nothing about what the test checks
			watchOpenSockets(ctx, bus, f.store, f.svc, logger)
			mux := http.NewServeMux()
			mux.Handle("GET /ws/stacks/{id}/services/{name}/logs", opensockettest.HoldIn(f.svc.authSvc.Sockets(), asUser(uReader, http.HandlerFunc(deploy.NewHandler(f.svc.deploySvc).LogsSocket))))
			srv := httptest.NewServer(mux)
			t.Cleanup(srv.Close)
			viewer, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/ws/stacks/stack-shop/services/web/logs?tail=20", nil)
			require.NoError(t, err)
			t.Cleanup(func() { _ = viewer.CloseNow() }) //nolint:errcheck // a close error says nothing about what the test checks
			require.True(t, readsUntil(t, viewer, `"lines"`))
			<-fake.requests

			lose(t, f, stack, shut.ID)

			_, err = f.svc.deploySvc.ServiceLogs(as(uReader), stack.ID, "web", 1, false)
			require.Error(t, err, "a request is refused")
			select {
			case <-fake.cancelled:
			case <-time.After(loopWait):
				t.Fatal("the runner still streams the logs to someone who may no longer read them")
			}
		})
	}
}

// TestOpenSockets_AnOrdinaryCommitAsksNothing: on a busy instance nearly every commit is a save, a message or a deploy,
// and none of them may cost a read per open socket; one role, rule or membership write asks each socket once.
func TestOpenSockets_AnOrdinaryCommitAsksNothing(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	ctx, now := t.Context(), time.Now()
	reg, holders, asks := &opensocket.Registry{}, &countedSignIns{SessionsRepo: f.store.Sessions}, 0
	reg.Watch(opensocket.Changes{SignIns: holders, SignIn: f.store.CommitsTo(storage.SocketHolderWrites...), Access: f.store.CommitsTo(storage.AccessPeopleWrites...),
		Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	srv := httptest.NewServer(opensockettest.HoldIn(reg, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := opensocket.Accept(w, r, func(context.Context) error { asks++; return nil })
		if err != nil {
			return
		}
		for {
			typ, p, err := conn.Read(r.Context())
			if err != nil || conn.Write(r.Context(), typ, p) != nil {
				return
			}
		}
	})))
	t.Cleanup(srv.Close)
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.CloseNow() }) //nolint:errcheck // a close error says nothing about what the test checks
	echo := func() {
		t.Helper()
		require.NoError(t, conn.Write(ctx, websocket.MessageText, []byte("hi")))
		require.True(t, readsUntil(t, conn, "hi"))
	}
	echo()
	asks, holders.asked = 0, 0

	_, err = f.svc.ticketsSvc.Create(as(uOwner), pGeneral, "Checkout is slow", "", "", "")
	require.NoError(t, err)
	_, err = f.svc.docsSvc.Update(as(uOwner), f.doc, "Runbook", `{"type":"doc","content":[]}`)
	require.NoError(t, err)
	f.svc.deploySvc.SetStackMoved(reg.AskAccess)
	stack, err := f.store.Stacks.GetByID(ctx, f.stack)
	require.NoError(t, err)
	stack.DockerNetwork, stack.Env = "web", map[string]string{"LOG_LEVEL": "debug"}
	_, err = f.svc.deploySvc.UpdateStack(as(uOwner), *stack)
	require.NoError(t, err)
	require.NoError(t, f.store.Deploys.Create(ctx, &deploy.Deploy{ID: "deploy-2", StackID: f.stack, Service: "web", Status: deploy.StatusHealthy, CreatedAt: now, UpdatedAt: now}))
	echo()
	assert.Zero(t, asks)
	assert.Zero(t, holders.asked)

	require.NoError(t, f.store.Access.Set(ctx, "stack", f.stack, uReader, grant("stacks:logs"), nil))
	echo()
	assert.Equal(t, 1, asks)
}

type countedSignIns struct {
	*storage.SessionsRepo
	asked int
}

func (c *countedSignIns) LiveSocketHolders(ctx context.Context, ids []string, now time.Time) (map[string]time.Time, error) {
	c.asked++
	return c.SessionsRepo.LiveSocketHolders(ctx, ids, now)
}
