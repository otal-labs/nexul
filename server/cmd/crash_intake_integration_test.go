package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/chat"
	"github.com/otal-labs/nexul/internal/crashintake"
	"github.com/otal-labs/nexul/internal/integrations"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/tickets"
	"github.com/otal-labs/nexul/internal/workspace"
)

// fixedBuilds answers every fix as merged into the build, or none.
type fixedBuilds bool

func (f fixedBuilds) MergedInto(context.Context, string, string, int, string) (bool, error) {
	return bool(f), nil
}

func crashPost(t *testing.T, fingerprint, version string) crashintake.Post {
	t.Helper()
	fields := []map[string]string{
		{"name": "Contract", "value": crashintake.Contract}, {"name": "Fingerprint", "value": fingerprint},
		{"name": "Kind", "value": "native-process"}, {"name": "App version", "value": version},
		{"name": "Build commit", "value": strings.Repeat("e", 40)}, {"name": "Signature", "value": "SIGSEGV"},
		{"name": "Stack", "value": "renderPanel"},
	}
	raw, err := json.Marshal([]map[string]any{{"fields": fields}})
	require.NoError(t, err)
	return crashintake.Post{Content: crashintake.FingerprintLine + fingerprint, Embeds: raw}
}

// asDefaultAutomation is a request as the gateway gives a shipped default automation: no creator, its workspace only.
func asDefaultAutomation() context.Context {
	return withTestMemo(identity.WithActor(context.Background(), identity.Actor{
		Automation: &identity.AutomationRef{ID: "default-crash-intake", Name: "Crash intake", WorkspaceID: "workspace-default"},
	}))
}

// TestCrashIntake_ADefaultAutomationFilesNotesAndFilesARegression walks one crash through the real tickets and chat: a
// bug for the first report, one running note for the repeats, and a high-priority bug found in it once it is done and
// the build holds its fix.
func TestCrashIntake_ADefaultAutomationFilesNotesAndFilesARegression(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	ctx := asDefaultAutomation()
	desk := crashIntakeDesk{tickets: f.svc.ticketsSvc, statuses: f.store.Statuses, types: f.store.TicketTypes}
	notes := crashIntakeNotes{tickets: f.svc.ticketsSvc, chat: f.svc.chatSvc, projects: f.store.Projects, users: f.store.Users}
	fingerprint := strings.Repeat("12", 32)
	cfg := crashintake.Config{ProjectID: "project-general"}
	svc := crashintake.NewService(desk, notes, fixedBuilds(true), nil)

	res, err := svc.Intake(ctx, cfg, crashPost(t, fingerprint, "2.0.0"))
	require.NoError(t, err)
	require.Equal(t, crashintake.OutcomeFiled, res.Outcome)
	filed, err := f.svc.ticketsSvc.Get(as(uOwner), res.TicketID)
	require.NoError(t, err)
	assert.Equal(t, "ticket-type-bug", filed.TypeID)
	assert.Equal(t, "Crash: SIGSEGV in renderPanel (native-process)", filed.Title)
	links, err := f.svc.ticketsSvc.Links(as(uOwner), filed.ID)
	require.NoError(t, err)
	assert.True(t, links.OriginUnknown)

	for _, version := range []string{"2.0.0", "2.1.0"} {
		res, err = svc.Intake(ctx, cfg, crashPost(t, fingerprint, version))
		require.NoError(t, err)
		assert.Equal(t, crashintake.Result{Outcome: crashintake.OutcomeSeenAgain, TicketID: filed.ID}, res)
	}
	thread, err := f.svc.chatSvc.TicketNotes(as(uOwner), filed.ID, uOwner)
	require.NoError(t, err)
	require.Len(t, thread.Notes, 1, "repeats update one note in place")
	files, err := f.svc.chatSvc.NoteFiles(as(uOwner), thread.Notes)
	require.NoError(t, err)
	note := files[thread.Notes[0].AttachmentID]
	assert.Equal(t, "crash-seen-again.md", note.Name)
	assert.Contains(t, note.Markdown, "Reports: 2")
	assert.Contains(t, note.Markdown, "Versions: 2.0.0, 2.1.0")
	assert.Equal(t, uOwner, thread.Notes[0].AuthorID, "posted on the workspace Owner's behalf")

	moveToDone(t, f, filed.ID)
	require.NoError(t, f.svc.ticketsSvc.LinkPR(as(uOwner), filed.ID, tickets.PRRef{Owner: "acme", Repo: "app", Number: 9}))
	_, err = f.store.Tickets.MarkPRState(context.Background(), "acme", "app", 9, tickets.PRStateMerged)
	require.NoError(t, err)

	res, err = svc.Intake(ctx, cfg, crashPost(t, fingerprint, "2.2.0"))
	require.NoError(t, err)
	require.Equal(t, crashintake.OutcomeRegression, res.Outcome)
	regression, err := f.svc.ticketsSvc.Get(as(uOwner), res.TicketID)
	require.NoError(t, err)
	assert.Equal(t, []string{crashintake.DefaultLabel}, regression.Labels)
	assert.Equal(t, 0, regression.Position, "the top of its column")
	assert.Equal(t, tickets.PriorityHigh, regression.Priority)
	links, err = f.svc.ticketsSvc.Links(as(uOwner), regression.ID)
	require.NoError(t, err)
	require.NotNil(t, links.FoundIn)
	assert.Equal(t, filed.ID, links.FoundIn.ID)
}

// TestCrashIntake_ATicketFromABotsReport_IsAStrangers files a report the way the shipped automation does, naming the
// message: whoever holds the bot's address wrote it, so the ticket is linked to the message, counts as a stranger's and
// its filing starts no auto play. A report someone already filed by hand files no second ticket.
func TestCrashIntake_ATicketFromABotsReport_IsAStrangers(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	ctx, cfg := asDefaultAutomation(), crashintake.Config{ProjectID: "project-general"}
	report := func(conversationID, fingerprint string) crashintake.Post {
		post := crashPost(t, strings.Repeat(fingerprint, 32), "2.0.0")
		bot, err := f.svc.botwebhookSvc.Create(as(uOwner), conversationID, "Crashes "+fingerprint, "")
		require.NoError(t, err)
		m, err := f.svc.chatSvc.PostBotMessage(t.Context(), chat.BotPost{ConversationID: conversationID, BotID: bot.ID, Name: "Crashes", Body: post.Content, CreatorID: uOwner})
		require.NoError(t, err)
		post.MessageID = m.ID
		return post
	}

	post := report(f.channel.ID, "12")
	res, err := f.svc.crashIntakeSvc.Intake(ctx, cfg, post)
	require.NoError(t, err)
	require.Equal(t, crashintake.OutcomeFiled, res.Outcome)
	stranger, err := f.svc.ticketsSvc.StrangerWrote(t.Context(), res.TicketID)
	require.NoError(t, err)
	assert.True(t, stranger)
	m, _, err := f.svc.chatSvc.MessageForTicket(as(uOwner), post.MessageID)
	require.NoError(t, err)
	assert.Equal(t, res.TicketID, m.TicketID, "the report links to its ticket")
	var quiet bool
	require.NoError(t, f.db.QueryRow(`SELECT json_extract(payload, '$.quiet') FROM outbox WHERE topic = 'ticket.created' AND json_extract(payload, '$.ticket.id') = ?`, res.TicketID).Scan(&quiet))
	assert.True(t, quiet)

	byHand := report(f.channel.ID, "34")
	made, err := f.svc.ticketsSvc.CreateFromMessage(as(uOwner), tickets.MessageTicket{MessageID: byHand.MessageID, ProjectID: cfg.ProjectID})
	require.NoError(t, err)
	res, err = f.svc.crashIntakeSvc.Intake(ctx, cfg, byHand)
	require.NoError(t, err)
	assert.Equal(t, crashintake.OutcomeIgnored, res.Outcome)
	assert.Equal(t, made.Ticket.ID, res.TicketID)

	closed, err := f.svc.chatSvc.CreatePrivateChannel(as(uOwner), "workspace-default", uOwner, "leads", chat.KindChannel, nil)
	require.NoError(t, err)
	private := report(closed.ID, "56")
	_, err = f.svc.crashIntakeSvc.Intake(ctx, cfg, private)
	require.ErrorIs(t, err, apperrs.ErrNotFound, "an automation with no person names no message its workspace can't read")
	person, err := f.svc.chatSvc.PostMessage(t.Context(), f.channel.ID, uOwner, private.Content)
	require.NoError(t, err)
	private.MessageID = person.ID
	_, err = f.svc.crashIntakeSvc.Intake(as(uOwner), cfg, private)
	require.ErrorIs(t, err, apperrs.ErrInvalid, "a person's message is not a bot's report")
}

func moveToDone(t *testing.T, f permFixture, ticketID string) {
	t.Helper()
	statuses, err := f.store.Statuses.ListByProject(context.Background(), "project-general")
	require.NoError(t, err)
	for _, st := range statuses {
		if st.Kind != workspace.StatusKindDone {
			continue
		}
		_, err := f.svc.ticketsSvc.UpdateStatus(as(uOwner), ticketID, tickets.Status(st.ID))
		require.NoError(t, err)
		return
	}
	t.Fatal("the project has no done column")
}

func TestCrashIntake_AnAutomationTokenWithTicketsWriteReachesTheRoute(t *testing.T) {
	t.Parallel()
	assert.True(t, integrations.ScopeAllows("POST", "/api/crash-reports", []string{"tickets:write"}))
	assert.False(t, integrations.ScopeAllows("POST", "/api/crash-reports", []string{"tickets:read"}))
}
