package deadletter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

// Publisher republishes a stored payload back onto the bus. The bus satisfies
// this with Publish and PublishWithID.
type Publisher interface {
	Publish(ctx context.Context, topic string, payload any) error
	PublishWithID(ctx context.Context, id, topic string, payload any) error
}

// Replay republishes a dead letter under its original ID/topic. An event that came through the outbox goes back
// through it, in the transaction that deletes the dead letter; any other event is deleted, then published, and put
// back if the publish fails, so a replay that fails again can dead-letter it anew. One whose hold is lost is refused.
func Replay(ctx context.Context, store Storer, p Publisher, id string) error {
	dl, err := store.Get(ctx, id)
	if err != nil {
		return err
	}
	requeued, err := store.Requeue(ctx, id)
	if err != nil {
		return fmt.Errorf("replay %s: %w", id, err)
	}
	if requeued {
		return nil
	}
	if err := holdLost(dl); err != nil {
		return err
	}
	if err := store.Delete(ctx, id); err != nil {
		return fmt.Errorf("replay delete %s: %w", id, err)
	}
	if err := p.PublishWithID(ctx, dl.ID, dl.Topic, json.RawMessage(dl.Payload)); err != nil {
		return errors.Join(fmt.Errorf("replay %s: %w", id, err), store.Put(ctx, *dl))
	}
	return nil
}

// holdLost refuses an event with no outbox row when it was held to fewer tools, or may have been: what it sets off would
// run with none of the asks the person chose. An event older than LogRetention may have had a row that was purged.
func holdLost(dl *DeadLetter) error {
	if strings.HasSuffix(dl.Error, HeldNote) {
		return fmt.Errorf("%w: event %s was set off by a call or run held to fewer tools, and is not in the event log, so a replay would lift that", apperrs.ErrConflict, dl.ID)
	}
	if time.Since(eventTime(dl)) > eventbus.LogRetention {
		return fmt.Errorf("%w: event %s is no longer in the event log, which keeps a failed event for 180 days, so what it was held to and which handlers finished it are not known", apperrs.ErrConflict, dl.ID)
	}
	return nil
}

// eventTime is when the event happened: the time in its id, since a replay that fails again writes a young dead letter for
// an old event.
func eventTime(dl *DeadLetter) time.Time {
	id, err := uuid.Parse(dl.ID)
	if err != nil || id.Version() != 7 {
		return dl.CreatedAt
	}
	at := time.Unix(id.Time().UnixTime())
	if at.After(dl.CreatedAt) {
		return dl.CreatedAt
	}
	return at
}
