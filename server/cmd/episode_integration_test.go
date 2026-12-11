package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/plays"
	"github.com/otal-labs/nexul/internal/workspace"
)

// episodeCase is an outage of the fixture's stack that ended ten minutes ago, with one record of every source an
// episode's timeline reads.
type episodeCase struct {
	f        permFixture
	db       *sql.DB
	outage   string
	ticketID string
	start    time.Time
}

func newEpisodeCase(t *testing.T, f permFixture, db *sql.DB) episodeCase {
	t.Helper()
	ctx := t.Context()
	d := f.svc.deploySvc
	f.svc.playsRunner = plays.NewRunner(plays.RunnerConfig{Plays: f.store.Plays, Trails: f.store.PlayTrails, Perm: f.svc.accessSvc})
	start := time.Now().UTC().Add(-20 * time.Minute).Truncate(time.Second)
	c := episodeCase{f: f, db: db, outage: "outage-1", start: start}
	require.NoError(t, f.store.Outages.Open(ctx, &deploy.Outage{ID: c.outage, StackID: f.stack, Service: "web", Container: "web", StartedAt: start, ExitCode: 137, OOM: true}))
	require.NoError(t, f.store.Outages.Close(ctx, c.outage, start.Add(10*time.Minute)))
	require.NoError(t, f.store.Deploys.Create(ctx, &deploy.Deploy{ID: "d-before", StackID: f.stack, Service: "web", Status: deploy.StatusHealthy, Ref: "main", Commit: "abc1234",
		CreatedAt: start.Add(-2 * time.Hour), UpdatedAt: start.Add(-time.Hour)}))
	require.NoError(t, f.store.Deploys.Create(ctx, &deploy.Deploy{ID: "d-fix", StackID: f.stack, Service: "web", Status: deploy.StatusFailed, Ref: "fix", CreatedAt: start.Add(5 * time.Minute), UpdatedAt: start.Add(6 * time.Minute)}))

	switchCrashTickets(t, f, f.stack, true)
	stack, err := d.GetStack(as(uOwner), f.stack)
	require.NoError(t, err)
	c.ticketID, err = d.FileOrComment(ctx, stack, "web", "web crashed", "It went down.", "")
	require.NoError(t, err)
	_, err = d.FileOrComment(ctx, stack, "web", "web crashed", "", "web crashed again.")
	require.NoError(t, err)

	at := func(m int) int64 { return start.Add(time.Duration(m) * time.Minute).Unix() }
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO play_trails (id, workspace_id, play_id, play_label, target_type, target_id, project_id, starter_id, via, state, started_at)
			VALUES ('trail-1', 'workspace-default', 'play-1', 'Investigate a crash', 'stack', ?, 'project-general', ?, 'auto', 'done', ?)`, []any{f.stack, uOwner, at(2)}},
		{`INSERT INTO error_groups (id, stack_id, fingerprint, title, culprit, first_seen, last_seen, noted_at)
			VALUES ('group-1', ?, 'fp', 'KeyError: user', 'app.py in login', ?, ?, ?)`, []any{f.stack, at(3), at(4), at(4)}},
		{`INSERT INTO notification_destinations (id, workspace_id, name, kind, url, owner_id, created_at, updated_at)
			VALUES ('dest-1', 'workspace-default', 'Ops room', 'slack', 'https://hooks.example.com/secret-path', ?, 1, 1)`, []any{uOwner}},
		{`INSERT INTO notification_deliveries (id, destination_id, event_key, event, title, subject_type, subject_id, project_id, status, next_attempt_at, created_at)
			VALUES ('send-1', 'dest-1', 'k1', 'service_down', 'web crashed on web', 'stack', ?, 'project-general', 'sent', 0, ?)`, []any{f.stack, at(1)}},
		{`INSERT INTO memory_proposals (id, workspace_id, project_id, ticket_id, title, body, proposed_by, proposed_at, expires_at)
			VALUES ('lesson-1', 'workspace-default', 'project-general', ?, 'Raise the memory limit', 'Give web 1 GB.', ?, ?, ?)`, []any{c.ticketID, uOwner, at(8), at(60 * 24 * 30)}},
	} {
		_, err := db.ExecContext(ctx, q.sql, q.args...)
		require.NoError(t, err)
	}
	return c
}

// read is one timeline page as userID, by kind of line.
func (c episodeCase) read(t *testing.T, userID, before string) (*deploy.EpisodeTimeline, []string, error) {
	t.Helper()
	tl, err := c.f.svc.deploySvc.EpisodeTimeline(signedIn(userID), c.f.stack, c.outage, before)
	if err != nil {
		return nil, nil, err
	}
	var kinds []string
	for _, l := range tl.Lines {
		if !slices.Contains(kinds, l.Kind) {
			kinds = append(kinds, l.Kind)
		}
	}
	slices.Sort(kinds)
	return tl, kinds, nil
}

// TestEpisodeTimeline_EachSourceShowsOnlyToWhoeverCanOpenIt walks one outage as people who may open different parts
// of it: every line comes from a source its reader may open, and someone who may open none gets not found.
func TestEpisodeTimeline_EachSourceShowsOnlyToWhoeverCanOpenIt(t *testing.T) {
	t.Parallel()
	f, _, db := newCountedFixtureDB(t)
	c := newEpisodeCase(t, f, db)

	for _, tc := range []struct{ name, as, stack, episode, before, want string }{
		{"someone outside the workspace", uOutsider, f.stack, c.outage, "", notFound},
		{"a member who may open neither the stack nor its tickets", uPlain, f.stack, c.outage, "", notFound},
		{"an episode named under another stack", uOwner, f.infra, c.outage, "", notFound},
		{"no such episode", uOwner, f.stack, "outage-nope", "", notFound},
		{"a cursor that is not one", uOwner, f.stack, c.outage, "yesterday", invalid},
	} {
		_, err := f.svc.deploySvc.EpisodeTimeline(as(tc.as), tc.stack, tc.episode, tc.before)
		assert.Equal(t, tc.want, outcome(err), tc.name)
	}

	all := []string{deploy.LineComment, deploy.LineDeploy, deploy.LineError, deploy.LineLesson, deploy.LineOpened, deploy.LineRecovered, deploy.LineRun, deploy.LineSent, deploy.LineSuspect, deploy.LineTicket}
	tl, kinds, err := c.read(t, uOwner, "")
	require.NoError(t, err)
	assert.Equal(t, all, kinds, "the owner opens every source")
	assert.False(t, tl.Partial)
	require.NotNil(t, tl.Ticket)
	assert.Equal(t, c.ticketID, tl.Ticket.ID)
	require.NotNil(t, tl.Suspect)
	assert.Equal(t, "d-before", tl.Suspect.ID, "the last deploy live before the outage began")
	raw, err := json.Marshal(tl)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), "hooks.example.com", "a send never names where it went")
	assert.NotContains(t, string(raw), "Ops room")
	for i := 1; i < len(tl.Lines); i++ {
		assert.False(t, tl.Lines[i].At.After(tl.Lines[i-1].At), "newest first")
	}

	tl, kinds, err = c.read(t, uReader, "")
	require.NoError(t, err)
	assert.Equal(t, []string{deploy.LineComment, deploy.LineDeploy, deploy.LineError, deploy.LineOpened, deploy.LineRecovered, deploy.LineSuspect, deploy.LineTicket}, kinds,
		"a reader of the stack and its tickets, with no plays:read, destinations:read or memories:write")
	assert.True(t, tl.Partial, "a run they can't read is left out, and the page says part is hidden")

	tl, kinds, err = c.read(t, uWriter, "")
	require.NoError(t, err)
	assert.Equal(t, []string{deploy.LineComment, deploy.LineOpened, deploy.LineRecovered, deploy.LineTicket}, kinds, "tickets:read alone: the ticket's side of it")
	assert.Nil(t, tl.Suspect)
	assert.True(t, tl.Partial)

	agent, err := f.svc.deploySvc.EpisodeTimeline(as(uOwner), f.stack, c.outage, "")
	require.NoError(t, err)
	assert.False(t, slices.ContainsFunc(agent.Lines, func(l deploy.EpisodeLine) bool { return l.Kind == deploy.LineLesson }),
		"no agent reads a memory proposal until a person accepts it, so a token's read leaves the lesson out")

	// A crash ticket moved to a project the reader can't open goes with it: neither it nor its thread shows here.
	now := time.Now()
	require.NoError(t, f.store.Projects.Create(t.Context(), &workspace.Project{ID: "project-ops", Name: "Ops", Prefix: "OPS", WorkspaceID: wsDefault, CreatedAt: now, UpdatedAt: now}))
	_, err = db.ExecContext(t.Context(), `UPDATE tickets SET project_id = 'project-ops' WHERE id = ?`, c.ticketID)
	require.NoError(t, err)
	_, err = f.svc.ticketsSvc.Get(as(uReader), c.ticketID)
	require.Equal(t, notFound, outcome(err), "the ticket domain refuses the reader")
	tl, kinds, err = c.read(t, uReader, "")
	require.NoError(t, err)
	assert.Nil(t, tl.Ticket)
	assert.NotContains(t, kinds, deploy.LineTicket)
	assert.NotContains(t, kinds, deploy.LineComment)
	assert.True(t, tl.Partial)
	tl, _, err = c.read(t, uOwner, "")
	require.NoError(t, err)
	assert.NotNil(t, tl.Ticket, "the owner still opens it where it went")

	earlier := c.start.Add(-4 * time.Hour)
	require.NoError(t, f.store.Outages.Open(t.Context(), &deploy.Outage{ID: "outage-0", StackID: f.stack, Service: "web", Container: "web", StartedAt: earlier, ExitCode: 1}))
	require.NoError(t, f.store.Outages.Close(t.Context(), "outage-0", earlier.Add(5*time.Minute)))
	old, err := f.svc.deploySvc.EpisodeTimeline(as(uOwner), f.stack, "outage-0", "")
	require.NoError(t, err)
	assert.Nil(t, old.Ticket, "a ticket filed after an earlier outage was over belongs to a later one")
	_, err = f.svc.deploySvc.EpisodeTimeline(as(uWriter), f.stack, "outage-0", "")
	assert.Equal(t, notFound, outcome(err))

	_, err = db.ExecContext(t.Context(), `DELETE FROM tickets WHERE id = ?`, c.ticketID)
	require.NoError(t, err)
	_, err = f.svc.deploySvc.EpisodeTimeline(as(uWriter), f.stack, c.outage, "")
	assert.Equal(t, notFound, outcome(err), "with the ticket deleted, nothing is left that they may open")
	tl, _, err = c.read(t, uOwner, "")
	require.NoError(t, err)
	assert.Nil(t, tl.Ticket, "a deleted ticket leaves the rest of the episode")
}

// TestEpisodeTimeline_PagesCostTheSameStatementsAtAnyLengthAndUseTheirIndexes holds the read to a fixed number of
// statements however long the episode ran, walks every page once, and pins each source's query to its index, since
// this database never refreshes its statistics.
func TestEpisodeTimeline_PagesCostTheSameStatementsAtAnyLengthAndUseTheirIndexes(t *testing.T) {
	t.Parallel()
	f, st, db := newCountedFixtureDB(t)
	c := newEpisodeCase(t, f, db)

	st.Reset()
	first, _, err := c.read(t, uOwner, "")
	require.NoError(t, err)
	short := st.Count()
	assert.Empty(t, first.Before, "one page holds a short episode")

	var thread string
	require.NoError(t, db.QueryRowContext(t.Context(), `SELECT id FROM conversations WHERE ticket_id = ?`, c.ticketID).Scan(&thread))
	for i := range 130 {
		_, err := db.ExecContext(t.Context(), `INSERT INTO messages (id, conversation_id, author_id, body, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
			fmt.Sprintf("m-%03d", i), thread, uOwner, fmt.Sprintf("note %d", i), c.start.Unix()+int64(i), c.start.Unix()+int64(i))
		require.NoError(t, err)
	}

	st.Reset()
	page, _, err := c.read(t, uOwner, "")
	require.NoError(t, err)
	assert.Equal(t, short, st.Count(), "130 more comments cost no statement more")
	calls := st.Calls()
	require.Len(t, page.Lines, 50)
	require.NotEmpty(t, page.Before)

	seen := map[string]bool{}
	pages := 0
	for {
		for _, l := range page.Lines {
			key := l.Kind + "/" + l.ID
			assert.False(t, seen[key], "a line shows on one page only: %s", key)
			seen[key] = true
		}
		pages++
		if page.Before == "" {
			break
		}
		page, _, err = c.read(t, uOwner, page.Before)
		require.NoError(t, err)
	}
	assert.Len(t, seen, len(first.Lines)+130, "the pages hold every line once")
	assert.Equal(t, 3, pages)

	wants := map[string]string{
		"FROM deploys": "idx_deploys_stack_created", "FROM play_trails": "idx_play_trails_target", "FROM messages": "idx_messages_live",
		"FROM error_groups": "idx_error_groups_stack_seen", "notification_deliveries": "idx_notification_deliveries_destination",
	}
	checked := 0
	for _, call := range calls {
		for marker, index := range wants {
			if !strings.Contains(call.Text, marker) || !strings.Contains(call.Text, "-- name: Episode") {
				continue
			}
			plan := explain(t, db, call.Text, call.Args...)
			assert.Contains(t, plan, index, marker)
			checked++
		}
	}
	assert.Equal(t, len(wants), checked, "each list source ran once and was explained")
}

// TestAcknowledgeEpisode_OnlyAPersonInTheWebAppWhoMayChangeTheStack holds acknowledging to a browser session and
// stacks:write: a token is refused, a second press holds the first, withdrawing is the way back, and an episode that is
// over takes none.
func TestAcknowledgeEpisode_OnlyAPersonInTheWebAppWhoMayChangeTheStack(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	d := f.svc.deploySvc
	ctx := t.Context()
	require.NoError(t, f.store.Outages.Open(ctx, &deploy.Outage{ID: "o-open", StackID: f.stack, Service: "web", Container: "web", StartedAt: time.Now().UTC().Add(-time.Minute), ExitCode: 1}))
	acks := func() int {
		var n int
		require.NoError(t, f.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM outbox WHERE topic = ?`, deploy.TopicEpisodeAcknowledged).Scan(&n))
		return n
	}

	for _, tc := range []struct{ name, want string }{
		{"a token, even the owner's", forbidden},
		{"a reader in the web app", forbidden},
	} {
		ctx := as(uOwner)
		if tc.name == "a reader in the web app" {
			ctx = signedIn(uReader)
		}
		_, err := d.AcknowledgeEpisode(identitytest.OwnDevice(ctx), f.stack, "o-open")
		assert.Equal(t, tc.want, outcome(err), tc.name)
	}

	tl, err := d.AcknowledgeEpisode(identitytest.OwnDevice(signedIn(uOwner)), f.stack, "o-open")
	require.NoError(t, err)
	first := tl.Episode.Acknowledged
	require.NotNil(t, first)
	assert.Equal(t, uOwner, first.By)
	assert.True(t, first.Live)
	assert.Equal(t, first.At.Add(deploy.AckSilence), first.Until, "it holds repeats for 30 minutes")
	assert.True(t, slices.ContainsFunc(tl.Lines, func(l deploy.EpisodeLine) bool { return l.Kind == deploy.LineAck && l.ActorID == uOwner }))
	read, err := d.EpisodeTimeline(as(uOwner), f.stack, "o-open", "")
	require.NoError(t, err)
	require.NotNil(t, read.Episode.Acknowledged, "an agent's stack_get reads who acknowledged it and until when")

	_, err = d.AcknowledgeEpisode(identitytest.OwnDevice(signedIn(uOwner)), f.stack, "o-open")
	require.NoError(t, err)
	assert.Equal(t, 1, acks(), "a second press while one holds changes nothing and tells no page")

	_, err = d.UnacknowledgeEpisode(identitytest.OwnDevice(as(uOwner)), f.stack, "o-open")
	assert.Equal(t, forbidden, outcome(err), "withdrawing takes the same session")
	tl, err = d.UnacknowledgeEpisode(identitytest.OwnDevice(signedIn(uOwner)), f.stack, "o-open")
	require.NoError(t, err)
	assert.Nil(t, tl.Episode.Acknowledged)

	require.NoError(t, f.store.Outages.Close(ctx, "o-open", time.Now().UTC()))
	_, err = d.AcknowledgeEpisode(identitytest.OwnDevice(signedIn(uOwner)), f.stack, "o-open")
	assert.Equal(t, conflict, outcome(err), "an acknowledgement ends with its episode")
}
