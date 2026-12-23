package storage

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

// TestEpisodesRepo_ReadsEachSourceOnItsIndexAndAcknowledgesOnce reads one row of every source an episode's timeline
// lists, one statement each and each on its index, since this database keeps no fresh statistics; then acknowledges
// the open outage once, holds a second press, and withdraws it.
func TestEpisodesRepo_ReadsEachSourceOnItsIndexAndAcknowledgesOnce(t *testing.T) {
	s, st := newCountedStore(t)
	ctx := t.Context()
	_, err := s.db.ExecContext(ctx, `
INSERT INTO users (id, login, created_at, updated_at) VALUES ('alice', 'alice', 1, 1);
INSERT INTO stacks (id, project_id, name, slug, machine, strategy, created_at, updated_at) VALUES ('s-1', 'project-general', 'shop', 'shop', 'm1', 'compose', 1, 1);
INSERT INTO service_outages (id, stack_id, service, container, started_at) VALUES ('o-1', 's-1', 'api', 'c', 100);
INSERT INTO deploys (id, stack_id, service, target, image, status, strategy, created_at, updated_at) VALUES ('d-1', 's-1', 'shop', '', '', 'failed', 'compose', 110, 111);
INSERT INTO tickets (id, project_id, title, status, number, created_at, updated_at) VALUES ('t-1', 'project-general', 'api crashed', 'open', 3, 101, 101);
INSERT INTO stack_crash_tickets (stack_id, subject, ticket_id) VALUES ('s-1', 'api', 't-1');
INSERT INTO conversations (id, workspace_id, kind, ticket_id, created_by, created_at, updated_at) VALUES ('c-1', 'workspace-default', 'ticket_thread', 't-1', 'alice', 1, 1);
INSERT INTO messages (id, conversation_id, author_id, body, created_at, updated_at) VALUES ('m-1', 'c-1', 'alice', 'On it.', 120, 120);
INSERT INTO play_trails (id, workspace_id, play_id, play_label, target_type, target_id, project_id, starter_id, via, state, started_at) VALUES ('tr-1', 'workspace-default', 'p', 'Investigate', 'stack', 's-1', 'project-general', 'alice', 'auto', 'done', 130);
INSERT INTO error_groups (id, stack_id, fingerprint, title, first_seen, last_seen, noted_at) VALUES ('g-1', 's-1', 'fp', 'KeyError', 140, 140, 140);
INSERT INTO notification_destinations (id, workspace_id, name, kind, url, owner_id, created_at, updated_at) VALUES ('dest-1', 'workspace-default', 'Ops', 'slack', 'https://hooks.example.com/x', 'alice', 1, 1);
INSERT INTO notification_deliveries (id, destination_id, event_key, event, title, subject_type, subject_id, status, next_attempt_at, created_at) VALUES ('n-1', 'dest-1', 'k', 'service_down', 't', 'stack', 's-1', 'sent', 0, 150);
INSERT INTO memory_proposals (id, workspace_id, project_id, ticket_id, title, body, proposed_by, proposed_at, expires_at) VALUES ('l-1', 'workspace-default', 'project-general', 't-1', 'Lesson', 'b', 'alice', 160, 9999999999);`)
	require.NoError(t, err)

	ticket, err := s.Episodes.CrashTicket(ctx, "s-1", "api")
	require.NoError(t, err)
	assert.Equal(t, deploy.EpisodeTicket{ID: "t-1", ProjectID: "project-general", Key: ticket.Key, Title: "api crashed", CreatedAt: time.Unix(101, 0).UTC()}, *ticket)
	_, err = s.Episodes.CrashTicket(ctx, "s-1", "worker")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	lesson, project, err := s.Episodes.Lesson(ctx, "t-1")
	require.NoError(t, err)
	assert.Equal(t, []string{"l-1", "project-general"}, []string{lesson.ID, project})

	st.Reset()
	lines, err := s.Episodes.Lines(ctx, deploy.EpisodeQuery{StackID: "s-1", Stack: true, Deploys: true, TicketID: "t-1", SendsWorkspace: "workspace-default",
		Since: time.Unix(100, 0), Until: time.Unix(200, 0), BeforeKey: "~", Limit: 51})
	require.NoError(t, err)
	assert.Equal(t, int64(5), st.Count(), "one statement per source")
	got := map[string]string{}
	for _, l := range lines {
		got[l.Kind] = l.ID
	}
	assert.Equal(t, map[string]string{deploy.LineDeploy: "d-1", deploy.LineRun: "tr-1", deploy.LineError: "g-1", deploy.LineComment: "m-1", deploy.LineSent: "n-1"}, got)

	wants := map[string]string{
		"FROM deploys": "idx_deploys_stack_created", "FROM play_trails": "idx_play_trails_target", "FROM messages": "idx_messages_live",
		"FROM error_groups": "idx_error_groups_stack_seen", "notification_deliveries": "idx_notification_deliveries_destination",
	}
	for _, call := range st.Calls() {
		for marker, index := range wants {
			if strings.Contains(call.Text, marker) {
				assert.Contains(t, queryPlan(t, s.db, call.Text, call.Args...), index, marker)
				delete(wants, marker)
			}
		}
	}
	assert.Empty(t, wants, "every list source was read and explained")

	ep, err := s.Episodes.Get(ctx, "o-1")
	require.NoError(t, err)
	evt := eventbus.OutboxEvent{ID: "e-1", Topic: deploy.TopicEpisodeAcknowledged, Payload: map[string]string{}}
	at := time.Unix(1000, 0)
	changed, err := s.Episodes.Acknowledge(ctx, ep, "alice", at, at.Add(-deploy.AckSilence), evt)
	require.NoError(t, err)
	assert.True(t, changed)
	evt.ID = "e-2"
	changed, err = s.Episodes.Acknowledge(ctx, ep, "bob", at.Add(time.Minute), at.Add(time.Minute-deploy.AckSilence), evt)
	require.NoError(t, err)
	assert.False(t, changed, "a live acknowledgement holds a second press")
	ep, err = s.Episodes.Get(ctx, "o-1")
	require.NoError(t, err)
	assert.Equal(t, "alice", ep.Acknowledged.By)
	evt.ID = "e-3"
	changed, err = s.Episodes.Unacknowledge(ctx, ep, evt)
	require.NoError(t, err)
	assert.True(t, changed)
	ep, err = s.Episodes.Get(ctx, "o-1")
	require.NoError(t, err)
	assert.Nil(t, ep.Acknowledged)
	_, err = s.Episodes.Get(ctx, "nope")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
}
