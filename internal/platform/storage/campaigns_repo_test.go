package storage

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

var lookedAt = time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)

// seenOf reads the one stack's last look.
func seenOf(t *testing.T, s *Store, stackID string) deploy.SeenScorecard {
	t.Helper()
	seen, err := s.Campaigns.Seen(t.Context(), deploy.ScorecardScope{StackID: stackID})
	require.NoError(t, err)
	require.Len(t, seen, 1)
	return seen[0]
}

func TestCampaignsRepo_Seen_IsTheBaseStacksOfAScope(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	seedProject(t, s, "p-2", "workspace-default", "TWO")
	seedStackForContainers(t, s, "shop")
	other := newTestStack("blog")
	other.Name, other.Slug, other.ProjectID = "blog", "blog", "p-2"
	require.NoError(t, s.Stacks.Create(t.Context(), other))
	seedCopy(t, s, "copy", "shop", "mini")
	require.NoError(t, s.Docs.Create(t.Context(), newTestDoc("d-1")))
	require.NoError(t, s.StackRunbooks.Add(t.Context(), "shop", "d-1", lookedAt))
	for _, tt := range []struct {
		scope deploy.ScorecardScope
		want  []string
	}{
		{deploy.ScorecardScope{}, []string{"shop", "blog"}},
		{deploy.ScorecardScope{StackID: "blog"}, []string{"blog"}},
		{deploy.ScorecardScope{StackID: "copy"}, []string{}},
		{deploy.ScorecardScope{ProjectID: "project-general"}, []string{"shop"}},
		{deploy.ScorecardScope{DocID: "d-1"}, []string{"shop"}},
	} {
		seen, err := s.Campaigns.Seen(t.Context(), tt.scope)
		require.NoError(t, err)
		got := []string{}
		for _, c := range seen {
			got = append(got, c.StackID)
		}
		assert.ElementsMatch(t, tt.want, got, "%+v", tt.scope)
	}
	assert.Equal(t, deploy.SeenScorecard{StackID: "blog", StackName: "blog", ProjectID: "p-2", WorkspaceID: "workspace-default"}, seenOf(t, s, "blog"), "never looked at")
}

func TestCampaignsRepo_Look_OfTwoAtOnceOneCounts(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	seedStackForContainers(t, s, "shop")
	first := seenOf(t, s, "shop")
	look := func(was deploy.SeenScorecard, topic string, failing ...deploy.ScorecardRule) bool {
		ok, err := s.Campaigns.Look(t.Context(), was, failing, lookedAt, plainEvent(topic))
		require.NoError(t, err)
		return ok
	}
	assert.True(t, look(first, "look.1", deploy.RuleOwner, deploy.RuleRunbook))
	assert.False(t, look(first, "look.1 again", deploy.RuleBackups), "someone else looked first")
	second := seenOf(t, s, "shop")
	assert.True(t, second.Known)
	assert.Equal(t, []deploy.ScorecardRule{deploy.RuleOwner, deploy.RuleRunbook}, second.Failing)

	assert.True(t, look(second, "look.2"))
	assert.False(t, look(second, "look.2 again", deploy.RuleBackups))
	third := seenOf(t, s, "shop")
	assert.True(t, third.Known, "one that passes every rule was still looked at")
	assert.Empty(t, third.Failing)
	_, err := s.Campaigns.Look(t.Context(), third, []deploy.ScorecardRule{deploy.RuleOwner}, lookedAt, unstorable())
	require.Error(t, err)
	assert.Equal(t, third, seenOf(t, s, "shop"))
	_, err = s.Campaigns.Look(t.Context(), deploy.SeenScorecard{StackID: "gone"}, nil, lookedAt)
	require.ErrorIs(t, err, apperrs.ErrConflict)
	assert.ElementsMatch(t, []string{"look.1", "look.2"}, outboxTopicsOf(t, s))

	_, err = s.db.ExecContext(t.Context(), `UPDATE stack_scorecards SET failing = '{'`)
	require.NoError(t, err)
	require.ErrorContains(t, ign(s.Campaigns.Seen(t.Context(), deploy.ScorecardScope{})), "read the last scorecard of stack shop")
}

func TestCampaignsRepo_SetCampaign_ChangesOnlyWhatIsGiven(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	seedProject(t, s, "p-2", "workspace-default", "TWO")
	set := func(projectID string, rule deploy.ScorecardRule, c deploy.CampaignChange) {
		require.NoError(t, s.Campaigns.SetCampaign(t.Context(), projectID, rule, c, "alice", lookedAt))
	}
	set("project-general", deploy.RuleRunbook, deploy.CampaignChange{PlayID: new("play-1")})
	set("project-general", deploy.RuleRunbook, deploy.CampaignChange{Enabled: new(true)})
	set("project-general", deploy.RuleBackups, deploy.CampaignChange{Enabled: new(true), PlayID: new("play-2")})
	set("project-general", deploy.RuleBackups, deploy.CampaignChange{Enabled: new(false), PlayID: new("")})
	set("p-2", deploy.RuleOwner, deploy.CampaignChange{})
	want := []deploy.Campaign{{Rule: deploy.RuleBackups}, {Rule: deploy.RuleRunbook, PlayID: "play-1", Enabled: true}}

	require.Error(t, s.Campaigns.SetCampaign(t.Context(), "project-general", deploy.RuleRunbook, deploy.CampaignChange{Enabled: new(false)}, "alice", lookedAt, unstorable()))
	require.ErrorIs(t, s.Campaigns.SetCampaign(t.Context(), "gone", deploy.RuleOwner, deploy.CampaignChange{}, "alice", lookedAt), apperrs.ErrConflict)

	got, err := s.Campaigns.Campaigns(t.Context(), "project-general")
	require.NoError(t, err)
	assert.Equal(t, want, got)
	got, err = s.Campaigns.Campaigns(t.Context(), "p-2")
	require.NoError(t, err)
	assert.Equal(t, []deploy.Campaign{{Rule: deploy.RuleOwner}}, got)
}

func TestCampaignsRepo_Ticket_IsTheNewestForTheStacksRule(t *testing.T) {
	t.Parallel()
	s := newTestStore(t)
	seedStackForContainers(t, s, "shop")
	require.NoError(t, s.Campaigns.SetTicket(t.Context(), "shop", deploy.RuleOwner, "t-1"))
	require.NoError(t, s.Campaigns.SetTicket(t.Context(), "shop", deploy.RuleOwner, "t-2"))
	require.ErrorIs(t, s.Campaigns.SetTicket(t.Context(), "gone", deploy.RuleOwner, "t-1"), apperrs.ErrConflict)
	for rule, want := range map[deploy.ScorecardRule]string{deploy.RuleOwner: "t-2", deploy.RuleBackups: ""} {
		got, err := s.Campaigns.Ticket(t.Context(), "shop", rule)
		require.NoError(t, err)
		assert.Equal(t, want, got)
	}
}
