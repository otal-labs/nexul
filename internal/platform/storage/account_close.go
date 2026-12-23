package storage

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/storage/sqlcgen"
	"github.com/otal-labs/nexul/internal/plays"
	"github.com/otal-labs/nexul/internal/workspace"
)

// endWhatActsForAccount ends what would act for a person with no press of theirs: their yeses to running goals' pieces go
// and the notification destinations they set up are switched off (ADR 0569). It runs as an account is disabled or removed,
// and again as it comes back, for one that was closed before this was done, so nothing starts or sends by itself then.
func endWhatActsForAccount(ctx context.Context, tx *sql.Tx, q *sqlcgen.Queries, id string, now time.Time) error {
	var evts []eventbus.OutboxEvent
	goals, err := q.ListGoalsWithYesOf(ctx, id)
	if err != nil {
		return fmt.Errorf("list the goals %s agreed to run: %w", id, err)
	}
	for _, g := range goals {
		evts = append(evts, eventbus.OutboxEvent{ID: ids.New(), Topic: plays.TopicGoalUpdated, Payload: plays.GoalChangedEvent{GoalID: g.GoalID, ProjectID: g.ProjectID, WorkspaceID: g.WorkspaceID}})
	}
	if err := q.DeleteGoalPiecesOfPerson(ctx, id); err != nil {
		return fmt.Errorf("end the goal agreements of %s: %w", id, err)
	}
	if err := q.DeleteGoalOptInsOfPerson(ctx, id); err != nil {
		return fmt.Errorf("end the goal opt-ins of %s: %w", id, err)
	}
	off, err := q.SwitchOffDestinationsOf(ctx, sqlcgen.SwitchOffDestinationsOfParams{UpdatedAt: now.Unix(), OwnerID: id})
	if err != nil {
		return fmt.Errorf("switch off the destinations of %s: %w", id, err)
	}
	for _, d := range off {
		if err := q.SkipPendingNotificationDeliveries(ctx, sqlcgen.SkipPendingNotificationDeliveriesParams{Error: "it was switched off with the account that set it up", DestinationID: d.ID}); err != nil {
			return fmt.Errorf("skip the queue of %s: %w", d.ID, err)
		}
		evts = append(evts, eventbus.OutboxEvent{ID: ids.New(), Topic: workspace.TopicDestinationChanged, Payload: workspace.DestinationChangedEvent{ID: d.ID, WorkspaceID: d.WorkspaceID, OwnerClosed: true}})
	}
	return enqueueAccountEvents(ctx, tx, id, evts)
}
