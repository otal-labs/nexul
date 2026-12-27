package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/codereview"
	"github.com/otal-labs/nexul/internal/docs"
	"github.com/otal-labs/nexul/internal/eventcatalog"
	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/harness/harnesstest"
	"github.com/otal-labs/nexul/internal/memories"
	"github.com/otal-labs/nexul/internal/pairing"
	"github.com/otal-labs/nexul/internal/platform/crypto"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/storage"
	storagetest "github.com/otal-labs/nexul/internal/platform/storage/testutil"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
	"github.com/otal-labs/nexul/internal/plays"
	"github.com/otal-labs/nexul/internal/tickets"
	"github.com/otal-labs/nexul/internal/workspace"
)

// allowTickets lets every ticket and chat call through, for tests about what the adapters do past the permission check.
type allowTickets struct{}

func (allowTickets) RequireProject(context.Context, string, permissions.Action) error { return nil }

func (allowTickets) CallerProjects(context.Context, permissions.Action) ([]string, bool, error) {
	return nil, true, nil
}

func (allowTickets) Require(context.Context, string, permissions.Action) error { return nil }

func (allowTickets) CallerProjectsIn(context.Context, string, permissions.Action) ([]string, bool, error) {
	return nil, true, nil
}

func (allowTickets) RequireTicket(context.Context, string, permissions.Action) error { return nil }

func (allowTickets) RequireTickets(_ context.Context, ticketIDs []string, _ permissions.Action) (map[string]bool, error) {
	out := make(map[string]bool, len(ticketIDs))
	for _, id := range ticketIDs {
		out[id] = true
	}
	return out, nil
}

func (allowTickets) TicketProjects(context.Context, permissions.Action) ([]string, bool, error) {
	return nil, true, nil
}

// TestIntegration_PlaysLinkReader_OneHop names a bug's origin by its key, never the origin's own origin, and its blockers, marking a mailed one.
func TestIntegration_PlaysLinkReader_OneHop(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := migrated.DB(t)
	_, err := db.Exec(`UPDATE projects SET prefix = 'GEN' WHERE id = 'project-general'`)
	require.NoError(t, err)
	s := storage.New(db, []byte("0123456789abcdef0123456789abcdef"))
	ticketsSvc := tickets.NewService(s.Tickets, s.Statuses, nil)
	ticketsSvc.SetGate(allowTickets{})
	grand, err := ticketsSvc.Create(ctx, "project-general", "older work", "", "", "")
	require.NoError(t, err)
	origin, err := ticketsSvc.Create(ctx, "project-general", "Login page", "logs in", "", "")
	require.NoError(t, err)
	_, err = ticketsSvc.SetFoundIn(ctx, origin.ID, grand.ID, false)
	require.NoError(t, err)
	bug, err := ticketsSvc.Create(ctx, "project-general", "Login 500s", "", "", "", tickets.CreateOptions{OriginID: origin.ID})
	require.NoError(t, err)
	_, err = ticketsSvc.AddBlocker(ctx, bug.ID, grand.ID)
	require.NoError(t, err)
	_, err = db.Exec(`UPDATE tickets SET reporter_kind = 'email' WHERE id = ?`, grand.ID)
	require.NoError(t, err)

	got, err := playsLinkReader{tickets: ticketsSvc}.TicketLinks(ctx, bug.ID)
	require.NoError(t, err)
	require.NotNil(t, got.Origin)
	assert.Equal(t, "Login page", got.Origin.Title)
	assert.Equal(t, "GEN-2", got.Origin.Key)
	require.Len(t, got.Blockers, 1)
	assert.Equal(t, "older work", got.Blockers[0].Title)
	assert.False(t, got.Blockers[0].Done)
	assert.Equal(t, []bool{false, true}, []bool{got.Origin.Mailed, got.Blockers[0].Mailed}, "a mailed blocker is marked, so its title is fenced")
}

func TestPlaysInterviewAnswers_RoundsLandInOrderAsStoredAnswers(t *testing.T) {
	t.Parallel()
	svc, store := newWired(t)
	ctx := t.Context()
	require.NoError(t, store.Projects.Create(ctx, &workspace.Project{ID: "p-web", WorkspaceID: "workspace-default", Name: "Web", Prefix: "WEB", CreatedAt: time.Now(), UpdatedAt: time.Now()}))
	a := playsInterviewAnswers{svc: svc.memoriesSvc}

	require.NoError(t, a.RecordRound(ctx, "p-web", "u-1", []plays.FollowUp{
		{Question: "Which test runner?", Why: "ci.yml runs both", Options: []harness.QuestionOption{{Label: "Vitest", Description: "web/", Value: "vitest"}, {Label: "Bun"}}, Selected: []string{"Vitest"}},
		{Question: "What coverage floor?", Selected: []string{}},
	}))
	require.NoError(t, a.RecordRound(ctx, "p-web", "u-1", []plays.FollowUp{{Question: "Keep the 80 floor?", Text: "Raise it to 85"}}))

	got, err := store.Memories.ListAnswers(ctx, "p-web")
	require.NoError(t, err)
	require.Len(t, got, 3)
	assert.Equal(t, []int{1, 1, 2}, []int{got[0].Round, got[1].Round, got[2].Round})
	assert.Equal(t, []memories.AnswerOption{{Label: "Vitest", Description: "web/"}, {Label: "Bun"}}, got[0].Options)
	assert.Equal(t, "ci.yml runs both", got[0].Why)
	assert.Equal(t, []string{"Vitest"}, got[0].Selected)
	assert.True(t, got[1].Skipped, "an empty answer is stored as skipped")
	assert.Equal(t, "Raise it to 85", got[2].Text)
	assert.Equal(t, "u-1", got[2].AnsweredBy)
}

// TestProjectTargets_KeepsWhatTheCallerReads: a project's runs are asked about through the tickets' and docs' own
// use-cases, so a caller who cannot read them is refused, or shown none, and another project's never come back.
func TestProjectTargets_KeepsWhatTheCallerReads(t *testing.T) {
	parallel(t)
	f := newPermFixture(t)
	p := projectTargets{tickets: f.svc.ticketsSvc, docs: f.svc.docsSvc}
	far := &workspace.Project{ID: "p-far", Name: "Far", Prefix: "FAR", WorkspaceID: wsDefault, CreatedAt: time.Now(), UpdatedAt: time.Now()}
	require.NoError(t, f.store.Projects.Create(t.Context(), far))
	other, err := f.svc.ticketsSvc.Create(as(uOwner), far.ID, "Elsewhere", "", "", "")
	require.NoError(t, err)

	kept, err := p.TargetsIn(as(uReader), plays.TargetTicket, pGeneral, []string{other.ID, f.ticket.ID, "gone"})
	require.NoError(t, err)
	assert.Equal(t, []string{f.ticket.ID}, kept)
	kept, err = p.TargetsIn(as(uReader), plays.TargetDoc, pGeneral, []string{f.doc, "gone"})
	require.NoError(t, err)
	assert.Equal(t, []string{f.doc}, kept)
	require.NoError(t, f.svc.docsSvc.Delete(as(uOwner), f.doc))
	kept, err = p.TargetsIn(as(uReader), plays.TargetDoc, pGeneral, []string{f.doc})
	require.NoError(t, err)
	assert.Empty(t, kept, "a doc in the trash")

	_, err = p.TargetsIn(as(uPlain), plays.TargetTicket, pGeneral, nil)
	require.ErrorIs(t, err, apperrs.ErrForbidden, "also with nothing running")
	kept, err = p.TargetsIn(as(uPlain), plays.TargetDoc, pGeneral, []string{f.doc})
	require.NoError(t, err)
	assert.Empty(t, kept)
	_, err = p.TargetsIn(as(uReader), plays.TargetInterview, pGeneral, nil)
	require.ErrorIs(t, err, apperrs.ErrInvalid)
}

// TestPlaysMomentTopics_ArePublished keeps the auto play matcher subscribed to topics that exist; plays names them
// as strings, since it never imports tickets or docs.
func TestPlaysMomentTopics_ArePublished(t *testing.T) {
	t.Parallel()
	assert.Subset(t, eventcatalog.AllTopics(), plays.MomentTopics)
}

// TestIntegration_PlaysFacts_ReadsWhatConditionsCompare names a ticket's type, stage, people by user id, and its links.
func TestIntegration_PlaysFacts_ReadsWhatConditionsCompare(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := storage.New(migrated.DB(t), []byte("0123456789abcdef0123456789abcdef"))
	seedMentionsUser(t, s, "alice")
	now := time.Now().UTC()
	blocker := &tickets.Ticket{ID: "t-blocker", ProjectID: "project-general", Number: 1, Title: "first", Status: "open", TypeID: "ticket-type-task", CreatedAt: now, UpdatedAt: now}
	bug := &tickets.Ticket{
		ID: "t-bug", ProjectID: "project-general", Number: 2, Title: "breaks", Status: "in_progress", TypeID: "ticket-type-bug",
		Developer: "alice", Tester: "gone-login", DocID: "d-1", CreatedAt: now, UpdatedAt: now,
	}
	require.NoError(t, s.Docs.Create(ctx, &docs.Doc{ID: "d-1", Title: "Spec", ProjectID: "project-general", FolderID: storagetest.GeneralMainFolderID, Version: 1, CreatedAt: now, UpdatedAt: now}))
	require.NoError(t, s.Tickets.Create(ctx, blocker))
	require.NoError(t, s.Tickets.Create(ctx, bug))
	require.NoError(t, s.Tickets.AddLabel(ctx, "t-bug", "urgent", nil))
	require.NoError(t, s.Tickets.LinkPR(ctx, "t-bug", tickets.PRRef{Owner: "acme", Repo: "app", Number: 7}, tickets.PRStateOpen))
	require.NoError(t, s.Tickets.PutLink(ctx, tickets.TicketLink{TicketID: "t-bug", Kind: tickets.LinkBlockedBy, TargetID: "t-blocker", CreatedAt: now}, nil))

	got, err := playsFacts{store: s}.Facts(ctx, plays.TargetTicket, "t-bug")
	require.NoError(t, err)
	assert.Equal(t, plays.Facts{
		ProjectID: "project-general", Type: "bug", Stage: plays.StageProgress, Status: "in_progress", Labels: []string{"urgent"},
		Developer: "alice", SourceDoc: true, LinkedPR: true, Blocked: true,
	}, got, "a tester login no account holds is nobody")

	_, err = playsFacts{store: s}.Facts(ctx, plays.TargetTicket, "missing")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	_, err = playsFacts{store: s}.Facts(ctx, plays.TargetDoc, "missing")
	require.ErrorIs(t, err, apperrs.ErrNotFound)
	doc, err := playsFacts{store: s}.Facts(ctx, plays.TargetDoc, "d-1")
	require.NoError(t, err)
	assert.Equal(t, plays.Facts{ProjectID: "project-general", FolderID: storagetest.GeneralMainFolderID}, doc)
}

// TestIntegration_PlaysHarnessResolver_AQueuedRunNamingNoComputerGoesToTheFirstOneThatCanTakeIt resolves a queued run
// over the real pairing placement: with no computer named the first of the person's order that is offline or full is
// passed over for the next, and a run naming one computer still waits on it.
func TestIntegration_PlaysHarnessResolver_AQueuedRunNamingNoComputerGoesToTheFirstOneThatCanTakeIt(t *testing.T) {
	t.Parallel()
	none := plays.HarnessChoice{}
	tests := []struct {
		name       string
		offline    string
		busy       string
		autoOff    string
		choice     plays.HarnessChoice
		wantOn     string
		wantReason string
		wantPassed string
	}{
		{name: "the first one offline", offline: "a", choice: none, wantOn: "b", wantPassed: "a"},
		{name: "the first one full", busy: "a", choice: none, wantOn: "b", wantPassed: "a"},
		{name: "the order is the order tried", choice: none, wantOn: "a"},
		{name: "the first one off for auto plays", autoOff: "a", choice: plays.HarnessChoice{Auto: true}, wantOn: "b", wantPassed: "a"},
		{name: "off for auto plays still takes a run nobody's auto play started", autoOff: "a", choice: none, wantOn: "a"},
		{name: "one computer that is full still waits", busy: "a", choice: plays.HarnessChoice{ComputerID: "a"}, wantReason: string(pairing.ReasonNoComputerReady)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newPermFixture(t)
			ctx := as(uOwner)
			now := time.Now().UTC()
			client := &harnesstest.Client{
				KindValue: harness.KindT3CodeV2,
				ListProvidersFn: func(_ context.Context, s harness.Session) ([]harness.Provider, error) {
					if s.ComputerID == tt.offline {
						return nil, errors.New("offline")
					}
					return []harness.Provider{{ID: "provider", Driver: "provider", Name: "Provider"}}, nil
				},
				ListProjectsFn: func(context.Context, harness.Session) ([]harness.Project, error) {
					return []harness.Project{{ID: "checkout"}}, nil
				},
			}
			sealed, err := crypto.Encrypt(switchTestKey, []byte("token"))
			require.NoError(t, err)
			for _, id := range []string{"a", "b"} {
				require.NoError(t, f.store.Pairing.CreateComputer(ctx, pairing.Computer{ID: id, UserID: uOwner, Name: id, Kind: harness.KindT3CodeV2, ServerURL: "https://example.com", BearerToken: sealed, TokenExpiresAt: now.Add(time.Hour), CreatedAt: now, UpdatedAt: now}))
				outbox := func(topic string) eventbus.OutboxEvent {
					return eventbus.OutboxEvent{ID: topic + id, Topic: "test.setup", Payload: map[string]string{"computer_id": id}}
				}
				require.NoError(t, f.store.Pairing.SetSetupConfirmedAt(ctx, uOwner, id, &now, outbox("overall")))
				require.NoError(t, f.store.Pairing.SaveProviderSetup(ctx, id, pairing.ProviderSetup{Provider: "provider", ConfirmedAt: &now}, now, outbox("provider")))
			}
			svc := pairing.NewService(pairing.Config{Repo: f.store.Pairing, Harnesses: harnesstest.Registry(client), EncryptionKey: switchTestKey, Projects: f.svc.accessSvc})
			_, err = svc.SetDefaults(ctx, uOwner, pairing.Defaults{Provider: "provider", StartIn: pairing.StartInFolder})
			require.NoError(t, err)
			_, err = svc.SetProjectLink(ctx, uOwner, f.ticket.ProjectID, pairing.ProjectLink{Checkouts: []pairing.Checkout{{ComputerID: "a", HarnessProjectID: "checkout"}, {ComputerID: "b", HarnessProjectID: "checkout"}}})
			require.NoError(t, err)
			if tt.autoOff != "" {
				_, err = svc.SetAutoPlaysOff(ctx, uOwner, tt.autoOff, true)
				require.NoError(t, err)
			}
			if tt.busy != "" {
				require.NoError(t, f.store.PlayTrails.CreateTrail(ctx, &plays.Trail{
					ID: "tr-busy", WorkspaceID: wsDefault, PlayID: "p", PlayLabel: "pressed", TargetType: plays.TargetTicket, TargetID: f.ticket.ID,
					ProjectID: f.ticket.ProjectID, StarterID: uOwner, Via: plays.ViaWeb, SelectedMemoryIDs: []string{}, State: plays.TrailRunning, StartedAt: now, ComputerID: tt.busy,
				}))
			}

			got, err := playsHarnessResolver{svc: svc}.ResolveQueuedTarget(ctx, uOwner, f.ticket.ProjectID, tt.choice)

			if tt.wantReason != "" {
				var refusal *plays.HarnessRefusal
				require.ErrorAs(t, err, &refusal)
				assert.Equal(t, tt.wantReason, refusal.Reason)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.wantOn, got.ComputerID)
			if tt.wantPassed != "" {
				require.Len(t, got.PassedOver, 1)
				assert.Equal(t, tt.wantPassed, got.PassedOver[0].ComputerID, "the trail says which computer it passed over")
			}
		})
	}
}

// TestIntegration_PlaysPullRequests_ReadsLinksHeadAndState reads a pull request moment's tickets from their links and
// its head and checks from its review record: an unknown pull request is open with no checks, a merged one is not open.
func TestIntegration_PlaysPullRequests_ReadsLinksHeadAndState(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := storage.New(migrated.DB(t), []byte("0123456789abcdef0123456789abcdef"))
	now := time.Now().UTC()
	require.NoError(t, s.Tickets.Create(ctx, &tickets.Ticket{ID: "t-1", ProjectID: "project-general", Number: 1, Title: "a", Status: "open", TypeID: "ticket-type-task", CreatedAt: now, UpdatedAt: now}))
	require.NoError(t, s.Tickets.LinkPR(ctx, "t-1", tickets.PRRef{Owner: "acme", Repo: "app", Number: 7}, tickets.PRStateOpen))
	prs := playsPullRequests{store: s}

	unknown, err := prs.PullRequest(ctx, "acme/app", 7)
	require.NoError(t, err)
	assert.Equal(t, plays.PullRequest{Open: true}, unknown)
	none, err := prs.TicketsOnPR(ctx, "app", 7)
	require.NoError(t, err)
	assert.Empty(t, none, "a repository without its owner names nothing")

	require.NoError(t, s.CodeReviews.Create(ctx, &codereview.CodeReview{ID: "rev-7", Repo: "acme/app", PRNumber: 7, Status: codereview.StatusPending, CreatedAt: now}))
	require.NoError(t, s.CodeReviews.SetChecks(ctx, "rev-7", "", "aaa", []codereview.CheckRun{
		{ID: 2, Name: "lint", HeadSHA: "aaa", Status: "completed", Conclusion: "failure", URL: "https://example.com/runs/2"},
	}))
	linked, err := prs.TicketsOnPR(ctx, "acme/app", 7)
	require.NoError(t, err)
	assert.Equal(t, []string{"t-1"}, linked)
	open, err := prs.PullRequest(ctx, "acme/app", 7)
	require.NoError(t, err)
	assert.Equal(t, plays.PullRequest{Open: true, HeadSHA: "aaa", Checks: []plays.PullRequestCheck{{Name: "lint", Conclusion: "failure", URL: "https://example.com/runs/2"}}}, open)

	_, err = s.CodeReviews.UpdateStatus(ctx, "rev-7", codereview.StatusMerged, "")
	require.NoError(t, err)
	merged, err := prs.PullRequest(ctx, "acme/app", 7)
	require.NoError(t, err)
	assert.False(t, merged.Open)
}
