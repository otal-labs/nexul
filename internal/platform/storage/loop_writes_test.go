package storage

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"modernc.org/sqlite"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/automations"
	"github.com/otal-labs/nexul/internal/email"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/eventbus/deadletter"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/wake"
	"github.com/otal-labs/nexul/internal/runner"
	"github.com/otal-labs/nexul/internal/tickets"
	"github.com/otal-labs/nexul/internal/workspace"
)

// tablesRead records every table a statement compiled on the database reads.
type tablesRead struct {
	mu sync.Mutex
	m  map[string]bool
}

func (r *tablesRead) authorize(action sqlite.AuthorizerActionCode, table, _, _, _ string) sqlite.AuthorizerReturnCode {
	if action == sqlite.AuthRead {
		r.mu.Lock()
		r.m[table] = true
		r.mu.Unlock()
	}
	return sqlite.AuthorizerOK
}

func (r *tablesRead) sorted() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, 0, len(r.m))
	for t := range r.m {
		out = append(out, t)
	}
	slices.Sort(out)
	return out
}

type authorizingConnector struct {
	driver.Connector
	read *tablesRead
}

func (c authorizingConnector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.Connector.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return conn, conn.(sqlite.AuthorizerRegisterer).RegisterAuthorizer(c.read.authorize)
}

// newReadRecordingStore is newTestStore whose connections record the tables every statement reads.
func newReadRecordingStore(t *testing.T) (*Store, *tablesRead) {
	t.Helper()
	data, err := os.ReadFile(migratedTemplate(t))
	require.NoError(t, err)
	path := filepath.Join(t.TempDir(), "test.db")
	require.NoError(t, os.WriteFile(path, data, 0o600))
	inner, err := sqlite.NewConnector(path + "?" + pragmas)
	require.NoError(t, err)
	read := &tablesRead{m: map[string]bool{}}
	db := sql.OpenDB(authorizingConnector{inner, read})
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	return New(db, testEncKey), read
}

func TestLoopWrites_CoverEveryTableTheLoopsPassReads(t *testing.T) {
	now := time.Now()
	//nolint:errcheck // each pass only has to read its tables; what a read finds does not matter
	tests := []struct {
		name   string
		writes []TableWrite
		// exempt is a table the pass reads whose writes never give the loop work.
		exempt []string
		pass   func(ctx context.Context, s *Store)
	}{
		{"outbox relay", OutboxRelayWrites, nil, func(ctx context.Context, s *Store) {
			_, _ = s.Outbox.Unpublished(ctx, 100)
		}},
		{"webhook relay", WebhookRelayWrites, nil, func(ctx context.Context, s *Store) {
			_, _ = s.IntegrationDeliveries.Due(ctx, 50, now.Unix(), nil)
			_, _, _ = s.IntegrationDeliveries.NextAttempt(ctx, nil)
		}},
		{"automation dial-in", slices.Concat(DialinWrites, EventLogWrites), []string{"automation_cursors"}, func(ctx context.Context, s *Store) {
			_, _ = s.Automations.Get(ctx, "auto-acme")
			_, _, _ = s.AutomationCursors.Get(ctx, "auto-acme")
			_, _, _ = s.AutomationEventLog.Settled(ctx, automations.Cursor{})
			_, _ = s.AutomationEventLog.After(ctx, []string{"ticket.created"}, automations.Cursor{}, 50)
			_, _ = s.AutomationEventLog.Replays(ctx, "auto-acme", 50)
			_, _ = s.AutomationEventLog.HeadsFrom(ctx, "ev-1", 50)
			_, _, _ = s.AutomationEventLog.Latest(ctx)
		}},
		{"docs mirror", DocsMirrorWrites, []string{"projects"}, func(ctx context.Context, s *Store) {
			_, _ = s.Docs.EnabledMirrors(ctx)
			_, _ = s.Docs.MirrorDocs(ctx, "project-general")
			_, _ = s.Projects.Get(ctx, "project-general")
			_, _ = s.WorkspaceMembers.ListByWorkspace(ctx, "workspace-default")
			readers := access.NewService(s.Access, noUsers{})
			_, _ = readers.InProject(ctx, "alice", "project-general", permissions.DocsRead)
			_, _ = readers.CanDocs(ctx, "alice", "project-general", []string{"doc-1"}, permissions.DocsRead)
		}},
		{"stack sync", StackSyncWrites, []string{"projects"}, func(ctx context.Context, s *Store) {
			_, _ = s.StackSyncs.Waiting(ctx)
		}},
		{"doc settle", SettleWrites, nil, func(ctx context.Context, s *Store) {
			_, _, _ = s.Docs.NextSettleDue(ctx)
		}},
		{"git host deliveries", GitHostDeliveryWrites, []string{"outbox"}, func(ctx context.Context, s *Store) {
			_, _ = s.GitHostDeliveries.Next(ctx)
		}},
		{"github issue sweep", IssueSweepWrites, []string{"projects"}, func(ctx context.Context, s *Store) {
			_, _ = s.IssueSync.ListEnabledSyncs(ctx)
		}},
		{"search index", SearchIndexWrites, nil, func(ctx context.Context, s *Store) {
			_, _ = s.SearchIndex.Settings(ctx)
			_, _ = s.SearchIndex.Counts(ctx)
			_, _, _ = s.SearchIndex.NextDue(ctx, false)
			_, _ = s.SearchIndex.Due(ctx, now, false, 8)
		}},
		{"imports", ImportWrites, nil, func(ctx context.Context, s *Store) {
			_, _ = s.Imports.Open(ctx)
		}},
		{"project exports", ExportWrites, nil, func(ctx context.Context, s *Store) {
			_, _ = s.ProjectExports.Live(ctx)
		}},
		{"github issue push", IssuePushWrites, nil, func(ctx context.Context, s *Store) {
			_, _ = s.IssueSync.DueTicketPushes(ctx, now, 50)
			_, _ = s.IssueSync.DueCommentPushes(ctx, now, 50)
			_, _, _ = s.IssueSync.NextPushDue(ctx)
		}},
		{"audit stream relay", AuditStreamWrites, []string{"audit_log"}, func(ctx context.Context, s *Store) {
			_, _ = s.AuditSettings.Get(ctx)
			_, _ = s.License.Key(ctx)
			_, _ = s.AuditStream.Due(ctx, 50, now)
			_, _, _ = s.AuditStream.NextAttempt(ctx)
		}},
		{"audit streaming answer", AuditStreamingReads, nil, func(ctx context.Context, s *Store) {
			_, _ = s.AuditSettings.Get(ctx)
			_, _ = s.License.Key(ctx)
			_, _ = s.Settings.Get(ctx)
		}},
		{"notification destination relay", DestinationRelayWrites, nil, func(ctx context.Context, s *Store) {
			_, _ = s.Destinations.DueDeliveries(ctx, now, 50)
			_, _, _ = s.Destinations.NextAttempt(ctx)
			_, _ = s.Destinations.GetDestination(ctx, "dest-1")
		}},
		{"scheduled messages", ScheduleWrites, []string{"conversations"}, func(ctx context.Context, s *Store) {
			_, _ = s.Chat.ScheduledMessagesDue(ctx, now, 50)
			_, _, _ = s.Chat.NextScheduledMessage(ctx)
		}},
		{"dns trial reverts", TrialWrites, nil, func(ctx context.Context, s *Store) {
			_, _ = s.DNS.DueTrials(ctx, now)
			_, _, _ = s.DNS.NextTrialDeadline(ctx, now)
		}},
		{"calendar reminders", ReminderWrites, nil, func(ctx context.Context, s *Store) {
			_, _ = s.Meetings.RemindersDue(ctx, now)
			_, _ = s.Meetings.Replacements(ctx, []string{"meeting-standup"})
			_, _, _ = s.Meetings.NextReminder(ctx)
			_, _ = s.Meetings.DueTickets(ctx, "2026-01-01", "2026-12-31")
		}},
		{"missed-item mail", MissedMailWrites, []string{"projects", "tickets", "docs", "memories", "stacks"}, func(ctx context.Context, s *Store) {
			_, _ = s.Email.Enabled(ctx)
			_, _ = s.Connectors.GetCredentials(ctx, email.ConnectorID)
			_, _ = s.Email.MissedOptedIn(ctx)
			_, _ = s.Email.MissedItems(ctx, email.StoredPreference{UserID: "alice", Level: email.LevelAll}, permissions.InboxReach{}, 50)
		}},
		{"request counts while no stack is counted", RequestCountWrites, nil, func(ctx context.Context, s *Store) {
			_, _ = s.Stacks.ListWithErrorRate(ctx)
		}},
		{"ticket claim expiry", ClaimExpiryWrites, nil, func(ctx context.Context, s *Store) {
			_, _, _ = s.Tickets.NextClaimDeadline(ctx)
			_, _ = s.Tickets.LapseClaims(ctx, now, func([]*tickets.Ticket) []eventbus.OutboxEvent { return nil })
		}},
		{"access memo, what a person holds", AccessPeopleWrites, nil, func(ctx context.Context, s *Store) {
			_, _ = s.WorkspaceMembers.MemberRole(ctx, "ws-1", "alice")
			_, _ = s.WorkspaceMembers.WorkspaceIDs(ctx, "alice")
			for _, ids := range [][]string{{"p-1"}, {"p-1", "p-2"}} {
				_, _ = s.Access.OwnRules(ctx, "alice", ids)
				_, _ = s.Access.RoleRules(ctx, "project", ids, []string{"role-1"})
				_, _ = s.Access.Rules(ctx, "channel", ids, "alice")
			}
			_, _ = s.Access.RulesOfType(ctx, "play", "alice")
		}},
		{"live socket holders", SocketHolderWrites, nil, func(ctx context.Context, s *Store) {
			_, _ = s.Sessions.LiveSocketHolders(ctx, []string{"session-1", "token-1"}, now)
		}},
		{"access review reminder", AccessReviewReminderWrites, nil, func(ctx context.Context, s *Store) {
			_, _, _ = s.Users.AccessReviewReminder(ctx)
		}},
		{"shipped digest", ShippedDigestWrites, []string{"tickets", "statuses", "ticket_changes", "ticket_merges", "deploys", "stacks", "machines"}, func(ctx context.Context, s *Store) {
			_, _ = s.Shipped.ShippedDigestReaders(ctx)
			_, _ = s.Shipped.ShippedCounts(ctx, []string{"p-1"}, []string{"p-1"}, permissions.StackReach{}, workspace.ShippedWindow{Since: now.Add(-time.Hour), Until: now})
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, read := newReadRecordingStore(t)
			ctx := t.Context()
			_, err := s.db.ExecContext(ctx, `INSERT INTO meetings (id, workspace_id, organiser_id, title, starts_at, ends_at, repeats, next_remind_at, created_at, updated_at)
				SELECT 'meeting-standup', id, 'alice', 'Standup', ?, ?, 'weekly', ?, ?, ? FROM workspaces LIMIT 1`,
				now.Unix(), now.Add(time.Hour).Unix(), now.Add(-time.Minute).Unix(), now.Unix(), now.Unix())
			require.NoError(t, err)
			stored := storedTables(t, s.db)
			clear(read.m)

			tt.pass(ctx, s)

			watched := map[string]bool{}
			for _, w := range tt.writes {
				watched[w.table] = true
			}
			tables := slices.DeleteFunc(read.sorted(), func(table string) bool { return !stored[table] })
			require.NotEmpty(t, tables)
			for _, table := range tables {
				assert.True(t, watched[table] || slices.Contains(tt.exempt, table), "the pass reads %s, so a write to it must wake the loop", table)
			}
		})
	}
}

// noUsers leaves instance-wide powers out of an access check: they only ever add a reader with no deny.
type noUsers struct{}

func (noUsers) ListUsers(context.Context) ([]*access.User, error)           { return nil, nil }
func (noUsers) UsersByID(context.Context, []string) ([]*access.User, error) { return nil, nil }

// storedTables is every table the schema stores rows in, leaving out table-valued functions such as json_each.
func storedTables(t *testing.T, db *sql.DB) map[string]bool {
	t.Helper()
	rows, err := db.QueryContext(t.Context(), `SELECT name FROM sqlite_schema WHERE type = 'table'`)
	require.NoError(t, err)
	defer func() { require.NoError(t, rows.Close()) }()
	out := map[string]bool{}
	for rows.Next() {
		var name string
		require.NoError(t, rows.Scan(&name))
		out[name] = true
	}
	require.NoError(t, rows.Err())
	return out
}

func TestStore_CommitsTo_AMachineTouchWakesNoLoopButTheMemo(t *testing.T) {
	s := newTestStore(t)
	ctx := t.Context()
	now := time.Now()
	require.NoError(t, s.Machines.Create(ctx, &runner.Machine{ID: "machine-acme", Name: "acme-box", FirstSeen: now, LastSeen: now}))
	loops := map[string]*wake.Broadcast{
		"outbox relay":       s.CommitsTo(OutboxRelayWrites...),
		"webhook relay":      s.CommitsTo(WebhookRelayWrites...),
		"automation dial-in": s.CommitsTo(slices.Concat(DialinWrites, EventLogWrites)...),
		"doc settle":         s.CommitsTo(SettleWrites...),
		"calendar reminders": s.CommitsTo(ReminderWrites...),
		"scheduled messages": s.CommitsTo(ScheduleWrites...),
		"audit stream relay": s.CommitsTo(AuditStreamWrites...),
		"missed-item mail":   s.CommitsTo(MissedMailWrites...),
	}
	waits := map[string]<-chan struct{}{}
	for name, b := range loops {
		waits[name] = b.Next()
	}
	memo := s.Commits().Next()

	require.NoError(t, s.Machines.Touch(ctx, "machine-acme", "acme-box", now))

	assert.True(t, woken(memo), "every commit clears the access memo")
	for name, ch := range waits {
		assert.False(t, woken(ch), "a heartbeat touch woke the %s", name)
	}
}

// TestStore_CommitsTo_ACascadeWakesTheWatchOfTheTableItEmpties: an account deleted takes its memberships with it
// through the foreign key, rows no statement named, and the access memo must still hear of them.
func TestStore_CommitsTo_ACascadeWakesTheWatchOfTheTableItEmpties(t *testing.T) {
	s := newTestStore(t)
	ctx := t.Context()
	write := func(stmt string) {
		require.NoError(t, s.w.WithTx(ctx, s.db, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, stmt)
			return err
		}))
	}
	write(`INSERT INTO users (id, login, created_at, updated_at) VALUES ('u-alice', 'alice', 1, 1)`)
	write(`INSERT INTO workspace_members (user_id, workspace_id, created_at) SELECT 'u-alice', id, 1 FROM workspaces LIMIT 1`)
	people := s.CommitsTo(AccessPeopleWrites...)

	held := people.Next()
	write(`UPDATE users SET name = 'Alice' WHERE id = 'u-alice'`)
	assert.False(t, woken(held), "a profile edit changes nothing a person holds")
	write(`DELETE FROM users WHERE id = 'u-alice'`)
	assert.True(t, woken(held), "the membership went with the account")
}

// The relay reads on by itself while rows wait, so its own marks must not wake it, or a long backlog is read once per
// event; a replay, which only updates a row that is there, must.
func TestStore_CommitsTo_TheRelaysMarkLeavesItAsleepAndAReplayWakesIt(t *testing.T) {
	s := newTestStore(t)
	ctx := t.Context()
	insertOutboxTestRow(t, s, "evt-1", "ticket.created", []byte(`{}`))
	require.NoError(t, s.DeadLetters.Put(ctx, deadletter.DeadLetter{ID: "evt-1", Topic: "ticket.created", Payload: []byte(`{}`), Error: "boom", Attempts: 3, CreatedAt: time.Now()}))
	relay := s.CommitsTo(OutboxRelayWrites...)

	held := relay.Next()
	require.NoError(t, s.Outbox.MarkPublished(ctx, "evt-1"))
	assert.False(t, woken(held), "a mark queues nothing")
	requeued, err := s.DeadLetters.Requeue(ctx, "evt-1")
	require.NoError(t, err)
	require.True(t, requeued)
	assert.True(t, woken(held), "a replay queues its row again")
}

func TestStore_CommitsTo_WakesOnTheWritesItNamesOnly(t *testing.T) {
	s := newTestStore(t)
	ctx := t.Context()
	inserts := s.CommitsTo(Inserts("outbox"))
	writes := s.CommitsTo(Writes("outbox"))
	write := func(stmt string, fail error) error {
		return s.w.WithTx(ctx, s.db, func(tx *sql.Tx) error {
			if _, err := tx.ExecContext(ctx, stmt); err != nil {
				return err
			}
			return fail
		})
	}

	ins, wr := inserts.Next(), writes.Next()
	require.Error(t, write(`INSERT INTO outbox (id, topic, payload) VALUES ('ev-rolled-back', 'ticket.created', x'7b7d')`, assert.AnError))
	assert.False(t, woken(ins), "a rollback wakes nobody")
	require.NoError(t, write(`INSERT INTO outbox (id, topic, payload) VALUES ('ev-1', 'ticket.created', x'7b7d')`, nil))
	assert.True(t, woken(ins), "an insert wakes an inserts watch")
	assert.True(t, woken(wr), "an insert wakes a writes watch")

	ins, wr = inserts.Next(), writes.Next()
	require.NoError(t, write(`UPDATE outbox SET published = 1 WHERE id = 'ev-1'`, nil))
	assert.False(t, woken(ins), "an update leaves an inserts watch asleep")
	assert.True(t, woken(wr), "an update wakes a writes watch")
}

func woken(ch <-chan struct{}) bool {
	select {
	case <-ch:
		return true
	default:
		return false
	}
}
