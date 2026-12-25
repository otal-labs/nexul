package email_test

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/email"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/mail"
	"github.com/otal-labs/nexul/internal/platform/mail/mailtest"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
)

// connector keeps the email connector's fields in memory, merged as the connectors use-case merges them.
type connector struct{ fields map[string]string }

func (c *connector) Fields(context.Context) (map[string]string, error) {
	if c.fields == nil {
		return nil, apperrs.ErrNotFound
	}
	return maps.Clone(c.fields), nil
}

func (c *connector) Save(_ context.Context, _ string, fields map[string]string) error {
	if c.fields == nil {
		c.fields = map[string]string{}
	}
	maps.Copy(c.fields, fields)
	return nil
}

func (c *connector) Remove(context.Context) error {
	c.fields = nil
	return nil
}

// readOnly holds connectors:read and not connectors:write.
type readOnly struct{}

func (readOnly) RequireArea(_ context.Context, _ string, action permissions.Action) error {
	if action == permissions.ConnectorsRead {
		return nil
	}
	return apperrs.ErrForbidden
}

func (readOnly) RequireProject(context.Context, string, permissions.Action) error {
	return apperrs.ErrForbidden
}

// reach is what alice's inbox may show, set per test as the access service would answer it.
type reach struct{ workspaces, projects []string }

func (r *reach) InboxReach(context.Context, string) (permissions.InboxReach, error) {
	return permissions.InboxReach{WorkspaceIDs: r.workspaces, ProjectIDs: r.projects, Tickets: r.projects, Memories: r.projects, Docs: permissions.DocReach{ProjectIDs: r.projects}, Stacks: permissions.StackReach{ProjectIDs: r.projects}}, nil
}

type fixture struct {
	db    *sql.DB
	svc   *email.Service
	sink  *mailtest.Sink
	conn  *connector
	reach *reach
	now   time.Time
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	db := migrated.DB(t)
	store := storage.New(db, []byte("0123456789abcdef0123456789abcdef"))
	_, err := db.Exec(`INSERT INTO users (id, login, created_at, updated_at) VALUES ('alice', 'alice', 1, 1)`)
	require.NoError(t, err)
	f := &fixture{
		db: db, sink: mailtest.Start(t), conn: &connector{}, now: time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC),
		reach: &reach{workspaces: []string{"workspace-default"}, projects: []string{"project-general"}},
	}
	f.svc = email.NewService(email.Config{
		Repo: store.Email, Connector: f.conn, Access: f.reach, InstanceURL: func(context.Context) string { return "https://nexul.example.com" },
		Now: func() time.Time { return f.now }, Gate: everyArea{},
	})
	return f
}

// everyArea lets every caller through, so a fixture's person may change the mail settings as an Owner would.
type everyArea struct{}

func (everyArea) RequireArea(context.Context, string, permissions.Action) error    { return nil }
func (everyArea) RequireProject(context.Context, string, permissions.Action) error { return nil }

func (f *fixture) outbox(t *testing.T) []string {
	t.Helper()
	rows, err := f.db.Query(`SELECT topic || ' ' || CAST(payload AS TEXT) FROM outbox WHERE topic LIKE 'mail.%' AND topic <> 'mail.settings_changed' ORDER BY created_at, rowid`)
	require.NoError(t, err)
	defer func() { require.NoError(t, rows.Close()) }()
	var out []string
	for rows.Next() {
		var s string
		require.NoError(t, rows.Scan(&s))
		out = append(out, s)
	}
	require.NoError(t, rows.Err())
	return out
}

func (f *fixture) notify(t *testing.T, id, kind string, at time.Time, read bool) {
	t.Helper()
	_, err := f.db.Exec(`INSERT INTO tickets (id, project_id, title, status, position, created_at, updated_at) VALUES (?, 'project-general', 'Title', 'open', (SELECT COUNT(*) FROM tickets), 1, 1) ON CONFLICT DO NOTHING`, id)
	require.NoError(t, err)
	_, err = f.db.Exec(`INSERT INTO notifications (id, user_id, workspace_id, kind, subject_type, subject_id, subject_title, read, created_at)
		VALUES (?, 'alice', 'workspace-default', ?, 'ticket', ?, ?, ?, ?)`, id, kind, id, "Title of "+id, read, at.Unix())
	require.NoError(t, err)
}

func TestSend_NothingLeavesUntilMailIsOnAndTheServerIsSet(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	msg := mail.Message{To: "alice@example.com", Kind: "invitation", Subject: "Hi", Text: "Hello"}

	require.ErrorIs(t, f.svc.Send(ctx, msg), mail.ErrOff, "off by default")
	_, err := f.svc.Update(onDevice(ctx), email.Patch{Enabled: new(true)})
	require.NoError(t, err)
	require.ErrorIs(t, f.svc.Send(ctx, msg), mail.ErrOff, "on, but with no server set")
	assert.Empty(t, f.sink.Mails())

	fields := f.sink.Fields("Acme <team@example.com>")
	_, err = f.svc.Update(onDevice(ctx), email.Patch{Host: new(fields["host"]), Port: new(fields["port"]), Username: new("alice"), Password: new("sink-secret"), From: new(fields["from"])})
	require.NoError(t, err)
	require.NoError(t, f.svc.Send(ctx, msg))
	require.NoError(t, f.svc.Send(ctx, msg))

	mails := f.sink.Mails()
	require.Len(t, mails, 2)
	assert.Equal(t, "alice@example.com", mails[0].To)
	assert.Contains(t, mails[0].Data, "Auto-Submitted: auto-generated\r\n")
	id := header(mails[0].Data, "Message-ID")
	assert.True(t, strings.HasPrefix(id, "<invitation."), id)
	assert.Equal(t, id, header(mails[1].Data, "Message-ID"), "the same mail keeps its Message-ID")
	events := f.outbox(t)
	require.Len(t, events, 2)
	assert.True(t, strings.HasPrefix(events[0], "mail.sent "), events[0])
	assert.NotContains(t, events[0], "alice@example.com", "an event never carries the address")

	st, err := f.svc.Settings(ctx)
	require.NoError(t, err)
	raw, err := json.Marshal(st)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), "sink-secret", "the password never comes back")
	assert.True(t, st.PasswordSet)

	_, err = f.svc.Update(onDevice(ctx), email.Patch{Enabled: new(false)})
	require.NoError(t, err)
	require.ErrorIs(t, f.svc.Send(ctx, msg), mail.ErrOff, "turned off again")
	_, err = f.svc.Update(onDevice(ctx), email.Patch{Enabled: new(true), Remove: true})
	require.NoError(t, err)
	require.ErrorIs(t, f.svc.Send(ctx, msg), mail.ErrOff, "the server removed")
	assert.Len(t, f.sink.Mails(), 2)
}

func TestSendTest_NeedsWriteOnTheConnectorAndGoesOutWithMailOff(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	require.NoError(t, f.conn.Save(ctx, "", f.sink.Fields("team@example.com")))

	refused := email.NewService(email.Config{Repo: nil, Connector: f.conn, Gate: readOnly{}})
	require.ErrorIs(t, refused.SendTest(ctx, "alice@example.com"), apperrs.ErrForbidden)
	_, err := refused.Update(onDevice(ctx), email.Patch{Enabled: new(true)})
	require.ErrorIs(t, err, apperrs.ErrForbidden)
	require.ErrorIs(t, f.svc.SendTest(ctx, "not an address"), apperrs.ErrInvalid)
	assert.Empty(t, f.sink.Mails())

	require.NoError(t, f.svc.SendTest(ctx, "alice@example.com"))
	require.Len(t, f.sink.Mails(), 1)
}

func TestSetPreference_RefusesWhatCannotBeMailed(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	for _, tt := range []struct {
		name  string
		patch email.PreferencePatch
	}{
		{"a level with no address", email.PreferencePatch{Level: new(email.LevelAll)}},
		{"an address that is not one", email.PreferencePatch{Address: new("alice"), Level: new(email.LevelAll)}},
		{"an address over 254 characters", email.PreferencePatch{Address: new(strings.Repeat("a", 243) + "@example.com"), Level: new(email.LevelAll)}},
		{"a level that is not one", email.PreferencePatch{Address: new("alice@example.com"), Level: new(email.Level("daily"))}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := f.svc.SetPreference(ctx, "alice", tt.patch)
			require.ErrorIs(t, err, apperrs.ErrInvalid)
		})
	}
	p, err := f.svc.Preference(ctx, "alice")
	require.NoError(t, err)
	assert.Equal(t, email.LevelOff, p.Level, "off until someone turns it on")
	assert.Empty(t, p.Address, "a refused address is not kept")
}

func TestSendMissed_MailsUnreadItemsOncePerBatchAfterTheDelay(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	require.NoError(t, f.conn.Save(ctx, "", f.sink.Fields("team@example.com")))
	_, err := f.svc.Update(onDevice(ctx), email.Patch{Enabled: new(true)})
	require.NoError(t, err)
	f.notify(t, "before-opt-in", "ticket.assigned", f.now.Add(-time.Hour), false)
	_, err = f.svc.SetPreference(ctx, "alice", email.PreferencePatch{Address: new("alice@example.com"), Level: new(email.LevelMentions)})
	require.NoError(t, err)

	f.notify(t, "mention", "ticket.mentioned", f.now.Add(time.Minute), false)
	f.notify(t, "assigned", "ticket.assigned", f.now.Add(2*time.Minute), false)
	f.notify(t, "read-mention", "doc.mentioned", f.now.Add(3*time.Minute), true)

	f.now = f.now.Add(10 * time.Minute)
	wait, err := f.svc.SendMissed(ctx)
	require.NoError(t, err)
	assert.Empty(t, f.sink.Mails(), "nothing has waited 15 minutes yet")
	assert.Equal(t, 6*time.Minute, wait, "it wakes when the mention is due")

	f.now = f.now.Add(wait)
	_, err = f.svc.SendMissed(ctx)
	require.NoError(t, err)
	mails := f.sink.Mails()
	require.Len(t, mails, 1)
	body := mails[0].Data
	assert.Contains(t, body, "Title of mention")
	assert.NotContains(t, body, "Title of assigned", "mentions only")
	assert.NotContains(t, body, "Title of before-opt-in", "the inbox from before turning it on is never mailed")
	assert.NotContains(t, body, "Title of read-mention", "a read item is not missed")
	unsubscribe := header(body, "List-Unsubscribe")
	assert.True(t, strings.HasPrefix(unsubscribe, "<https://nexul.example.com/unsubscribe#"), unsubscribe)

	_, err = f.svc.SendMissed(ctx)
	require.NoError(t, err)
	assert.Len(t, f.sink.Mails(), 1, "a batch is mailed once")

	token := strings.TrimSuffix(strings.TrimPrefix(unsubscribe, "<https://nexul.example.com/unsubscribe#"), ">")
	require.ErrorIs(t, f.svc.Unsubscribe(ctx, "not-the-token"), apperrs.ErrNotFound)
	require.NoError(t, f.svc.Unsubscribe(ctx, token))
	f.notify(t, "later", "doc.mentioned", f.now, false)
	f.now = f.now.Add(time.Hour)
	_, err = f.svc.SendMissed(ctx)
	require.NoError(t, err)
	assert.Len(t, f.sink.Mails(), 1, "unsubscribed, nothing more")
}

func TestSendMissed_AReminderSaysWhenItWasSo(t *testing.T) {
	f := newFixture(t)
	f.mailing(t, email.LevelAll)
	filed := f.now.Add(time.Minute)
	f.notify(t, "standup", "meeting.reminder", filed, false)
	f.now = filed.Add(email.MissedDelay)
	_, err := f.svc.SendMissed(t.Context())
	require.NoError(t, err)
	require.Len(t, f.sink.Mails(), 1)
	body := f.sink.Mails()[0].Data
	then := "Title of standup, as of " + filed.UTC().Format("2 Jan 15:04 UTC")
	assert.Contains(t, body, "Meeting: "+then)
	assert.Contains(t, body, "Subject: Unread: "+then)
}

// mailing turns mail on and alice's missed-item mail to level, with the sink as the server.
func (f *fixture) mailing(t *testing.T, level email.Level) {
	t.Helper()
	ctx := t.Context()
	require.NoError(t, f.conn.Save(ctx, "", f.sink.Fields("team@example.com")))
	_, err := f.svc.Update(onDevice(ctx), email.Patch{Enabled: new(true)})
	require.NoError(t, err)
	_, err = f.svc.SetPreference(ctx, "alice", email.PreferencePatch{Address: new("alice@example.com"), Level: new(level)})
	require.NoError(t, err)
}

func TestSendMissed_NeverMailsWhatTheInboxNoLongerShows(t *testing.T) {
	t.Run("someone in no workspace", func(t *testing.T) {
		f := newFixture(t)
		f.mailing(t, email.LevelAll)
		f.reach.workspaces, f.reach.projects = nil, nil
		f.notify(t, "secret", "ticket.mentioned", f.now.Add(time.Minute), false)

		f.now = f.now.Add(20 * time.Minute)
		_, err := f.svc.SendMissed(t.Context())
		require.NoError(t, err)
		assert.Empty(t, f.sink.Mails(), "a workspace they are not in is never mailed, not even its title")
	})
	t.Run("a project taken away inside the 15 minutes", func(t *testing.T) {
		f := newFixture(t)
		f.mailing(t, email.LevelAll)
		_, err := f.db.Exec(`INSERT INTO projects (id, workspace_id, name, prefix, position, created_at, updated_at) VALUES ('p-open', 'workspace-default', 'Open', 'OPN', 1, 1, 1);
			INSERT INTO statuses (id, project_id, name, position, kind, icon, created_at, updated_at) VALUES ('opn-open', 'p-open', 'Open', 0, 'backlog', '', 1, 1);
			INSERT INTO tickets (id, project_id, title, status, created_at, updated_at) VALUES ('open', 'p-open', 'Title', 'opn-open', 1, 1)`)
		require.NoError(t, err)
		f.notify(t, "private", "ticket.mentioned", f.now.Add(time.Minute), false)
		f.notify(t, "open", "ticket.mentioned", f.now.Add(2*time.Minute), false)

		f.reach.projects = []string{"p-open"}
		f.now = f.now.Add(20 * time.Minute)
		_, err = f.svc.SendMissed(t.Context())
		require.NoError(t, err)
		mails := f.sink.Mails()
		require.Len(t, mails, 1)
		assert.NotContains(t, mails[0].Data, "Title of private", "a ticket in a project they lost is left out")
		assert.Contains(t, mails[0].Data, "Title of open")
	})
}

// Whoever may read connectors sees why the last mail failed; the address a person gave for their own mail is theirs.
func TestSettings_TheMailServersAnswer_KeepsItsReasonAndLosesTheAddress(t *testing.T) {
	f := newFixture(t)
	f.mailing(t, email.LevelAll)
	f.sink.Answer("alice@example.com", "550 5.1.1 <Alice@example.com>: Alice unknown, ask postmaster@mail.example.com")
	f.notify(t, "mention", "ticket.mentioned", f.now.Add(time.Minute), false)
	f.now = f.now.Add(20 * time.Minute)
	_, err := f.svc.SendMissed(t.Context())
	require.NoError(t, err)
	shown := func() string {
		st, err := f.svc.Settings(t.Context())
		require.NoError(t, err)
		return st.LastError
	}
	assert.Contains(t, shown(), `550 "5.1.1 <[address]>: [address] unknown, ask [address]"`)

	_, err = f.db.Exec(`UPDATE email_settings SET last_error = 'rcpt to: 550 <alice@example.com>: no such user'`)
	require.NoError(t, err)
	assert.Equal(t, "rcpt to: 550 <[address]>: no such user", shown(), "one stored before addresses were cut out")
}

func TestSendMissed_AFailureShowsOnSettingsUntilAMailGoes(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	f.mailing(t, email.LevelAll)
	fields := f.sink.Fields("team@example.com")
	fields["port"] = "1"
	require.NoError(t, f.conn.Save(ctx, "", fields))
	f.notify(t, "mention", "ticket.mentioned", f.now.Add(time.Minute), false)

	f.now = f.now.Add(20 * time.Minute)
	_, err := f.svc.SendMissed(ctx)
	require.ErrorContains(t, err, "connect to")
	st, err := f.svc.Settings(ctx)
	require.NoError(t, err)
	assert.Contains(t, st.LastError, "connect to", "a refused send shows where admins look")
	require.NotNil(t, st.LastErrorAt)
	assert.NotContains(t, st.LastError, "sink-secret")

	require.NoError(t, f.conn.Save(ctx, "", f.sink.Fields("team@example.com")))
	require.NoError(t, f.svc.SendTest(ctx, "alice@example.com"))
	st, err = f.svc.Settings(ctx)
	require.NoError(t, err)
	assert.Empty(t, st.LastError, "the next mail that goes clears it")
	assert.Nil(t, st.LastErrorAt)
}

// A mail that is final counts as sent: the server refused it, or took it and gave no answer. A server that is away, or
// asks to send later, gets the same items again.
func TestSendMissed_AMailThatDidNotGo_GoesOnceTheServerTakesIt(t *testing.T) {
	away := func(f *fixture) {
		fields := f.sink.Fields("team@example.com")
		fields["port"] = "1"
		require.NoError(t, f.conn.Save(t.Context(), "", fields))
	}
	answer := func(line string) func(*fixture) {
		return func(f *fixture) { f.sink.Answer("alice@example.com", line) }
	}
	tests := []struct {
		name    string
		trouble func(f *fixture)
		err     string
		mails   int
	}{
		{"the server is away", away, "connect to", 1},
		{"the server asks to send later", answer("451 greylisted, try later"), "", 1},
		{"the server refuses the address", answer("550 no such mailbox"), "", 0},
		{"the server takes the mail and hangs up", answer(mailtest.HangUp), "", 1},
		{"the server drops the connection on the address", answer(mailtest.Drop), "", 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t)
			f.mailing(t, email.LevelAll)
			tt.trouble(f)
			f.notify(t, "mention", "ticket.mentioned", f.now.Add(time.Minute), false)
			f.now = f.now.Add(20 * time.Minute)
			_, err := f.svc.SendMissed(t.Context())
			if tt.err != "" {
				require.ErrorContains(t, err, tt.err)
			}
			if tt.err == "" {
				require.NoError(t, err)
			}
			st, err := f.svc.Settings(t.Context())
			require.NoError(t, err)
			assert.NotEmpty(t, st.LastError, "Settings shows it")

			require.NoError(t, f.conn.Save(t.Context(), "", f.sink.Fields("team@example.com")))
			f.sink.Answer("alice@example.com", "")
			for range 2 {
				f.now = f.now.Add(time.Hour)
				_, err = f.svc.SendMissed(t.Context())
				require.NoError(t, err)
			}
			assert.Len(t, f.sink.Mails(), tt.mails)
		})
	}
}

// addZoe is a second person, mailed the same items as alice.
func (f *fixture) addZoe(t *testing.T) {
	t.Helper()
	_, err := f.db.Exec(`INSERT INTO users (id, login, created_at, updated_at) VALUES ('zoe', 'zoe', 1, 1);
		INSERT INTO email_preferences (user_id, address, level, mailed_through, unsubscribe_token, updated_at) VALUES ('zoe', 'zoe@example.com', 'all', 0, 'u-zoe', 0);
		INSERT INTO notifications (id, user_id, workspace_id, kind, subject_type, subject_id, subject_title, read, created_at)
			SELECT 'n-zoe', 'zoe', workspace_id, kind, subject_type, subject_id, subject_title, read, created_at FROM notifications WHERE user_id = 'alice'`)
	require.NoError(t, err)
}

// An address with a space in its local part needs quotes. It is stored with them, and one stored without is mailed too.
func TestSendMissed_AnAddressThatNeedsQuotes_IsMailed(t *testing.T) {
	for name, stored := range map[string]string{"as settings store it": "", "stored without its quotes": "alice smith@example.com"} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.mailing(t, email.LevelAll)
			got, err := f.svc.SetPreference(t.Context(), "alice", email.PreferencePatch{Address: new(`"alice smith"@example.com`)})
			require.NoError(t, err)
			assert.Equal(t, `"alice smith"@example.com`, got.Address)
			if stored != "" {
				_, err := f.db.Exec(`UPDATE email_preferences SET address = ?`, stored)
				require.NoError(t, err)
			}
			f.notify(t, "mention", "ticket.mentioned", f.now.Add(time.Minute), false)
			f.addZoe(t)
			f.now = f.now.Add(20 * time.Minute)

			_, err = f.svc.SendMissed(t.Context())

			require.NoError(t, err)
			to := []string{}
			for _, m := range f.sink.Mails() {
				to = append(to, m.To)
			}
			assert.ElementsMatch(t, []string{`"alice smith"@example.com`, "zoe@example.com"}, to)
		})
	}
}

// The server never takes one person's mail: they wait longer each time, nobody else waits, and after two days of tries the
// items it was about are given up while a newer one is still tried.
func TestSendMissed_AMailAlwaysPutOff_IsGivenUpInTheEnd(t *testing.T) {
	f := newFixture(t)
	f.mailing(t, email.LevelAll)
	f.sink.Answer("alice@example.com", "452 mailbox full")
	f.notify(t, "mention", "ticket.mentioned", f.now.Add(time.Minute), false)
	f.now = f.now.Add(20 * time.Minute)
	started := f.now
	waits := []time.Duration{}
	for range 47 {
		wait, err := f.svc.SendMissed(t.Context())
		require.NoError(t, err)
		waits = append(waits, wait)
		f.now = f.now.Add(wait)
	}
	assert.Equal(t, []time.Duration{5 * time.Minute, 10 * time.Minute, 20 * time.Minute, 40 * time.Minute, time.Hour, time.Hour}, waits[:6])
	assert.InDelta(t, 48*time.Hour, f.now.Sub(started), float64(6*time.Hour))
	f.notify(t, "newer", "ticket.mentioned", f.now.Add(-time.Hour), false)
	_, err := f.svc.SendMissed(t.Context())
	require.NoError(t, err)

	f.sink.Answer("alice@example.com", "")
	f.now = f.now.Add(time.Hour)
	_, err = f.svc.SendMissed(t.Context())
	require.NoError(t, err)

	mails := f.sink.Mails()
	require.Len(t, mails, 1)
	assert.Contains(t, mails[0].Data, "newer")
	assert.NotContains(t, mails[0].Data, "Title of mention", "the item that was tried for two days stays in the inbox")
}

func TestSendMissed_OnePersonsMailPutOff_HoldsUpNobodyElse(t *testing.T) {
	for _, answer := range []string{"452 mailbox full", mailtest.Drop} {
		t.Run(answer, func(t *testing.T) {
			f := newFixture(t)
			f.mailing(t, email.LevelAll)
			f.sink.Answer("alice@example.com", answer)
			f.notify(t, "mention", "ticket.mentioned", f.now.Add(time.Minute), false)
			f.addZoe(t)

			f.now = f.now.Add(20 * time.Minute)
			wait, err := f.svc.SendMissed(t.Context())

			require.NoError(t, err)
			assert.Equal(t, 5*time.Minute, wait, "alice's is tried again")
			require.Len(t, f.sink.Mails(), 1)
			assert.Equal(t, "zoe@example.com", f.sink.Mails()[0].To)
		})
	}
}

// An item is stamped before its write waits its turn, so one can land behind items already read; a mail lists only what
// is a minute old, and the rest go in the next.
func TestSendMissed_AnItemFiledWhileAMailGoesOut_IsInTheNextOne(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	f.mailing(t, email.LevelAll)
	f.notify(t, "first", "ticket.mentioned", f.now.Add(time.Minute), false)
	f.now = f.now.Add(20 * time.Minute)
	f.notify(t, "just-now", "ticket.mentioned", f.now, false)
	_, err := f.svc.SendMissed(ctx)
	require.NoError(t, err)
	require.Len(t, f.sink.Mails(), 1)
	f.notify(t, "late", "ticket.mentioned", f.now.Add(-2*time.Second), false)

	f.now = f.now.Add(time.Hour)
	_, err = f.svc.SendMissed(ctx)
	require.NoError(t, err)

	mails := f.sink.Mails()
	require.Len(t, mails, 2)
	assert.NotContains(t, mails[0].Data, "just-now")
	assert.Contains(t, mails[1].Data, "just-now")
	assert.Contains(t, mails[1].Data, "late")
}

// failingPass is a repo whose every pass fails, as with the mail server away.
type failingPass struct {
	email.Repo
	passes int
}

func (*failingPass) Enabled(context.Context) (bool, error) { return true, nil }
func (r *failingPass) MissedOptedIn(context.Context) ([]email.StoredPreference, error) {
	r.passes++
	return nil, errors.New("the mail server is away")
}

// A failed send writes its own error down, so a loop that woke on that commit would try again at once, for ever.
func TestRunMissedLoop_AFailingPassWaitsLongerEachTimeWhateverCommits(t *testing.T) {
	conn := &connector{fields: map[string]string{"host": "smtp.example.com"}}
	synctest.Test(t, func(t *testing.T) {
		repo := &failingPass{}
		svc := email.NewService(email.Config{Repo: repo, Connector: conn, Now: time.Now, Gate: everyArea{}})
		committed := make(chan struct{})
		close(committed)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		saved := make(chan struct{}, 1)
		go svc.RunMissedLoop(ctx, func() <-chan struct{} { return committed }, func() <-chan struct{} { return saved }, slog.New(slog.DiscardHandler))

		time.Sleep(4*time.Hour + time.Minute)
		synctest.Wait()

		assert.Equal(t, 7, repo.passes, "at 0, 5, 15, 35, 75, 135 and 195 minutes")
		saved <- struct{}{} // another connector's
		time.Sleep(time.Second)
		synctest.Wait()
		assert.Equal(t, 7, repo.passes, "another connector's change is not waited for")
		require.NoError(t, conn.Save(ctx, "", map[string]string{"host": "mail.example.com"}))
		saved <- struct{}{}
		time.Sleep(5*time.Minute + time.Second)
		synctest.Wait()
		assert.Equal(t, 9, repo.passes, "a change of the SMTP server is tried at once, and then as from the start")
	})
}

// failingRead fails the connector read numbered failOn, as a locked database would.
type failingRead struct {
	*connector
	calls, failOn int
}

func (c *failingRead) Fields(ctx context.Context) (map[string]string, error) {
	c.calls++
	if c.calls == c.failOn {
		return nil, errors.New("database is locked")
	}
	return c.connector.Fields(ctx)
}

func TestSendMissed_AConnectorReadThatFailsLeavesTheBatchForTheNextPass(t *testing.T) {
	f := newFixture(t)
	f.mailing(t, email.LevelAll)
	read := &failingRead{connector: f.conn, failOn: 2} // Ready reads first, deliver second
	f.svc = email.NewService(email.Config{
		Repo: storage.New(f.db, []byte("0123456789abcdef0123456789abcdef")).Email, Connector: read, Access: f.reach,
		InstanceURL: func(context.Context) string { return "https://nexul.example.com" }, Now: func() time.Time { return f.now }, Gate: everyArea{},
	})
	f.notify(t, "mention", "ticket.mentioned", f.now.Add(time.Minute), false)
	f.now = f.now.Add(20 * time.Minute)

	_, err := f.svc.SendMissed(t.Context())
	require.ErrorContains(t, err, "database is locked", "the loop logs it and retries")
	assert.Empty(t, f.sink.Mails())

	f.now = f.now.Add(time.Minute)
	_, err = f.svc.SendMissed(t.Context())
	require.NoError(t, err)
	assert.Len(t, f.sink.Mails(), 1, "the unread mention goes once the connector reads again")
}

func TestUnsubscribe_AnAddressThatLeftIsNeverSetOrMailedAgain(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	f.mailing(t, email.LevelAll)
	p, err := f.svc.SetPreference(ctx, "alice", email.PreferencePatch{Address: new("bob@example.com")})
	require.NoError(t, err)
	require.Equal(t, email.LevelAll, p.Level)
	var token string
	require.NoError(t, f.db.QueryRow(`SELECT unsubscribe_token FROM email_preferences WHERE user_id = 'alice'`).Scan(&token))
	require.NoError(t, f.svc.Unsubscribe(ctx, token))

	_, err = f.svc.SetPreference(ctx, "alice", email.PreferencePatch{Level: new(email.LevelAll)})
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	assert.Contains(t, err.Error(), "bob@example.com unsubscribed")
	_, err = f.svc.SetPreference(ctx, "alice", email.PreferencePatch{Address: new("BOB@example.com"), Level: new(email.LevelAll)})
	require.ErrorIs(t, err, apperrs.ErrInvalid, "case does not get round it")

	_, err = f.db.Exec(`UPDATE email_preferences SET level = 'all', address = 'BOB@example.com'`)
	require.NoError(t, err)
	f.notify(t, "mention", "ticket.mentioned", f.now.Add(time.Minute), false)
	f.now = f.now.Add(20 * time.Minute)
	_, err = f.svc.SendMissed(ctx)
	require.NoError(t, err)
	assert.Empty(t, f.sink.Mails(), "nor is it mailed, whatever the row says")
}

// header reads one header's value from a raw mail.
func header(raw, name string) string {
	for line := range strings.SplitSeq(raw, "\r\n") {
		if v, ok := strings.CutPrefix(line, name+": "); ok {
			return v
		}
	}
	return ""
}

// An acknowledged outage holds its unread notice's mail back for 30 minutes from the acknowledgement, and it goes out
// once that ends: the one notice of an open episode that repeats is this mail (ADR 0259).
func TestSendMissed_HoldsAnAcknowledgedEpisodesNoticeForThirtyMinutes(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	require.NoError(t, f.conn.Save(ctx, "", f.sink.Fields("team@example.com")))
	_, err := f.svc.Update(onDevice(ctx), email.Patch{Enabled: new(true)})
	require.NoError(t, err)
	_, err = f.svc.SetPreference(ctx, "alice", email.PreferencePatch{Address: new("alice@example.com"), Level: new(email.LevelAll)})
	require.NoError(t, err)
	down := f.now.Add(time.Minute)
	_, err = f.db.Exec(`INSERT INTO stacks (id, project_id, name, slug, machine, strategy, created_at, updated_at) VALUES ('s-shop', 'project-general', 'shop', 'shop', 'm1', 'compose', 1, 1);
		INSERT INTO service_outages (id, stack_id, service, container, started_at) VALUES ('o-1', 's-shop', 'api', 'shop-api-1', ?);
		INSERT INTO notifications (id, user_id, workspace_id, kind, subject_type, subject_id, subject_title, read, created_at)
		VALUES ('n-down', 'alice', 'workspace-default', 'service.container_stopped', 'stack', 's-shop', 'api crashed on shop: exit 137', 0, ?)`, down.Unix(), down.Unix())
	require.NoError(t, err)
	store := storage.New(f.db, []byte("0123456789abcdef0123456789abcdef"))
	ep, err := store.Episodes.Get(ctx, "o-1")
	require.NoError(t, err)
	acked := down.Add(5 * time.Minute)
	silence := 30 * time.Minute
	changed, err := store.Episodes.Acknowledge(ctx, ep, "bob", acked, acked.Add(-silence), eventbus.OutboxEvent{ID: "e-1", Topic: "stack.episode_acknowledged", Payload: map[string]string{}})
	require.NoError(t, err)
	require.True(t, changed)

	f.now = down.Add(email.MissedDelay)
	wait, err := f.svc.SendMissed(ctx)
	require.NoError(t, err)
	assert.Empty(t, f.sink.Mails(), "inside the 30 minutes the repeat is not sent")
	assert.Equal(t, acked.Add(silence).Sub(f.now), wait, "the loop wakes when the hold ends")

	f.now = acked.Add(silence)
	_, err = f.svc.SendMissed(ctx)
	require.NoError(t, err)
	mails := f.sink.Mails()
	require.Len(t, mails, 1, "after it, the unread notice is mailed")
	assert.Contains(t, mails[0].Data, "api crashed on shop")
}

// onDevice is ctx's person, or the fixture's owner when none is attached, changing a setting on their own device.
func onDevice(ctx context.Context) identity.OwnDevice {
	a, _ := identity.ActorFromCtx(ctx)
	a.ID = cmp.Or(a.ID, "u-owner")
	a.Session = true
	return identitytest.OwnDevice(identity.WithActor(ctx, a))
}

// stoppingRepo is a server told to stop once the mail has gone, before it is written down.
type stoppingRepo struct {
	email.Repo
	stop func()
}

func (r stoppingRepo) Delivered(ctx context.Context, ev eventbus.OutboxEvent, failure string, at time.Time) error {
	r.stop()
	return r.Repo.Delivered(ctx, ev, failure, at)
}

func TestSend_AMailThatWentIsWrittenDownThoughTheServerStops(t *testing.T) {
	f := newFixture(t)
	f.mailing(t, email.LevelAll)
	ctx, stop := context.WithCancel(t.Context())
	svc := email.NewService(email.Config{Repo: stoppingRepo{storage.New(f.db, []byte("0123456789abcdef0123456789abcdef")).Email, stop}, Connector: f.conn, Gate: everyArea{}, Access: f.reach})
	require.NoError(t, svc.Send(ctx, mail.Message{To: "bob@example.com", Kind: "test", Subject: "Hi", Text: "Hello"}), "an error here has the caller send it again")
	assert.Contains(t, strings.Join(f.outbox(t), "\n"), "mail.sent")
}

// TestSend_ARefusedMailNamesNobodyInItsEvent: automations of whoever reads accounts hear mail.failed, and no page shows
// them any of these addresses: a visitor's, an invited person's, or the one a member gave for their own mail.
func TestSend_ARefusedMailNamesNobodyInItsEvent(t *testing.T) {
	for _, kind := range []string{"feedback_sign_in", "feedback_shipped", "booking", "invitation", "missed", "test"} {
		f := newFixture(t)
		f.mailing(t, email.LevelAll)
		f.sink.Answer("bob@example.com", "550 5.1.1 <Bob@example.com>: bob unknown")
		require.Error(t, f.svc.Send(t.Context(), mail.Message{To: "bob@example.com", Kind: kind, Subject: "Hi", Text: "Hello"}))
		var payload string
		require.NoError(t, f.db.QueryRow(`SELECT payload FROM outbox WHERE topic = ? ORDER BY rowid DESC LIMIT 1`, email.TopicMailFailed).Scan(&payload))
		assert.NotContains(t, strings.ToLower(payload), "bob", kind)
		assert.Contains(t, payload, "[address]", "the reason stays")
	}
}
