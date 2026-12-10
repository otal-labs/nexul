package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/attachments"
	"github.com/otal-labs/nexul/internal/email"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/tickets"
	"github.com/otal-labs/nexul/internal/workspace"
)

// TestInboundEmail_AHostileMailFilesOneQuietTicket posts a spoofed HTML-only mail that mentions a member, with a file,
// twice, through the real tickets, attachments and notifications: one ticket in the backlog, labelled, its reporter
// the mail, its file kept, and nobody told when it lands or moves.
func TestInboundEmail_AHostileMailFilesOneQuietTicket(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	owner := as(uOwner)
	secret := "0123456789abcdef0123456789abcdef"
	_, err := f.svc.emailSvc.Update(owner, email.Patch{InboundAddress: new("tickets@example.com"), InboundSecret: new(secret), InboundEnabled: new(true)})
	require.NoError(t, err)
	addr, err := f.svc.emailSvc.SetProjectAddress(owner, "project-general", true)
	require.NoError(t, err)
	raw := "From: \"u-owner\" <u-owner@example.com>\r\nMessage-ID: <hostile@example.com>\r\nSubject: Please look @u-writer\r\n" +
		"Content-Type: multipart/mixed; boundary=b\r\n\r\n" +
		"--b\r\nContent-Type: text/html\r\n\r\n<p>Hey [@u-writer](/people/u-writer) and @u-writer</p><script>x()</script>\r\n" +
		"--b\r\nContent-Type: text/plain\r\nContent-Disposition: attachment; filename=\"log.txt\"\r\n\r\nboom\r\n--b--\r\n"
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(ts + "\n" + addr.Address + "\n" + raw))
	delivery := func() email.Delivery {
		return email.Delivery{Timestamp: ts, Recipient: addr.Address, Signature: "sha256=" + hex.EncodeToString(mac.Sum(nil)), Body: strings.NewReader(raw)}
	}

	got, err := f.svc.emailSvc.Receive(context.Background(), delivery())
	require.NoError(t, err)
	require.Equal(t, email.OutcomeFiled, got.Outcome)
	again, err := f.svc.emailSvc.Receive(context.Background(), delivery())
	require.NoError(t, err)
	assert.Equal(t, email.Receipt{Outcome: email.OutcomeDuplicate, TicketID: got.TicketID}, again)

	tk, err := f.svc.ticketsSvc.Get(owner, got.TicketID)
	require.NoError(t, err)
	assert.Equal(t, tickets.Reporter{Kind: tickets.ReporterKindEmail, Source: "u-owner@example.com"}, tk.Reporter)
	assert.Equal(t, []string{"email"}, tk.Labels)
	assert.Equal(t, "Please look @u-writer", tk.Title)
	assert.NotContains(t, tk.Body, "<script>")
	backlog, err := issueDesk{statuses: f.store.Statuses}.firstOfStage(owner, "project-general", workspace.StatusKindBacklog)
	require.NoError(t, err)
	assert.Equal(t, backlog, string(tk.Status))
	files, err := f.svc.attachmentsSvc.List(owner, attachments.Owner{TicketID: tk.ID})
	require.NoError(t, err)
	require.Len(t, files, 1)
	assert.Equal(t, "log.txt", files[0].Name)

	_, err = f.svc.ticketsSvc.UpdateStatus(owner, tk.ID, tickets.StatusDone)
	require.NoError(t, err)
	for topic, handle := range map[string]func(context.Context, *workspace.NotificationService, eventbus.Event) error{
		tickets.TopicCreated: workspace.HandleTicketCreated, tickets.TopicStatusChanged: workspace.HandleTicketStatusChanged,
	} {
		var payload []byte
		require.NoError(t, f.db.QueryRow(`SELECT payload FROM outbox WHERE topic = ? AND json_extract(payload, '$.ticket.id') = ?`, topic, tk.ID).Scan(&payload))
		require.NoError(t, handle(context.Background(), f.svc.notifSvc, eventbus.Event{ID: "evt-" + topic, Topic: topic, Payload: payload}))
	}
	var told int
	require.NoError(t, f.db.QueryRow(`SELECT COUNT(*) FROM notifications WHERE subject_id = ?`, tk.ID).Scan(&told))
	assert.Zero(t, told, "a mention inside a mail tells nobody")
}
