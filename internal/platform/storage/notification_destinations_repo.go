package storage

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"time"

	"github.com/otal-labs/nexul/internal/platform/crypto"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
	"github.com/otal-labs/nexul/internal/workspace"
)

var _ workspace.DestinationRepo = (*NotificationDestinationsRepo)(nil)

// NotificationDestinationsRepo stores notification destinations, their URL and secret sealed, and their delivery logs.
type NotificationDestinationsRepo struct {
	db     *sql.DB
	w      *Serializer
	q      *sqlcgen.Queries
	encKey []byte
}

func (r *NotificationDestinationsRepo) seal(plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	sealed, err := crypto.Encrypt(r.encKey, []byte(plain))
	if err != nil {
		return "", fmt.Errorf("seal destination secret: %w", err)
	}
	return sealed, nil
}

func (r *NotificationDestinationsRepo) open(sealed, id string) (string, error) {
	if sealed == "" {
		return "", nil
	}
	// Sealed under another auth secret, as after a restore without the old one, it reads as none until it is entered again.
	plain, err := crypto.Decrypt(r.encKey, sealed)
	if err != nil && !errors.Is(err, crypto.ErrDecrypt) {
		return "", fmt.Errorf("open destination secret: %w", err)
	}
	if err != nil {
		warnLost(context.Background(), sealed, "a secret of notification destination "+id)
	}
	return string(plain), nil
}

// CreateDestination inserts d with evts in the same transaction.
func (r *NotificationDestinationsRepo) CreateDestination(ctx context.Context, d *workspace.Destination, evts ...eventbus.OutboxEvent) error {
	sealedURL, err := r.seal(d.URL)
	if err != nil {
		return err
	}
	sealedSecret, err := r.seal(d.Secret)
	if err != nil {
		return err
	}
	events, err := json.Marshal(d.Events)
	if err != nil {
		return fmt.Errorf("encode destination events: %w", err)
	}
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		err := r.q.WithTx(tx).CreateNotificationDestination(ctx, sqlcgen.CreateNotificationDestinationParams{
			ID: d.ID, WorkspaceID: d.WorkspaceID, Name: d.Name, Kind: string(d.Kind), Url: sealedURL, Secret: sealedSecret,
			Events: string(events), ProjectID: d.ProjectID, Enabled: boolToInt(d.Enabled), OwnerID: d.OwnerID,
			CreatedAt: d.CreatedAt.Unix(), UpdatedAt: d.UpdatedAt.Unix(),
		})
		if err != nil {
			return fmt.Errorf("create destination: %w", classifyWriteErr(err))
		}
		return enqueueWorkspaceOutbox(ctx, tx, evts)
	})
}

// UpdateDestination applies change to the stored row in the transaction that saves it with evts, so a switch-off the relay
// made meanwhile is kept; switched off, its queue is skipped.
func (r *NotificationDestinationsRepo) UpdateDestination(ctx context.Context, id string, change func(*workspace.Destination), evts ...eventbus.OutboxEvent) (*workspace.Destination, error) {
	var d *workspace.Destination
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		row, err := q.GetNotificationDestination(ctx, id)
		if err != nil {
			return fmt.Errorf("get destination %s: %w", id, notFoundIfNoRows(err))
		}
		if d, err = r.readDestination(row.NotificationDestination, row.OwnerClosed); err != nil {
			return err
		}
		change(d)
		if err := r.saveDestination(ctx, q, d, row.NotificationDestination); err != nil {
			return err
		}
		return enqueueWorkspaceOutbox(ctx, tx, evts)
	})
	if err != nil {
		return nil, err
	}
	return d, nil
}

// saveDestination saves d over stored; what d has none of could not be read, or was never set, and stays as it is stored.
func (r *NotificationDestinationsRepo) saveDestination(ctx context.Context, q *sqlcgen.Queries, d *workspace.Destination, stored sqlcgen.NotificationDestination) error {
	sealedURL, err := r.seal(d.URL)
	if err != nil {
		return err
	}
	sealedSecret, err := r.seal(d.Secret)
	if err != nil {
		return err
	}
	events, err := json.Marshal(d.Events)
	if err != nil {
		return fmt.Errorf("encode destination events: %w", err)
	}
	if _, err := q.UpdateNotificationDestination(ctx, sqlcgen.UpdateNotificationDestinationParams{
		Name: d.Name, Url: cmp.Or(sealedURL, stored.Url), Secret: cmp.Or(sealedSecret, stored.Secret), Events: string(events), ProjectID: d.ProjectID, Enabled: boolToInt(d.Enabled),
		OwnerID: d.OwnerID, Failures: int64(d.Failures), UpdatedAt: d.UpdatedAt.Unix(), ID: d.ID,
	}); err != nil {
		return fmt.Errorf("update destination %s: %w", d.ID, err)
	}
	if d.Enabled {
		return nil
	}
	if err := q.SkipPendingNotificationDeliveries(ctx, sqlcgen.SkipPendingNotificationDeliveriesParams{Error: "it was switched off", DestinationID: d.ID}); err != nil {
		return fmt.Errorf("skip the queue of %s: %w", d.ID, err)
	}
	return nil
}

// DeleteDestination removes the destination; its queue goes with it by cascade.
func (r *NotificationDestinationsRepo) DeleteDestination(ctx context.Context, id string, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		n, err := r.q.WithTx(tx).DeleteNotificationDestination(ctx, id)
		if err != nil {
			return fmt.Errorf("delete destination %s: %w", id, err)
		}
		if n == 0 {
			return fmt.Errorf("destination %s: %w", id, apperrs.ErrNotFound)
		}
		return enqueueWorkspaceOutbox(ctx, tx, evts)
	})
}

// GetDestination returns ErrNotFound for an unknown id.
func (r *NotificationDestinationsRepo) GetDestination(ctx context.Context, id string) (*workspace.Destination, error) {
	row, err := r.q.GetNotificationDestination(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get destination %s: %w", id, notFoundIfNoRows(err))
	}
	return r.readDestination(row.NotificationDestination, row.OwnerClosed)
}

// ListDestinations reads the workspace's destinations and their last deliveries in two statements.
func (r *NotificationDestinationsRepo) ListDestinations(ctx context.Context, workspaceID string) ([]*workspace.Destination, error) {
	rows, err := r.q.ListNotificationDestinations(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("list destinations of %s: %w", workspaceID, err)
	}
	last, err := r.q.LastNotificationDeliveries(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("last deliveries of %s: %w", workspaceID, err)
	}
	byDestination := make(map[string]*workspace.Delivery, len(last))
	for _, d := range last {
		byDestination[d.DestinationID] = toDestinationDelivery(d)
	}
	out := make([]*workspace.Destination, 0, len(rows))
	for _, row := range rows {
		d, err := r.readDestination(row.NotificationDestination, row.OwnerClosed)
		if err != nil {
			return nil, err
		}
		d.LastDelivery = byDestination[d.ID]
		out = append(out, d)
	}
	return out, nil
}

// DestinationsFor matches the event against each destination's events in SQL.
func (r *NotificationDestinationsRepo) DestinationsFor(ctx context.Context, workspaceID, projectID string, event workspace.AlertEvent) ([]*workspace.Destination, error) {
	quoted, err := json.Marshal(string(event))
	if err != nil {
		return nil, fmt.Errorf("encode event: %w", err)
	}
	rows, err := r.q.ListNotificationDestinationsFor(ctx, sqlcgen.ListNotificationDestinationsForParams{
		WorkspaceID: workspaceID, ProjectID: projectID, QuotedEvent: string(quoted),
	})
	if err != nil {
		return nil, fmt.Errorf("destinations for %s in %s: %w", event, workspaceID, err)
	}
	return r.toDestinations(rows)
}

// Enqueue inserts each row unless its (destination, event key) pair is already there.
func (r *NotificationDestinationsRepo) Enqueue(ctx context.Context, ds []*workspace.Delivery, evts ...eventbus.OutboxEvent) error {
	if len(ds) == 0 {
		return nil
	}
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		for _, d := range ds {
			err := q.EnqueueNotificationDelivery(ctx, sqlcgen.EnqueueNotificationDeliveryParams{
				ID: d.ID, DestinationID: d.DestinationID, EventKey: d.EventKey, Event: string(d.Event), Title: d.Title, Link: d.Link,
				SubjectType: string(d.SubjectType), SubjectID: d.SubjectID, ProjectID: d.ProjectID, Status: string(d.Status),
				Attempts: int64(d.Attempts), NextAttemptAt: d.NextAttemptAt.Unix(), HttpStatus: int64(d.HTTPStatus), Error: d.Error,
				CreatedAt: d.CreatedAt.Unix(),
			})
			if err != nil {
				return fmt.Errorf("queue a send to %s: %w", d.DestinationID, classifyWriteErr(err))
			}
		}
		return enqueueWorkspaceOutbox(ctx, tx, evts)
	})
}

// DueDeliveries reads each destination's head of the queue in one statement.
func (r *NotificationDestinationsRepo) DueDeliveries(ctx context.Context, now time.Time, limit int) ([]*workspace.Delivery, error) {
	rows, err := r.q.DueNotificationDeliveries(ctx, sqlcgen.DueNotificationDeliveriesParams{Now: now.Unix(), Lim: int64(limit)})
	if err != nil {
		return nil, fmt.Errorf("due destination sends: %w", err)
	}
	return toDestinationDeliveries(rows), nil
}

// NextAttempt is when the earliest send DueDeliveries would read comes due, false when none waits.
func (r *NotificationDestinationsRepo) NextAttempt(ctx context.Context) (time.Time, bool, error) {
	v, err := r.q.NextNotificationDeliveryAttempt(ctx)
	return nextAt(v, err, "next destination send")
}

// RecordAttempt saves the send's outcome and the destination's count of sends given up, in one transaction.
func (r *NotificationDestinationsRepo) RecordAttempt(ctx context.Context, d *workspace.Delivery, failures int, switchOff bool, evts ...eventbus.OutboxEvent) error {
	return r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		q := r.q.WithTx(tx)
		n, err := q.UpdateNotificationDelivery(ctx, sqlcgen.UpdateNotificationDeliveryParams{
			Status: string(d.Status), Attempts: int64(d.Attempts), NextAttemptAt: d.NextAttemptAt.Unix(), HttpStatus: int64(d.HTTPStatus),
			Error: d.Error, ID: d.ID,
		})
		if err != nil {
			return fmt.Errorf("record a send to %s: %w", d.DestinationID, err)
		}
		if n == 0 {
			return nil // no longer pending: a switch-off or a delete got there first
		}
		err = q.SetNotificationDestinationFailures(ctx, sqlcgen.SetNotificationDestinationFailuresParams{Failures: int64(failures), Enabled: boolToInt(!switchOff), ID: d.DestinationID})
		if err != nil {
			return fmt.Errorf("count the failures of %s: %w", d.DestinationID, err)
		}
		if switchOff {
			reason := fmt.Sprintf("it was switched off after %d sends failed in a row", workspace.DisableAfter)
			if err := q.SkipPendingNotificationDeliveries(ctx, sqlcgen.SkipPendingNotificationDeliveriesParams{Error: reason, DestinationID: d.DestinationID}); err != nil {
				return fmt.Errorf("skip the queue of %s: %w", d.DestinationID, err)
			}
		}
		return enqueueWorkspaceOutbox(ctx, tx, evts)
	})
}

// Deliveries is the destination's newest sends, newest first.
func (r *NotificationDestinationsRepo) Deliveries(ctx context.Context, destinationID string) ([]*workspace.Delivery, error) {
	rows, err := r.q.ListNotificationDeliveries(ctx, sqlcgen.ListNotificationDeliveriesParams{DestinationID: destinationID, Limit: workspace.DeliveryLogSize})
	if err != nil {
		return nil, fmt.Errorf("deliveries of %s: %w", destinationID, err)
	}
	return toDestinationDeliveries(rows), nil
}

// DeleteFinishedBefore drops every finished row older than cutoff.
func (r *NotificationDestinationsRepo) DeleteFinishedBefore(ctx context.Context, cutoff time.Time) (int64, error) {
	var n int64
	err := r.w.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		var err error
		n, err = r.q.WithTx(tx).DeleteFinishedNotificationDeliveries(ctx, cutoff.Unix())
		return err
	})
	if err != nil {
		return 0, fmt.Errorf("delete finished destination sends: %w", err)
	}
	return n, nil
}

func (r *NotificationDestinationsRepo) toDestinations(rows []sqlcgen.NotificationDestination) ([]*workspace.Destination, error) {
	out := make([]*workspace.Destination, 0, len(rows))
	for _, row := range rows {
		d, err := r.toDestination(row)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, nil
}

// readDestination is toDestination with its owner's account read: a closed one's destination is off whatever its row says,
// so one whose owner was disabled before that switched it off sends nothing either.
func (r *NotificationDestinationsRepo) readDestination(row sqlcgen.NotificationDestination, ownerClosed int64) (*workspace.Destination, error) {
	d, err := r.toDestination(row)
	if err != nil {
		return nil, err
	}
	d.OwnerClosed = ownerClosed != 0
	d.Enabled = d.Enabled && !d.OwnerClosed
	return d, nil
}

// DestinationsOf is the destinations switched on that ownerID set up, in the workspaces in use.
func (r *NotificationDestinationsRepo) DestinationsOf(ctx context.Context, ownerID string) ([]workspace.OwnedDestination, error) {
	rows, err := r.q.ListDestinationsOfOwner(ctx, ownerID)
	if err != nil {
		return nil, fmt.Errorf("list the destinations of %s: %w", ownerID, err)
	}
	out := make([]workspace.OwnedDestination, 0, len(rows))
	for _, row := range rows {
		out = append(out, workspace.OwnedDestination(row))
	}
	return out, nil
}

func (r *NotificationDestinationsRepo) toDestination(row sqlcgen.NotificationDestination) (*workspace.Destination, error) {
	plainURL, err := r.open(row.Url, row.ID)
	if err != nil {
		return nil, err
	}
	secret, err := r.open(row.Secret, row.ID)
	if err != nil {
		return nil, err
	}
	var events []workspace.AlertEvent
	if err := json.Unmarshal([]byte(row.Events), &events); err != nil {
		return nil, fmt.Errorf("decode events of destination %s: %w", row.ID, err)
	}
	host := ""
	if u, err := url.Parse(plainURL); err == nil {
		host = u.Hostname()
	}
	return &workspace.Destination{
		ID: row.ID, WorkspaceID: row.WorkspaceID, Name: row.Name, Kind: workspace.DestinationKind(row.Kind), URL: plainURL,
		Secret: secret, URLHost: host, Events: events, ProjectID: row.ProjectID, Enabled: row.Enabled != 0, OwnerID: row.OwnerID,
		Failures:  int(row.Failures),
		CreatedAt: time.Unix(row.CreatedAt, 0).UTC(), UpdatedAt: time.Unix(row.UpdatedAt, 0).UTC(),
	}, nil
}

func toDestinationDeliveries(rows []sqlcgen.NotificationDelivery) []*workspace.Delivery {
	out := make([]*workspace.Delivery, 0, len(rows))
	for _, row := range rows {
		out = append(out, toDestinationDelivery(row))
	}
	return out
}

func toDestinationDelivery(row sqlcgen.NotificationDelivery) *workspace.Delivery {
	return &workspace.Delivery{
		ID: row.ID, DestinationID: row.DestinationID, EventKey: row.EventKey, Event: workspace.AlertEvent(row.Event), Title: row.Title,
		Link: row.Link, SubjectType: workspace.SubjectType(row.SubjectType), SubjectID: row.SubjectID, ProjectID: row.ProjectID,
		Status: workspace.DeliveryStatus(row.Status), Attempts: int(row.Attempts), NextAttemptAt: time.Unix(row.NextAttemptAt, 0).UTC(),
		HTTPStatus: int(row.HttpStatus), Error: row.Error, CreatedAt: time.Unix(row.CreatedAt, 0).UTC(),
	}
}
