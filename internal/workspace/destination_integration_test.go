package workspace_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
	"github.com/otal-labs/nexul/internal/platform/webhooksig"
	"github.com/otal-labs/nexul/internal/workspace"
)

const home = "workspace-default"

// people is the domains around the notifier: everyone's name is their id, alice and bob belong to the default workspace, and
// shut and refused take away what is named in them.
type people struct {
	workspace.UserStore
	workspace.DestinationGate
	workspace.PermissionChecker
	mu sync.Mutex
	// shut is "user:subject" pairs a person can't open.
	shut map[string]bool
	// refused is what the caller may not do, "workspace:action", with the error to answer.
	refused map[string]error
	closes  bool
}

func (p *people) setShut(key string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.shut[key] = true
}

func (p *people) opens(key string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return !p.shut[key]
}

func (*people) NameForUserID(_ context.Context, id string) (string, error) {
	return "Name of " + id, nil
}

func (*people) ListMemberUserIDs(context.Context, string) ([]string, error) {
	return []string{"alice", "bob"}, nil
}

func (p *people) CanReadStack(_ context.Context, userID, stackID string) bool {
	return p.opens(userID + ":" + stackID)
}

func (p *people) CanChangeStack(ctx context.Context, userID, stackID string) bool {
	return p.CanReadStack(ctx, userID, stackID)
}

func (p *people) CanInProject(_ context.Context, userID, projectID string, _ permissions.Action) bool {
	return p.opens(userID + ":" + projectID)
}

func (p *people) HasPermission(_ context.Context, userID, workspaceID string, action permissions.Action) bool {
	return p.opens(userID + ":" + string(action))
}

func (p *people) ProjectsAnywhere(context.Context, string, permissions.Action) ([]string, []string, error) {
	return []string{home}, []string{"project-general"}, nil
}

func (p *people) InboxReach(context.Context, string) (permissions.InboxReach, error) {
	return permissions.InboxReach{WorkspaceIDs: []string{home}, ProjectIDs: []string{"project-general"}}, nil
}

func (p *people) Require(_ context.Context, workspaceID string, action permissions.Action) error {
	return p.refused[workspaceID+":"+string(action)]
}

func (p *people) RequireProject(_ context.Context, projectID string, _ permissions.Action) error {
	return p.refused[projectID]
}

func (p *people) HoldsAnywhere(context.Context, string, permissions.Action) (bool, error) {
	return p.closes, nil
}

func (*people) StackPlace(_ context.Context, stackID string) (name, projectID, workspaceID string, err error) {
	if stackID == "s-gone" {
		return "", "", "", apperrs.ErrNotFound
	}
	return "shop", "project-general", home, nil
}

func (*people) WorkspaceURL(context.Context, string) (string, error) {
	return "https://nexul.example.com/acme/", nil
}

// receiver is the place outside, answering every post with status.
type receiver struct {
	*httptest.Server
	mu     sync.Mutex
	status int
	got    []string
	signed []string
}

func newReceiver(t *testing.T) *receiver {
	t.Helper()
	r := &receiver{status: http.StatusOK}
	r.Server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		body, _ := io.ReadAll(req.Body) //nolint:errcheck // a cut body fails the assertion on it
		r.mu.Lock()
		defer r.mu.Unlock()
		r.got, r.signed = append(r.got, string(body)), append(r.signed, req.Header.Get(webhooksig.Header))
		w.WriteHeader(r.status)
	}))
	t.Cleanup(r.Close)
	return r
}

func (r *receiver) answer(status int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.status = status
}

func (r *receiver) posts() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.got)
}

type destRig struct {
	svc    *workspace.NotificationService
	store  *storage.Store
	db     *sql.DB
	people *people
	out    *receiver
	now    time.Time
}

func newDestRig(t *testing.T) *destRig {
	t.Helper()
	db := migrated.DB(t)
	r := &destRig{db: db, store: storage.New(db, []byte("0123456789abcdef0123456789abcdef")), out: newReceiver(t),
		people: &people{shut: map[string]bool{}, refused: map[string]error{}}, now: time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)}
	r.svc = workspace.NewNotificationService(r.store.Notifications, r.people, r.people, r.people, r.store.Projects).
		WithDestinations(r.store.Destinations, r.people, r.people, r.people, r.out.Client(), nil)
	workspace.SetNotificationClock(r.svc, func() time.Time { return r.now })
	for _, q := range []string{
		`INSERT INTO users (id, login, created_at, updated_at) VALUES ('alice', 'alice', 1, 1), ('bob', 'bob', 1, 1)`,
		`INSERT INTO workspaces (id, name, slug, created_at, updated_at) VALUES ('ws-acme', 'Acme', 'acme', 1, 1)`,
		`INSERT INTO projects (id, name, prefix, position, workspace_id, created_at, updated_at) VALUES ('project-acme', 'Shop', 'SHOP', 0, 'ws-acme', 1, 1)`,
	} {
		_, err := db.Exec(q)
		require.NoError(t, err, q)
	}
	return r
}

func as(login string) context.Context {
	return identity.WithActor(context.Background(), identity.Actor{ID: login, Session: true})
}

func (r *destRig) add(t *testing.T, in workspace.DestinationInput) workspace.SavedDestination {
	t.Helper()
	if in.URL == "" {
		in.URL = r.out.URL + "/hook/secret-path"
	}
	saved, err := r.svc.CreateDestination(identitytest.OwnDevice(as("alice")), home, in)
	require.NoError(t, err)
	return saved
}

func (r *destRig) alerts(t *testing.T) workspace.SavedDestination {
	t.Helper()
	return r.add(t, workspace.DestinationInput{Name: "Ops room", Kind: workspace.DestinationSlack, Events: workspace.AlertEvents})
}

func (r *destRig) handle(topic, eventID string, payload map[string]any) error {
	b, _ := json.Marshal(payload) //nolint:errcheck // strings and numbers
	return workspace.HandleDestinationAlert(context.Background(), r.svc, eventbus.Event{ID: eventID, Topic: topic, Payload: b})
}

func (r *destRig) crash(t *testing.T, eventID string) {
	t.Helper()
	require.NoError(t, r.handle("service.container_stopped", eventID, map[string]any{
		"workspace_id": home, "project_id": "project-general", "stack_id": "s-1", "stack_name": "shop", "service": "api", "exit_code": 137,
	}))
}

// send runs one pass of the relay to its end.
func (r *destRig) send(t *testing.T) {
	t.Helper()
	require.NoError(t, r.svc.FlushDestinations(t.Context(), r.now))
	r.svc.WaitDestinationSends()
}

func (r *destRig) log(t *testing.T, id string) []*workspace.Delivery {
	t.Helper()
	rows, err := r.svc.DestinationDeliveries(as("alice"), id)
	require.NoError(t, err)
	return rows
}

func (r *destRig) inbox(t *testing.T, login string) []string {
	t.Helper()
	rows, _, err := r.svc.Page(t.Context(), login, workspace.InboxFilter{}, paging.Window{Limit: 50})
	require.NoError(t, err)
	titles := []string{}
	for _, n := range rows {
		titles = append(titles, n.SubjectTitle)
	}
	return titles
}

func TestCreateDestination_Refuses(t *testing.T) {
	t.Parallel()
	r := newDestRig(t)
	good := func(change func(*workspace.DestinationInput)) workspace.DestinationInput {
		in := workspace.DestinationInput{Name: "Ops room", Kind: workspace.DestinationWebhook, URL: "https://hooks.example.com/x"}
		change(&in)
		return in
	}
	for name, in := range map[string]workspace.DestinationInput{
		"no name":                   good(func(in *workspace.DestinationInput) { in.Name = " " }),
		"a name too long":           good(func(in *workspace.DestinationInput) { in.Name = strings.Repeat("x", 81) }),
		"a kind there is none of":   good(func(in *workspace.DestinationInput) { in.Kind = "email" }),
		"plain http":                good(func(in *workspace.DestinationInput) { in.URL = "http://hooks.example.com/x" }),
		"no address":                good(func(in *workspace.DestinationInput) { in.URL = "hooks" }),
		"a password in the address": good(func(in *workspace.DestinationInput) { in.URL = "https://alice:pw@hooks.example.com/x" }),
		"a short secret":            good(func(in *workspace.DestinationInput) { in.Secret = "short" }),
		"a secret Slack would not check": good(func(in *workspace.DestinationInput) {
			in.Kind, in.Secret = workspace.DestinationSlack, "0123456789abcdef"
		}),
		"an event there is none of":   good(func(in *workspace.DestinationInput) { in.Events = []workspace.AlertEvent{"test"} }),
		"another workspace's project": good(func(in *workspace.DestinationInput) { in.ProjectID = "project-acme" }),
		"a project that is gone":      good(func(in *workspace.DestinationInput) { in.ProjectID = "project-gone" }),
	} {
		_, err := r.svc.CreateDestination(identitytest.OwnDevice(as("alice")), home, in)
		require.ErrorIs(t, err, apperrs.ErrInvalid, name)
	}
	r.people.refused["project-general"] = apperrs.ErrForbidden
	_, err := r.svc.CreateDestination(identitytest.OwnDevice(as("alice")), home, good(func(in *workspace.DestinationInput) { in.ProjectID = "project-general" }))
	require.ErrorIs(t, err, apperrs.ErrInvalid, "one the caller can't open answers as one that is gone")
	r.people.refused[home+":destinations:write"] = apperrs.ErrForbidden
	_, err = r.svc.CreateDestination(identitytest.OwnDevice(as("alice")), home, good(func(*workspace.DestinationInput) {}))
	require.ErrorIs(t, err, apperrs.ErrForbidden)

	ds, err := r.svc.ListDestinations(as("alice"), home)
	require.NoError(t, err)
	assert.Empty(t, ds)
}

func TestDestinations_ShowTheHostAndNeverTheURLOrSecret(t *testing.T) {
	t.Parallel()
	r := newDestRig(t)
	made := r.add(t, workspace.DestinationInput{Name: " Hook ", Kind: workspace.DestinationWebhook, ProjectID: "project-general",
		Events: []workspace.AlertEvent{workspace.AlertServiceDown, workspace.AlertServiceDown}})
	assert.Len(t, made.NewSecret, 64, "a webhook given none gets a secret, shown this once")
	own := r.add(t, workspace.DestinationInput{Name: "Mine", Kind: workspace.DestinationWebhook, Secret: "my-own-signing-secret"})
	assert.Empty(t, own.NewSecret)
	assert.Empty(t, r.alerts(t).NewSecret)

	ds, err := r.svc.ListDestinations(as("bob"), home)
	require.NoError(t, err)
	require.Len(t, ds, 3)
	assert.Equal(t, "Hook", ds[0].Name)
	assert.Equal(t, "127.0.0.1", ds[0].URLHost)
	assert.Equal(t, "Name of alice", ds[0].OwnerName)
	assert.Equal(t, []workspace.AlertEvent{workspace.AlertServiceDown}, ds[0].Events)
	shown, err := json.Marshal(ds)
	require.NoError(t, err)
	for _, hidden := range []string{"secret-path", made.NewSecret, "my-own-signing-secret"} {
		assert.NotContains(t, string(shown), hidden)
	}
	r.people.refused[home+":destinations:read"] = apperrs.ErrForbidden
	_, err = r.svc.ListDestinations(as("bob"), home)
	require.ErrorIs(t, err, apperrs.ErrForbidden)
}

func TestUpdateDestination_WhoeverPointsItElsewhereBecomesItsOwner(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		patch workspace.DestinationPatch
		owner string
	}{
		"a new name":    {workspace.DestinationPatch{Name: new("Room 2")}, "alice"},
		"switched off":  {workspace.DestinationPatch{Enabled: new(false)}, "alice"},
		"a new address": {workspace.DestinationPatch{URL: new("https://hooks.example.com/y")}, "bob"},
		"other events":  {workspace.DestinationPatch{Events: &[]workspace.AlertEvent{workspace.AlertErrorRate}}, "bob"},
		"a project":     {workspace.DestinationPatch{ProjectID: new("project-general")}, "bob"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newDestRig(t)
			saved, err := r.svc.UpdateDestination(identitytest.OwnDevice(as("bob")), r.alerts(t).ID, tc.patch)
			require.NoError(t, err)
			assert.Equal(t, tc.owner, saved.OwnerID, "every later send is checked against the owner's access")
		})
	}
}

func TestUpdateDestination_RefusesWithoutChangingAnything(t *testing.T) {
	t.Parallel()
	r := newDestRig(t)
	id := r.alerts(t).ID
	for name, patch := range map[string]workspace.DestinationPatch{
		"no name":                     {Name: new("")},
		"plain http":                  {Name: new("New"), URL: new("http://hooks.example.com")},
		"an event there is none of":   {Name: new("New"), Events: &[]workspace.AlertEvent{"all"}},
		"another workspace's project": {Name: new("New"), ProjectID: new("project-acme")},
		"a secret Slack has none of":  {Name: new("New"), RotateSecret: true},
	} {
		_, err := r.svc.UpdateDestination(identitytest.OwnDevice(as("bob")), id, patch)
		require.ErrorIs(t, err, apperrs.ErrInvalid, name)
	}
	_, err := r.svc.UpdateDestination(identitytest.OwnDevice(as("bob")), " ", workspace.DestinationPatch{})
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	_, err = r.svc.UpdateDestination(identitytest.OwnDevice(as("bob")), "d-gone", workspace.DestinationPatch{})
	require.ErrorIs(t, err, apperrs.ErrNotFound)

	r.people.refused[home+":destinations:write"] = apperrs.ErrForbidden
	_, err = r.svc.UpdateDestination(identitytest.OwnDevice(as("bob")), id, workspace.DestinationPatch{Name: new("New")})
	require.ErrorIs(t, err, apperrs.ErrForbidden)
	r.people.refused[home+":destinations:write"] = apperrs.ErrNotFound
	require.ErrorIs(t, r.svc.DeleteDestination(as("bob"), id), apperrs.ErrNotFound)

	got, err := r.store.Destinations.GetDestination(t.Context(), id)
	require.NoError(t, err)
	assert.Equal(t, "Ops room", got.Name)
	assert.Equal(t, "alice", got.OwnerID)
}

func TestDestinationSend_SignsWithTheSecretOfNow(t *testing.T) {
	t.Parallel()
	r := newDestRig(t)
	made := r.add(t, workspace.DestinationInput{Name: "Hook", Kind: workspace.DestinationWebhook})
	rotated, err := r.svc.UpdateDestination(identitytest.OwnDevice(as("bob")), made.ID, workspace.DestinationPatch{RotateSecret: true})
	require.NoError(t, err)
	assert.NotEqual(t, made.NewSecret, rotated.NewSecret)
	assert.Equal(t, "alice", rotated.OwnerID)

	row, err := r.svc.TestDestination(as("bob"), made.ID)
	require.NoError(t, err)
	assert.Equal(t, workspace.DeliverySent, row.Status)
	require.Len(t, r.out.posts(), 1)
	assert.Equal(t, webhooksig.Sign(rotated.NewSecret, []byte(r.out.posts()[0])), r.out.signed[0])
	var body map[string]any
	require.NoError(t, json.Unmarshal([]byte(r.out.posts()[0]), &body))
	assert.Equal(t, "https://nexul.example.com/acme/configuration/notifications", body["url"])
	assert.Equal(t, home, body["workspace_id"])
}

// After a restore without the old auth-secret file nobody can read where a destination sends.
func TestADestinationWhoseAddressIsLost_IsListedAndSaysWhy_AndSendsAgainOnceItIsEntered(t *testing.T) {
	r := newDestRig(t)
	hook := r.add(t, workspace.DestinationInput{Name: "Ops hook", Kind: workspace.DestinationWebhook, Events: workspace.AlertEvents})
	kept := r.svc
	r.svc = workspace.NewNotificationService(r.store.Notifications, r.people, r.people, r.people, r.store.Projects).
		WithDestinations(storage.New(r.db, []byte("fedcba9876543210fedcba9876543210")).Destinations, r.people, r.people, r.people, r.out.Client(), nil)
	workspace.SetNotificationClock(r.svc, func() time.Time { return r.now })

	r.crash(t, "evt-1")
	r.send(t)
	listed, err := r.svc.ListDestinations(as("alice"), home)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Contains(t, listed[0].LastDelivery.Error, "enter the address again")

	renamed, err := r.svc.UpdateDestination(identitytest.OwnDevice(as("alice")), hook.ID, workspace.DestinationPatch{Name: new("Night hook")})
	require.NoError(t, err)
	assert.Empty(t, renamed.NewSecret)
	before, err := kept.ListDestinations(as("alice"), home)
	require.NoError(t, err)
	assert.Equal(t, hook.URL, before[0].URL, "the old auth-secret file, once back, still opens it")
	assert.Equal(t, hook.Secret, before[0].Secret)

	saved, err := r.svc.UpdateDestination(identitytest.OwnDevice(as("alice")), hook.ID, workspace.DestinationPatch{URL: new(r.out.URL + "/hook/new-path")})
	require.NoError(t, err)
	assert.NotEmpty(t, saved.NewSecret, "nothing is signed with a secret nobody can read")
	r.crash(t, "evt-2")
	r.now = r.now.Add(time.Hour)
	r.send(t)
	r.send(t)
	assert.Equal(t, workspace.DeliverySent, r.log(t, hook.ID)[0].Status)
	require.NoError(t, r.svc.DeleteDestination(as("alice"), hook.ID))
}

func TestTestDestination_AReceiverThatRefusesIsTheAnswerAndCountsForNothing(t *testing.T) {
	t.Parallel()
	r := newDestRig(t)
	id := r.alerts(t).ID
	r.out.answer(http.StatusGone)
	for range workspace.DisableAfter {
		row, err := r.svc.TestDestination(as("bob"), id)
		require.NoError(t, err)
		assert.Equal(t, workspace.DeliveryFailed, row.Status)
		assert.Equal(t, http.StatusGone, row.HTTPStatus)
		assert.Contains(t, row.Error, "answered 410")
	}
	r.out.Close()
	row, err := r.svc.TestDestination(as("bob"), id)
	require.NoError(t, err)
	assert.Zero(t, row.HTTPStatus)
	assert.NotContains(t, row.Error, "127.0.0.1", "nothing of the server's network shows")

	got, err := r.store.Destinations.GetDestination(t.Context(), id)
	require.NoError(t, err)
	assert.True(t, got.Enabled)
	assert.Zero(t, got.Failures)
	assert.Len(t, r.log(t, id), workspace.DisableAfter+1)
	var told int
	require.NoError(t, r.db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM outbox WHERE topic = ?`, workspace.TopicDestinationChanged).Scan(&told))
	assert.Equal(t, 1+workspace.DisableAfter+1, told, "adding it, then each test, tells every open page")
	r.people.refused[home+":destinations:write"] = apperrs.ErrForbidden
	_, err = r.svc.TestDestination(as("bob"), id)
	require.ErrorIs(t, err, apperrs.ErrForbidden)
}

func TestHandleDestinationAlert_SendsOneShortLineForEachEventOnce(t *testing.T) {
	t.Parallel()
	place := map[string]any{"workspace_id": home, "project_id": "project-general", "stack_id": "s-1", "stack_name": "<shop>"}
	with := func(more map[string]any) map[string]any {
		out := map[string]any{}
		for _, m := range []map[string]any{place, more} {
			for k, v := range m {
				out[k] = v
			}
		}
		return out
	}
	const link = " <https://nexul.example.com/acme"
	for name, tc := range map[string]struct {
		topic   string
		payload map[string]any
		want    string
	}{
		"a failed deploy": {"deploy.updated", map[string]any{"id": "d-1", "stack_id": "s-1", "status": "failed"}, "Deploy failed on shop" + link + "/stacks/s-1/deploys/d-1|Open in Nexul>"},
		"a crash": {"service.container_stopped", with(map[string]any{"service": "api", "exit_code": 137, "oom": true}),
			"api crashed on &lt;shop&gt;: exit 137, out of memory" + link + "/stacks/s-1|Open in Nexul>"},
		"errors": {"stack.error_rate_crossed", with(map[string]any{"peak_percent": 7.24, "limit_percent": 5, "window_minutes": 5}),
			"5xx at 7.2% on &lt;shop&gt; over the last 5 minutes, above 5%" + link + "/stacks/s-1|Open in Nexul>"},
		"a check": {"stack.check_failed", with(map[string]any{"check_name": "home", "status": "down", "status_code": 503}),
			"home on &lt;shop&gt; failed: down (503)" + link + "/stacks/s-1|Open in Nexul>"},
		"a play that asks": {"play.run_waiting", map[string]any{"trail_id": "tr-1", "workspace_id": home, "play_label": "Fix", "target_type": "stack", "target_id": "s-1", "target_title": "secret plan"},
			"Fix is waiting on an answer" + link + "/stacks/s-1|Open in Nexul>"},
		"a play that still asks": {"play.run_waiting", map[string]any{"trail_id": "tr-1", "workspace_id": home, "play_label": "Fix", "target_type": "interview", "target_id": "project-general", "reminder": true},
			"Fix is still waiting on an answer" + link + "/projects/project-general/interview|Open in Nexul>"},
		"a play whose computer is off": {"play.run_waiting", map[string]any{"trail_id": "tr-1", "workspace_id": home, "play_label": "Fix", "target_type": "stack", "target_id": "s-1", "waits_for": "alice's laptop"},
			"Fix still waits for alice's laptop" + link + "/stacks/s-1|Open in Nexul>"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newDestRig(t)
			id := r.alerts(t).ID
			require.NoError(t, r.handle(tc.topic, "ev-1", tc.payload))
			require.NoError(t, r.handle(tc.topic, "ev-1", tc.payload))
			r.send(t)
			r.send(t)
			require.Len(t, r.out.posts(), 1, "delivered twice, sent once")
			var body map[string]string
			require.NoError(t, json.Unmarshal([]byte(r.out.posts()[0]), &body))
			assert.Equal(t, tc.want, body["text"])
			assert.Equal(t, workspace.DeliverySent, r.log(t, id)[0].Status)
		})
	}
}

func TestHandleDestinationAlert_SaysNothingOfWhatIsNoAlert(t *testing.T) {
	t.Parallel()
	r := newDestRig(t)
	id := r.alerts(t).ID
	require.NoError(t, r.handle("deploy.updated", "ev-1", map[string]any{"id": "d-1", "stack_id": "s-1", "status": "healthy"}))
	require.NoError(t, r.handle("ticket.created", "ev-2", map[string]any{}))
	require.NoError(t, r.handle("service.container_stopped", "ev-3", map[string]any{"stack_id": "s-instance", "service": "gateway"}), "a stack of no workspace")
	assert.Empty(t, r.log(t, id))
	require.ErrorIs(t, r.handle("deploy.updated", "ev-4", map[string]any{"id": "d-1", "stack_id": "s-gone", "status": "failed"}), apperrs.ErrNotFound)
	for _, topic := range []string{"deploy.updated", "service.container_stopped", "stack.error_rate_crossed", "stack.check_failed", "play.run_waiting"} {
		require.ErrorIs(t, r.handle(topic, "ev-5", map[string]any{}), apperrs.ErrFatal, topic)
	}
}

func TestDestinationSend_FollowsTheOwnersAccessAtBothEnds(t *testing.T) {
	t.Parallel()
	r := newDestRig(t)
	id := r.alerts(t).ID
	r.crash(t, "ev-1")
	r.people.setShut("alice:s-1")
	r.crash(t, "ev-2")
	r.send(t)
	assert.Empty(t, r.out.posts(), "neither one queued before the owner lost the stack nor one after")

	seen, err := r.svc.DestinationDeliveries(as("bob"), id)
	require.NoError(t, err)
	require.Len(t, seen, 2)
	for _, row := range seen {
		assert.Equal(t, workspace.DeliverySkipped, row.Status)
		assert.Equal(t, "its owner can no longer read this", row.Error)
	}
	assert.Empty(t, r.log(t, id), "and alice is told nothing of a stack she can't open")
	ds, err := r.svc.ListDestinations(as("alice"), home)
	require.NoError(t, err)
	require.NotNil(t, ds[0].LastDelivery)
	assert.Empty(t, ds[0].LastDelivery.Title)
}

func TestDestinationSend_BacksOffThenGivesUpThenSwitchesOffAndTellsItsOwner(t *testing.T) {
	t.Parallel()
	r := newDestRig(t)
	id := r.alerts(t).ID
	r.out.answer(http.StatusInternalServerError)
	r.crash(t, "ev-1")
	r.send(t)
	r.now = r.now.Add(29 * time.Second)
	r.send(t)
	assert.Len(t, r.out.posts(), 1, "not before thirty seconds are over")
	for range workspace.SendAttempts {
		r.now = r.now.Add(10 * time.Minute)
		r.send(t)
	}
	assert.Len(t, r.out.posts(), workspace.SendAttempts)
	assert.Equal(t, workspace.DeliveryFailed, r.log(t, id)[0].Status)
	assert.Equal(t, http.StatusInternalServerError, r.log(t, id)[0].HTTPStatus)

	for i := range workspace.DisableAfter - 1 {
		r.crash(t, "later-"+string(rune('a'+i)))
		for range workspace.SendAttempts {
			r.send(t)
			r.now = r.now.Add(10 * time.Minute)
		}
	}
	got, err := r.store.Destinations.GetDestination(t.Context(), id)
	require.NoError(t, err)
	assert.False(t, got.Enabled)
	assert.Equal(t, []string{"Ops room was switched off after 3 sends failed in a row"}, r.inbox(t, "alice"))
	assert.Empty(t, r.inbox(t, "bob"))
	told, _, err := r.svc.Page(t.Context(), "alice", workspace.InboxFilter{}, paging.Window{Limit: 1})
	require.NoError(t, err)
	assert.Equal(t, workspace.KindDestinationOff, told[0].Kind)

	r.out.answer(http.StatusOK)
	on, err := r.svc.UpdateDestination(identitytest.OwnDevice(as("bob")), id, workspace.DestinationPatch{Enabled: new(true)})
	require.NoError(t, err)
	assert.Zero(t, on.Failures, "it starts over")
}

func TestDestinationSend_ARefusedAddressIsNotTriedAgain(t *testing.T) {
	t.Parallel()
	r := newDestRig(t)
	refuse := func(netip.AddrPort) string { return "a private network" }
	r.svc.WithDestinations(r.store.Destinations, r.people, r.people, r.people, workspace.NewDestinationClient(refuse), nil)
	id := r.alerts(t).ID
	r.crash(t, "ev-1")
	r.send(t)
	row := r.log(t, id)[0]
	assert.Equal(t, workspace.DeliveryFailed, row.Status)
	assert.Equal(t, 1, row.Attempts)
	assert.Equal(t, "refused: the address is a private network", row.Error)
}

func TestRunDestinationRelay_ASendCutOffByAShutdownGoesOutAtTheNextStart(t *testing.T) {
	t.Parallel()
	r := newDestRig(t)
	id := r.alerts(t).ID
	r.crash(t, "ev-1")
	ctx, stop := context.WithCancel(t.Context())
	hung := httptest.NewTLSServer(http.HandlerFunc(func(_ http.ResponseWriter, req *http.Request) {
		_, _ = io.Copy(io.Discard, req.Body) //nolint:errcheck // read to its end, so the server notices the caller go
		stop()
		<-req.Context().Done()
		panic(http.ErrAbortHandler) // returning would answer 200, which can still reach the caller as it hangs up
	}))
	t.Cleanup(hung.Close)
	_, err := r.svc.UpdateDestination(identitytest.OwnDevice(as("alice")), id, workspace.DestinationPatch{URL: &hung.URL})
	require.NoError(t, err)
	r.svc.WithDestinations(r.store.Destinations, r.people, r.people, r.people, hung.Client(), nil)
	r.svc.RunDestinationRelay(ctx, func() <-chan struct{} { return nil }, slog.New(slog.DiscardHandler))
	require.Error(t, ctx.Err())
	assert.Equal(t, workspace.DeliveryPending, r.log(t, id)[0].Status)
	assert.Zero(t, r.log(t, id)[0].Attempts, "a shutdown is not the receiver's failure")

	_, err = r.svc.UpdateDestination(identitytest.OwnDevice(as("alice")), id, workspace.DestinationPatch{URL: &r.out.URL})
	require.NoError(t, err)
	r.svc.WithDestinations(r.store.Destinations, r.people, r.people, r.people, r.out.Client(), nil)
	r.send(t)
	assert.Len(t, r.out.posts(), 1)
	assert.Equal(t, workspace.DeliverySent, r.log(t, id)[0].Status)
}

func TestDeleteDestination_TakesItsLogWithIt(t *testing.T) {
	t.Parallel()
	r := newDestRig(t)
	id := r.alerts(t).ID
	r.crash(t, "ev-1")
	require.NoError(t, r.svc.DeleteDestination(as("bob"), id))
	r.send(t)
	assert.Empty(t, r.out.posts())
	_, err := r.svc.DestinationDeliveries(as("bob"), id)
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	require.ErrorIs(t, r.svc.DeleteDestination(as("bob"), id), apperrs.ErrNotFound)
}

func TestStoppingWith_NamesOnlyWhatTheAskerReads(t *testing.T) {
	t.Parallel()
	r := newDestRig(t)
	id := r.alerts(t).ID
	_, err := r.svc.CreateDestination(identitytest.OwnDevice(as("alice")), "ws-acme", workspace.DestinationInput{Name: "Acme's", Kind: workspace.DestinationSlack, URL: "https://hooks.example.com/z"})
	require.NoError(t, err)

	_, err = r.svc.StoppingWith(as("bob"), "alice")
	require.ErrorIs(t, err, apperrs.ErrForbidden, "only for whoever may close an account")
	r.people.closes = true
	r.people.refused["ws-acme:destinations:read"] = apperrs.ErrForbidden
	got, err := r.svc.StoppingWith(as("bob"), " alice ")
	require.NoError(t, err)
	require.Len(t, got.Destinations, 1)
	assert.Equal(t, id, got.Destinations[0].ID)
	assert.Equal(t, 1, got.Others)

	r.people.refused["ws-acme:destinations:read"] = errors.New("the rules can't be read")
	_, err = r.svc.StoppingWith(as("bob"), "alice")
	require.ErrorContains(t, err, "can't be read")
}

func TestDestination_AClosedOwnerIsSaidAndWhoeverSwitchesItOnOwnsIt(t *testing.T) {
	t.Parallel()
	r := newDestRig(t)
	id := r.alerts(t).ID
	told := func(payload string) error {
		return workspace.HandleDestinationChanged(t.Context(), r.svc, eventbus.Event{ID: "ev-1", Payload: json.RawMessage(payload)})
	}
	_, err := r.db.Exec(`UPDATE users SET account_status = 'disabled' WHERE id = 'alice'`)
	require.NoError(t, err)
	r.people.setShut("alice:destinations:read")
	require.NoError(t, told(`{"id":"`+id+`","workspace_id":"`+home+`"}`))
	assert.Empty(t, r.inbox(t, "bob"), "any other change is no news")
	require.NoError(t, told(`{"id":"d-gone","workspace_id":"`+home+`","owner_closed":true}`))
	require.NoError(t, told(`{"id":"`+id+`","workspace_id":"`+home+`","owner_closed":true}`))
	assert.Equal(t, []string{"Ops room was switched off, since the account that set it up was disabled or removed"}, r.inbox(t, "bob"))
	assert.Empty(t, r.inbox(t, "alice"), "only who may see the workspace's destinations")
	require.ErrorIs(t, told(`{"id":"`+id+`"}`), apperrs.ErrFatal)

	r.crash(t, "ev-2")
	r.send(t)
	assert.Empty(t, r.out.posts())
	saved, err := r.svc.UpdateDestination(identitytest.OwnDevice(as("bob")), id, workspace.DestinationPatch{Enabled: new(true)})
	require.NoError(t, err)
	assert.Equal(t, "bob", saved.OwnerID)
	r.crash(t, "ev-3")
	r.send(t)
	assert.Len(t, r.out.posts(), 1)
}

func TestCleanupDestinationSends_KeepsAMonth(t *testing.T) {
	t.Parallel()
	r := newDestRig(t)
	id := r.alerts(t).ID
	r.crash(t, "ev-1")
	r.send(t)
	r.now = r.now.Add(workspace.DeliveryRetention)
	n, err := r.svc.CleanupDestinationSends(t.Context())
	require.NoError(t, err)
	assert.Zero(t, n)
	r.now = r.now.Add(time.Second)
	n, err = r.svc.CleanupDestinationSends(t.Context())
	require.NoError(t, err)
	assert.Equal(t, int64(1), n)
	assert.Empty(t, r.log(t, id))
}

func TestDestinations_AServerWithoutThem(t *testing.T) {
	t.Parallel()
	r := newDestRig(t)
	bare := workspace.NewNotificationService(r.store.Notifications, r.people, r.people, r.people, r.store.Projects)
	_, err := bare.ListDestinations(as("alice"), home)
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	_, err = bare.CreateDestination(identitytest.OwnDevice(as("alice")), home, workspace.DestinationInput{})
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	_, err = bare.StoppingWith(as("alice"), "bob")
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	require.ErrorIs(t, bare.DeleteDestination(as("alice"), "d-1"), apperrs.ErrInvalid)
	bare.RunDestinationRelay(t.Context(), nil, nil)
	n, err := bare.CleanupDestinationSends(t.Context())
	require.NoError(t, err)
	assert.Zero(t, n)
}

func TestDestinationRoutes(t *testing.T) {
	t.Parallel()
	r := newDestRig(t)
	r.people.closes = true
	h := workspace.NewDestinationHandler(r.svc).Routes()
	send := func(ctx context.Context, method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(ctx, method, path, strings.NewReader(body)))
		return rec
	}
	const all = "/api/workspaces/" + home + "/notification-destinations"
	const one = "/api/notification-destinations/"
	body := `{"name":"Hook","kind":"webhook","url":"` + r.out.URL + `/secret-path"}`
	token := identity.WithActor(context.Background(), identity.Actor{ID: "alice"})
	assert.Equal(t, http.StatusForbidden, send(token, "POST", all, body).Code, "a token points nothing out of the instance")
	assert.Equal(t, http.StatusBadRequest, send(as("alice"), "POST", all, `{`).Code)

	rec := send(as("alice"), "POST", all, body)
	require.Equal(t, http.StatusCreated, rec.Code)
	var saved struct {
		ID        string `json:"id"`
		NewSecret string `json:"new_secret"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &saved))
	assert.NotEmpty(t, saved.NewSecret)
	assert.NotContains(t, rec.Body.String(), "secret-path")

	assert.Equal(t, http.StatusForbidden, send(token, "PATCH", one+saved.ID, `{"name":"x"}`).Code)
	assert.Equal(t, http.StatusBadRequest, send(as("alice"), "PATCH", one+saved.ID, `[]`).Code)
	assert.Contains(t, send(as("alice"), "PATCH", one+saved.ID, `{"name":"Hook 2"}`).Body.String(), `"name":"Hook 2"`)
	assert.Contains(t, send(as("alice"), "POST", one+saved.ID+"/test", "").Body.String(), `"status":"sent"`)
	assert.Contains(t, send(as("alice"), "GET", one+saved.ID+"/deliveries", "").Body.String(), "Test from Nexul: Hook 2")
	assert.Contains(t, send(as("alice"), "GET", all, "").Body.String(), saved.ID)
	assert.Contains(t, send(as("bob"), "GET", "/api/notification-destinations?owner_id=alice", "").Body.String(), saved.ID)
	assert.Equal(t, http.StatusNoContent, send(as("alice"), "DELETE", one+saved.ID, "").Code)
	assert.Equal(t, http.StatusNotFound, send(as("alice"), "DELETE", one+saved.ID, "").Code)
}
