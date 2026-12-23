package gitea

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/otal-labs/nexul/internal/gitprovider"
	apperrors "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/repohost"
)

// Hosts opens an attached repository and its host once a delivery about it is recorded.
type Hosts interface {
	gitprovider.RepoMatcher
	// Open is the attachment of the repository with id on the host keyed key and the host's client, ErrNotFound when it was
	// detached or its host disconnected meanwhile.
	Open(ctx context.Context, key string, id int64) (Attachment, *Client, error)
}

// Translator turns a recorded delivery into the events GitHub's become. It runs on the bus after the host has its answer,
// so asking the host is tried again when it fails, and one given up on waits among the failed events.
type Translator struct {
	hosts  Hosts
	events gitprovider.Recorder
}

// NewTranslator wires the translator.
func NewTranslator(hosts Hosts, events gitprovider.Recorder) *Translator {
	return &Translator{hosts: hosts, events: events}
}

// Handle is registered on git.provider_event, whose GitHub deliveries their own receiver has already read.
func (t *Translator) Handle(ctx context.Context, ev eventbus.Event) error {
	var env gitprovider.ProviderEvent
	if err := json.Unmarshal(ev.Payload, &env); err != nil {
		return apperrors.Fatal(fmt.Errorf("read %s: %w", ev.Topic, err))
	}
	if env.Provider != repohost.Connector || env.Repository == nil {
		return nil
	}
	var d delivery
	if err := json.Unmarshal(env.Payload, &d); err != nil {
		return apperrors.Fatal(fmt.Errorf("read a %s delivery: %w", env.EventType, err))
	}
	_, key := repohost.Split(env.Repository.Owner)
	at, _, err := t.open(ctx, key, env.Repository.ID, d)
	if errors.Is(err, apperrors.ErrNotFound) {
		return nil
	}
	if err != nil {
		return retry(err)
	}
	topic, payload := mapEvent(env.EventType, at.Owner, at.Name, d)
	if topic == "" {
		return nil
	}
	receipt := receiptOf(key, env.Repository.ID, env.EventType, env.Payload) + topic
	return retry(t.events.Record(ctx, receipt, eventbus.OutboxEvent{ID: ids.New(), Topic: topic, Payload: payload}))
}

// retry has the bus try a failed call again, whatever it failed with: a token replaced or a host back up answers then.
func retry(err error) error {
	if err == nil {
		return nil
	}
	return apperrors.Retryable(err)
}

// open is the repository under its stored name. A delivery with another name may be a rename, or somebody who reads one
// repository's secret on the host naming another, so the host is asked what the id is called now and only it is followed.
func (t *Translator) open(ctx context.Context, key string, id int64, d delivery) (Attachment, *Client, error) {
	at, host, err := t.hosts.Open(ctx, key, id)
	if err != nil {
		return at, nil, err
	}
	if repohost.Join(d.Repository.Owner.Login, key) == at.Owner && d.Repository.Name == at.Name {
		return at, host, nil
	}
	now, err := host.repoByID(ctx, id)
	if err != nil {
		return at, nil, err
	}
	if now.Owner == at.Owner && now.Name == at.Name {
		return at, host, nil
	}
	if err := t.hosts.MatchDeliveredRepo(ctx, id, now.Owner, now.Name, "", ""); err != nil {
		return at, nil, err
	}
	// The new name may be attached on its own as well, and then this one keeps the name it had.
	return t.hosts.Open(ctx, key, id)
}
