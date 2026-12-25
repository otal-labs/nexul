package main

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/automations"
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
		return botReport(t, f, conversationID, strings.Repeat(fingerprint, 32))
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

}

// TestCrashIntake_AReportWithNoMessageNamed_IsAStrangersToo: the crash automation's first version, which a workspace runs
// until someone merges the newer one, names no message, and what it files is still the sender's text. A crash ticket Nexul
// writes itself holds nothing from outside, so it stays the instance's own.
func TestCrashIntake_AReportWithNoMessageNamed_IsAStrangersToo(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	res, err := f.svc.crashIntakeSvc.Intake(asDefaultAutomation(), crashintake.Config{ProjectID: "project-general"}, crashPost(t, strings.Repeat("56", 32), "2.0.0"))
	require.NoError(t, err)
	require.Equal(t, crashintake.OutcomeFiled, res.Outcome)
	stranger, err := f.svc.ticketsSvc.StrangerWrote(t.Context(), res.TicketID)
	require.NoError(t, err)
	assert.True(t, stranger)

	rewritten := "Rewritten without the line."
	isStranger := func(id, why string) {
		t.Helper()
		_, err := f.svc.ticketsSvc.UpdateTicket(as(uOwner), id, "Rewritten", rewritten)
		require.NoError(t, err)
		stranger, err := f.svc.ticketsSvc.StrangerWrote(t.Context(), id)
		require.NoError(t, err)
		assert.True(t, stranger, why)
	}
	isStranger(res.TicketID, "rewriting its text makes it nobody else's")
	person, err := f.svc.crashIntakeSvc.Intake(as(uOwner), crashintake.Config{ProjectID: "project-general"}, crashPost(t, strings.Repeat("78", 32), "2.0.0"))
	require.NoError(t, err)
	isStranger(person.TicketID, "a report a person's token files is still the sender's text")
	for i, id := range []string{crashintake.AutomationID, crashintake.AutomationID + "-ws-2"} {
		old, err := f.svc.crashIntakeSvc.Intake(asDefaultAutomation(), crashintake.Config{ProjectID: "project-general"}, crashPost(t, strings.Repeat(fmt.Sprintf("%02x", 0x90+i), 32), "2.0.0"))
		require.NoError(t, err)
		_, err = f.db.Exec(`UPDATE tickets SET reporter_source = '', reporter_automation_id = ? WHERE id = ?`, id, old.TicketID)
		require.NoError(t, err)
		isStranger(old.TicketID, "one filed before its source was kept")
	}
	assert.True(t, slices.ContainsFunc(automations.DefaultDefinitions(), func(d automations.DefaultDefinition) bool { return d.ID == crashintake.AutomationID }), "the shipped automation keeps this id")

	desk := crashTicketDesk{tickets: f.svc.ticketsSvc, statuses: f.store.Statuses, types: f.store.TicketTypes, projects: f.store.Projects, users: f.store.Users, merges: f.store.Tickets}
	own, err := desk.File(t.Context(), "", "project-general", "web crashed: exit 137", "Service `web` of stack `shop` went down: exit 137.", "")
	require.NoError(t, err)
	stranger, err = f.svc.ticketsSvc.StrangerWrote(t.Context(), own)
	require.NoError(t, err)
	assert.False(t, stranger)
}

// botReport posts a crash report in a channel through a bot of its own, as a crash sender does.
func botReport(t *testing.T, f permFixture, conversationID, fingerprint string) crashintake.Post {
	t.Helper()
	post := crashPost(t, fingerprint, "2.0.0")
	bot, err := f.svc.botwebhookSvc.Create(as(uOwner), conversationID, "Crashes "+fingerprint[:2], "")
	require.NoError(t, err)
	m, err := f.svc.chatSvc.PostBotMessage(t.Context(), chat.BotPost{ConversationID: conversationID, BotID: bot.ID, Name: "Crashes", Body: post.Content, CreatorID: uOwner})
	require.NoError(t, err)
	post.MessageID = m.ID
	return post
}

// TestCrashIntake_FiledByHandAtTheSameMoment_IsOneTicket: whoever comes second answers with the ticket the first made,
// which is linked to the report and so counts as a stranger's, whichever of the two it was.
func TestCrashIntake_FiledByHandAtTheSameMoment_IsOneTicket(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	cfg := crashintake.Config{ProjectID: "project-general"}
	for i := range 10 {
		post := botReport(t, f, f.channel.ID, strings.Repeat(fmt.Sprintf("%02x", i+1), 32))
		var made tickets.FeedbackResult
		var res crashintake.Result
		var handErr, intakeErr error
		var wg sync.WaitGroup
		start := make(chan struct{})
		wg.Go(func() {
			<-start
			made, handErr = f.svc.ticketsSvc.CreateFromMessage(as(uOwner), tickets.MessageTicket{MessageID: post.MessageID, ProjectID: cfg.ProjectID})
		})
		wg.Go(func() {
			<-start
			res, intakeErr = f.svc.crashIntakeSvc.Intake(asDefaultAutomation(), cfg, post)
		})
		close(start)
		wg.Wait()
		require.NoError(t, handErr)
		require.NoError(t, intakeErr)
		require.Equal(t, made.Ticket.ID, res.TicketID)
		stranger, err := f.svc.ticketsSvc.StrangerWrote(t.Context(), res.TicketID)
		require.NoError(t, err)
		require.True(t, stranger)
	}
	var filed int
	require.NoError(t, f.db.QueryRow(`SELECT COUNT(*) FROM messages WHERE ticket_id IS NOT NULL`).Scan(&filed))
	assert.Equal(t, 10, filed)
}

// TestCrashIntake_AMessageTheCallerCannotUse_ReadsAsNoMessage: a private channel's report, another workspace's and a
// person's message are answered word for word like an id nobody ever used, by the intake and by filing it by hand.
func TestCrashIntake_AMessageTheCallerCannotUse_ReadsAsNoMessage(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	cfg := crashintake.Config{ProjectID: "project-general"}
	leads, err := f.svc.chatSvc.CreatePrivateChannel(as(uOwner), "workspace-default", uOwner, "leads", chat.KindChannel, nil)
	require.NoError(t, err)
	ws, err := f.svc.tenancySvc.Create(as(uOwner), uOwner, "Globex")
	require.NoError(t, err)
	far, err := f.svc.chatSvc.CreateChannel(as(uOwner), ws.ID, uOwner, "far")
	require.NoError(t, err)
	person, err := f.svc.chatSvc.PostMessage(t.Context(), f.channel.ID, uOwner, "It crashed")
	require.NoError(t, err)
	deleted := botReport(t, f, f.channel.ID, strings.Repeat("ab", 32)).MessageID
	_, err = f.db.Exec(`UPDATE messages SET deleted_at = updated_at, body = '' WHERE id = ?`, deleted)
	require.NoError(t, err)
	hidden := map[string]string{
		"a private channel's": botReport(t, f, leads.ID, strings.Repeat("ac", 32)).MessageID,
		"another workspace's": botReport(t, f, far.ID, strings.Repeat("ad", 32)).MessageID,
		"a deleted one":       deleted,
		"nobody's":            "m-never",
	}
	intake := func(ctx context.Context, id string) string {
		post := crashPost(t, strings.Repeat("ae", 32), "2.0.0")
		post.MessageID = id
		_, err := f.svc.crashIntakeSvc.Intake(ctx, cfg, post)
		require.ErrorIs(t, err, apperrs.ErrNotFound)
		return strings.ReplaceAll(err.Error(), id, "ID")
	}
	byHand := func(id string) string {
		_, err := f.svc.ticketsSvc.CreateFromMessage(as(uWriter), tickets.MessageTicket{MessageID: id, ProjectID: cfg.ProjectID})
		require.ErrorIs(t, err, apperrs.ErrNotFound)
		return strings.ReplaceAll(err.Error(), id, "ID")
	}
	for kind, id := range hidden {
		for _, ctx := range []context.Context{asDefaultAutomation(), as(uWriter)} {
			assert.Equal(t, intake(ctx, "m-never"), intake(ctx, id), kind)
		}
		assert.Equal(t, byHand("m-never"), byHand(id), kind)
	}
	assert.Equal(t, intake(asDefaultAutomation(), "m-never"), intake(asDefaultAutomation(), person.ID), "a person's message is no bot's report")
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
	assert.NoError(t, integrations.RequireScope("POST", "/api/crash-reports", []string{"tickets:write"}))
	assert.Error(t, integrations.RequireScope("POST", "/api/crash-reports", []string{"tickets:read"}))
}
