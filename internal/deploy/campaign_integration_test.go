package deploy_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/deploy"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
)

// campaignPlays has one ticket play, p-fix, and hides the stacks in hidden from the people who read the project's tickets.
type campaignPlays struct {
	hidden map[string]bool
	err    error
}

func (c *campaignPlays) TicketPlay(_ context.Context, _, playID string) (string, bool, error) {
	return "Fix the gap", playID == "p-fix", c.err
}

func (c *campaignPlays) StacksOpenToTicketReaders(_ context.Context, _ string, stackIDs []string) (map[string]bool, error) {
	open := map[string]bool{}
	for _, id := range stackIDs {
		open[id] = !c.hidden[id]
	}
	return open, nil
}

// campaignDesk files tickets once per key, as the real one does.
type campaignDesk struct {
	byKey  map[string]string
	titles []string
	bodies []string
	closed map[string]bool
	refuse map[string]error
}

func (d *campaignDesk) File(_ context.Context, key, _, title, body, _ string) (string, error) {
	if err := d.refuse[title]; err != nil {
		return "", err
	}
	if id := d.byKey[key]; id != "" {
		return id, nil
	}
	d.titles, d.bodies = append(d.titles, title), append(d.bodies, body)
	d.byKey[key] = "t-" + title
	return d.byKey[key], nil
}

func (d *campaignDesk) Open(_ context.Context, _, id string) (bool, error) { return !d.closed[id], nil }

func (*campaignDesk) Comment(context.Context, string, string, string) error { return nil }

func (d *campaignDesk) FiledAs(key string) string { return d.byKey[key] }

type campaignRig struct {
	svc   *deploy.Service
	store *storage.Store
	db    *sql.DB
	plays *campaignPlays
	desk  *campaignDesk
}

// newCampaignRig is the stacks api and worker of the general project, both looked at once and both without a runbook,
// and zeta in another project.
func newCampaignRig(t *testing.T) *campaignRig {
	t.Helper()
	db := migrated.DB(t)
	store := storage.New(db, []byte("0123456789abcdef0123456789abcdef"))
	r := &campaignRig{svc: newService(t, store), store: store, db: db, plays: &campaignPlays{hidden: map[string]bool{}},
		desk: &campaignDesk{byKey: map[string]string{}, closed: map[string]bool{}, refuse: map[string]error{}}}
	r.svc.SetGate(allowGate{})
	r.svc.SetCatalog(store.Stacks)
	r.svc.SetCampaigns(store.Campaigns, r.plays)
	r.svc.SetCrashTickets(r.desk, nil)
	for _, q := range []string{
		`INSERT INTO projects (id, name, prefix, position, workspace_id, created_at, updated_at) VALUES ('project-other', 'Other', 'OTH', 1, 'workspace-default', 1, 1)`,
		`INSERT INTO stacks (id, project_id, name, slug, machine, strategy, crash_tickets, created_at, updated_at)
			VALUES ('s-api', 'project-general', 'api', 'api', 'm1', 'compose', 1, 1, 1), ('s-worker', 'project-general', 'worker', 'worker', 'm1', 'compose', 0, 1, 1),
			       ('s-zeta', 'project-other', 'zeta', 'zeta', 'm1', 'compose', 0, 1, 1)`,
	} {
		_, err := db.Exec(q)
		require.NoError(t, err, q)
	}
	require.NoError(t, r.svc.LookAtScorecards(t.Context(), deploy.ScorecardScope{}))
	return r
}

func (r *campaignRig) set(t *testing.T, rule deploy.ScorecardRule, c deploy.CampaignChange) deploy.Campaign {
	t.Helper()
	list, err := r.svc.SetCampaign(signedIn(), "project-general", rule, c)
	require.NoError(t, err)
	return campaignFor(t, list, rule)
}

// switched is the campaign's own event reaching its consumer.
func (r *campaignRig) switched(rule deploy.ScorecardRule) error {
	payload, _ := json.Marshal(deploy.CampaignChangedEvent{ProjectID: "project-general", Rule: rule}) //nolint:errcheck // plain strings
	return r.svc.HandleCampaignChanged(context.Background(), eventbus.Event{Topic: deploy.TopicCampaignChanged, Payload: payload})
}

func campaignFor(t *testing.T, list []deploy.Campaign, rule deploy.ScorecardRule) deploy.Campaign {
	t.Helper()
	for _, c := range list {
		if c.Rule == rule {
			return c
		}
	}
	t.Fatalf("no campaign for %s in %v", rule, list)
	return deploy.Campaign{}
}

func TestSetCampaign_Refuses(t *testing.T) {
	t.Parallel()
	r := newCampaignRig(t)
	play := func(id string) deploy.CampaignChange { return deploy.CampaignChange{PlayID: &id, Enabled: on()} }
	for name, tc := range map[string]struct {
		project string
		rule    deploy.ScorecardRule
		change  deploy.CampaignChange
		refused permissions.Action
		want    error
	}{
		"no project":                       {rule: deploy.RuleRunbook, want: apperrs.ErrInvalid},
		"a rule every stack shares":        {project: "project-general", rule: deploy.RuleBackups, want: apperrs.ErrInvalid},
		"a rule there is none of":          {project: "project-general", rule: "has_tests", want: apperrs.ErrInvalid},
		"a play that runs on no ticket":    {project: "project-general", rule: deploy.RuleRunbook, change: play("p-doc"), want: apperrs.ErrInvalid},
		"someone who may not edit stacks":  {project: "project-general", rule: deploy.RuleRunbook, refused: permissions.StacksWrite, want: apperrs.ErrForbidden},
		"someone who may not file tickets": {project: "project-general", rule: deploy.RuleRunbook, refused: permissions.TicketsWrite, want: apperrs.ErrForbidden},
	} {
		r.svc.SetGate(episodeGate{refused: []permissions.Action{tc.refused}})
		_, err := r.svc.SetCampaign(signedIn(), tc.project, tc.rule, tc.change)
		require.ErrorIs(t, err, tc.want, name)
	}
	r.svc.SetGate(episodeGate{refused: []permissions.Action{permissions.StacksRead}})
	_, err := r.svc.Campaigns(signedIn(), "project-general")
	require.ErrorIs(t, err, apperrs.ErrForbidden)

	r.svc.SetGate(allowGate{})
	r.plays.err = errors.New("plays are down")
	_, err = r.svc.SetCampaign(signedIn(), "project-general", deploy.RuleRunbook, play("p-fix"))
	require.ErrorIs(t, err, r.plays.err)
	stored, err := r.store.Campaigns.Campaigns(t.Context(), "project-general")
	require.NoError(t, err)
	assert.Empty(t, stored, "no refusal stored anything")

	r.svc.SetCampaigns(nil, nil)
	_, err = r.svc.Campaigns(signedIn(), "project-general")
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	require.NoError(t, r.switched(deploy.RuleRunbook), "unwired, an event files nothing")
	require.NoError(t, r.svc.LookAtScorecards(t.Context(), deploy.ScorecardScope{}))
}

func TestCampaigns_CountTheProjectsFailingStacksTheCallerReads(t *testing.T) {
	t.Parallel()
	r := newCampaignRig(t)
	r.plays.hidden["s-worker"] = true
	list, err := r.svc.Campaigns(signedIn(), "project-general")
	require.NoError(t, err)
	runbook := campaignFor(t, list, deploy.RuleRunbook)
	assert.Equal(t, deploy.Campaign{Rule: deploy.RuleRunbook, Failing: 2, LeftOut: 1}, runbook, "another project's stack is not counted")
	assert.Equal(t, 1, campaignFor(t, list, deploy.RuleCrashTickets).Failing)
	for _, c := range list {
		assert.NotEqual(t, deploy.RuleBackups, c.Rule)
	}

	playID := "p-fix"
	set := r.set(t, deploy.RuleRunbook, deploy.CampaignChange{PlayID: &playID, Enabled: on()})
	assert.True(t, set.Enabled)
	assert.Equal(t, "Fix the gap", set.Play)
	set = r.set(t, deploy.RuleRunbook, deploy.CampaignChange{Enabled: ptr(false)})
	assert.False(t, set.Enabled)
	assert.Equal(t, "p-fix", set.PlayID, "a field left out keeps what is stored")

	r.svc.SetGate(readsOnly{stack: "s-api"})
	list, err = r.svc.Campaigns(signedIn(), "project-general")
	require.NoError(t, err)
	assert.Equal(t, 1, campaignFor(t, list, deploy.RuleRunbook).Failing, "a bigger number would tell of a stack they can't see")
}

// readsOnly reads the one stack it names through a rule on it.
type readsOnly struct {
	allowGate
	stack string
}

func (r readsOnly) CallerStacks(context.Context, string, permissions.Action) (permissions.StackReach, bool, error) {
	return permissions.StackReach{Allowed: []string{r.stack}}, false, nil
}

func TestHandleCampaignChanged_FilesOneTicketForEachFailingStack(t *testing.T) {
	t.Parallel()
	r := newCampaignRig(t)
	require.NoError(t, r.switched(deploy.RuleRunbook))
	assert.Empty(t, r.desk.titles, "a campaign that is off files nothing")

	playID := "p-fix"
	r.set(t, deploy.RuleRunbook, deploy.CampaignChange{PlayID: &playID, Enabled: on()})
	r.plays.hidden["s-worker"] = true
	require.NoError(t, r.switched(deploy.RuleRunbook))
	require.NoError(t, r.switched(deploy.RuleRunbook))
	assert.Equal(t, []string{"api has no runbook"}, r.desk.titles, "once, and never naming a stack a ticket reader can't open")
	assert.Contains(t, r.desk.bodies[0], "Fix the gap")
	assert.Contains(t, r.desk.bodies[0], "Nothing has started it")

	r.plays.hidden = map[string]bool{}
	r.desk.refuse["worker has no runbook"] = errors.New("the board is locked")
	r.desk.closed["t-api has no runbook"] = true
	err := r.switched(deploy.RuleRunbook)
	require.ErrorContains(t, err, "the board is locked", "the event is tried again")
	assert.Equal(t, []string{"api has no runbook", "api has no runbook"}, r.desk.titles, "a closed ticket's stack that still fails gets a new one, whatever befell another's")

	delete(r.desk.refuse, "worker has no runbook")
	r.desk.closed = map[string]bool{}
	require.NoError(t, r.switched(deploy.RuleRunbook))
	assert.Len(t, r.desk.titles, 3, "the retry files only the one that was missing")
}

func TestHandleRuleFailing_FilesForTheStackThatStartedFailing(t *testing.T) {
	t.Parallel()
	r := newCampaignRig(t)
	r.set(t, deploy.RuleCrashTickets, deploy.CampaignChange{Enabled: on()})
	_, err := r.db.Exec(`UPDATE stacks SET crash_tickets = 0 WHERE id = 's-api'`)
	require.NoError(t, err)
	require.NoError(t, r.svc.LookAtScorecards(t.Context(), deploy.ScorecardScope{StackID: "s-api"}))
	var payload string
	require.NoError(t, r.db.QueryRow(`SELECT payload FROM outbox WHERE topic = ?`, deploy.TopicRuleFailing).Scan(&payload))

	require.NoError(t, r.svc.HandleRuleFailing(t.Context(), eventbus.Event{Payload: json.RawMessage(payload)}))
	assert.Equal(t, []string{"api opens no crash tickets"}, r.desk.titles, "worker failed before the campaign and is the switch's to file")
	assert.NotContains(t, r.desk.bodies[0], "run the play", "no play was picked")

	for _, handle := range []func(context.Context, eventbus.Event) error{r.svc.HandleRuleFailing, r.svc.HandleCampaignChanged} {
		require.ErrorIs(t, handle(t.Context(), eventbus.Event{Payload: json.RawMessage(`{`)}), apperrs.ErrFatal)
	}
}

// overtaken is a store where another look always comes first.
type overtaken struct{ deploy.CampaignRepo }

func (o overtaken) Seen(ctx context.Context, scope deploy.ScorecardScope) ([]deploy.SeenScorecard, error) {
	seen, err := o.CampaignRepo.Seen(ctx, scope)
	for i := range seen {
		seen[i].Failing = []deploy.ScorecardRule{deploy.RuleOwner}
	}
	return seen, err
}

func TestLookAtScorecards_OvertakenEachTime_IsTriedAgainLater(t *testing.T) {
	t.Parallel()
	r := newCampaignRig(t)
	r.svc.SetCampaigns(overtaken{r.store.Campaigns}, nil)
	require.ErrorIs(t, r.svc.LookAtScorecards(t.Context(), deploy.ScorecardScope{}), apperrs.ErrRetryable)
}
