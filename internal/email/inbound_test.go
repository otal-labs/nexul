package email_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/email"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/fence/fencetest"
	"github.com/otal-labs/nexul/internal/platform/redact"
	"github.com/otal-labs/nexul/internal/platform/storage"
)

const secret = "0123456789abcdef0123456789abcdef-acme"

// desk records what a received mail filed or replied, answering with a ticket id or fail.
type desk struct {
	filed   []email.Filing
	replies []email.Reply
	fail    error
}

func (d *desk) PostReply(_ context.Context, r email.Reply) error {
	if d.fail != nil {
		return d.fail
	}
	d.replies = append(d.replies, r)
	return nil
}

func (d *desk) FileMail(_ context.Context, f email.Filing) (string, error) {
	if d.fail != nil {
		return "", d.fail
	}
	d.filed = append(d.filed, f)
	return fmt.Sprintf("ticket-%d", len(d.filed)), nil
}

// inbound is a fixture with inbound mail on and project-general's address turned on.
func inbound(t *testing.T) (*fixture, *desk, string) {
	t.Helper()
	f := newFixture(t)
	d := &desk{}
	f.svc.SetDesk(d)
	ctx := t.Context()
	_, err := f.svc.Update(onDevice(ctx), email.Patch{InboundAddress: new("Tickets@Example.com"), InboundSecret: new(secret), InboundEnabled: new(true)})
	require.NoError(t, err)
	a, err := f.svc.SetProjectAddress(ctx, "project-general", true)
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(a.Address, "tickets+") && strings.HasSuffix(a.Address, "@example.com"), a.Address)
	return f, d, a.Address
}

func signed(to, raw string, at time.Time, key string) email.Delivery {
	ts := strconv.FormatInt(at.Unix(), 10)
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(ts + "\n" + to + "\n" + raw))
	return email.Delivery{Timestamp: ts, Recipient: to, Signature: "sha256=" + hex.EncodeToString(mac.Sum(nil)), Body: strings.NewReader(raw)}
}

func mailFrom(from, id, text string) string {
	return "From: " + from + "\r\nMessage-ID: <" + id + ">\r\nSubject: Printer on fire\r\n\r\n" + text + "\r\n"
}

func TestReceive_FilesNothingUnlessOnSignedAndAddressedToAProject(t *testing.T) {
	f, d, addr := inbound(t)
	ctx := t.Context()
	raw := mailFrom("alice@example.com", "m1@example.com", "hello")

	for name, tc := range map[string]struct {
		delivery email.Delivery
		err      error
		dropped  string
	}{
		"a wrong secret":    {delivery: signed(addr, raw, f.now, secret+"x"), err: apperrs.ErrUnauthorized},
		"a stale timestamp": {delivery: signed(addr, raw, f.now.Add(-6*time.Minute), secret), err: apperrs.ErrUnauthorized},
		"a recipient re-signed": {delivery: func() email.Delivery {
			d := signed(addr, raw, f.now, secret)
			d.Recipient = "tickets+other@example.com"
			return d
		}(), err: apperrs.ErrUnauthorized},
		"another domain":   {delivery: signed(strings.Replace(addr, "example.com", "example.org", 1), raw, f.now, secret), dropped: "not a project's address"},
		"an unknown token": {delivery: signed("tickets+nosuchtoken@example.com", raw, f.now, secret), dropped: "no project has this address"},
		"no sender":        {delivery: signed(addr, "Subject: hi\r\n\r\nbody\r\n", f.now, secret), dropped: "names no sender"},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := f.svc.Receive(ctx, tc.delivery)
			if tc.err != nil {
				require.ErrorIs(t, err, tc.err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, email.OutcomeDropped, got.Outcome)
			assert.Contains(t, got.Reason, tc.dropped)
		})
	}

	_, err := f.svc.SetProjectAddress(ctx, "project-general", false)
	require.NoError(t, err)
	got, err := f.svc.Receive(ctx, signed(addr, raw, f.now, secret))
	require.NoError(t, err)
	assert.Equal(t, email.OutcomeDropped, got.Outcome, "a turned off address files nothing")

	_, err = f.svc.Update(onDevice(ctx), email.Patch{InboundEnabled: new(false)})
	require.NoError(t, err)
	_, err = f.svc.Receive(ctx, signed(addr, raw, f.now, secret))
	require.ErrorIs(t, err, apperrs.ErrNotFound, "inbound mail off")
	assert.Empty(t, d.filed)
}

func TestReceive_FilesEachMailOnceUnderTheSenderCap(t *testing.T) {
	f, d, addr := inbound(t)
	ctx := t.Context()

	d.fail = errors.New("database is locked")
	_, err := f.svc.Receive(ctx, signed(addr, mailFrom("alice@example.com", "m0@example.com", "first"), f.now, secret))
	require.ErrorIs(t, err, apperrs.ErrRetryable, "the relay is asked to send it again")
	assert.NotContains(t, err.Error(), "database", "why is the server's to know")
	d.fail = nil
	got, err := f.svc.Receive(ctx, signed(addr, mailFrom("alice@example.com", "m0@example.com", "first"), f.now, secret))
	require.NoError(t, err)
	assert.Equal(t, email.Receipt{Outcome: email.OutcomeFiled, TicketID: "ticket-1"}, got, "a failed filing leaves the mail for the relay's retry")

	again, err := f.svc.Receive(ctx, signed(addr, mailFrom("alice@example.com", "m0@example.com", "first"), f.now, secret))
	require.NoError(t, err)
	assert.Equal(t, email.Receipt{Outcome: email.OutcomeDuplicate, TicketID: "ticket-1"}, again)

	f.now = f.now.Add(61 * time.Minute)
	d.filed = nil
	for i := 1; i <= email.PerSenderHour; i++ {
		got, err := f.svc.Receive(ctx, signed(addr, mailFrom("Alice@Example.com", fmt.Sprintf("m%d@example.com", i), "more"), f.now, secret))
		require.NoError(t, err)
		require.Equal(t, email.OutcomeFiled, got.Outcome)
	}
	capped, err := f.svc.Receive(ctx, signed(addr, mailFrom("alice@example.com", "over@example.com", "one too many"), f.now, secret))
	require.NoError(t, err)
	assert.Equal(t, email.OutcomeDropped, capped.Outcome)
	assert.Contains(t, capped.Reason, "last hour")
	assert.Len(t, d.filed, email.PerSenderHour)

	f.now = f.now.Add(61 * time.Minute)
	later, err := f.svc.Receive(ctx, signed(addr, mailFrom("alice@example.com", "over@example.com", "one too many"), f.now, secret))
	require.NoError(t, err)
	assert.Equal(t, email.OutcomeFiled, later.Outcome, "the cap is per hour")
}

// TestReceive_ShowsTheMailVerbatim files a mail whose text tries to close the code block and mention someone; the body
// lands in client-core/testdata/fences, where client-core's reader checks nothing escapes the block.
func TestReceive_ShowsTheMailVerbatim(t *testing.T) {
	f, d, addr := inbound(t)

	_, err := f.svc.Receive(t.Context(), signed(addr, mailFrom("\"Mallory\" <mallory@example.com>", "m@example.com", fencetest.Hostile), f.now, secret))
	require.NoError(t, err)

	require.Len(t, d.filed, 1)
	got := d.filed[0]
	assert.Equal(t, "project-general", got.ProjectID)
	assert.Equal(t, "Printer on fire", got.Title)
	assert.Equal(t, "mallory@example.com", got.Sender)
	fencetest.Golden(t, "mail", got.Body)
}

func TestInboundSettings_SecretNeverComesBackAndTurningOnNeedsItAll(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()

	_, err := f.svc.Update(onDevice(ctx), email.Patch{InboundEnabled: new(true)})
	require.ErrorIs(t, err, apperrs.ErrInvalid, "no address or secret yet")
	_, err = f.svc.Update(onDevice(ctx), email.Patch{InboundSecret: new("short")})
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	_, err = f.svc.Update(onDevice(ctx), email.Patch{InboundAddress: new("tickets+x@example.com")})
	require.ErrorIs(t, err, apperrs.ErrInvalid)

	st, err := f.svc.Update(onDevice(ctx), email.Patch{InboundAddress: new("tickets@example.com"), InboundSecret: new(secret), InboundEnabled: new(true)})
	require.NoError(t, err)
	assert.True(t, st.InboundEnabled && st.InboundSecretSet)
	var sealed string
	require.NoError(t, f.db.QueryRow(`SELECT inbound_secret FROM email_settings`).Scan(&sealed))
	assert.NotContains(t, sealed, secret, "stored sealed")

	st, err = f.svc.Update(onDevice(ctx), email.Patch{InboundSecret: new("")})
	require.NoError(t, err)
	assert.False(t, st.InboundEnabled, "clearing the secret turns inbound mail off")

	refused := email.NewService(email.Config{Repo: storage.New(f.db, []byte("0123456789abcdef0123456789abcdef")).Email, Connector: f.conn, Gate: readOnly{}})
	_, err = refused.SetProjectAddress(ctx, "project-general", true)
	require.ErrorIs(t, err, apperrs.ErrForbidden)
	_, err = refused.ProjectAddress(ctx, "project-general")
	require.ErrorIs(t, err, apperrs.ErrForbidden)
}

func TestSetProjectAddress_TurningItOnAgainRetiresTheOldAddress(t *testing.T) {
	f, d, old := inbound(t)
	ctx := t.Context()

	fresh, err := f.svc.SetProjectAddress(ctx, "project-general", true)
	require.NoError(t, err)
	require.NotEqual(t, old, fresh.Address)
	shown, _ := redact.Secrets(`{"mail_address":"` + fresh.Address + `"}`)
	assert.NotContains(t, shown, fresh.Address, "an address is masked in a trail from the moment it is made")

	got, err := f.svc.Receive(ctx, signed(old, mailFrom("alice@example.com", "a@example.com", "x"), f.now, secret))
	require.NoError(t, err)
	assert.Equal(t, email.OutcomeDropped, got.Outcome)
	got, err = f.svc.Receive(ctx, signed(strings.ToUpper(fresh.Address), mailFrom("alice@example.com", "b@example.com", "x"), f.now, secret))
	require.NoError(t, err)
	assert.Equal(t, email.OutcomeFiled, got.Outcome, "addresses match in any case")
	assert.Len(t, d.filed, 1)
}

// addProject gives the fixture another project with its address on, for the instance cap.
func (f *fixture) addProject(t *testing.T, id string) string {
	t.Helper()
	_, err := f.db.Exec(`INSERT INTO projects (id, name, prefix, position, workspace_id, created_at, updated_at) SELECT ?, ?, ?, (SELECT MAX(position) + 1 FROM projects), workspace_id, 1, 1 FROM projects WHERE id = 'project-general'`,
		id, id, "X"+id[len(id)-1:])
	require.NoError(t, err)
	a, err := f.svc.SetProjectAddress(t.Context(), id, true)
	require.NoError(t, err)
	return a.Address
}

// post signs and posts a mail from sender a tenth of a second after the last, under the door's own rate.
func (f *fixture) post(t *testing.T, addr, sender, id string) email.Receipt {
	t.Helper()
	f.now = f.now.Add(100 * time.Millisecond)
	got, err := f.svc.Receive(t.Context(), signed(addr, mailFrom(sender, id, "x"), f.now, secret))
	require.NoError(t, err)
	return got
}

func TestReceive_DropsPastTheProjectAndInstanceCaps(t *testing.T) {
	for name, tc := range map[string]struct {
		projects int
		filed    int
		reason   string
	}{
		"one project":   {projects: 1, filed: email.PerProjectHour, reason: "this project already received 60 mails"},
		"four projects": {projects: 4, filed: email.PerInstanceHour, reason: "this instance already received 200 mails"},
	} {
		t.Run(name, func(t *testing.T) {
			f, d, addr := inbound(t)
			addrs := []string{addr}
			for i := 1; i < tc.projects; i++ {
				addrs = append(addrs, f.addProject(t, fmt.Sprintf("proj%d", i)))
			}
			for i := range tc.filed {
				got := f.post(t, addrs[i%len(addrs)], fmt.Sprintf("s%d@example.com", i), fmt.Sprintf("m%d@example.com", i))
				require.Equal(t, email.OutcomeFiled, got.Outcome, i)
			}

			over := f.post(t, addrs[0], "fresh@example.com", "over@example.com")

			assert.Equal(t, email.OutcomeDropped, over.Outcome)
			assert.Contains(t, over.Reason, tc.reason)
			assert.Len(t, d.filed, tc.filed)
		})
	}
}

func TestReceive_TellsTheProjectOnceForAnHourOfDroppedMail(t *testing.T) {
	f, _, addr := inbound(t)
	for i := range email.PerSenderHour + 15 {
		f.post(t, addr, "mallory@example.com", fmt.Sprintf("m%d@example.com", i))
	}

	var told int
	require.NoError(t, f.db.QueryRow(`SELECT COUNT(*) FROM outbox WHERE topic = 'mail.dropped'`).Scan(&told))
	assert.Equal(t, 1, told, "15 drops, one notice")
	a, err := f.svc.ProjectAddress(t.Context(), "project-general")
	require.NoError(t, err)
	assert.Equal(t, 15, a.DroppedLastHour)

	f.now = f.now.Add(61 * time.Minute)
	f.post(t, addr, "other@example.com", "next-hour@example.com")
	a, err = f.svc.ProjectAddress(t.Context(), "project-general")
	require.NoError(t, err)
	assert.Zero(t, a.DroppedLastHour, "a new hour starts the count over")
}

func TestReceive_TakesAgainAMailWhoseFilingCrashed(t *testing.T) {
	f, d, addr := inbound(t)
	store := storage.New(f.db, []byte("0123456789abcdef0123456789abcdef"))
	var projectID string
	require.NoError(t, f.db.QueryRow(`SELECT project_id FROM email_project_addresses`).Scan(&projectID))
	_, err := store.Email.Claim(t.Context(), email.Claim{MessageID: "crash@example.com", ProjectID: projectID, Sender: "alice@example.com", At: f.now},
		email.Caps{Since: f.now.Add(-time.Hour), StaleBefore: f.now.Add(-email.StaleClaim), PerSender: 10, PerProject: 60, PerInstance: 200})
	require.NoError(t, err, "claimed, then the server stopped before the ticket was recorded")

	again := func() (email.Receipt, error) {
		return f.svc.Receive(t.Context(), signed(addr, mailFrom("alice@example.com", "crash@example.com", "hello"), f.now, secret))
	}
	_, err = again()
	require.ErrorIs(t, err, apperrs.ErrRetryable, "nobody is told a mail is in while no ticket says so")
	f.now = f.now.Add(email.StaleClaim + time.Second)
	got, err := again()
	require.NoError(t, err)
	assert.Equal(t, email.OutcomeFiled, got.Outcome)
	assert.Len(t, d.filed, 1)
}

// written puts the ticket of f in the database, as the real desk does.
func (f *fixture) written(t *testing.T, id string) {
	t.Helper()
	_, err := f.db.Exec(`INSERT INTO tickets (id, project_id, title, body, status, position, reporter_kind, reporter_source, created_at, updated_at)
		VALUES (?, 'project-general', 'Printer on fire', '', 'open', (SELECT COUNT(*) FROM tickets), 'email', 'alice@example.com', ?, ?)`, id, f.now.Unix(), f.now.Unix())
	require.NoError(t, err)
}

// hookDesk files a mail as file says.
type hookDesk struct {
	*desk
	file func(email.Filing) (string, error)
}

func (d *hookDesk) FileMail(_ context.Context, f email.Filing) (string, error) { return d.file(f) }

// The ticket is written and what follows fails: the server stops before the mail's record names it, or the desk answers
// an error. The mail is that ticket, never a second one.
func TestReceive_AMailWhoseTicketWasWrittenBeforeAFailure_IsThatTicket(t *testing.T) {
	t.Run("the server stops", func(t *testing.T) {
		f, d, addr := inbound(t)
		var id string
		f.svc.SetDesk(&hookDesk{desk: d, file: func(m email.Filing) (string, error) {
			id = m.TicketID
			f.written(t, id)
			panic("killed")
		}})
		assert.Panics(t, func() { f.post(t, addr, "alice@example.com", "m1@example.com") })
		f.now = f.now.Add(email.StaleClaim + time.Second)

		got := f.post(t, addr, "alice@example.com", "m1@example.com")

		assert.Equal(t, email.Receipt{Outcome: email.OutcomeDuplicate, TicketID: id}, got)
	})
	t.Run("an error after the write", func(t *testing.T) {
		f, d, addr := inbound(t)
		var id string
		f.svc.SetDesk(&hookDesk{desk: d, file: func(m email.Filing) (string, error) {
			id = m.TicketID
			f.written(t, id)
			return "", errors.New("get ticket: disk I/O error")
		}})

		got := f.post(t, addr, "alice@example.com", "m1@example.com")
		assert.Equal(t, email.Receipt{Outcome: email.OutcomeFiled, TicketID: id}, got)
		got = f.post(t, addr, "alice@example.com", "m1@example.com")
		assert.Equal(t, email.Receipt{Outcome: email.OutcomeDuplicate, TicketID: id}, got)
	})
}

// A mail was cut off before its ticket was written, and another of the same sender and subject, an alert that repeats, is
// being filed when the first comes again: each gets its own ticket.
func TestReceive_ACutOffMail_NeverTakesAnotherMailsTicket(t *testing.T) {
	f, d, addr := inbound(t)
	filing := func(m email.Filing) (string, error) {
		f.written(t, m.TicketID)
		return m.TicketID, nil
	}
	f.svc.SetDesk(&hookDesk{desk: d, file: func(email.Filing) (string, error) { panic("killed") }})
	assert.Panics(t, func() { f.post(t, addr, "alice@example.com", "a@example.com") })
	f.now = f.now.Add(email.StaleClaim + time.Second)
	var a email.Receipt
	f.svc.SetDesk(&hookDesk{desk: d, file: func(m email.Filing) (string, error) {
		id, err := filing(m)
		f.svc.SetDesk(&hookDesk{desk: d, file: filing})
		a = f.post(t, addr, "alice@example.com", "a@example.com")
		return id, err
	}})

	b := f.post(t, addr, "alice@example.com", "b@example.com")

	assert.Equal(t, []email.Outcome{email.OutcomeFiled, email.OutcomeFiled}, []email.Outcome{a.Outcome, b.Outcome})
	assert.NotEqual(t, a.TicketID, b.TicketID)
}

// While filing fails, a sender gets as many tries in five minutes as the cap lets through tickets. Past that a mail is asked
// for again, not dropped, since nothing was wrong with it.
func TestReceive_WhileFilingFails_TriesCountTowardsTheCap(t *testing.T) {
	f, d, addr := inbound(t)
	tries := 0
	f.svc.SetDesk(&hookDesk{desk: d, file: func(email.Filing) (string, error) {
		tries++
		return "", errors.New("database is locked")
	}})
	post := func(i int) (email.Receipt, error) {
		return f.svc.Receive(t.Context(), signed(addr, mailFrom("alice@example.com", fmt.Sprintf("m%d@example.com", i), "hi"), f.now, secret))
	}
	for i := range 2 * email.PerSenderHour {
		_, err := post(i / 2)
		require.ErrorIs(t, err, apperrs.ErrRetryable)
	}
	assert.Equal(t, email.PerSenderHour, tries)

	f.svc.SetDesk(d)
	f.now = f.now.Add(email.TryWindow + time.Second)
	got, err := post(0)
	require.NoError(t, err)
	assert.Equal(t, email.OutcomeFiled, got.Outcome, "five minutes later the mail is let in")
}

// slowDesk files a mail only once release closes, so a test can act while the ticket is being written.
type slowDesk struct {
	*desk
	filing  chan context.Context
	release chan struct{}
}

func (d *slowDesk) FileMail(ctx context.Context, f email.Filing) (string, error) {
	d.filing <- ctx
	<-d.release
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	return d.desk.FileMail(ctx, f)
}

// The relay's connection drops while the ticket is being written and it posts the mail again: the mail is filed all the
// same, once, and the second post hears which ticket it is.
func TestReceive_AMailPostedAgainAfterTheRelayHungUp_IsFiledOnceAndAnsweredWithItsTicket(t *testing.T) {
	f, d, addr := inbound(t)
	slow := &slowDesk{desk: d, filing: make(chan context.Context, 2), release: make(chan struct{})}
	f.svc.SetDesk(slow)
	raw := mailFrom("alice@example.com", "m1@example.com", "the printer burns")
	first, hangUp := context.WithCancel(t.Context())
	type answer struct {
		email.Receipt
		err error
	}
	answers := make(chan answer, 2)
	post := func(ctx context.Context) {
		got, err := f.svc.Receive(ctx, signed(addr, raw, f.now, secret))
		answers <- answer{got, err}
	}

	go post(first)
	<-slow.filing
	hangUp()
	go post(t.Context())
	close(slow.release)
	a, b := <-answers, <-answers

	require.NoError(t, a.err)
	require.NoError(t, b.err)
	assert.ElementsMatch(t, []email.Receipt{{Outcome: email.OutcomeFiled, TicketID: "ticket-1"}, {Outcome: email.OutcomeDuplicate, TicketID: "ticket-1"}}, []email.Receipt{a.Receipt, b.Receipt})
	assert.Len(t, d.filed, 1)
}

func TestReceive_DropsMailAMachineSentWithoutFilingOrAnsweringIt(t *testing.T) {
	f, d, addr := inbound(t)
	ctx := t.Context()
	require.NoError(t, f.conn.Save(ctx, "", f.sink.Fields("Acme Nexul <notify@example.com>")))
	_, err := f.svc.Update(onDevice(ctx), email.Patch{Enabled: new(true)})
	require.NoError(t, err)
	n := 0
	with := func(header, from string) string {
		n++
		return header + "\r\n" + mailFrom(from, fmt.Sprintf("m-%d@example.org", n), "I am out of the office.")
	}
	report := func(contentType string) string {
		n++
		return fmt.Sprintf("From: mx@example.org\r\nMessage-ID: <dsn-%d@example.org>\r\nContent-Type: %s\r\n\r\n", n, contentType) +
			"--b\r\nContent-Type: text/plain\r\n\r\nYour mail could not be delivered.\r\n--b--\r\n"
	}

	machine := map[string]struct{ raw, reason string }{
		"an auto-reply by RFC 3834":                 {with("Auto-Submitted: auto-replied", "bob@example.org"), "automatic"},
		"a second Auto-Submitted after a no":        {with("Auto-Submitted: no\r\nAuto-Submitted: auto-replied", "bob@example.org"), "automatic"},
		"an auto-reply by X-Autoreply":              {with("X-Autoreply: yes", "bob@example.org"), "automatic"},
		"an X-Autoreply with no value":              {with("X-Autoreply:", "bob@example.org"), "automatic"},
		"an Exchange auto-response":                 {with("X-Auto-Response-Suppress: All", "bob@example.org"), "automatic"},
		"an X-Autogenerated mail":                   {with("X-Autogenerated: Reply", "bob@example.org"), "automatic"},
		"a mail that says it looped":                {with("X-Loop: tickets@example.org", "bob@example.org"), "automatic"},
		"Precedence: auto-reply, with a dash":       {with("Precedence: auto-reply", "bob@example.org"), "automatic"},
		"bulk mail":                                 {with("Precedence: bulk", "news@example.org"), "bulk or list"},
		"list mail":                                 {with("List-Id: <dev.example.org>", "bob@example.org"), "bulk or list"},
		"a bounce":                                  {with("X-Note: none", "MAILER-DAEMON@example.org"), "bounce"},
		"a postmaster with a tag":                   {with("X-Note: none", "postmaster+dsn@example.org"), "bounce"},
		"a delivery report":                         {report("multipart/report; report-type=delivery-status; boundary=b"), "bounce"},
		"a delivery report with a doubled boundary": {report("multipart/report; boundary=b; boundary=c"), "bounce"},
		"the instance's own missed mail":            {with("X-Note: forwarded", "notify@example.com"), "own address"},
		"a project's address, forwarded":            {with("X-Note: forwarded", strings.Replace(addr, "tickets+", "tickets+zz", 1)), "own address"},
	}
	for name, tc := range machine {
		t.Run(name, func(t *testing.T) {
			got, err := f.svc.Receive(ctx, signed(addr, tc.raw, f.now, secret))
			require.NoError(t, err)
			assert.Equal(t, email.OutcomeDropped, got.Outcome)
			assert.Contains(t, got.Reason, tc.reason)
		})
	}
	assert.Empty(t, d.filed)
	a, err := f.svc.ProjectAddress(ctx, "project-general")
	require.NoError(t, err)
	assert.Equal(t, len(machine), a.DroppedLastHour, "each drop shows on the Mail card")

	for _, header := range []string{"Auto-Submitted: no", "Auto-Submitted: no (sent by a person)"} {
		person, err := f.svc.Receive(ctx, signed(addr, with(header, "alice@example.com"), f.now, secret))
		require.NoError(t, err)
		assert.Equal(t, email.OutcomeFiled, person.Outcome, header+" is a person's mail")
	}
	assert.Empty(t, f.sink.Mails(), "nothing answers a dropped mail, with mail on and a server set")
}
