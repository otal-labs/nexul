package email_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/email"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/fence/fencetest"
	"github.com/otal-labs/nexul/internal/platform/mail"
)

// replying is an inbound fixture with outgoing mail on, alice's missed-item mail on at every level, and ticket tkt-1.
func replying(t *testing.T) (*fixture, *desk) {
	t.Helper()
	f, d, _ := inbound(t)
	f.mailing(t, email.LevelAll)
	_, err := f.db.Exec(`INSERT INTO tickets (id, project_id, number, title, status, created_at, updated_at) VALUES ('tkt-1', 'project-general', 1, 'Printer on fire', 'open', 1, 1)`)
	require.NoError(t, err)
	return f, d
}

// missedMail lets one item about tkt-1 wait out the delay and returns the mail it sent and how it reads.
func (f *fixture) missedMail(t *testing.T, ids ...string) (string, mail.Inbound) {
	t.Helper()
	for _, id := range ids {
		f.notify(t, id, "ticket.mentioned", f.now.Add(time.Second), false)
	}
	f.now = f.now.Add(email.MissedDelay + time.Minute)
	_, err := f.svc.SendMissed(t.Context())
	require.NoError(t, err)
	mails := f.sink.Mails()
	require.NotEmpty(t, mails)
	raw := mails[len(mails)-1].Data
	read, err := mail.ParseInbound([]byte(raw))
	require.NoError(t, err)
	return raw, read
}

func TestSendMissed_GivesAReplyAddressOnlyToAMailAboutOneTicketWhileRepliesAreOn(t *testing.T) {
	f, _ := replying(t)
	ctx := t.Context()

	raw, read := f.missedMail(t, "tkt-1")
	assert.Empty(t, header(raw, "Reply-To"), "replies are off: the mail is what it was")
	assert.NotContains(t, read.Text, mail.ReplyAbove)

	_, err := f.svc.Update(onDevice(ctx), email.Patch{RepliesEnabled: new(true)})
	require.NoError(t, err)
	f.notify(t, "doc-1", "doc.mentioned", f.now.Add(time.Second), false)
	f.notify(t, "tkt-2", "ticket.mentioned", f.now.Add(time.Second), false)
	raw, _ = f.missedMail(t)
	assert.Empty(t, header(raw, "Reply-To"), "a batch names no one ticket a reply could mean")

	_, err = f.db.Exec(`UPDATE notifications SET id = 'tkt-1-again' WHERE id = 'tkt-1'`)
	require.NoError(t, err)
	raw, read = f.missedMail(t, "tkt-1")
	replyTo := header(raw, "Reply-To")
	assert.Regexp(t, `^<tickets\+r-[a-z2-7]{26}@example\.com>$`, replyTo)
	assert.True(t, strings.HasPrefix(read.Text, "--- "+mail.ReplyAbove), read.Text)

	_, err = f.svc.Update(onDevice(ctx), email.Patch{InboundEnabled: new(false)})
	require.NoError(t, err)
	st, err := f.svc.Settings(ctx)
	require.NoError(t, err)
	assert.False(t, st.RepliesEnabled, "turning inbound mail off stops replies")
	_, err = f.svc.Update(onDevice(ctx), email.Patch{RepliesEnabled: new(true)})
	require.ErrorIs(t, err, apperrs.ErrInvalid, "replies come in through inbound mail")
}

// TestReceive_AReplyPostsOnceAsItsPersonOnlyFromTheirAddressWhileItHolds answers a real notification mail: what its
// person writes above the quote posts once, and every reply that does not hold, the auto-reply that would start a loop
// included, posts nothing.
func TestReceive_AReplyPostsOnceAsItsPersonOnlyFromTheirAddressWhileItHolds(t *testing.T) {
	f, d := replying(t)
	ctx := t.Context()
	_, err := f.svc.Update(onDevice(ctx), email.Patch{RepliesEnabled: new(true)})
	require.NoError(t, err)
	raw, notice := f.missedMail(t, "tkt-1")
	to := strings.Trim(header(raw, "Reply-To"), "<>")
	quoted := "\r\n\r\nOn Thu, 10 Dec 2026 at 09:00, Acme <team@example.com> wrote:\r\n> " + strings.ReplaceAll(notice.Text, "\n", "\r\n> ")
	answer := func(from, id, text string, headers ...string) email.Receipt {
		t.Helper()
		m := "From: " + from + "\r\nMessage-ID: <" + id + ">\r\nIn-Reply-To: " + header(raw, "Message-ID") + "\r\nSubject: Re: Unread\r\n" +
			strings.Join(headers, "") + "\r\n" + text + "\r\n"
		got, err := f.svc.Receive(ctx, signed(to, m, f.now, secret))
		require.NoError(t, err)
		return got
	}

	for name, tc := range map[string]struct {
		got    email.Receipt
		reason string
	}{
		"an autoresponder answering the notification": {answer("alice@example.com", "ooo@example.com", "I am away until Monday."+quoted,
			"Auto-Submitted: auto-replied\r\n"), "automatic reply"},
		"someone the mail was forwarded to": {answer("bob@example.com", "fwd@example.com", "Me too"+quoted), "not the address"},
		"a reply that only quotes":          {answer("alice@example.com", "empty@example.com", strings.TrimSpace(quoted)), "no text of its own"},
		"a charset nothing here reads": {answer("alice@example.com", "charset@example.com", "\xf0\xd2\xc9"+quoted,
			"Content-Type: text/plain; charset=x-nobody-knows\r\n"), "charset"},
	} {
		assert.Equal(t, email.OutcomeDropped, tc.got.Outcome, name)
		assert.Contains(t, tc.got.Reason, tc.reason, name)
	}
	forged := strings.Replace(to, "+r-", "+r-x", 1)
	got, err := f.svc.Receive(ctx, signed(forged, mailFrom("alice@example.com", "guess@example.com", "hi"), f.now, secret))
	require.NoError(t, err)
	assert.Equal(t, email.OutcomeDropped, got.Outcome, "a token the instance never minted")
	assert.Empty(t, d.replies)
	card, err := f.svc.ProjectAddress(ctx, "project-general")
	require.NoError(t, err)
	assert.Equal(t, 4, card.DroppedLastHour, "a drop on a live address counts for the ticket's project; a token never minted names none")
	outbox := strings.Join(f.outbox(t), "\n")
	assert.Contains(t, outbox, `mail.dropped {"project_id":"project-general"`, "its managers hear of the first")
	assert.NotContains(t, outbox, "bob@example.com", "never the sender")

	d.fail = apperrs.ErrForbidden
	got = answer("Alice@Example.com", "reply@example.com", "Fixed on my side.\r\n-- \r\nAlice"+quoted)
	assert.Contains(t, got.Reason, "can no longer open the ticket")
	d.fail = nil
	got = answer("Alice@Example.com", "reply@example.com", "Fixed on my side.\r\n-- \r\nAlice"+quoted)
	assert.Equal(t, email.Receipt{Outcome: email.OutcomeReplied, TicketID: "tkt-1"}, got, "a refused reply leaves the mail for a retry once access returns")
	again := answer("alice@example.com", "reply@example.com", "Fixed on my side.")
	assert.Equal(t, email.Receipt{Outcome: email.OutcomeDuplicate, TicketID: "tkt-1"}, again)
	require.Len(t, d.replies, 1)
	assert.Equal(t, "alice", d.replies[0].UserID)
	assert.Equal(t, "tkt-1", d.replies[0].TicketID)
	assert.Contains(t, d.replies[0].Body, "```text\nFixed on my side.\n```")
	assert.NotContains(t, d.replies[0].Body, "Unread", "the quoted notification is cut")
	assert.NotContains(t, d.replies[0].Body, "Alice", "the signature is cut")
	hostile := answer("alice@example.com", "hostile@example.com", fencetest.Hostile+quoted)
	require.Equal(t, email.OutcomeReplied, hostile.Outcome)
	fencetest.Golden(t, "mail-reply", d.replies[1].Body)

	for name, revoke := range map[string]func(f *fixture){
		"after 14 days": func(f *fixture) { f.now = f.now.Add(email.ReplyTTL) },
		"once alice mails another address": func(f *fixture) {
			_, err := f.svc.SetPreference(ctx, "alice", email.PreferencePatch{Address: new("alice@example.org")})
			require.NoError(t, err)
		},
		"once replies are off": func(f *fixture) {
			_, err := f.svc.Update(onDevice(ctx), email.Patch{RepliesEnabled: new(false)})
			require.NoError(t, err)
		},
		"once replies were off, and on again": func(f *fixture) {
			_, err := f.svc.Update(onDevice(ctx), email.Patch{RepliesEnabled: new(false)})
			require.NoError(t, err)
			_, err = f.svc.Update(onDevice(ctx), email.Patch{RepliesEnabled: new(true)})
			require.NoError(t, err)
		},
		"once inbound mail was off, and on again": func(f *fixture) {
			_, err := f.svc.Update(onDevice(ctx), email.Patch{InboundEnabled: new(false)})
			require.NoError(t, err)
			_, err = f.svc.Update(onDevice(ctx), email.Patch{InboundEnabled: new(true), RepliesEnabled: new(true)})
			require.NoError(t, err)
		},
		"once alice turned her mail off, and on again": func(f *fixture) {
			_, err := f.svc.SetPreference(ctx, "alice", email.PreferencePatch{Level: new(email.LevelOff)})
			require.NoError(t, err)
			_, err = f.svc.SetPreference(ctx, "alice", email.PreferencePatch{Level: new(email.LevelAll)})
			require.NoError(t, err)
		},
		"once alice was disabled, and active again": func(f *fixture) {
			_, err := f.db.Exec(`UPDATE users SET account_status = 'disabled' WHERE id = 'alice'`)
			require.NoError(t, err)
			_, err = f.db.Exec(`UPDATE users SET account_status = 'active' WHERE id = 'alice'`)
			require.NoError(t, err)
		},
	} {
		t.Run(name, func(t *testing.T) {
			f, d := replying(t)
			_, err := f.svc.Update(onDevice(t.Context()), email.Patch{RepliesEnabled: new(true)})
			require.NoError(t, err)
			raw, _ := f.missedMail(t, "tkt-1")
			revoke(f)
			got, err := f.svc.Receive(t.Context(), signed(strings.Trim(header(raw, "Reply-To"), "<>"), mailFrom("alice@example.com", "late@example.com", "ok"), f.now, secret))
			require.NoError(t, err)
			assert.Equal(t, email.OutcomeDropped, got.Outcome)
			assert.Empty(t, d.replies)
			var left int
			require.NoError(t, f.db.QueryRow(`SELECT COUNT(*) FROM email_reply_tokens`).Scan(&left))
			if name != "after 14 days" {
				assert.Zero(t, left, "a revoked address is deleted, not only refused")
			}
		})
	}
}

// TestReceive_FilingsInAPersonsNameLeaveTheirRepliesTheirOwnCap: mail forged as alice to the project's public address
// uses up the filing cap for her address, never her replies, which count per person.
func TestReceive_FilingsInAPersonsNameLeaveTheirRepliesTheirOwnCap(t *testing.T) {
	f, d := replying(t)
	ctx := t.Context()
	_, err := f.svc.Update(onDevice(ctx), email.Patch{RepliesEnabled: new(true)})
	require.NoError(t, err)
	project, err := f.svc.ProjectAddress(ctx, "project-general")
	require.NoError(t, err)
	for i := range email.PerSenderHour + 1 {
		_, err := f.svc.Receive(ctx, signed(project.Address, mailFrom("alice@example.com", fmt.Sprintf("forged-%d@example.com", i), "spam"), f.now, secret))
		require.NoError(t, err)
	}
	raw, _ := f.missedMail(t, "tkt-1")
	to := strings.Trim(header(raw, "Reply-To"), "<>")

	for i := range email.PerSenderHour {
		got, err := f.svc.Receive(ctx, signed(to, mailFrom("alice@example.com", fmt.Sprintf("reply-%d@example.com", i), "on it"), f.now, secret))
		require.NoError(t, err)
		require.Equal(t, email.OutcomeReplied, got.Outcome, "reply %d", i)
	}
	over, err := f.svc.Receive(ctx, signed(to, mailFrom("alice@example.com", "reply-over@example.com", "on it"), f.now, secret))
	require.NoError(t, err)
	assert.Equal(t, email.OutcomeDropped, over.Outcome, "replies have a cap of their own")
	assert.Contains(t, over.Reason, "already replied")
	assert.Len(t, d.replies, email.PerSenderHour)
}
