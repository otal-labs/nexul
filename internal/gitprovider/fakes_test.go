package gitprovider

import (
	"context"
	"encoding/json"
	"sync"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

// fakeBus is an in-process bus for tests: it records published events and synchronously dispatches them to subscribed handlers.
type fakeBus struct {
	mu         sync.Mutex
	published  []eventbus.Event
	publishErr error
	handlers   map[string][]eventbus.Handler
	receipts   map[string]bool
}

func newFakeBus() *fakeBus {
	return &fakeBus{handlers: map[string][]eventbus.Handler{}, receipts: map[string]bool{}}
}

func (f *fakeBus) Publish(ctx context.Context, topic string, payload any) error {
	f.mu.Lock()
	if f.publishErr != nil {
		f.mu.Unlock()
		return f.publishErr
	}
	b, _ := json.Marshal(payload) //nolint:errcheck // marshalling plain test values cannot fail
	ev := eventbus.Event{Topic: topic, Payload: b}
	f.published = append(f.published, ev)
	hs := append([]eventbus.Handler(nil), f.handlers[topic]...)
	f.mu.Unlock()
	for _, h := range hs {
		if err := h(ctx, ev); err != nil {
			return err
		}
	}
	return nil
}

// Record stands in for the outbox: a receipt it already holds writes nothing, anything else publishes.
func (f *fakeBus) Record(ctx context.Context, receipt string, ev eventbus.OutboxEvent) error {
	f.mu.Lock()
	if receipt != "" && f.receipts[receipt] {
		f.mu.Unlock()
		return nil
	}
	if f.publishErr == nil && receipt != "" {
		f.receipts[receipt] = true
	}
	f.mu.Unlock()
	return f.Publish(ctx, ev.Topic, ev.Payload)
}

func (f *fakeBus) Subscribe(_ context.Context, topic string, h eventbus.Handler) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.handlers[topic] = append(f.handlers[topic], h)
	return nil
}

func (f *fakeBus) Enqueue(context.Context, string, any) error              { return nil }
func (f *fakeBus) Consume(context.Context, string, eventbus.Handler) error { return nil }
func (f *fakeBus) Close() error                                            { return nil }

func (f *fakeBus) lastPublished() eventbus.Event {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.published) == 0 {
		return eventbus.Event{}
	}
	return f.published[len(f.published)-1]
}

// fakeLinker records ticket link calls for the event handlers.
type fakeLinker struct {
	mu       sync.Mutex
	linked   []string
	branches []string
	linkErr  error
}

func (f *fakeLinker) LinkBranch(_ context.Context, ticketID, owner, repo, branch string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.branches = append(f.branches, ticketID+" "+owner+"/"+repo+"@"+branch)
	return nil
}

func (f *fakeLinker) LinkPR(_ context.Context, ticketID string, _ PRRef) error {
	if f.linkErr != nil {
		return f.linkErr
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.linked = append(f.linked, ticketID)
	return nil
}

// fakeTicketResolver answers keys from a map, the way the tickets domain resolves them in the repository's workspace.
type fakeTicketResolver struct {
	ids  map[string]string
	keys []string
	err  error
}

func (f *fakeTicketResolver) TicketIDs(_ context.Context, _, _ string, keys []string) ([]string, error) {
	f.keys = keys
	if f.err != nil {
		return nil, f.err
	}
	var ids []string
	for _, k := range keys {
		if id, ok := f.ids[k]; ok {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

// fakeProvider is a scriptable GitProvider for use-case and tool tests; the issue methods panic through the nil embed.
type fakeProvider struct {
	GitProvider
	repo         *Repo
	prs          []*PR
	pr           *PR
	err          error
	hookID       string
	installRepos []*Repo
	tree         []TreeEntry
	file         []byte
	listOpts     PROpts
}

func (f *fakeProvider) GetRepo(context.Context, string, string) (*Repo, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.repo, nil
}

func (f *fakeProvider) ListPRs(_ context.Context, _, _ string, opts PROpts) ([]*PR, error) {
	f.listOpts = opts
	if f.err != nil {
		return nil, f.err
	}
	return f.prs, nil
}

func (f *fakeProvider) GetPR(context.Context, string, string, int) (*PR, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.pr, nil
}

func (f *fakeProvider) PRsForCommit(context.Context, string, string, string) ([]*PR, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.prs, nil
}

func (f *fakeProvider) MergedInto(context.Context, string, string, int, string) (bool, error) {
	return false, f.err
}

func (f *fakeProvider) CreateWebhook(context.Context, string, string, WebhookConfig) (string, error) {
	if f.err != nil {
		return "", f.err
	}
	return f.hookID, nil
}

func (f *fakeProvider) ListWebhooks(context.Context, string, string) ([]Webhook, error) {
	return nil, f.err
}

func (f *fakeProvider) DeleteWebhook(context.Context, string, string, string) error {
	return f.err
}

func (f *fakeProvider) ListInstallationRepos(context.Context) ([]*Repo, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.installRepos, nil
}

func (f *fakeProvider) ListInstallations(context.Context) ([]*Installation, error) {
	return nil, f.err
}

func (f *fakeProvider) GetTree(context.Context, string, string, string) ([]TreeEntry, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.tree, nil
}

func (f *fakeProvider) GetFile(context.Context, string, string, string, string) ([]byte, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.file, nil
}
