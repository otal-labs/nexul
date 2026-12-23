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
// back if the publish fails, so a replay that fails again can dead-letter it anew. One whose row is lost is refused.
// evts are written with the change.
func Replay(ctx context.Context, store Storer, p Publisher, id string, evts ...eventbus.OutboxEvent) error {
	dl, err := store.Get(ctx, id)
	if err != nil {
		return err
	}
	requeued, err := store.Requeue(ctx, id, evts...)
	if err != nil {
		return fmt.Errorf("replay %s: %w", id, err)
	}
	if requeued {
		return nil
	}
	if err := rowLost(dl); err != nil {
		return err
	}
	if err := store.Delete(ctx, id, evts...); err != nil {
		return fmt.Errorf("replay delete %s: %w", id, err)
	}
	if err := p.PublishWithID(ctx, dl.ID, dl.Topic, json.RawMessage(dl.Payload)); err != nil {
		return errors.Join(fmt.Errorf("replay %s: %w", id, err), store.Put(ctx, *dl))
	}
	return nil
}

// rowLost refuses an event that has no outbox row but had one, or was held to fewer tools: what it sets off would run with
// none of the asks the person chose, and its handlers that finished would run again. One without a row of its own is
// refused past LogRetention, when its receipts are gone.
func rowLost(dl *DeadLetter) error {
	if strings.HasSuffix(dl.Error, UnloggedNote) && time.Since(eventTime(dl)) <= eventbus.LogRetention {
		return nil
	}
	return fmt.Errorf("%w: event %s can't be replayed: it is not in the event log, which alone says what it was held to and which handlers finished it. "+
		"The log keeps an event for 45 days, and one that failed for up to 180", apperrs.ErrConflict, dl.ID)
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
