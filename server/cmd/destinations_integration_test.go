package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/platform/config"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/eventbus/inprocess"
	"github.com/otal-labs/nexul/internal/platform/eventbus/outbox"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
	"github.com/otal-labs/nexul/internal/platform/webhooksig"
	"github.com/otal-labs/nexul/internal/roles"
	"github.com/otal-labs/nexul/internal/tenancy"
	"github.com/otal-labs/nexul/internal/workspace"
)

// receiver is one TLS listener standing in for Slack, Discord and webhooks: /ok answers 200, /broken 500, and /hang
// holds the request until the test ends.
type receiver struct {
	srv     *httptest.Server
	release chan struct{}
	once    sync.Once
	mu      sync.Mutex
	got     map[string][]receivedMessage
}

type receivedMessage struct {
	body      []byte
	signature string
}

func newReceiver(t *testing.T) *receiver {
	r := &receiver{release: make(chan struct{}), got: map[string][]receivedMessage{}}
	r.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		body, _ := io.ReadAll(req.Body) //nolint:errcheck // a bad request fails the test's checks on what the fake received
		r.mu.Lock()
		r.got[req.URL.Path] = append(r.got[req.URL.Path], receivedMessage{body: body, signature: req.Header.Get(webhooksig.Header)})
		r.mu.Unlock()
		switch req.URL.Path {
		case "/broken":
			w.WriteHeader(http.StatusInternalServerError)
		case "/hang":
			<-r.release
		}
	}))
	t.Cleanup(r.srv.Close)
	t.Cleanup(r.free)
	return r
}

// free lets every held /hang request answer.
func (r *receiver) free() { r.once.Do(func() { close(r.release) }) }

func (r *receiver) messages(path string) []receivedMessage {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]receivedMessage(nil), r.got[path]...)
}

// destinationFixture wires every service over a real bus, with destinations posting through the receiver's TLS client:
// the production client reaches public addresses only, which a test listener never is.
func destinationFixture(t *testing.T) (permFixture, *inprocess.Bus, *receiver) {
	t.Helper()
	db := migrated.DB(t)
	store := storage.New(db, []byte("0123456789abcdef0123456789abcdef"))
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	bus := inprocess.New(inprocess.Options{Logger: logger, DedupeStore: store.ProcessedEvents, DeadLetterStore: store.DeadLetters})
	t.Cleanup(func() { _ = bus.Close() }) //nolint:errcheck // a close error says nothing about what the test checks
	cfg := &config.Config{DBPath: filepath.Join(t.TempDir(), "nexul.db"), HTTPAddr: "127.0.0.1:0", AuthSecret: "0123456789abcdef0123456789abcdef"}
	svc := wireCoreServices(cfg, store, []byte("0123456789abcdef0123456789abcdef"), bus, logger)
	r := newReceiver(t)
	svc.notifSvc.WithDestinations(store.Destinations, svc.accessSvc, destinationPlaces{stacks: store.Stacks, projects: store.Projects},
		workspaceLinks{workspaces: store.Workspaces, instance: dnsSettingsAdapter{store.Settings}}, r.srv.Client(), nil)
	wireDomainEventSubscriptions(context.Background(), bus, svc)
	return seedPermFixture(t, db, svc, store), bus, r
}

func addDestination(t *testing.T, f permFixture, r *receiver, name, path string, kind workspace.DestinationKind, events ...workspace.AlertEvent) workspace.SavedDestination {
	t.Helper()
	saved, err := f.svc.notifSvc.CreateDestination(identitytest.OwnDevice(signedIn(uOwner)), "workspace-default", workspace.DestinationInput{Name: name, Kind: kind, URL: r.srv.URL + path, Events: events})
	require.NoError(t, err)
	return saved
}

// switchedOffAfterRead lets the relay give up on a destination between an edit's read of it and the edit's save.
type switchedOffAfterRead struct {
	workspace.DestinationRepo
	off func()
}

func (r switchedOffAfterRead) GetDestination(ctx context.Context, id string) (*workspace.Destination, error) {
	d, err := r.DestinationRepo.GetDestination(ctx, id)
	r.off()
	return d, err
}

// A rename sets the name only: a destination the relay switched off meanwhile stays off, with its count of failed sends.
func TestDestinations_RenamedWhileTheRelaySwitchesItOff_StaysOff(t *testing.T) {
	t.Parallel()
	f, _, r := destinationFixture(t)
	ctx := t.Context()
	dest := addDestination(t, f, r, "ops", "/broken", workspace.DestinationDiscord, workspace.AlertServiceDown)
	now := time.Now().UTC()
	row := &workspace.Delivery{ID: "send-1", DestinationID: dest.ID, EventKey: "down-1", Event: workspace.AlertServiceDown, Status: workspace.DeliveryPending, CreatedAt: now, NextAttemptAt: now}
	require.NoError(t, f.store.Destinations.Enqueue(ctx, []*workspace.Delivery{row}))
	repo := switchedOffAfterRead{f.store.Destinations, func() {
		row.Status = workspace.DeliveryFailed
		require.NoError(t, f.store.Destinations.RecordAttempt(ctx, row, workspace.DisableAfter, true))
	}}
	f.svc.notifSvc.WithDestinations(repo, f.svc.accessSvc, nil, nil, r.srv.Client(), nil)

	name := "ops alerts"
	saved, err := f.svc.notifSvc.UpdateDestination(identitytest.OwnDevice(signedIn(uOwner)), dest.ID, workspace.DestinationPatch{Name: &name})
	require.NoError(t, err)
	assert.False(t, saved.Enabled, "the answer is the destination as saved")
	got, err := f.store.Destinations.GetDestination(ctx, dest.ID)
	require.NoError(t, err)
	assert.Equal(t, []any{"ops alerts", false, workspace.DisableAfter}, []any{got.Name, got.Enabled, got.Failures})
}

// drain runs relay passes at now until nothing is due, as the relay's own commits would.
func drain(t *testing.T, f permFixture, now time.Time) {
	t.Helper()
	for range 200 {
		due, err := f.store.Destinations.DueDeliveries(context.Background(), now, 1)
		require.NoError(t, err)
		if len(due) == 0 {
			return
		}
		require.NoError(t, f.svc.notifSvc.FlushDestinations(context.Background(), now))
		f.svc.notifSvc.WaitDestinationSends()
	}
	t.Fatal("the queue never drained")
}

func eventOf(id, topic string, payload any) eventbus.Event {
	raw, _ := json.Marshal(payload) //nolint:errcheck // marshalling plain test values cannot fail
	return eventbus.Event{ID: id, Topic: topic, Payload: raw}
}

// A failed deploy reaches each destination once however many log batches repeat its status, signed for a webhook and
// linked to the deploy; and the queue row stays the receipt after many newer sends, so the event delivered again
// sends nothing.
func TestDestinations_SendAFailedDeployOncePerDestinationAndKeepTheReceipt(t *testing.T) {
	t.Parallel()
	f, _, r := destinationFixture(t)
	ctx := context.Background()
	_, err := f.svc.authSvc.UpdateInstanceURL(identitytest.OwnDevice(signedIn(uOwner)), uOwner, "https://nexul.example.com")
	require.NoError(t, err)
	signed := addDestination(t, f, r, "ops", "/ok", workspace.DestinationWebhook, workspace.AlertDeployFailed, workspace.AlertServiceDown)
	addDestination(t, f, r, "#ops", "/slack", workspace.DestinationSlack, workspace.AlertDeployFailed)
	require.NotEmpty(t, signed.NewSecret)

	failed := eventOf("", deploy.TopicDeployUpdated, deploy.DeployUpdatedEvent{ID: f.deploy, Status: "failed", StackID: f.stack})
	for i := range 20 {
		failed.ID = fmt.Sprintf("batch-%d", i)
		require.NoError(t, workspace.HandleDestinationAlert(ctx, f.svc.notifSvc, failed))
	}
	drain(t, f, time.Now())

	require.Len(t, r.messages("/ok"), 1, "twenty log batches of one failed deploy send once")
	require.Len(t, r.messages("/slack"), 1)
	got := r.messages("/ok")[0]
	assert.Equal(t, webhooksig.Sign(signed.NewSecret, got.body), got.signature)
	var msg struct{ Event, Title, URL string }
	require.NoError(t, json.Unmarshal(got.body, &msg))
	assert.Equal(t, "deploy_failed", msg.Event)
	assert.Equal(t, "Deploy failed on web", msg.Title)
	assert.Regexp(t, `^https://nexul\.example\.com/\S+/stacks/`+f.stack+`/deploys/`+f.deploy+`$`, msg.URL)
	var slack struct{ Text string }
	require.NoError(t, json.Unmarshal(r.messages("/slack")[0].body, &slack))
	assert.Regexp(t, `^Deploy failed on web <https://nexul\.example\.com/\S+\|Open in Nexul>$`, slack.Text)

	for i := range workspace.DeliveryLogSize + 5 {
		down := deploy.OutageEvent{WorkspaceID: "workspace-default", ProjectID: "project-general", StackID: f.stack, StackName: "web", Service: "api", ExitCode: 1}
		require.NoError(t, workspace.HandleDestinationAlert(ctx, f.svc.notifSvc, eventOf(fmt.Sprintf("down-%d", i), deploy.TopicContainerStopped, down)))
	}
	drain(t, f, time.Now())
	require.NoError(t, workspace.HandleDestinationAlert(ctx, f.svc.notifSvc, failed))
	drain(t, f, time.Now())
	assert.Len(t, r.messages("/ok"), 1+workspace.DeliveryLogSize+5, "the failed deploy, older than the last 50 sends, is not sent again")
}

// A play waiting on an answer reaches a destination, and its reminder an hour later goes out again saying it still waits.
func TestDestinations_APlayStillWaitingIsSentAgainAsAReminder(t *testing.T) {
	t.Parallel()
	f, _, r := destinationFixture(t)
	addDestination(t, f, r, "ops", "/ok", workspace.DestinationWebhook, workspace.AlertPlayWaiting)
	waiting := map[string]any{"trail_id": "tr-1", "play_label": "Fix with AI", "target_type": "ticket", "target_id": f.ticket.ID,
		"starter_id": uOwner, "workspace_id": "workspace-default"}
	require.NoError(t, workspace.HandleDestinationAlert(context.Background(), f.svc.notifSvc, eventOf("asked", "play.run_waiting", waiting)))
	waiting["reminder"] = true
	require.NoError(t, workspace.HandleDestinationAlert(context.Background(), f.svc.notifSvc, eventOf("reminded", "play.run_waiting", waiting)))
	drain(t, f, time.Now())

	var titles []string
	for _, m := range r.messages("/ok") {
		var msg struct{ Title string }
		require.NoError(t, json.Unmarshal(m.body, &msg))
		titles = append(titles, msg.Title)
	}
	assert.ElementsMatch(t, []string{"Fix with AI is waiting on an answer", "Fix with AI is still waiting on an answer"}, titles)
}

// A destination whose send hangs never holds the bus: its failed deploys go through the real outbox relay and every
// row is published while the send hangs, since the bus subscriber only queues it (ADR 0227).
func TestDestinations_ADestinationThatHangsNeverHoldsTheBus(t *testing.T) {
	t.Parallel()
	f, bus, r := destinationFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	addDestination(t, f, r, "stuck", "/hang", workspace.DestinationDiscord, workspace.AlertDeployFailed)
	for i := range 3 {
		_, err := f.db.Exec(`INSERT INTO outbox (id, topic, payload, created_at, published) VALUES (?, ?, ?, unixepoch(), 0)`,
			fmt.Sprintf("deploy-%d", i), deploy.TopicDeployUpdated, fmt.Sprintf(`{"id":"deploy-%d","status":"failed","stack_id":"%s"}`, i, f.stack))
		require.NoError(t, err)
	}

	go f.svc.notifSvc.RunDestinationRelay(ctx, f.store.CommitsTo(storage.DestinationRelayWrites...).Next, slog.New(slog.NewTextHandler(io.Discard, nil)))
	relay := outbox.NewRelay(f.store.Outbox, bus, outbox.RelayConfig{Wake: f.store.CommitsTo(storage.OutboxRelayWrites...).Next})
	go func() { _ = relay.Run(ctx) }() //nolint:errcheck // it returns only once the test cancels its context

	require.Eventually(t, func() bool { return len(r.messages("/hang")) == 1 }, loopWait, 5*time.Millisecond, "the stuck destination is being sent to")
	require.Eventually(t, func() bool {
		var left int
		require.NoError(t, f.db.QueryRow(`SELECT COUNT(*) FROM outbox WHERE published = 0`).Scan(&left))
		return left == 0
	}, loopWait, 5*time.Millisecond, "no outbox row waits on the destination")
	assert.Len(t, r.messages("/hang"), 1, "the queue behind it waits its turn")
}

// A destination whose sends keep failing gives each up after SendAttempts tries, and DisableAfter given up in a row
// switch it off, skip the rest of its queue, and tell its owner.
func TestDestinations_SwitchOffAfterSendsFailInARowAndTellTheOwner(t *testing.T) {
	t.Parallel()
	f, _, r := destinationFixture(t)
	ctx := context.Background()
	broken := addDestination(t, f, r, "broken", "/broken", workspace.DestinationDiscord, workspace.AlertServiceDown)
	for i := range workspace.DisableAfter + 1 {
		down := deploy.OutageEvent{WorkspaceID: "workspace-default", ProjectID: "project-general", StackID: f.stack, StackName: "web", Service: fmt.Sprintf("svc-%d", i), ExitCode: 1}
		require.NoError(t, workspace.HandleDestinationAlert(ctx, f.svc.notifSvc, eventOf(fmt.Sprintf("down-%d", i), deploy.TopicContainerStopped, down)))
	}
	start := time.Now()
	for hour := range 40 {
		require.NoError(t, f.svc.notifSvc.FlushDestinations(ctx, start.Add(time.Duration(hour)*time.Hour)))
		f.svc.notifSvc.WaitDestinationSends()
	}

	assert.Len(t, r.messages("/broken"), workspace.DisableAfter*workspace.SendAttempts)
	d, err := f.store.Destinations.GetDestination(ctx, broken.ID)
	require.NoError(t, err)
	assert.False(t, d.Enabled)
	log, err := f.svc.notifSvc.DestinationDeliveries(as(uOwner), broken.ID)
	require.NoError(t, err)
	require.Len(t, log, workspace.DisableAfter+1)
	assert.Equal(t, workspace.DeliverySkipped, log[0].Status, "the send behind them is skipped")
	assert.Equal(t, workspace.DeliveryFailed, log[1].Status)
	assert.Equal(t, http.StatusInternalServerError, log[1].HTTPStatus)
	inbox, _, err := f.svc.notifSvc.Page(ctx, uOwner, workspace.InboxFilter{}, paging.Window{Limit: 10})
	require.NoError(t, err)
	require.NotEmpty(t, inbox)
	assert.Equal(t, workspace.KindDestinationOff, inbox[0].Kind)
	assert.Equal(t, "broken was switched off after 3 sends failed in a row", inbox[0].SubjectTitle)
}

// Whoever changes a destination's URL becomes its owner, so a person who cannot read a stack cannot point an Owner's
// destination at their own endpoint and receive it: the send is skipped with why, and their Last sends hides it.
func TestDestinations_AURLChangeMakesTheChangerTheOwnerWhoseAccessSendsAreCheckedAgainst(t *testing.T) {
	t.Parallel()
	f, _, r := destinationFixture(t)
	ctx := context.Background()
	now := time.Now()
	require.NoError(t, f.store.Roles.Create(ctx, &roles.Role{ID: "role-notifier", WorkspaceID: "workspace-default", Name: "Notifier",
		Permissions: permissions.SetOf(permissions.DestinationsRead, permissions.DestinationsWrite), CreatedAt: now, UpdatedAt: now}))
	const notifier = "u-notifier"
	_, _, err := f.store.Users.UpsertUser(ctx, &auth.Identity{UserID: notifier, Provider: auth.ProviderGitHub, ProviderUserID: notifier, Login: notifier})
	require.NoError(t, err)
	require.NoError(t, f.store.WorkspaceMembers.AddMember(ctx, &tenancy.Member{UserID: notifier, WorkspaceID: "workspace-default", RoleID: "role-notifier", CreatedAt: now}))
	owners := addDestination(t, f, r, "ops", "/ok", workspace.DestinationDiscord, workspace.AlertServiceDown)
	failing := addDestination(t, f, r, "ops-failing", "/broken", workspace.DestinationDiscord, workspace.AlertServiceDown)
	_, err = f.svc.notifSvc.CreateDestination(identitytest.OwnDevice(signedIn(uOwner)), "workspace-default", workspace.DestinationInput{
		Name: "elsewhere", Kind: workspace.DestinationDiscord, URL: r.srv.URL + "/ok", Events: []workspace.AlertEvent{workspace.AlertServiceDown}, ProjectID: "project-other",
	})
	require.ErrorContains(t, err, "project_id", "a project outside the workspace is refused")

	down := deploy.OutageEvent{WorkspaceID: "workspace-default", ProjectID: "project-general", StackID: f.stack, StackName: "payroll-api", Service: "api", ExitCode: 1}
	for i := range 3 {
		down.Service = fmt.Sprintf("api-%d", i)
		require.NoError(t, workspace.HandleDestinationAlert(ctx, f.svc.notifSvc, eventOf(fmt.Sprintf("queued-%d", i), deploy.TopicContainerStopped, down)))
	}
	require.NoError(t, f.svc.notifSvc.FlushDestinations(ctx, time.Now()))
	f.svc.notifSvc.WaitDestinationSends()
	require.Len(t, r.messages("/broken"), 1, "the Owner's endpoint is failing, its queue waiting")

	theirs := r.srv.URL + "/theirs"
	saved, err := f.svc.notifSvc.UpdateDestination(identitytest.OwnDevice(signedIn(notifier)), owners.ID, workspace.DestinationPatch{URL: &theirs})
	require.NoError(t, err)
	assert.Equal(t, notifier, saved.OwnerID)
	_, err = f.svc.notifSvc.UpdateDestination(identitytest.OwnDevice(signedIn(notifier)), failing.ID, workspace.DestinationPatch{URL: &theirs})
	require.NoError(t, err)
	require.NoError(t, workspace.HandleDestinationAlert(ctx, f.svc.notifSvc, eventOf("down-1", deploy.TopicContainerStopped, down)))
	drain(t, f, now.Add(time.Hour))

	assert.Empty(t, r.messages("/theirs"), "nothing about a stack they cannot read reaches their endpoint, queued before the change or after")
	log, err := f.svc.notifSvc.DestinationDeliveries(as(uOwner), failing.ID)
	require.NoError(t, err)
	require.Len(t, log, 4)
	for _, row := range log {
		assert.Equal(t, workspace.DeliverySkipped, row.Status, row.Title)
		assert.Equal(t, "its owner can no longer read this", row.Error)
	}
	log, err = f.svc.notifSvc.DestinationDeliveries(as(uOwner), owners.ID)
	require.NoError(t, err)
	require.Len(t, log, 4)
	theirLog, err := f.svc.notifSvc.DestinationDeliveries(as(notifier), owners.ID)
	require.NoError(t, err)
	assert.Empty(t, theirLog, "Last sends hides a send about a stack its reader cannot open")
	list, err := f.svc.notifSvc.ListDestinations(as(notifier), "workspace-default")
	require.NoError(t, err)
	require.Len(t, list, 2)
	require.NotNil(t, list[0].LastDelivery)
	assert.Empty(t, list[0].LastDelivery.Title)

	_, err = f.svc.notifSvc.ListDestinations(as(uReader), "workspace-default")
	require.Error(t, err, "listing needs destinations:read")
	_, err = f.svc.notifSvc.CreateDestination(identitytest.OwnDevice(signedIn(uReader)), "workspace-default", workspace.DestinationInput{Name: "x", Kind: workspace.DestinationSlack, URL: theirs, Events: []workspace.AlertEvent{workspace.AlertServiceDown}})
	require.Error(t, err, "adding needs destinations:write")
}

// A destination whose send hangs holds only itself: the next pass sends to another destination while it is held, and
// never starts a second send to the held one.
func TestDestinations_ASendThatHangsHoldsOnlyItsOwnDestination(t *testing.T) {
	t.Parallel()
	f, _, r := destinationFixture(t)
	ctx := context.Background()
	client := r.srv.Client()
	f.svc.notifSvc.WithDestinations(f.store.Destinations, f.svc.accessSvc, destinationPlaces{stacks: f.store.Stacks, projects: f.store.Projects},
		workspaceLinks{workspaces: f.store.Workspaces, instance: dnsSettingsAdapter{f.store.Settings}}, client, nil)
	addDestination(t, f, r, "stuck", "/hang", workspace.DestinationDiscord, workspace.AlertServiceDown)
	addDestination(t, f, r, "fine", "/ok", workspace.DestinationDiscord, workspace.AlertServiceDown)
	t.Cleanup(func() {
		r.free()
		f.svc.notifSvc.WaitDestinationSends()
	})
	for i := range 2 {
		down := deploy.OutageEvent{WorkspaceID: "workspace-default", ProjectID: "project-general", StackID: f.stack, StackName: "web", Service: fmt.Sprintf("api-%d", i), ExitCode: 1}
		require.NoError(t, workspace.HandleDestinationAlert(ctx, f.svc.notifSvc, eventOf(fmt.Sprintf("down-%d", i), deploy.TopicContainerStopped, down)))
	}

	// One clock for every pass, so however long the waits run, no retry of the held send comes due.
	now := time.Now()
	require.NoError(t, f.svc.notifSvc.FlushDestinations(ctx, now))
	require.Eventually(t, func() bool { return len(r.messages("/hang")) == 1 && len(r.messages("/ok")) == 1 }, loopWait, 5*time.Millisecond)
	// A pass skips a destination until its last send is recorded and cleared, so passes repeat as the relay's would.
	require.Eventually(t, func() bool {
		return f.svc.notifSvc.FlushDestinations(ctx, now) == nil && len(r.messages("/ok")) == 2
	}, loopWait, 5*time.Millisecond, "the next pass reaches the other destination while one hangs")
	assert.Len(t, r.messages("/hang"), 1, "a destination with a send in flight gets no second one")
}

// A signed-in app keeps every other workspace_update field, and is refused adding or changing a destination, its own
// secret or not: where the instance sends data is a person's own act (ADR 0309).
func TestDestinations_ASignedInAppRenamesTheWorkspaceButAddsOrChangesNoDestination(t *testing.T) {
	t.Parallel()
	h, store, svc := newRouter(t)
	userID, _ := signedInOwner(t, store, svc)
	_, access, _ := signIn(t, h, svc, userID)
	hook, err := svc.notifSvc.CreateDestination(identitytest.OwnDevice(signedIn(userID)), "workspace-default", workspace.DestinationInput{
		Name: "ops", Kind: workspace.DestinationWebhook, URL: "https://hooks.example.com/nexul", Events: []workspace.AlertEvent{workspace.AlertServiceDown},
	})
	require.NoError(t, err)

	renamed := callToolResult(t, h, access, "workspace_update", `{"id":"workspace-default","name":"Acme"}`)
	assert.Contains(t, renamed, `\"name\":\"Acme\"`)
	rotate := callToolResult(t, h, access, "workspace_update", `{"id":"workspace-default","update_destination":{"id":"`+hook.ID+`","rotate_secret":true}}`)
	assert.Contains(t, rotate, "add a notification destination in the web app, or change one in the web or phone app")
	made := callToolResult(t, h, access, "workspace_update", `{"id":"workspace-default","add_destination":{"name":"x","kind":"webhook","url":"https://hooks.example.com/x","events":["service_down"]}}`)
	assert.Contains(t, made, "add a notification destination in the web app, or change one in the web or phone app")
	own := callToolResult(t, h, access, "workspace_update", `{"id":"workspace-default","add_destination":{"name":"y","kind":"webhook","url":"https://hooks.example.com/y","events":["service_down"],"secret":"0123456789abcdef-own"}}`)
	assert.Contains(t, own, "add a notification destination in the web app, or change one in the web or phone app", "its own secret changes nothing")
	list, err := svc.notifSvc.ListDestinations(as(userID), "workspace-default")
	require.NoError(t, err)
	assert.Len(t, list, 1, "nothing was added")
}

// cancelAfter answers each request, then cancels the pass that sent it, as a shutdown landing mid-send would.
type cancelAfter struct {
	inner  http.RoundTripper
	cancel context.CancelFunc
}

func (c cancelAfter) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := c.inner.RoundTrip(req.WithContext(context.WithoutCancel(req.Context())))
	c.cancel()
	return resp, err
}

// A send that went out while the relay was shutting down is recorded as sent, so the next start does not post it again.
func TestDestinations_ASendThatWentOutDuringShutdownIsRecorded(t *testing.T) {
	t.Parallel()
	f, _, r := destinationFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	client := r.srv.Client()
	client.Transport = cancelAfter{inner: client.Transport, cancel: cancel}
	f.svc.notifSvc.WithDestinations(f.store.Destinations, f.svc.accessSvc, destinationPlaces{stacks: f.store.Stacks, projects: f.store.Projects},
		workspaceLinks{workspaces: f.store.Workspaces, instance: dnsSettingsAdapter{f.store.Settings}}, client, nil)
	d := addDestination(t, f, r, "ops", "/ok", workspace.DestinationDiscord, workspace.AlertServiceDown)
	down := deploy.OutageEvent{WorkspaceID: "workspace-default", ProjectID: "project-general", StackID: f.stack, StackName: "web", Service: "api", ExitCode: 1}
	require.NoError(t, workspace.HandleDestinationAlert(context.Background(), f.svc.notifSvc, eventOf("down-1", deploy.TopicContainerStopped, down)))

	require.NoError(t, f.svc.notifSvc.FlushDestinations(ctx, time.Now()))
	f.svc.notifSvc.WaitDestinationSends()

	require.Error(t, ctx.Err())
	require.Len(t, r.messages("/ok"), 1)
	log, err := f.svc.notifSvc.DestinationDeliveries(as(uOwner), d.ID)
	require.NoError(t, err)
	require.Len(t, log, 1)
	assert.Equal(t, workspace.DeliverySent, log[0].Status)
}
