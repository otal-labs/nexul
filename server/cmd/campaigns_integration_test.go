package main

import (
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
	"github.com/otal-labs/nexul/internal/tickets"
)

// TestCampaigns_FileOneTicketPerFailingStackWhileSwitchedOn walks a campaign through the wired services: who may switch
// it, which plays it may name, and that a stack has one open ticket for a rule however often the campaign runs.
func TestCampaigns_FileOneTicketPerFailingStackWhileSwitchedOn(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	d := f.svc.deploySvc
	openStacksToTicketReaders(t, f)
	_, err := f.db.Exec(`INSERT INTO stacks (id, project_id, name, slug, machine, strategy, created_at, updated_at) VALUES ('s-two', ?, 'worker', 'worker', 'm1', 'run', 1, 1);
		INSERT INTO plays (id, workspace_id, label, type, instructions, enabled, created_at, updated_at) VALUES
			('p-fix', 'workspace-default', 'Add a runbook', 'ticket', 'x', 1, 1, 1), ('p-doc', 'workspace-default', 'Tidy', 'doc', 'x', 1, 1, 1)`, pGeneral)
	require.NoError(t, err)
	require.NoError(t, d.LookAtScorecards(t.Context(), deploy.ScorecardScope{}))
	set := func(user string, rule deploy.ScorecardRule, play string, enabled bool) ([]deploy.Campaign, error) {
		return d.SetCampaign(as(user), pGeneral, rule, deploy.CampaignChange{PlayID: &play, Enabled: &enabled})
	}
	before := len(projectTickets(t, f))
	filed := func() []*tickets.Ticket { return projectTickets(t, f)[before:] }
	event := func(topic string, payload any) eventbus.Event {
		raw, err := json.Marshal(payload)
		require.NoError(t, err)
		return eventbus.Event{Topic: topic, Payload: raw}
	}
	changed := event(deploy.TopicCampaignChanged, deploy.CampaignChangedEvent{ProjectID: pGeneral, Rule: deploy.RuleRunbook, Enabled: true})

	for _, user := range []string{uReader, uWriter} {
		_, err = set(user, deploy.RuleRunbook, "p-fix", true)
		require.ErrorIs(t, err, apperrs.ErrForbidden, "%s can't both change stacks and write tickets", user)
	}
	_, err = d.Campaigns(as(uOutsider), pGeneral)
	require.Error(t, err)
	for _, bad := range []deploy.Campaign{{Rule: deploy.RuleBackups}, {Rule: "tests"}, {Rule: deploy.RuleOwner, PlayID: "p-doc"}} {
		_, err = set(uOwner, bad.Rule, bad.PlayID, true)
		require.ErrorIs(t, err, apperrs.ErrInvalid, "%+v", bad)
	}
	require.NoError(t, d.HandleCampaignChanged(t.Context(), changed))
	assert.Empty(t, filed(), "a project has no campaign until someone switches one on")

	list, err := set(uOwner, deploy.RuleRunbook, "p-fix", true)
	require.NoError(t, err)
	assert.Contains(t, list, deploy.Campaign{Rule: deploy.RuleRunbook, PlayID: "p-fix", Play: "Add a runbook", Enabled: true, Failing: 2})
	require.NoError(t, d.HandleCampaignChanged(t.Context(), changed))
	require.NoError(t, d.HandleCampaignChanged(t.Context(), changed))
	require.Len(t, filed(), 2, "one per failing stack, however often it runs")
	first := filed()[0]
	assert.Contains(t, first.Title, "has no runbook")
	assert.Contains(t, first.Body, "run the play `Add a runbook` on this ticket. Nothing has started it.")
	assert.Empty(t, first.Reporter.Login, "filed by the instance, whose tickets start no auto play")

	_, err = f.db.Exec(`UPDATE tickets SET status = 'done' WHERE id = ?`, first.ID)
	require.NoError(t, err)
	stackOf := func(ticketID string) (id string) {
		require.NoError(t, f.db.QueryRow(`SELECT stack_id FROM scorecard_campaign_tickets WHERE ticket_id = ?`, ticketID).Scan(&id))
		return id
	}
	again := event(deploy.TopicRuleFailing, deploy.RuleFailingEvent{ProjectID: pGeneral, StackID: stackOf(first.ID), Rule: deploy.RuleRunbook})
	require.NoError(t, d.HandleRuleFailing(t.Context(), again))
	require.Len(t, filed(), 3, "the rule failed again after its ticket was done")

	_, err = set(uOwner, deploy.RuleRunbook, "", false)
	require.NoError(t, err)
	_, err = f.db.Exec(`UPDATE tickets SET status = 'done' WHERE project_id = ?`, pGeneral)
	require.NoError(t, err)
	require.NoError(t, d.HandleRuleFailing(t.Context(), again))
	assert.Len(t, filed(), 3, "switched off it files no more, and the filed ones stay")
}

// TestCampaigns_LeaveOutAStackSomeTicketReaderCannotOpen: a ticket names its stack to everyone who reads the project's
// tickets, so a stack hidden from one of them gets none, whoever switched the campaign on and whenever it fails.
func TestCampaigns_LeaveOutAStackSomeTicketReaderCannotOpen(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	d := f.svc.deploySvc
	openStacksToTicketReaders(t, f)
	_, err := f.db.Exec(`INSERT INTO stacks (id, project_id, name, slug, machine, strategy, created_at, updated_at) VALUES ('s-hidden', ?, 'secret-api', 'secret-api', 'm1', 'run', 1, 1)`, pGeneral)
	require.NoError(t, err)
	_, err = f.db.Exec(`INSERT INTO permission_overwrites (resource_type, resource_id, target, user_id, allow, deny, created_at, updated_at) VALUES ('stack', 's-hidden', 'person', ?, '[]', '["stacks:read"]', 1, 1)`, uReader)
	require.NoError(t, err)
	require.NoError(t, d.LookAtScorecards(t.Context(), deploy.ScorecardScope{}))
	before := len(projectTickets(t, f))
	update := tool(t, deploy.MCPTools(d), "campaign_update")
	call := func(args string) string {
		out, err := update.Call(as(uOwner), json.RawMessage(args))
		require.NoError(t, err)
		raw, err := json.Marshal(out)
		require.NoError(t, err)
		return string(raw)
	}
	handle := func(topic string, payload any) {
		raw, err := json.Marshal(payload)
		require.NoError(t, err)
		consume := d.HandleCampaignChanged
		if topic == deploy.TopicRuleFailing {
			consume = d.HandleRuleFailing
		}
		require.NoError(t, consume(t.Context(), eventbus.Event{Topic: topic, Payload: raw}))
	}

	_, err = update.Call(as(uOwner), json.RawMessage(`{"project_id":"`+pGeneral+`","enabled":true}`))
	require.ErrorIs(t, err, apperrs.ErrInvalid, "a switch with no rule named must not answer as if it was thrown")
	call(`{"project_id":"` + pGeneral + `","rule":"runbook","enabled":true}`)
	handle(deploy.TopicCampaignChanged, deploy.CampaignChangedEvent{ProjectID: pGeneral, Rule: deploy.RuleRunbook, Enabled: true})
	handle(deploy.TopicRuleFailing, deploy.RuleFailingEvent{ProjectID: pGeneral, StackID: "s-hidden", Rule: deploy.RuleRunbook})
	filed := projectTickets(t, f)[before:]
	require.Len(t, filed, 1, "the fixture's own stack, which every ticket reader opens")
	assert.NotContains(t, filed[0].Title+filed[0].Body, "secret-api")

	leftOut := func(user string) (failing, left int) {
		list, err := d.Campaigns(as(user), pGeneral)
		require.NoError(t, err)
		for _, c := range list {
			if c.Rule == deploy.RuleRunbook {
				failing, left = c.Failing, c.LeftOut
			}
		}
		return failing, left
	}
	failing, left := leftOut(uOwner)
	assert.Equal(t, []int{2, 1}, []int{failing, left}, "whoever reads the hidden stack is told one is left out")
	failing, left = leftOut(uReader)
	assert.Equal(t, []int{1, 0}, []int{failing, left}, "the number is no hint to someone who can't see it")
}

// TestCampaignUpdate_ChangesOnlyWhatItNames: naming a play leaves a running campaign on, and switching keeps its play.
func TestCampaignUpdate_ChangesOnlyWhatItNames(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	_, err := f.db.Exec(`INSERT INTO plays (id, workspace_id, label, type, instructions, enabled, created_at, updated_at) VALUES ('p-fix', 'workspace-default', 'Add a runbook', 'ticket', 'x', 1, 1, 1)`)
	require.NoError(t, err)
	update := tool(t, deploy.MCPTools(f.svc.deploySvc), "campaign_update")
	stored := func(args string) (play string, enabled bool) {
		_, err := update.Call(as(uOwner), json.RawMessage(`{"project_id":"`+pGeneral+`","rule":"runbook",`+args+`}`))
		require.NoError(t, err)
		require.NoError(t, f.db.QueryRow(`SELECT play_id, enabled FROM scorecard_campaigns WHERE rule = 'runbook'`).Scan(&play, &enabled))
		return play, enabled
	}

	_, on := stored(`"enabled":true`)
	assert.True(t, on)
	play, on := stored(`"play_id":"p-fix"`)
	assert.Equal(t, "p-fix", play)
	assert.True(t, on, "naming a play leaves it on")
	play, on = stored(`"enabled":false`)
	assert.False(t, on)
	assert.Equal(t, "p-fix", play, "switching it keeps its play")
	play, _ = stored(`"play_id":""`)
	assert.Empty(t, play)
}

// TestCampaigns_OverHTTPAndMCP_KnowWhoIsAsking: a play hidden from someone is no play to them on either road, and the
// campaign keeps who changed it.
func TestCampaigns_OverHTTPAndMCP_KnowWhoIsAsking(t *testing.T) {
	t.Parallel()
	db := migrated.DB(t)
	h, store, svc := routerOver(t, db)
	seedPermFixture(t, db, svc, store)
	_, err := db.Exec(`UPDATE roles SET permissions = json_insert(permissions, '$[#]', 'stacks:write', '$[#]', 'stacks:read') WHERE id = 'role-writer';
		INSERT INTO plays (id, workspace_id, label, type, instructions, enabled, created_at, updated_at) VALUES ('p-hidden', 'workspace-default', 'Quiet layoffs', 'ticket', 'x', 1, 1, 1);
		INSERT INTO permission_overwrites (resource_type, resource_id, target, user_id, allow, deny, created_at, updated_at) VALUES ('play', 'p-hidden', 'person', ?, '[]', '["plays:read"]', 1, 1)`, uWriter)
	require.NoError(t, err)
	token := func(user string) string {
		raw, _, err := svc.authSvc.MintPAT(t.Context(), user, "campaigns")
		require.NoError(t, err)
		return raw
	}
	roads := map[string]func(token, args string) string{
		"HTTP": func(token, args string) string {
			return callAPI(t, h, http.MethodPut, "/api/projects/"+pGeneral+"/campaigns/runbook", token, args).Body.String()
		},
		"MCP": func(token, args string) string {
			return callMCP(t, h, token, "tools/call", "campaign_update", `{"project_id":"`+pGeneral+`","rule":"runbook",`+strings.TrimPrefix(args, "{")).Body.String()
		},
	}
	for name, change := range roads {
		assert.NotContains(t, change(token(uWriter), `{"play_id":"p-hidden","enabled":true}`), "Quiet layoffs", name)
		assert.Contains(t, change(token(uWriter), `{"play_id":"p-hidden","enabled":true}`), "pick a play that runs", name)
		assert.Contains(t, change(token(uOwner), `{"play_id":"p-hidden","enabled":true}`), "Quiet layoffs", name)
		var by, announced string
		require.NoError(t, db.QueryRow(`SELECT updated_by FROM scorecard_campaigns WHERE rule = 'runbook'`).Scan(&by))
		require.NoError(t, db.QueryRow(`SELECT json_extract(payload, '$.actor_id') FROM outbox WHERE topic = ? ORDER BY rowid DESC LIMIT 1`, deploy.TopicCampaignChanged).Scan(&announced))
		assert.Equal(t, []string{uOwner, uOwner}, []string{by, announced}, name)
		_, err := db.Exec(`DELETE FROM scorecard_campaigns; DELETE FROM outbox`)
		require.NoError(t, err)
	}
}

// openStacksToTicketReaders gives every role that reads the project's tickets its stacks too.
func openStacksToTicketReaders(t *testing.T, f permFixture) {
	t.Helper()
	_, err := f.db.Exec(`UPDATE roles SET permissions = json_insert(permissions, '$[#]', 'stacks:read')
		WHERE is_owner_role = 0 AND permissions LIKE '%tickets:read%' AND permissions NOT LIKE '%stacks:read%'`)
	require.NoError(t, err)
}

// TestCampaigns_ATicketMergedAwayIsOpenWhileItsSurvivorIs: a person folds the campaign's ticket into one that already
// covers the gap, so the stack has its open ticket and the rule failing again files no second one.
func TestCampaigns_ATicketMergedAwayIsOpenWhileItsSurvivorIs(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	d := f.svc.deploySvc
	openStacksToTicketReaders(t, f)
	require.NoError(t, d.LookAtScorecards(t.Context(), deploy.ScorecardScope{}))
	on := true
	_, err := d.SetCampaign(as(uOwner), pGeneral, deploy.RuleRunbook, deploy.CampaignChange{Enabled: &on})
	require.NoError(t, err)
	fails := func() []*tickets.Ticket {
		raw, err := json.Marshal(deploy.RuleFailingEvent{ProjectID: pGeneral, StackID: f.stack, Rule: deploy.RuleRunbook})
		require.NoError(t, err)
		require.NoError(t, d.HandleRuleFailing(t.Context(), eventbus.Event{Topic: deploy.TopicRuleFailing, Payload: raw}))
		return projectTickets(t, f)
	}
	filed := fails()
	campaigns := filed[len(filed)-1]
	require.Contains(t, campaigns.Title, "has no runbook")
	_, err = f.svc.ticketsSvc.Merge(onDevice(uOwner), campaigns.ID, f.ticket.ID)
	require.NoError(t, err)
	assert.Len(t, fails(), len(filed), "the ticket it was merged into is still open")

	_, err = f.db.Exec(`UPDATE tickets SET status = 'done', position = 9 WHERE id = ?`, f.ticket.ID)
	require.NoError(t, err)
	assert.Len(t, fails(), len(filed)+1, "that one is done and the rule fails again")
}

// TestStackTickets_FiledAgainAfterACrashAreTheSameTicket: the server stops between filing a ticket and keeping its id, so the
// event comes again and finds nothing kept.
func TestStackTickets_FiledAgainAfterACrashAreTheSameTicket(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	d := f.svc.deploySvc
	openStacksToTicketReaders(t, f)
	switchCrashTickets(t, f, f.stack, true)
	require.NoError(t, d.LookAtScorecards(t.Context(), deploy.ScorecardScope{}))
	on := true
	_, err := d.SetCampaign(as(uOwner), pGeneral, deploy.RuleRunbook, deploy.CampaignChange{Enabled: &on})
	require.NoError(t, err)
	before := len(projectTickets(t, f))
	deliver := func() []*tickets.Ticket {
		raw, err := json.Marshal(deploy.RuleFailingEvent{ProjectID: pGeneral, StackID: f.stack, Rule: deploy.RuleRunbook})
		require.NoError(t, err)
		require.NoError(t, d.HandleRuleFailing(t.Context(), eventbus.Event{Topic: deploy.TopicRuleFailing, Payload: raw}))
		require.NoError(t, d.HandleContainerStopped(t.Context(), crashEvent(t, deploy.TopicContainerStopped, f.stack, "o1")))
		return projectTickets(t, f)[before:]
	}
	first := deliver()
	require.Len(t, first, 2, "the campaign's and the crash's")
	for _, table := range []string{"scorecard_campaign_tickets", "stack_crash_tickets"} {
		_, err = f.db.Exec(`DELETE FROM ` + table)
		require.NoError(t, err)
	}
	assert.Len(t, deliver(), 2)

	_, err = f.db.Exec(`UPDATE tickets SET status = 'done' WHERE project_id = ?`, pGeneral)
	require.NoError(t, err)
	next := deliver()
	require.Len(t, next, 4, "both are done, so the next failure and the next crash get new ones")

	_, err = f.db.Exec(`DELETE FROM scorecard_campaign_tickets; DELETE FROM tickets WHERE project_id = ? AND status != 'done' AND id != ?`, pGeneral, f.ticket.ID)
	require.NoError(t, err)
	again := deliver()
	require.Len(t, again, 4, "the newer two were deleted, so nothing is on record, and the older ones are done")
	open := slices.DeleteFunc(again, func(tk *tickets.Ticket) bool { return tk.Status == "done" })
	assert.Len(t, open, 2, "a live crash and a failing rule each have an open ticket")
}

// TestStackTickets_AMovedStackOrTicketStartsAnew: a stack in another project has other people looking after it, and a ticket
// in another workspace is read by people who know nothing of the stack. A ticket moved inside the workspace goes on.
func TestStackTickets_AMovedStackOrTicketStartsAnew(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	d, owner := f.svc.deploySvc, as(uOwner)
	switchCrashTickets(t, f, f.stack, true)
	crashed := 0
	crash := func() {
		crashed++
		require.NoError(t, d.HandleContainerStopped(t.Context(), crashEvent(t, deploy.TopicContainerStopped, f.stack, "o"+strconv.Itoa(crashed))))
	}
	in := func(projectID string) (ids []string) {
		ts, err := f.svc.ticketsSvc.ListByProject(owner, projectID)
		require.NoError(t, err)
		for _, tk := range ts {
			if strings.Contains(tk.Title, "web crashed") {
				ids = append(ids, tk.ID)
			}
		}
		return ids
	}
	project := func(workspaceID, name, prefix string) string {
		p, err := f.svc.workspaceSvc.Create(owner, workspaceID, name, prefix, "")
		require.NoError(t, err)
		return p.ID
	}
	bugs, shop := project(wsDefault, "Bugs", "BUG"), project(wsDefault, "Shop", "SHOP")
	globex, err := f.svc.tenancySvc.Create(owner, uOwner, "Globex")
	require.NoError(t, err)
	elsewhere := project(globex.ID, "Elsewhere", "ELSE")

	crash()
	first := in(pGeneral)
	require.Len(t, first, 1)
	require.NoError(t, f.svc.workspaceSvc.MoveTicket(owner, first[0], bugs))
	crash()
	assert.Empty(t, in(pGeneral), "the ticket someone moved to another project of the workspace is still the stack's")

	st, err := f.store.Stacks.GetByID(t.Context(), f.stack)
	require.NoError(t, err)
	st.ProjectID = shop
	_, err = d.UpdateStack(owner, *st)
	require.NoError(t, err)
	crash()
	moved := in(shop)
	require.Len(t, moved, 1, "the stack's new project gets its own")

	require.NoError(t, f.svc.workspaceSvc.MoveTicket(owner, moved[0], elsewhere))
	crash()
	assert.Len(t, in(shop), 1, "its ticket went to another workspace")
}
