package email_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/email"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// channels is two channels' email bots, bot-1 at token "abc" and bot-2 at "def"; it records each post, or refuses with fail.
type channels struct {
	senders []string
	posted  []email.ChannelPost
	fail    error
}

func (c *channels) ChannelByToken(_ context.Context, token string) (email.Channel, error) {
	bot, ok := map[string]string{"abc": "bot-1", "def": "bot-2"}[token]
	if !ok {
		return email.Channel{}, apperrs.ErrNotFound
	}
	return email.Channel{BotID: bot, Senders: c.senders}, nil
}

func (c *channels) PostMail(_ context.Context, p email.ChannelPost) (string, error) {
	if c.fail != nil {
		return "", c.fail
	}
	c.posted = append(c.posted, p)
	return fmt.Sprintf("msg-%d", len(c.posted)), nil
}

// channelInbound is inbound with a channel whose email bot's address is tickets+c-abc@example.com.
func channelInbound(t *testing.T) (*fixture, *desk, *channels, string) {
	t.Helper()
	f, d, projectAddr := inbound(t)
	_, err := f.db.Exec(`INSERT INTO conversations (id, workspace_id, kind, name, created_by, created_at, updated_at) VALUES ('c-eng', 'workspace-default', 'channel', 'eng', 'alice', 1, 1);
		INSERT INTO conversations (id, workspace_id, kind, name, created_by, created_at, updated_at) VALUES ('c-ops', 'workspace-default', 'channel', 'ops', 'alice', 1, 1);
		INSERT INTO botwebhooks (id, conversation_id, name, token, created_by, created_at, updated_at, kind, mail_token) VALUES ('bot-1', 'c-eng', 'Vendor mail', 'x', 'alice', 1, 1, 'email', 'abc');
		INSERT INTO botwebhooks (id, conversation_id, name, token, created_by, created_at, updated_at, kind, mail_token) VALUES ('bot-2', 'c-ops', 'Alerts', 'y', 'alice', 1, 1, 'email', 'def')`)
	require.NoError(t, err)
	c := &channels{}
	f.svc.SetChannels(c)
	addr, err := f.svc.ChannelAddress(t.Context(), "abc")
	require.NoError(t, err)
	require.Equal(t, "tickets+c-abc@example.com", addr)
	return f, d, c, projectAddr
}

func droppedOnBot(t *testing.T, f *fixture) int {
	t.Helper()
	var n int
	require.NoError(t, f.db.QueryRow(`SELECT mail_dropped FROM botwebhooks WHERE id = 'bot-1'`).Scan(&n))
	return n
}

// TestChannelAddress_IsGoneWhileInboundMailIsOff: switching inbound mail off takes every channel bot's address with it.
func TestChannelAddress_IsGoneWhileInboundMailIsOff(t *testing.T) {
	f, _, _, _ := channelInbound(t)
	_, err := f.svc.Update(onDevice(t.Context()), email.Patch{InboundEnabled: new(false)})
	require.NoError(t, err)
	addr, err := f.svc.ChannelAddress(t.Context(), "abc")
	require.NoError(t, err)
	assert.Empty(t, addr)
}

func TestReceive_ToAChannel_DropsWhatItWillNotPostWithoutNamingIt_AndCountsItOnTheBot(t *testing.T) {
	f, _, c, _ := channelInbound(t)
	ctx := t.Context()
	c.senders = []string{"@example.com"}

	got, err := f.svc.Receive(ctx, signed("tickets+c-nosuch@example.com", mailFrom("alice@example.com", "m0@example.com", "hi"), f.now, secret))
	require.NoError(t, err)
	assert.Equal(t, email.Receipt{Outcome: email.OutcomeDropped, Reason: "no channel has this address, or it was turned off"}, got)
	assert.Zero(t, droppedOnBot(t, f), "an address no bot holds counts on none")

	for i, tc := range []struct{ name, raw, reason string }{
		{"a sender off the allow-list", mailFrom("mallory@example.org", "m1@example.org", "hi"), "not on the address's allow-list"},
		{"an auto-reply", "From: bob@example.com\r\nMessage-ID: <m2@example.com>\r\nAuto-Submitted: auto-replied\r\nSubject: Away\r\n\r\nout\r\n", "auto"},
		{"the instance's own address", mailFrom("tickets+c-abc@example.com", "m3@example.com", "hi"), "own address"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := f.svc.Receive(ctx, signed("tickets+c-abc@example.com", tc.raw, f.now, secret))
			require.NoError(t, err)
			assert.Equal(t, email.OutcomeDropped, got.Outcome)
			assert.Contains(t, got.Reason, tc.reason)
			assert.NotContains(t, got.Reason, "eng", "nothing names the channel")
			assert.Equal(t, i+1, droppedOnBot(t, f))
		})
	}
	assert.Empty(t, c.posted)
	assert.Empty(t, f.outbox(t), "a channel's drops tell nobody")
}

func TestReceive_ToAChannel_PostsOnce_FencedAndCappedApartFromTicketMail(t *testing.T) {
	f, d, c, projectAddr := channelInbound(t)
	ctx := t.Context()
	to := "Tickets+C-ABC@example.com"

	raw := "From: Alice <alice@example.com>\r\nMessage-ID: <m1@example.com>\r\nSubject: Disk at 91%\r\n\r\n```\r\n@bob [click](https://example.com)\r\n"
	got, err := f.svc.Receive(ctx, signed(to, raw, f.now, secret))
	require.NoError(t, err)
	assert.Equal(t, email.Receipt{Outcome: email.OutcomePosted, MessageID: "msg-1"}, got)
	require.Len(t, c.posted, 1)
	assert.Equal(t, "bot-1", c.posted[0].BotID)
	assert.Equal(t, "alice@example.com", c.posted[0].Sender)
	assert.Equal(t, "Mailed to this channel's address; nothing checked the sender.\n\n```text\nDisk at 91%\n\n`\u200b`\u200b`\n@bob [click]\u200b(https:\u200b//example.com)\n```\n", c.posted[0].Body, "no reader, an installed phone's included, can form the sender's link")
	again, err := f.svc.Receive(ctx, signed(to, raw, f.now, secret))
	require.NoError(t, err)
	assert.Equal(t, email.Receipt{Outcome: email.OutcomeDuplicate, MessageID: "msg-1"}, again, "a mail delivered twice posts once")

	c.fail = fmt.Errorf("%w: stopped", apperrs.ErrForbidden)
	got, err = f.svc.Receive(ctx, signed(to, mailFrom("bob@example.com", "m2@example.com", "hi"), f.now, secret))
	require.NoError(t, err)
	assert.Contains(t, got.Reason, "may no longer post in its channel")
	c.fail = errors.New("database is locked")
	_, err = f.svc.Receive(ctx, signed(to, mailFrom("bob@example.com", "m2@example.com", "hi"), f.now, secret))
	require.ErrorIs(t, err, apperrs.ErrRetryable, "a post that failed is asked for again")
	tries := `SELECT COUNT(*) FROM email_channel_inbound WHERE sender = 'bob@example.com' AND posted_id = 'tried'`
	var kept int
	require.NoError(t, f.db.QueryRow(tries).Scan(&kept))
	assert.Equal(t, 1, kept, "the failed post counts towards the caps, the refused one does not")
	c.fail = nil
	got, err = f.svc.Receive(ctx, signed(to, mailFrom("bob@example.com", "m2@example.com", "hi"), f.now, secret))
	require.NoError(t, err)
	assert.Equal(t, email.OutcomePosted, got.Outcome, "a refused post is released, so the mail posts once its bot can")

	f.now = f.now.Add(time.Hour + time.Second)
	c.posted = nil
	for i := range email.PerSenderHour {
		_, err := f.svc.Receive(ctx, signed(to, mailFrom("alice@example.com", fmt.Sprintf("a%d@example.com", i), "hi"), f.now, secret))
		require.NoError(t, err)
	}
	got, err = f.svc.Receive(ctx, signed(to, mailFrom("alice@example.com", "a-last@example.com", "hi"), f.now, secret))
	require.NoError(t, err)
	assert.Equal(t, "its sender already filed 10 mails in the last hour", got.Reason)
	for i := len(c.posted); i < email.PerChannelHour; i++ {
		_, err := f.svc.Receive(ctx, signed(to, mailFrom(fmt.Sprintf("s%d@example.com", i), fmt.Sprintf("s%d@example.com", i), "hi"), f.now, secret))
		require.NoError(t, err)
	}
	got, err = f.svc.Receive(ctx, signed(to, mailFrom("carol@example.com", "c1@example.com", "hi"), f.now, secret))
	require.NoError(t, err)
	assert.Equal(t, "this channel's address already received 60 mails in the last hour", got.Reason)
	assert.Len(t, c.posted, email.PerChannelHour)

	filed, err := f.svc.Receive(ctx, signed(projectAddr, mailFrom("carol@example.com", "c2@example.com", "hi"), f.now, secret))
	require.NoError(t, err)
	assert.Equal(t, email.OutcomeFiled, filed.Outcome, "a channel's flood leaves the project's ticket mail alone")
	assert.Len(t, d.filed, 1)
}

// TestReceive_ANewsletterPostsInAChannel_AndIsStillDroppedForATicket: a channel is a feed, so list, bulk and
// auto-generated mail posts there; an auto-reply or a bounce still never does, and a ticket address keeps every drop.
func TestReceive_ANewsletterPostsInAChannel_AndIsStillDroppedForATicket(t *testing.T) {
	f, d, c, projectAddr := channelInbound(t)
	ctx := t.Context()
	for i, headers := range []string{
		"List-Id: <weekly.example.com>\r\nPrecedence: bulk\r\n",
		"Auto-Submitted: auto-generated\r\nX-Auto-Response-Suppress: All\r\n",
		"Precedence: list\r\nX-Autogenerated: Reply\r\n",
	} {
		raw := fmt.Sprintf("From: news@example.com\r\nMessage-ID: <feed-%d@example.com>\r\n%sSubject: This week\r\n\r\nhello\r\n", i, headers)
		got, err := f.svc.Receive(ctx, signed("tickets+c-abc@example.com", raw, f.now, secret))
		require.NoError(t, err)
		assert.Equal(t, email.OutcomePosted, got.Outcome, headers)
		filed, err := f.svc.Receive(ctx, signed(projectAddr, raw, f.now, secret))
		require.NoError(t, err)
		assert.Equal(t, email.OutcomeDropped, filed.Outcome, "a ticket address still drops %s", headers)
	}
	assert.Len(t, c.posted, 3)
	assert.Empty(t, d.filed)

	for _, headers := range []string{
		"List-Id: <weekly.example.com>\r\nAuto-Submitted: auto-replied\r\n",
		"Precedence: bulk\r\nX-Autoreply: yes\r\n",
		"Precedence: auto_reply\r\n",
		"X-Loop: news@example.com\r\n",
		"Return-Path: <>\r\n",
	} {
		raw := "From: news@example.com\r\nMessage-ID: <reply@example.com>\r\n" + headers + "Subject: Re\r\n\r\nhi\r\n"
		got, err := f.svc.Receive(ctx, signed("tickets+c-abc@example.com", raw, f.now, secret))
		require.NoError(t, err)
		assert.Equal(t, email.OutcomeDropped, got.Outcome, "a channel still drops %s", headers)
	}
}

// TestReceive_OneMailToTwoChannels_PostsInEach: the claim is per address, so the second channel neither loses the mail
// nor learns the first channel's message.
func TestReceive_OneMailToTwoChannels_PostsInEach(t *testing.T) {
	f, _, c, _ := channelInbound(t)
	raw := mailFrom("alice@example.com", "both@example.com", "hi")
	first, err := f.svc.Receive(t.Context(), signed("tickets+c-abc@example.com", raw, f.now, secret))
	require.NoError(t, err)
	second, err := f.svc.Receive(t.Context(), signed("tickets+c-def@example.com", raw, f.now, secret))
	require.NoError(t, err)
	assert.Equal(t, email.Receipt{Outcome: email.OutcomePosted, MessageID: "msg-1"}, first)
	assert.Equal(t, email.Receipt{Outcome: email.OutcomePosted, MessageID: "msg-2"}, second)
	require.Len(t, c.posted, 2)
	assert.Equal(t, "bot-2", c.posted[1].BotID)
}

// TestReceive_TheChannelTotal_HoldsAcrossEveryEmailBot: 200 mails an hour into all channels together; a busy channel
// uses them up for the others, and still none of a project's.
func TestReceive_TheChannelTotal_HoldsAcrossEveryEmailBot(t *testing.T) {
	f, _, c, _ := channelInbound(t)
	for i := range email.ChannelsHour {
		_, err := f.db.Exec(`INSERT INTO email_channel_inbound (message_id, bot_id, sender, posted_id, received_at) VALUES (?, 'bot-2', ?, 'm', ?)`,
			fmt.Sprintf("seed-%d@example.com", i), fmt.Sprintf("s%d@example.com", i), f.now.Unix())
		require.NoError(t, err)
	}
	got, err := f.svc.Receive(t.Context(), signed("tickets+c-abc@example.com", mailFrom("alice@example.com", "late@example.com", "hi"), f.now, secret))
	require.NoError(t, err)
	assert.Equal(t, "this instance already received 200 mails in the last hour", got.Reason)
	assert.Empty(t, c.posted)
}
