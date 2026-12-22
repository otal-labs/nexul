package main

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/tickets"
)

// TestCampaigns_FileOneTicketPerFailingStackWhileSwitchedOn walks a campaign through the wired services: who may switch
// it, which plays it may name, and that a stack has one open ticket for a rule however often the campaign runs.
func TestCampaigns_FileOneTicketPerFailingStackWhileSwitchedOn(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	d := f.svc.deploySvc
	_, err := f.db.Exec(`INSERT INTO stacks (id, project_id, name, slug, machine, strategy, created_at, updated_at) VALUES ('s-two', ?, 'worker', 'worker', 'm1', 'run', 1, 1);
		INSERT INTO plays (id, workspace_id, label, type, instructions, enabled, created_at, updated_at) VALUES
			('p-fix', 'workspace-default', 'Add a runbook', 'ticket', 'x', 1, 1, 1), ('p-doc', 'workspace-default', 'Tidy', 'doc', 'x', 1, 1, 1)`, pGeneral)
	require.NoError(t, err)
	require.NoError(t, d.LookAtScorecards(t.Context(), deploy.ScorecardScope{}))
	on := deploy.Campaign{Rule: deploy.RuleRunbook, PlayID: "p-fix", Enabled: true}
	before := len(projectTickets(t, f))
	filed := func() []*tickets.Ticket { return projectTickets(t, f)[before:] }
	event := func(topic string, payload any) eventbus.Event {
		raw, err := json.Marshal(payload)
		require.NoError(t, err)
		return eventbus.Event{Topic: topic, Payload: raw}
	}
	changed := event(deploy.TopicCampaignChanged, deploy.CampaignChangedEvent{ProjectID: pGeneral, Rule: deploy.RuleRunbook, Enabled: true})

	for _, user := range []string{uReader, uWriter} {
		_, err = d.SetCampaign(as(user), pGeneral, on)
		require.ErrorIs(t, err, apperrs.ErrForbidden, "%s can't both change stacks and write tickets", user)
	}
	_, err = d.Campaigns(as(uOutsider), pGeneral)
	require.Error(t, err)
	for _, bad := range []deploy.Campaign{{Rule: deploy.RuleBackups, Enabled: true}, {Rule: "tests", Enabled: true}, {Rule: deploy.RuleOwner, PlayID: "p-doc", Enabled: true}} {
		_, err = d.SetCampaign(as(uOwner), pGeneral, bad)
		require.ErrorIs(t, err, apperrs.ErrInvalid, "%+v", bad)
	}
	require.NoError(t, d.HandleCampaignChanged(t.Context(), changed))
	assert.Empty(t, filed(), "a project has no campaign until someone switches one on")

	list, err := d.SetCampaign(as(uOwner), pGeneral, on)
	require.NoError(t, err)
	assert.Equal(t, []deploy.Campaign{{Rule: deploy.RuleRunbook, PlayID: "p-fix", Play: "Add a runbook", Enabled: true}}, list)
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

	_, err = d.SetCampaign(as(uOwner), pGeneral, deploy.Campaign{Rule: deploy.RuleRunbook})
	require.NoError(t, err)
	_, err = f.db.Exec(`UPDATE tickets SET status = 'done' WHERE project_id = ?`, pGeneral)
	require.NoError(t, err)
	require.NoError(t, d.HandleRuleFailing(t.Context(), again))
	assert.Len(t, filed(), 3, "switched off it files no more, and the filed ones stay")
}
