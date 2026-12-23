package deadletter

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/platform/auditnote"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// Store is Storer with what listing by page and deleting many take.
type Store interface {
	Storer
	Count(ctx context.Context) (int, error)
	// Discard deletes what sel names for good and returns the topic of each, writing evt of them when there were any.
	Discard(ctx context.Context, sel Selection, evt func(topics []string) eventbus.OutboxEvent) ([]string, error)
}

// Gate is the instance-level permission check (ADR 0087): the caller holds the action in any workspace.
type Gate interface {
	RequireAnywhere(ctx context.Context, action permissions.Action) error
}

// Owners says whether a person holds the instance's Owner role.
type Owners interface {
	IsInstanceOwner(ctx context.Context, userID string) (bool, error)
}

// Entry is a failed event as its reader is shown it: the payload as JSON, cut to its ids when they may not read what it
// is about.
type Entry struct {
	ID        string          `json:"id"`
	Topic     string          `json:"topic"`
	Payload   json.RawMessage `json:"payload"`
	Withheld  string          `json:"withheld,omitempty"`
	Error     string          `json:"error"`
	Attempts  int             `json:"attempts"`
	CreatedAt time.Time       `json:"created_at"`
	// AutomationID is the one automation that skipped the event, the only one a replay hands it to.
	AutomationID string `json:"automation_id,omitempty"`
}

// Service lists, replays and deletes failed events. They take instance:read and instance:write, which say nothing about
// what an event holds, a private message for one, so reads decides whose payload is shown.
type Service struct {
	store  Store
	pub    Publisher
	gate   Gate
	owners Owners
	reads  eventbus.PayloadReader
}

// NewService wires the failed events' use-cases; without owners nobody may delete.
func NewService(store Store, pub Publisher, gate Gate, owners Owners, reads eventbus.PayloadReader) *Service {
	return &Service{store: store, pub: pub, gate: gate, owners: owners, reads: reads}
}

// TopicChanged is failed events replayed or deleted by a person, for the pages that list them.
const TopicChanged = "instance.failed_events_changed"

// Topics declares each topic with its payload.
func Topics() []eventbus.Topic {
	return []eventbus.Topic{{Name: TopicChanged, Payload: ChangedEvent{}}}
}

// ChangedEvent says what became of how many failed events, and of which kinds.
type ChangedEvent struct {
	Change  string   `json:"change" enum:"replayed,deleted"`
	Count   int      `json:"count"`
	Topics  []string `json:"topics" jsonschema:"The kinds of events they were."`
	ActorID string   `json:"actor_id,omitempty"`
}

func changed(ctx context.Context, change string, topics []string) eventbus.OutboxEvent {
	actor, _ := identity.ActorFromCtx(ctx)
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicChanged, Payload: ChangedEvent{Change: change, Count: len(topics), Topics: kinds(topics), ActorID: actor.ID}}
}

func kinds(topics []string) []string {
	return slices.Compact(slices.Sorted(slices.Values(topics)))
}

// List returns one page, newest first, and how many there are.
func (s *Service) List(ctx context.Context, w paging.Window) ([]Entry, int, error) {
	if err := s.gate.RequireAnywhere(ctx, permissions.InstanceRead); err != nil {
		return nil, 0, err
	}
	letters, err := s.store.List(ctx, w.Limit, w.Offset)
	if err != nil {
		return nil, 0, err
	}
	total, err := s.store.Count(ctx)
	if err != nil {
		return nil, 0, err
	}
	return shape(ctx, letters, s.reads.For(ctx)), total, nil
}

// Replay sends one event again: to every handler that did not finish it, or to the automation that skipped it.
func (s *Service) Replay(ctx context.Context, id string) error {
	if err := s.gate.RequireAnywhere(ctx, permissions.InstanceWrite); err != nil {
		return err
	}
	dl, err := s.store.Get(ctx, id)
	if err != nil {
		return err
	}
	return Replay(ctx, s.store, s.pub, id, changed(ctx, "replayed", []string{dl.Topic}))
}

var errDeleteOnOwnDevice = fmt.Errorf("%w: delete failed events in the web app, signed in as yourself; a token, an agent's sign-in or viewing as someone can't", apperrs.ErrForbidden)

// maxSelected is how many entries one delete may name; Through takes any number.
const maxSelected = 100

// Delete removes what sel names for good, and leaves how many and which kinds on the request's audit row. It is the
// Owner's own act: a deleted event is the last trace of work that was never done.
func (s *Service) Delete(own identity.OwnDevice, sel Selection) (int, error) {
	ctx := own.Context()
	actor, _ := identity.ActorFromCtx(ctx)
	owner := false
	if s.owners != nil {
		var err error
		if owner, err = s.owners.IsInstanceOwner(ctx, actor.ID); err != nil {
			return 0, fmt.Errorf("check the Owner: %w", err)
		}
	}
	if !owner {
		return 0, fmt.Errorf("%w: only the Owner deletes failed events", apperrs.ErrForbidden)
	}
	if (len(sel.IDs) == 0) == (sel.Through == "") || len(sel.IDs) > maxSelected {
		return 0, fmt.Errorf("%w: name 1 to %d failed events by id, or the newest of the ones to delete with through", apperrs.ErrInvalid, maxSelected)
	}
	topics, err := s.store.Discard(ctx, sel, func(topics []string) eventbus.OutboxEvent { return changed(ctx, "deleted", topics) })
	if err != nil {
		return 0, err
	}
	if len(topics) == 0 {
		return 0, fmt.Errorf("%w: those failed events were replayed or deleted meanwhile", apperrs.ErrNotFound)
	}
	auditnote.Did(ctx, fmt.Sprintf("deleted %d failed event(s): %s", len(topics), strings.Join(kinds(topics), ", ")))
	return len(topics), nil
}

// shape renders payloads as JSON, falling back to a JSON string for a payload that is not JSON, and cuts one the caller
// may not read to its ids.
func shape(ctx context.Context, letters []DeadLetter, reads eventbus.PayloadRead) []Entry {
	out := make([]Entry, 0, len(letters))
	for _, dl := range letters {
		payload := json.RawMessage(dl.Payload)
		if !json.Valid(payload) {
			payload, _ = json.Marshal(string(dl.Payload)) //nolint:errcheck // marshalling a string cannot fail
		}
		seen, withheld, err := eventbus.Withhold(reads, dl.Topic, payload)
		if err != nil {
			logging.FromCtx(ctx).Warn("a dead letter's payload is withheld: the caller's access could not be read", "id", cmp.Or(dl.EventID, dl.ID), "topic", dl.Topic, "error", err)
		}
		out = append(out, Entry{
			ID: dl.ID, Topic: dl.Topic, Payload: seen, Withheld: withheld, Error: dl.Error, Attempts: dl.Attempts, CreatedAt: dl.CreatedAt, AutomationID: dl.AutomationID,
		})
	}
	return out
}
