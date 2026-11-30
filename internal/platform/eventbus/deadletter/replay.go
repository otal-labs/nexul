package deadletter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
)

// Publisher republishes a stored payload back onto the bus. The bus satisfies
// this with Publish and PublishWithID.
type Publisher interface {
	Publish(ctx context.Context, topic string, payload any) error
	PublishWithID(ctx context.Context, id, topic string, payload any) error
}

// Replay republishes a dead letter under its original ID/topic. An event that came through the outbox goes back
// through it, in the transaction that deletes the dead letter; any other event is deleted, then published, and put
// back if the publish fails, so a replay that fails again can dead-letter it anew.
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
	if err := store.Delete(ctx, id); err != nil {
		return fmt.Errorf("replay delete %s: %w", id, err)
	}
	if err := p.PublishWithID(ctx, dl.ID, dl.Topic, json.RawMessage(dl.Payload)); err != nil {
		return errors.Join(fmt.Errorf("replay %s: %w", id, err), store.Put(ctx, *dl))
	}
	return nil
}
