package deploy_test

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
)

// episodeGate refuses the actions it names, and every action in the projects it names.
type episodeGate struct {
	allowGate
	refused  []permissions.Action
	projects []string
}

func (g episodeGate) check(projectID string, action permissions.Action) error {
	if slices.Contains(g.refused, action) || slices.Contains(g.projects, projectID) {
		return fmt.Errorf("%w: %s required", apperrs.ErrForbidden, action)
	}
	return nil
}

func (g episodeGate) CallerStacks(ctx context.Context, workspaceID string, action permissions.Action) (permissions.StackReach, bool, error) {
	if slices.Contains(g.refused, action) {
		return permissions.StackReach{}, false, nil
	}
	return g.allowGate.CallerStacks(ctx, workspaceID, action)
}

func (g episodeGate) RequireProject(_ context.Context, projectID string, action permissions.Action) error {
	return g.check(projectID, action)
}

func (g episodeGate) RequireStack(_ context.Context, projectID, _ string, action permissions.Action) error {
	return g.check(projectID, action)
}

// runsReadable answers every run readable, or none.
type runsReadable bool

func (r runsReadable) Readable(_ context.Context, runs map[string]deploy.RunOwner) (map[string]bool, error) {
	out := map[string]bool{}
	for id := range runs {
		out[id] = bool(r)
	}
	return out, nil
}

const episodeStack = "stack-shop"

// episodeFixture is an outage of a stack in the general project that ended ten minutes ago, with one record of every
// source its timeline reads, and a second outage still open.
type episodeFixture struct {
	svc    *deploy.Service
	db     *sql.DB
	start  time.Time
	ticket string
}

func newEpisodeFixture(t *testing.T) episodeFixture {
	t.Helper()
	db := migrated.DB(t)
	store := storage.New(db, []byte("0123456789abcdef0123456789abcdef"))
	svc := newService(t, store)
	svc.SetEpisodes(store.Episodes, runsReadable(true))
	ctx := t.Context()
	start := time.Now().UTC().Add(-20 * time.Minute).Truncate(time.Second)
	at := func(m int) int64 { return start.Add(time.Duration(m) * time.Minute).Unix() }
	f := episodeFixture{svc: svc, db: db, start: start, ticket: "ticket-1"}
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO users (id, login, created_at, updated_at) VALUES ('alice', 'alice', 1, 1)`, nil},
		{`INSERT INTO stacks (id, project_id, name, slug, machine, strategy, created_at, updated_at) VALUES (?, 'project-general', 'shop', 'shop', 'm1', 'compose', 1, 1)`, []any{episodeStack}},
		{`INSERT INTO service_outages (id, stack_id, service, container, started_at, exit_code, oom, ended_at) VALUES ('o-1', ?, 'api', 'shop-api-1', ?, 137, 1, ?)`, []any{episodeStack, at(0), at(10)}},
		{`INSERT INTO service_outages (id, stack_id, service, container, started_at, exit_code) VALUES ('o-open', ?, 'worker', 'shop-worker-1', ?, 1)`, []any{episodeStack, at(15)}},
		{`INSERT INTO deploys (id, stack_id, service, target, image, status, strategy, ref, commit_sha, created_at, updated_at) VALUES
			('d-before', ?, 'shop', '', '', 'healthy', 'compose', 'main', 'abc1234', ?, ?), ('d-fix', ?, 'shop', '', '', 'failed', 'compose', 'fix', '', ?, ?)`,
			[]any{episodeStack, at(-120), at(-60), episodeStack, at(5), at(6)}},
		{`INSERT INTO tickets (id, project_id, title, status, number, created_at, updated_at) VALUES ('ticket-1', 'project-general', 'api crashed', 'open', 7, ?, ?)`, []any{at(1), at(1)}},
		{`INSERT INTO stack_crash_tickets (stack_id, subject, ticket_id) VALUES (?, 'api', 'ticket-1')`, []any{episodeStack}},
		{`INSERT INTO conversations (id, workspace_id, kind, ticket_id, created_by, created_at, updated_at) VALUES ('conv-1', 'workspace-default', 'ticket_thread', 'ticket-1', 'alice', 1, 1)`, nil},
		{`INSERT INTO messages (id, conversation_id, author_id, body, created_at, updated_at) VALUES ('m-1', 'conv-1', 'alice', 'Looking now.', ?, ?)`, []any{at(2), at(2)}},
		{`INSERT INTO play_trails (id, workspace_id, play_id, play_label, target_type, target_id, project_id, starter_id, via, state, started_at, ended_at) VALUES ('trail-1', 'workspace-default', 'play-1', 'Investigate a crash', 'stack', ?, 'project-general', 'alice', 'auto', 'done', ?, ?)`, []any{episodeStack, at(3), at(3)}},
		{`INSERT INTO error_groups (id, stack_id, fingerprint, title, first_seen, last_seen, noted_at) VALUES ('g-1', ?, 'fp', 'KeyError', ?, ?, ?)`, []any{episodeStack, at(4), at(4), at(4)}},
		{`INSERT INTO notification_destinations (id, workspace_id, name, kind, url, owner_id, created_at, updated_at) VALUES ('dest-1', 'workspace-default', 'Ops room', 'slack', 'https://hooks.example.com/x', 'alice', 1, 1)`, nil},
		{`INSERT INTO notification_deliveries (id, destination_id, event_key, event, title, subject_type, subject_id, status, next_attempt_at, created_at) VALUES ('send-1', 'dest-1', 'k', 'service_down', 't', 'stack', ?, 'sent', 0, ?)`, []any{episodeStack, at(1)}},
		{`INSERT INTO memory_proposals (id, workspace_id, project_id, ticket_id, title, body, proposed_by, proposed_at, expires_at) VALUES ('lesson-1', 'workspace-default', 'project-general', 'ticket-1', 'Raise the limit', 'b', 'alice', ?, ?)`, []any{at(8), at(9000)}},
	} {
		_, err := db.ExecContext(ctx, q.sql, q.args...)
		require.NoError(t, err, q.sql)
	}
	return f
}

// signedIn is alice in the web app; withToken is alice on a token.
func signedIn() context.Context {
	return identity.WithActor(context.Background(), identity.Actor{ID: "alice", Session: true})
}

func withToken() context.Context {
	return identity.WithActor(context.Background(), identity.Actor{ID: "alice"})
}

func lineKinds(tl *deploy.EpisodeTimeline) []string {
	var kinds []string
	for _, l := range tl.Lines {
		if !slices.Contains(kinds, l.Kind) {
			kinds = append(kinds, l.Kind)
		}
	}
	slices.Sort(kinds)
	return kinds
}

// TestEpisodeTimeline_EachSourceAnswersToItsOwnCheck reads one outage under gates that refuse one source at a time: a
// refused source leaves no line, a ticket moved to a project the caller can't open goes with it, and a caller who may
// open nothing gets not found.
func TestEpisodeTimeline_EachSourceAnswersToItsOwnCheck(t *testing.T) {
	f := newEpisodeFixture(t)
	all := []string{deploy.LineComment, deploy.LineDeploy, deploy.LineError, deploy.LineLesson, deploy.LineOpened, deploy.LineRecovered, deploy.LineRun, deploy.LineSent, deploy.LineSuspect, deploy.LineTicket}
	ticketSide := []string{deploy.LineComment, deploy.LineLesson, deploy.LineOpened, deploy.LineRecovered, deploy.LineTicket}

	for _, tc := range []struct {
		name    string
		gate    episodeGate
		ctx     context.Context
		runs    runsReadable
		want    []string
		partial bool
	}{
		{"every source", episodeGate{}, signedIn(), true, all, false},
		{"a token never reads the lesson", episodeGate{}, withToken(), true, slices.DeleteFunc(slices.Clone(all), func(k string) bool { return k == deploy.LineLesson }), false},
		{"the ticket's side alone", episodeGate{refused: []permissions.Action{permissions.StacksRead}}, signedIn(), true, ticketSide, true},
		{"the stack without its deploys", episodeGate{refused: []permissions.Action{permissions.DeploysRead}}, signedIn(), true,
			slices.DeleteFunc(slices.Clone(all), func(k string) bool { return k == deploy.LineDeploy || k == deploy.LineSuspect }), true},
		{"no destinations or memories rights", episodeGate{refused: []permissions.Action{permissions.DestinationsRead, permissions.MemoriesWrite}}, signedIn(), true,
			[]string{deploy.LineComment, deploy.LineDeploy, deploy.LineError, deploy.LineOpened, deploy.LineRecovered, deploy.LineRun, deploy.LineSuspect, deploy.LineTicket}, false},
		{"a run the caller can't read", episodeGate{}, signedIn(), false, slices.DeleteFunc(slices.Clone(all), func(k string) bool { return k == deploy.LineRun }), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f.svc.SetGate(tc.gate)
			f.svc.SetEpisodes(storage.New(f.db, []byte("0123456789abcdef0123456789abcdef")).Episodes, tc.runs)
			tl, err := f.svc.EpisodeTimeline(tc.ctx, episodeStack, "o-1", "")
			require.NoError(t, err)
			assert.Equal(t, tc.want, lineKinds(tl))
			assert.Equal(t, tc.partial, tl.Partial)
		})
	}

	f.svc.SetGate(episodeGate{})
	for _, tc := range []struct{ name, stack, episode, before string }{
		{"no such episode", episodeStack, "o-nope", ""},
		{"an episode named under another stack", "stack-other", "o-1", ""},
	} {
		_, err := f.svc.EpisodeTimeline(signedIn(), tc.stack, tc.episode, tc.before)
		assert.ErrorIs(t, err, apperrs.ErrNotFound, tc.name)
	}
	_, err := f.svc.EpisodeTimeline(signedIn(), episodeStack, "o-1", "yesterday")
	assert.ErrorIs(t, err, apperrs.ErrInvalid, "a cursor that is not one")

	_, err = f.db.Exec(`INSERT INTO projects (id, workspace_id, name, prefix, position, created_at, updated_at) VALUES ('project-ops', 'workspace-default', 'Ops', 'OPS', 9, 1, 1);
		INSERT INTO statuses (id, project_id, name, position, kind, icon, created_at, updated_at) VALUES ('ops-open', 'project-ops', 'Open', 0, 'backlog', '', 1, 1);
		UPDATE tickets SET project_id = 'project-ops', status = 'ops-open' WHERE id = 'ticket-1'`)
	require.NoError(t, err)
	f.svc.SetGate(episodeGate{projects: []string{"project-ops"}})
	tl, err := f.svc.EpisodeTimeline(signedIn(), episodeStack, "o-1", "")
	require.NoError(t, err)
	assert.Nil(t, tl.Ticket, "a ticket moved where the caller can't read tickets goes with its thread")
	assert.NotContains(t, lineKinds(tl), deploy.LineComment)
	assert.True(t, tl.Partial)
	f.svc.SetGate(episodeGate{projects: []string{"project-ops"}, refused: []permissions.Action{permissions.StacksRead}})
	_, err = f.svc.EpisodeTimeline(signedIn(), episodeStack, "o-1", "")
	assert.ErrorIs(t, err, apperrs.ErrNotFound, "with the stack refused too, nothing is left to open")
}

// TestEpisodeTimeline_PagesHoldEveryLineOnce walks a long episode page by page: no line twice, none lost.
func TestEpisodeTimeline_PagesHoldEveryLineOnce(t *testing.T) {
	f := newEpisodeFixture(t)
	f.svc.SetGate(episodeGate{})
	for i := range 70 {
		_, err := f.db.Exec(`INSERT INTO messages (id, conversation_id, author_id, body, created_at, updated_at) VALUES (?, 'conv-1', 'alice', 'note', ?, ?)`,
			fmt.Sprintf("n-%03d", i), f.start.Unix()+int64(i), f.start.Unix()+int64(i))
		require.NoError(t, err)
	}
	seen, before, pages := map[string]bool{}, "", 0
	for {
		tl, err := f.svc.EpisodeTimeline(signedIn(), episodeStack, "o-1", before)
		require.NoError(t, err)
		for _, l := range tl.Lines {
			assert.False(t, seen[l.Kind+"/"+l.ID], "once: %s", l.ID)
			seen[l.Kind+"/"+l.ID] = true
		}
		pages++
		if before = tl.Before; before == "" {
			break
		}
	}
	assert.Equal(t, 2, pages)
	assert.Len(t, seen, 10+70)
}

// TestAcknowledgeEpisode_APersonInTheWebAppWhoMayChangeTheStack holds acknowledging to a session and stacks:write, keeps a
// second press from moving it, takes it back on withdraw, and refuses an episode that is over.
func TestAcknowledgeEpisode_APersonInTheWebAppWhoMayChangeTheStack(t *testing.T) {
	f := newEpisodeFixture(t)
	f.svc.SetGate(episodeGate{})

	f.svc.SetGate(episodeGate{refused: []permissions.Action{permissions.StacksWrite}})
	_, err := f.svc.AcknowledgeEpisode(identitytest.OwnDevice(signedIn()), episodeStack, "o-open")
	assert.ErrorIs(t, err, apperrs.ErrForbidden, "someone who may not change the stack")
	f.svc.SetGate(episodeGate{})

	tl, err := f.svc.AcknowledgeEpisode(identitytest.OwnDevice(signedIn()), episodeStack, "o-open")
	require.NoError(t, err)
	first := tl.Episode.Acknowledged
	require.NotNil(t, first)
	assert.Equal(t, "alice", first.By)
	assert.True(t, first.Live)
	assert.Equal(t, first.At.Add(deploy.AckSilence), first.Until)
	assert.Contains(t, lineKinds(tl), deploy.LineAck)

	again, err := f.svc.AcknowledgeEpisode(identitytest.OwnDevice(signedIn()), episodeStack, "o-open")
	require.NoError(t, err)
	assert.Equal(t, first.At, again.Episode.Acknowledged.At, "a second press while one holds changes nothing")
	var events int
	require.NoError(t, f.db.QueryRow(`SELECT COUNT(*) FROM outbox WHERE topic = ?`, deploy.TopicEpisodeAcknowledged).Scan(&events))
	assert.Equal(t, 1, events, "and tells no page")

	tl, err = f.svc.UnacknowledgeEpisode(identitytest.OwnDevice(signedIn()), episodeStack, "o-open")
	require.NoError(t, err)
	assert.Nil(t, tl.Episode.Acknowledged)

	_, err = f.svc.AcknowledgeEpisode(identitytest.OwnDevice(signedIn()), episodeStack, "o-1")
	assert.ErrorIs(t, err, apperrs.ErrConflict, "an acknowledgement ends with its episode")
	_, err = f.svc.AcknowledgeEpisode(identitytest.OwnDevice(signedIn()), episodeStack, "o-nope")
	assert.ErrorIs(t, err, apperrs.ErrNotFound)
}

// TestEpisodeTimeline_AnUnhealthyContainer: it is an episode of its own, not of its service's crash ticket, its healthcheck's
// output takes stacks:logs as container output does, and it pages nobody, so nobody acknowledges it.
func TestEpisodeTimeline_AnUnhealthyContainer(t *testing.T) {
	f := newEpisodeFixture(t)
	_, err := f.db.Exec(`INSERT INTO degraded_episodes (id, stack_id, service, container, started_at, output, ended_at, ended_by)
		VALUES ('h-open', ?, 'worker', 'shop-worker-1', ?, 'connection refused', NULL, ''), ('h-over', ?, 'api', 'shop-api-1', ?, '', ?, 'crashed')`,
		episodeStack, f.start.Unix(), episodeStack, f.start.Unix(), f.start.Unix()+60)
	require.NoError(t, err)

	f.svc.SetGate(episodeGate{})
	tl, err := f.svc.EpisodeTimeline(signedIn(), episodeStack, "h-open", "")
	require.NoError(t, err)
	assert.Equal(t, deploy.EpisodeKindDegraded, tl.Episode.Kind)
	assert.Equal(t, "connection refused", tl.Episode.Degraded.Output)
	_, err = f.svc.AcknowledgeEpisode(identitytest.OwnDevice(signedIn()), episodeStack, "h-open")
	assert.ErrorIs(t, err, apperrs.ErrInvalid)

	over, err := f.svc.EpisodeTimeline(signedIn(), episodeStack, "h-over", "")
	require.NoError(t, err)
	assert.Nil(t, over.Ticket, "the service's crash ticket is about its crashes")
	i := slices.IndexFunc(over.Lines, func(l deploy.EpisodeLine) bool { return l.Kind == deploy.LineEnded })
	require.GreaterOrEqual(t, i, 0)
	assert.Equal(t, "The container crashed", over.Lines[i].Title)

	f.svc.SetGate(episodeGate{refused: []permissions.Action{permissions.StacksLogs}})
	tl, err = f.svc.EpisodeTimeline(signedIn(), episodeStack, "h-open", "")
	require.NoError(t, err)
	assert.Empty(t, tl.Episode.Degraded.Output)
}
