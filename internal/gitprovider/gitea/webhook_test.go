package gitea

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/gitprovider"
	apperrors "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

func pemOf(der []byte) string {
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

// recorder keeps the first event of each receipt, as the outbox does.
type recorder struct {
	seen   map[string]bool
	topics []string
	events map[string]any
}

func (r *recorder) Record(_ context.Context, receipt string, ev eventbus.OutboxEvent) error {
	if r.seen[receipt] {
		return nil
	}
	r.seen[receipt] = true
	r.topics = append(r.topics, ev.Topic)
	r.events[ev.Topic] = ev.Payload
	return nil
}

// attachments holds the stored name of each attached source, and the host behind them all.
type attachments struct {
	stored map[HookSource]Attachment
	host   *Client
}

func (a *attachments) Attached(_ context.Context, src HookSource) (Attachment, error) {
	at, ok := a.stored[src]
	if !ok {
		return at, apperrors.ErrNotFound
	}
	return at, nil
}

func (a *attachments) Open(_ context.Context, key string, id int64) (Attachment, *Client, error) {
	for src, at := range a.stored {
		if src.Host == key && src.RepoID == id {
			return at, a.host, nil
		}
	}
	return Attachment{}, nil, apperrors.ErrNotFound
}

func (a *attachments) MatchDeliveredRepo(_ context.Context, id int64, owner, name, _, _ string) error {
	for src := range a.stored {
		if src.RepoID == id {
			a.stored[src] = Attachment{Owner: owner, Name: name}
		}
	}
	return nil
}

func perRepo(src HookSource) string { return "secret of " + src.Path() }

var widgets = HookSource{WorkspaceID: "ws-a", Host: "git.example.com", RepoID: 1, Version: "v1"}

// harness is a receiver and the translator that reads what it recorded, as the bus would.
type harness struct {
	t     *testing.T
	mux   *http.ServeMux
	rec   *recorder
	repos *attachments
	heads *headChecks
	// clock is when the translator asks the host, a second later each time.
	clock time.Time
}

// headChecks keeps the newest answer about each pull request, as the review record does.
type headChecks struct {
	asked map[string]time.Time
	runs  map[string][]gitprovider.CheckRun
}

func (h *headChecks) SetHeadChecks(_ context.Context, repo string, number int, sha string, asked time.Time, runs []gitprovider.CheckRun) error {
	pr := fmt.Sprintf("%s#%d", repo, number)
	if asked.After(h.asked[pr]) {
		h.asked[pr], h.runs[pr] = asked, runs
	}
	return nil
}

// tickets knows ACME-1 alone.
type tickets struct{}

func (tickets) TicketIDs(_ context.Context, _, _ string, keys []string) ([]string, error) {
	if slices.Contains(keys, "ACME-1") {
		return []string{"t-1"}, nil
	}
	return nil, nil
}

func newReceiver(t *testing.T, host *Client, attached ...HookSource) *harness {
	t.Helper()
	h := &harness{t: t, mux: http.NewServeMux(), rec: &recorder{seen: map[string]bool{}, events: map[string]any{}}, repos: &attachments{stored: map[HookSource]Attachment{}, host: host},
		heads: &headChecks{asked: map[string]time.Time{}, runs: map[string][]gitprovider.CheckRun{}}, clock: time.Unix(1_800_000_000, 0)}
	for _, src := range attached {
		h.repos.stored[src] = Attachment{Owner: "acme@git.example.com", Name: "widgets"}
	}
	h.mux.Handle("POST "+HookPath, NewReceiver(perRepo, h.rec, h.repos))
	return h
}

// take delivers body signed by src and hands what was recorded to the translator.
func (h *harness) take(src HookSource, event string, body []byte) {
	h.t.Helper()
	require.Equal(h.t, http.StatusOK, deliver(h.mux, src.Path(), perRepo(src), event, "d1", body))
	require.NoError(h.t, h.translate(h.envelope()))
}

// envelope is the last delivery as it was recorded.
func (h *harness) envelope() []byte {
	h.t.Helper()
	raw, err := json.Marshal(h.rec.events[gitprovider.TopicProviderEvent])
	require.NoError(h.t, err)
	return raw
}

func (h *harness) translate(envelope []byte) error {
	queue := &memoryQueue{payload: envelope}
	tr := NewTranslator(h.repos, h.rec, tickets{}, h.heads, queue)
	tr.now = func() time.Time {
		h.clock = h.clock.Add(time.Second)
		return h.clock
	}
	err := tr.Handle(h.t.Context(), eventbus.Event{ID: "ev-1", Topic: gitprovider.TopicProviderEvent, Payload: envelope})
	if err != nil || queue.waiting == nil {
		return err
	}
	return tr.ask(h.t.Context(), envelope)
}

func deliver(h http.Handler, path, secret, event, id string, body []byte) int {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(string(body)))
	r.Header.Set("X-Gitea-Event", event)
	r.Header.Set("X-Gitea-Delivery", id)
	r.Header.Set("X-Gitea-Signature", hex.EncodeToString(mac.Sum(nil)))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w.Code
}

func payload(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name + ".json")
	require.NoError(t, err)
	return b
}

func TestReceiver_RefusesWhatTheRepositorysOwnWebhookDidNotSend(t *testing.T) {
	other := HookSource{WorkspaceID: "ws-a", Host: "git.example.com", RepoID: 2, Version: "v1"}
	elsewhere := HookSource{WorkspaceID: "ws-b", Host: "git.example.com", RepoID: 1, Version: "v1"}
	former := HookSource{WorkspaceID: "ws-a", Host: "git.example.com", RepoID: 1, Version: "v0"}
	h := newReceiver(t, nil, widgets, other)
	push := payload(t, "push")

	assert.Equal(t, http.StatusBadRequest, deliver(h.mux, widgets.Path(), "guess", "push", "d1", push), "a wrong secret")
	assert.Equal(t, http.StatusBadRequest, deliver(h.mux, widgets.Path(), perRepo(other), "push", "d1", push), "another repository's secret")
	assert.Equal(t, http.StatusBadRequest, deliver(h.mux, widgets.Path(), perRepo(former), "push", "d1", push), "the secret from before it was attached again")
	assert.Equal(t, http.StatusNotFound, deliver(h.mux, former.Path(), perRepo(former), "push", "d1", push), "the webhook from before it was attached again")
	assert.Equal(t, http.StatusBadRequest, deliver(h.mux, other.Path(), perRepo(other), "push", "d1", push), "a repository signing with another one's id")
	assert.Equal(t, http.StatusNotFound, deliver(h.mux, elsewhere.Path(), perRepo(elsewhere), "push", "d1", push), "a workspace that does not attach it")
	assert.Equal(t, http.StatusNotFound, deliver(h.mux, "/hooks/git/ws-a/git.example.com/x/v1", "s", "push", "d1", push))
	assert.Empty(t, h.rec.topics)
}

func TestReceiver_APushAndADeletedBranchBecomeTheSameEventsAsGitHubs(t *testing.T) {
	for _, name := range []string{"push", "forgejo_push"} {
		h := newReceiver(t, nil, widgets)
		h.take(widgets, "push", payload(t, name))
		require.Equal(t, []string{gitprovider.TopicProviderEvent, gitprovider.TopicPush}, h.rec.topics)
		push, ok := h.rec.events[gitprovider.TopicPush].(gitprovider.PushEvent)
		require.True(t, ok)
		assert.Equal(t, []string{"acme@git.example.com", "widgets", "main", "main", "acme"}, []string{push.Owner, push.Repo, push.Branch, push.DefaultBranch, push.Pusher})
		assert.Len(t, push.SHA, 40)
	}
	h := newReceiver(t, nil, widgets)
	h.take(widgets, "delete", payload(t, "delete"))
	assert.Equal(t, gitprovider.BranchDeletedEvent{Owner: "acme@git.example.com", Repo: "widgets", Branch: "ACME-1-greeting"}, h.rec.events[gitprovider.TopicBranchDeleted])
}

// The delivery id is no part of what is signed, so only the body can tell a replay from a new delivery.
func TestReceiver_AReplayUnderANewDeliveryIDRecordsNothing(t *testing.T) {
	h := newReceiver(t, nil, widgets)
	h.take(widgets, "push", payload(t, "push"))
	require.Equal(t, http.StatusOK, deliver(h.mux, widgets.Path(), perRepo(widgets), "push", "another", payload(t, "push")))
	h.take(widgets, "push", payload(t, "push"))
	assert.Len(t, h.rec.topics, 2)
}

// Whoever administers a repository reads its webhook's secret on the host, so a delivery it signs may name any other one.
func TestTranslator_FollowsTheHostsNameForARepositoryAndNeverADeliverys(t *testing.T) {
	named := func(name string) []byte {
		return []byte(strings.Replace(string(payload(t, "push")), `"name": "widgets"`, `"name": "`+name+`"`, 1))
	}
	hostSays := func(id int, name string) *Client {
		mux := http.NewServeMux()
		mux.HandleFunc("GET /api/v1/repositories/1", answer(http.StatusOK, map[string]any{"id": id, "name": name, "owner": map[string]any{"login": "acme"}}))
		return newHost(t, mux)
	}

	h := newReceiver(t, hostSays(1, "widgets"), widgets)
	h.take(widgets, "push", named("payroll"))
	push, ok := h.rec.events[gitprovider.TopicPush].(gitprovider.PushEvent)
	require.True(t, ok)
	assert.Equal(t, "widgets", push.Repo, "the push is the signing repository's, whatever it says")
	assert.Equal(t, "widgets", h.repos.stored[widgets].Name)

	h = newReceiver(t, hostSays(1, "renamed"), widgets)
	h.take(widgets, "push", named("payroll"))
	push, ok = h.rec.events[gitprovider.TopicPush].(gitprovider.PushEvent)
	require.True(t, ok)
	assert.Equal(t, "renamed", push.Repo, "a rename is followed to what the host says")

	h = newReceiver(t, hostSays(2, "payroll"), widgets)
	require.Equal(t, http.StatusOK, deliver(h.mux, widgets.Path(), perRepo(widgets), "push", "d1", named("payroll")))
	raw, err := json.Marshal(h.rec.events[gitprovider.TopicProviderEvent])
	require.NoError(t, err)
	err = h.translate(raw)
	require.ErrorIs(t, err, apperrors.ErrInvalid, "an answer about another repository is no answer")
	assert.Equal(t, []string{gitprovider.TopicProviderEvent}, h.rec.topics)
}
