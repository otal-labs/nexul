package main

import (
	"context"
	"encoding/json"
	"flag"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/attachments"
	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/calendar"
	"github.com/otal-labs/nexul/internal/chat"
	"github.com/otal-labs/nexul/internal/connectors"
	"github.com/otal-labs/nexul/internal/crashintake"
	"github.com/otal-labs/nexul/internal/deploy"
	"github.com/otal-labs/nexul/internal/dns"
	"github.com/otal-labs/nexul/internal/docs"
	"github.com/otal-labs/nexul/internal/email"
	"github.com/otal-labs/nexul/internal/eventcatalog"
	"github.com/otal-labs/nexul/internal/integrations"
	"github.com/otal-labs/nexul/internal/issuesync"
	"github.com/otal-labs/nexul/internal/memories"
	"github.com/otal-labs/nexul/internal/pairing"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/live"
	"github.com/otal-labs/nexul/internal/platform/opensocket/opensockettest"
	"github.com/otal-labs/nexul/internal/plays"
	"github.com/otal-labs/nexul/internal/repository"
	"github.com/otal-labs/nexul/internal/roles"
	"github.com/otal-labs/nexul/internal/runner"
	"github.com/otal-labs/nexul/internal/tenancy"
	"github.com/otal-labs/nexul/internal/tickets"
	"github.com/otal-labs/nexul/internal/workspace"
)

var updateLiveTopics = flag.Bool("update-live-topics", false, "rewrite the clients' copy of the pushed topic list")

// liveTopicsFile is what the web and phone contract tests read to check their topic maps against the rules.
const liveTopicsFile = "../../client-core/liveTopics.generated.json"

// allows is frame's check for one person.
func (a liveAudience) allows(ctx context.Context, topic string, payload any) bool {
	return a.frame(topic, payload)(ctx)
}

// memoizedAudience is the hub's audience without the memo handle the hub keeps.
func memoizedAudience(svc *coreServices) live.Audience {
	audience, _ := liveAudienceMemo(svc)
	return audience
}

// TestLiveLanes_AMessagesTopicsShareOneAndEveryTopicHasOne: client-core/testing/liveWorld.ts plays a message's frames in order
// because of it.
func TestLiveLanes_AMessagesTopicsShareOneAndEveryTopicHasOne(t *testing.T) {
	t.Parallel()
	lanes := liveLanes()
	assert.ElementsMatch(t, []string{chat.TopicMessageCreated, chat.TopicMessageUpdated, chat.TopicMessageDeleted, chat.TopicMessageReactionsChanged}, lanes[0])
	assert.ElementsMatch(t, bridgedLiveTopics, slices.Concat(lanes...))
}

// TestLiveRules_BridgedTopicsArePublished fails when a rule names a bus topic nothing publishes, which a removed
// event leaves behind.
func TestLiveRules_BridgedTopicsArePublished(t *testing.T) {
	t.Parallel()
	assert.Subset(t, eventcatalog.AllTopics(), bridgedLiveTopics)
}

// TestLiveTopicsFile_MatchesTheRules fails when the generated topic list is stale, the way sqlc diff does.
func TestLiveTopicsFile_MatchesTheRules(t *testing.T) {
	t.Parallel()
	want, err := json.MarshalIndent(slices.Sorted(maps.Keys(liveRules)), "", "  ")
	require.NoError(t, err)
	want = append(want, '\n')
	if *updateLiveTopics {
		require.NoError(t, os.WriteFile(liveTopicsFile, want, 0o644))
	}
	got, err := os.ReadFile(liveTopicsFile)
	require.NoError(t, err)
	assert.Equal(t, string(want), string(got), "stale; regenerate with make live-topics")
}

// TestLiveAudience_FramesFollowTheEntitysRead pushes real payloads through the wired audience: a frame reaches the
// people who could load its entity and nobody else.
func TestLiveAudience_FramesFollowTheEntitysRead(t *testing.T) {
	parallel(t)
	f := newPermFixture(t)
	a := liveAudience{access: f.svc.accessSvc, tickets: f.svc.ticketsSvc, chat: f.svc.chatSvc, deploy: f.svc.deploySvc, docs: f.svc.docsSvc}
	stack, err := f.store.Stacks.GetByID(t.Context(), f.stack)
	require.NoError(t, err)
	// A doc closed to the reader role, opened to the writer by a rule, then trashed by its owner.
	paragraphDoc(t, f, "doc-shut", "project-general", "Salaries", "Not for everyone.")
	require.NoError(t, f.store.Access.SetRole(t.Context(), "doc", "doc-shut", "role-reader", nil, grant("docs:read")))
	require.NoError(t, f.store.Access.Set(t.Context(), "doc", "doc-shut", uWriter, grant("docs:read"), nil))
	require.NoError(t, f.svc.docsSvc.Delete(as(uOwner), "doc-shut"))
	// A doc whose thread the writer sees but whose text they don't, their role holding no docs:read: a comment's anchor
	// quotes that text. A rule that denied them docs:read would take the thread with it.
	paragraphDoc(t, f, "doc-quoted", "project-general", "Plan", "Quoted.")
	require.NoError(t, f.store.Access.Set(t.Context(), "doc", "doc-quoted", uWriter, grant("docs:thread"), nil))
	require.NoError(t, f.store.Access.Set(t.Context(), "doc", "doc-quoted", uReader, grant("docs:thread"), grant("docs:read")))
	quoted, err := f.svc.chatSvc.GetOrCreateDocThread(as(uOwner), "workspace-default", "doc-quoted", uOwner)
	require.NoError(t, err)
	// A folder a reader has a doc in, and one that holds nothing yet, which only a writer's list shows.
	filed, err := f.svc.docsSvc.CreateFolder(as(uOwner), pGeneral, "", "Runbooks")
	require.NoError(t, err)
	require.NoError(t, f.store.Docs.SetDocFolder(t.Context(), f.doc, filed.ID))
	empty, err := f.svc.docsSvc.CreateFolder(as(uOwner), pGeneral, "", "Drafts")
	require.NoError(t, err)
	cases := []struct {
		topic   string
		payload any
		want    map[string]bool
	}{
		{tickets.TopicCreated, tickets.CreatedEvent{Ticket: *f.ticket}, map[string]bool{uReader: true, uPlain: false, uOutsider: false}},
		{chat.TopicMessageCreated, chat.MessageCreatedEvent{Message: chat.Message{ConversationID: f.dm.ID, Body: "hi"}}, map[string]bool{uWriter: true, uPlain: false, uOutsider: false}},
		{chat.TopicMessageCreated, chat.MessageCreatedEvent{Message: chat.Message{ConversationID: quoted.ID, Body: "hi"}}, map[string]bool{uWriter: true, uOwner: true, uReader: false}},
		{auth.TopicSettingsChanged, auth.SettingsChangedEvent{Setting: "address"}, map[string]bool{uOwner: true, uPlain: true}},
		{integrations.TopicPrivateTargetsChanged, integrations.PrivateTargetsChangedEvent{Enabled: true}, map[string]bool{uOwner: true, uReader: false, uPlain: false, uOutsider: false}},
		{email.TopicSettingsChanged, email.SettingsChangedEvent{ActorID: uOwner}, map[string]bool{uOwner: true, uPlain: false, uOutsider: false}},
		{dns.TopicTrialSettingsChanged, dns.TrialSettingsChangedEvent{Enabled: true}, map[string]bool{uOwner: true, uPlain: false, uOutsider: false}},
		{crashintake.TopicTrackingChanged, crashintake.TrackingChangedEvent{StackID: f.stack, Enabled: true}, map[string]bool{uOwner: true, uPlain: false, uOutsider: false}},
		{integrations.TopicChanged, integrations.ChangedEvent{InstallID: "i-1"}, map[string]bool{uOwner: true, uPlain: false, uOutsider: false}},
		{connectors.TopicChanged, connectors.ChangedEvent{ConnectorID: "github"}, map[string]bool{uOwner: true, uPlain: false, uOutsider: false}},
		{connectors.TopicChanged, connectors.ChangedEvent{}, map[string]bool{uOwner: false}},
		{docs.TopicMirrorChanged, docs.MirrorChangedEvent{ProjectID: pGeneral}, map[string]bool{uReader: true, uPlain: false, uOutsider: false}},
		{tickets.TopicLabelColorsChanged, tickets.LabelColorsChangedEvent{ProjectID: pGeneral, Label: "infra"}, map[string]bool{uReader: true, uPlain: false, uOutsider: false}},
		{tickets.TopicCIReportsChanged, tickets.CIReportsChangedEvent{ProjectID: pGeneral, Enabled: true}, map[string]bool{uOwner: true, uReader: false, uPlain: false, uOutsider: false}},
		{issuesync.TopicChanged, issuesync.ChangedEvent{ProjectID: pGeneral}, map[string]bool{uOwner: true, uReader: false, uPlain: false, uOutsider: false}},
		{issuesync.TopicChanged, issuesync.ChangedEvent{}, map[string]bool{uOwner: false}},
		{deploy.TopicStackUpdated, deploy.StackEvent{Stack: *stack}, map[string]bool{uReader: true, uPlain: false}},
		{deploy.TopicStatsSampled, deploy.StatsSampledEvent{Machine: "m1", StackIDs: []string{"stack-gone", f.stack}}, map[string]bool{uReader: true, uPlain: false, uOutsider: false}},
		{deploy.TopicStatsSampled, deploy.StatsSampledEvent{Machine: "m1", StackIDs: []string{"stack-gone"}}, map[string]bool{uReader: false, uOwner: false}},
		{chat.TopicConversationRead, chat.ConversationReadEvent{UserID: uPlain, ConversationID: f.dm.ID, MembersOnly: true}, map[string]bool{uPlain: true, uOwner: false}},
		{workspace.TopicNotificationReadChanged, workspace.NotificationReadChangedEvent{UserID: uPlain, MembersOnly: true}, map[string]bool{uPlain: true, uOwner: false}},
		{auth.TopicPasskeyRenamed, auth.PasskeyChangedEvent{UserID: uPlain}, map[string]bool{uPlain: true, uOwner: false}},
		{auth.TopicTokenUpdated, auth.TokenChangedEvent{UserID: uPlain}, map[string]bool{uPlain: true, uOwner: false}},
		{calendar.TopicBookingPageChanged, calendar.BookingPageChangedEvent{UserID: uPlain}, map[string]bool{uPlain: true, uOwner: false}},
		{deploy.TopicWatchingChanged, deploy.WatchingChangedEvent{UserID: uReader, StackID: f.stack}, map[string]bool{uReader: true, uOwner: false}},
		{pairing.TopicPlacementChanged, pairing.PlacementChangedEvent{UserID: uPlain, MembersOnly: true}, map[string]bool{uPlain: true, uOwner: false}},
		{auth.TopicSessionCreated, auth.SessionChangedEvent{UserID: uPlain}, map[string]bool{uPlain: true, uOwner: false}},
		{tenancy.TopicWorkspaceUpdated, tenancy.WorkspaceEvent{WorkspaceID: "workspace-default", Name: "Acme", Slug: "acme"}, map[string]bool{uOwner: true, uPlain: true, uOutsider: false}},
		{access.TopicGrantChanged, access.GrantEvent{ResourceType: "doc", ResourceID: "doc-gone", UserID: uPlain}, map[string]bool{uPlain: true, uOwner: false, uOutsider: false}},
		{access.TopicGrantChanged, access.GrantEvent{ResourceType: "doc", ResourceID: "doc-gone", Target: access.TargetRole, RoleID: "role-reader"},
			map[string]bool{uReader: true, uPlain: false, uOwner: false, uOutsider: false}},
		{roles.TopicUpdated, roles.RoleEvent{RoleID: "role-1", WorkspaceID: "workspace-default"}, map[string]bool{uOwner: true, uPlain: true, uOutsider: false}},
		{docs.TopicDeleted, docs.DeletedEvent{ID: "doc-gone", Title: "Runbook", ProjectID: "project-general"}, map[string]bool{uReader: true, uPlain: false, uOutsider: false}},
		{docs.TopicDeleted, docs.DeletedEvent{ID: "doc-gone", Title: "Runbook"}, map[string]bool{uOwner: false}},
		{docs.TopicTrashed, docs.TrashedEvent{ID: "doc-shut", ProjectID: "project-general"}, map[string]bool{uOwner: true, uWriter: true, uReader: false, uPlain: false, uOutsider: false}},
		{docs.TopicFolderCreated, docs.FolderEvent{Folder: *filed}, map[string]bool{uReader: true, uOwner: true, uPlain: false, uOutsider: false}},
		{docs.TopicFolderCreated, docs.FolderEvent{Folder: *empty}, map[string]bool{uReader: false, uOwner: true, uPlain: false, uOutsider: false}},
		{docs.TopicFolderDeleted, docs.FolderDeletedEvent{Folder: docs.Folder{ID: "f-gone", ProjectID: pGeneral}}, map[string]bool{uReader: true, uPlain: false, uOutsider: false}},
		{memories.TopicUpdated, memories.UpdatedEvent{Memory: memories.MemoryRef{ID: "memory-1", WorkspaceID: "workspace-default", ProjectID: "project-general"}}, map[string]bool{uReader: true, uPlain: false, uOutsider: false}},
		{memories.TopicAnswerSaved, memories.AnswerEvent{WorkspaceID: "workspace-default", ProjectID: "project-general", Question: "Testing"}, map[string]bool{uReader: true, uPlain: false, uOutsider: false}},
		{memories.TopicSourceAdded, memories.SourceEvent{WorkspaceID: "workspace-default", ProjectID: "project-general", SourceID: "s-1", Kind: memories.SourceDoc}, map[string]bool{uReader: true, uPlain: false, uOutsider: false}},
		{memories.TopicDraftSaved, memories.DraftEvent{WorkspaceID: "workspace-default", ProjectID: "project-general", DraftID: "d-1", Question: "Testing"}, map[string]bool{uReader: true, uPlain: false, uOutsider: false}},
		{workspace.TopicProjectSetupChanged, workspace.ProjectSetupChangedEvent{ProjectID: "project-general", WorkspaceID: "workspace-default", Setup: workspace.NewSetup(true)}, map[string]bool{uReader: true, uOwner: true, uOutsider: false}},
		{workspace.TopicProjectUpdated, workspace.ProjectUpdatedEvent{ProjectID: "project-general", WorkspaceID: "workspace-default", Name: "Core"}, map[string]bool{uReader: true, uOwner: true, uOutsider: false}},
		{workspace.TopicProjectCreated, workspace.ProjectCreatedEvent{ProjectID: "project-general", WorkspaceID: "workspace-default", Name: "Core"}, map[string]bool{uReader: true, uOwner: true, uOutsider: false}},
		{workspace.TopicProjectCreated, workspace.ProjectCreatedEvent{ProjectID: "project-hidden", WorkspaceID: "workspace-default", Name: "Core"}, map[string]bool{uReader: false, uOutsider: false}},
		{workspace.TopicProjectDeleted, workspace.ProjectDeletedEvent{WorkspaceID: "workspace-default"}, map[string]bool{uReader: true, uPlain: true, uOutsider: false}},
		{workspace.TopicProjectReordered, workspace.ProjectReorderedEvent{WorkspaceID: "workspace-default"}, map[string]bool{uReader: true, uPlain: true, uOutsider: false}},
		{workspace.TopicCategoryReordered, workspace.CategoryReorderedEvent{ProjectID: "project-general", CategoryIDs: []string{"c-1"}}, map[string]bool{uReader: true, uOwner: true, uOutsider: false}},
		{workspace.TopicStatusReordered, workspace.StatusReorderedEvent{ProjectID: "project-general", StatusIDs: []string{"s-1"}}, map[string]bool{uReader: true, uOwner: true, uOutsider: false}},
		{workspace.TopicTicketTypeReordered, workspace.TicketTypeReorderedEvent{ProjectID: "project-general", TicketTypeIDs: []string{"t-1"}}, map[string]bool{uReader: true, uOwner: true, uOutsider: false}},
		{workspace.TopicCategoryDeleted, workspace.CategoryEvent{Category: workspace.Category{ID: "c-1", ProjectID: "project-general"}}, map[string]bool{uReader: true, uOwner: true, uOutsider: false}},
		{workspace.TopicCategoryDeleted, workspace.CategoryEvent{Category: workspace.Category{ID: "c-1"}}, map[string]bool{uOwner: false}},
		{tickets.TopicPositionChanged, tickets.PositionChangedEvent{TicketID: f.ticket.ID, ProjectID: "project-general"}, map[string]bool{uReader: true, uPlain: false, uOutsider: false}},
		{tickets.TopicPositionChanged, tickets.PositionChangedEvent{TicketID: f.ticket.ID}, map[string]bool{uOwner: false}},
		{tickets.TopicLabelsChanged, tickets.LabelsChangedEvent{Ticket: *f.ticket, Added: []string{"bug"}}, map[string]bool{uReader: true, uPlain: false, uOutsider: false}},
		{attachments.TopicAdded, attachments.Event{AttachmentID: "a-1", Name: "plan.pdf", TicketID: f.ticket.ID}, map[string]bool{uReader: true, uPlain: false, uOutsider: false}},
		{attachments.TopicDeleted, attachments.Event{AttachmentID: "a-1", Name: "plan.pdf", DocID: f.doc}, map[string]bool{uReader: true, uPlain: false, uOutsider: false}},
		{attachments.TopicAdded, attachments.Event{AttachmentID: "a-1", Name: "plan.pdf"}, map[string]bool{uOwner: false}},
		{docs.TopicWatchersChanged, docs.WatchersChangedEvent{Doc: docs.WatchedDoc{ID: f.doc, ProjectID: "project-general"}, UserID: uReader, Watching: true}, map[string]bool{uReader: true, uPlain: false, uOutsider: false}},
		{tickets.TopicReleaseUpdated, tickets.ReleaseEvent{Release: tickets.Release{ID: "r-1", ProjectID: "project-general"}, TicketID: f.ticket.ID}, map[string]bool{uReader: true, uPlain: false, uOutsider: false}},
		{email.TopicProjectAddressChanged, email.ProjectAddressChangedEvent{ProjectID: "project-general", On: true}, map[string]bool{uWriter: true, uOwner: true, uReader: false, uOutsider: false}},
	}
	for _, tc := range cases {
		raw, err := json.Marshal(tc.payload)
		require.NoError(t, err)
		for user, want := range tc.want {
			assert.Equal(t, want, a.allows(as(user), tc.topic, json.RawMessage(raw)), "%s as %s", tc.topic, user)
		}
	}
	// A doc comment reaches a reader of the thread who doesn't read the doc once, as HTTP shows it: without its anchor.
	for _, topic := range []string{chat.TopicMessageCreated, chat.TopicMessageUpdated} {
		raw, err := json.Marshal(chat.MessageCreatedEvent{Message: chat.Message{ID: "m-1", ConversationID: quoted.ID, Body: "fix", Anchor: "Quoted."}})
		require.NoError(t, err)
		for user, anchor := range map[string]string{uWriter: "", uOwner: "Quoted."} {
			var got []chat.MessageCreatedEvent
			for _, frame := range liveFrames(eventbus.Event{Topic: topic, Payload: raw}) {
				if a.allows(as(user), topic, frame) {
					b, err := json.Marshal(frame)
					require.NoError(t, err)
					var e chat.MessageCreatedEvent
					require.NoError(t, json.Unmarshal(b, &e))
					got = append(got, e)
				}
			}
			require.Len(t, got, 1, "%s as %s", topic, user)
			assert.Equal(t, "m-1", got[0].Message.ID, "%s as %s", topic, user)
			assert.Equal(t, anchor, got[0].Message.Anchor, "%s as %s", topic, user)
		}
	}
}

// TestLiveAudience_AnInvitationFrameReachesWhoTheListShowsItTo holds the frame to the list for everyone in the cast: an
// invitation into one workspace, one into two of which the manager runs only the first, and one that is gone.
func TestLiveAudience_AnInvitationFrameReachesWhoTheListShowsItTo(t *testing.T) {
	parallel(t)
	f := newPermFixture(t)
	a := liveAudience{access: f.svc.accessSvc, invitations: f.svc.invitationSvc}
	_, err := f.svc.authSvc.UpdateInstanceURL(identitytest.OwnDevice(signedIn(uOwner)), uOwner, "https://nexul.example.com")
	require.NoError(t, err)
	second, err := f.svc.tenancySvc.Create(as(uOwner), uOwner, "Globex")
	require.NoError(t, err)
	require.NoError(t, f.store.Roles.Create(t.Context(), &roles.Role{ID: "role-guest", WorkspaceID: second.ID, Name: "Guest", Permissions: grant("docs:read"), CreatedAt: time.Now(), UpdatedAt: time.Now()}))
	home := &tenancy.InvitationGrant{WorkspaceID: "workspace-default", RoleID: "role-plain"}
	invite := func(grants ...*tenancy.InvitationGrant) string {
		created, err := f.svc.invitationSvc.Create(as(uOwner), uOwner, tenancy.CreateInvitationInput{ExpiresInDays: 1, Grants: grants})
		require.NoError(t, err)
		return created.Invitation.ID
	}
	one, both := invite(home), invite(home, &tenancy.InvitationGrant{WorkspaceID: second.ID, RoleID: "role-guest"})
	reached := map[string]int{}
	for _, user := range people {
		list, err := f.svc.invitationSvc.List(as(user), user)
		require.NoError(t, err)
		for _, id := range []string{one, both, "invitation-gone"} {
			raw, err := json.Marshal(tenancy.InvitationEvent{InvitationID: id})
			require.NoError(t, err)
			listed := slices.ContainsFunc(list.Invitations, func(i *tenancy.Invitation) bool { return i.ID == id })
			got := a.allows(as(user), tenancy.TopicInvitationRevoked, json.RawMessage(raw))
			assert.Equal(t, listed, got, "%s as %s", id, user)
			if got {
				reached[id]++
			}
		}
	}
	assert.Greater(t, reached[one], reached[both], "a manager of one of its workspaces doesn't see an invitation into two")
	assert.Positive(t, reached[both])
}

// TestLiveAudience_GrantFramesReachWhoManagesTheRules: a rule change on a doc or play reaches the person it names and
// whoever may change that entity's rules, so an open permissions panel follows it, and nobody else.
func TestLiveAudience_GrantFramesReachWhoManagesTheRules(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	ctx := t.Context()
	now := time.Now()
	require.NoError(t, f.store.Plays.Create(ctx, &plays.Play{ID: "play-rules", WorkspaceID: "workspace-default", Label: "Ship it", Type: plays.TypeDoc,
		Instructions: "Do it.", Enabled: true, ExcludedProjectIDs: []string{}, CreatedAt: now, UpdatedAt: now}, plays.Revision{}))
	require.NoError(t, f.store.Access.Set(ctx, "doc", f.doc, uReader, grant("permissions:write"), nil))
	require.NoError(t, f.store.Access.Set(ctx, "play", "play-rules", uWriter, grant("plays:write"), nil))
	a := liveAudience{access: f.svc.accessSvc}
	cases := []struct {
		payload access.GrantEvent
		want    map[string]bool
	}{
		{access.GrantEvent{ResourceType: "doc", ResourceID: f.doc, UserID: uPlain}, map[string]bool{uPlain: true, uOwner: true, uReader: true, uWriter: false, uOutsider: false}},
		{access.GrantEvent{ResourceType: "play", ResourceID: "play-rules", UserID: uPlain}, map[string]bool{uPlain: true, uOwner: true, uWriter: true, uReader: false, uOutsider: false}},
	}
	for _, tc := range cases {
		raw, err := json.Marshal(tc.payload)
		require.NoError(t, err)
		for user, want := range tc.want {
			assert.Equal(t, want, a.allows(as(user), access.TopicGrantChanged, json.RawMessage(raw)), "%s %s as %s", tc.payload.ResourceType, tc.payload.ResourceID, user)
		}
	}
}

// TestLiveAudience_MemoryDeletedStaysInItsProject: the deleted frame carries the memory's title, so it reaches
// readers of the memory's own project, not someone who reads memories in another workspace, and a frame from before
// it named its project reaches nobody.
func TestLiveAudience_MemoryDeletedStaysInItsProject(t *testing.T) {
	parallel(t)
	f := newPermFixture(t)
	ctx := t.Context()
	now := time.Now()
	require.NoError(t, f.store.Workspaces.Create(ctx, &tenancy.Workspace{ID: "workspace-other", Name: "Other", CreatedAt: now, UpdatedAt: now}))
	require.NoError(t, f.store.Roles.Create(ctx, &roles.Role{ID: "role-other-reader", WorkspaceID: "workspace-other", Name: "Reader", Permissions: grant("memories:read"), CreatedAt: now, UpdatedAt: now}))
	require.NoError(t, f.store.WorkspaceMembers.AddMember(ctx, &tenancy.Member{UserID: uOutsider, WorkspaceID: "workspace-other", RoleID: "role-other-reader", CreatedAt: now}))
	a := liveAudience{access: f.svc.accessSvc}
	deleted := memories.DeletedEvent{ID: "memory-1", WorkspaceID: "workspace-default", ProjectID: "project-general", Title: "Deploy keys", AuthorID: uOwner}
	raw, err := json.Marshal(deleted)
	require.NoError(t, err)
	for user, want := range map[string]bool{uReader: true, uPlain: false, uOutsider: false} {
		assert.Equal(t, want, a.allows(as(user), memories.TopicDeleted, json.RawMessage(raw)), "as %s", user)
	}
	deleted.ProjectID = ""
	raw, err = json.Marshal(deleted)
	require.NoError(t, err)
	assert.False(t, a.allows(as(uOwner), memories.TopicDeleted, json.RawMessage(raw)))
}

// TestLiveAudience_ProposalFramesReachOnlyMemoryWriters: a proposal's frame names its title, and only people who may
// write memories in its project see proposals, so a member who may only read memories gets none.
func TestLiveAudience_ProposalFramesReachOnlyMemoryWriters(t *testing.T) {
	parallel(t)
	f := newPermFixture(t)
	a := liveAudience{access: f.svc.accessSvc}
	frame := memories.ProposalEvent{ProposalID: "mp-1", WorkspaceID: "workspace-default", ProjectID: "project-general", Title: "Migrate first", AuthorID: uOwner}
	raw, err := json.Marshal(frame)
	require.NoError(t, err)
	for _, topic := range []string{memories.TopicProposed, memories.TopicProposalAccepted, memories.TopicProposalDismissed} {
		for user, want := range map[string]bool{uOwner: true, uReader: false, uPlain: false} {
			assert.Equal(t, want, a.allows(as(user), topic, json.RawMessage(raw)), "%s as %s", topic, user)
		}
	}
}

// TestLiveAudience_PlayFramesReachWhoSeesThePlay: a play reaches whoever can see it, through a role's plays:read or a
// rule on that play, never a member who can't.
func TestLiveAudience_PlayFramesReachWhoSeesThePlay(t *testing.T) {
	parallel(t)
	f := newPermFixture(t)
	ctx := t.Context()
	now := time.Now()
	const uPlayReader = "u-play-reader"
	_, _, err := f.store.Users.UpsertUser(ctx, &auth.Identity{UserID: uPlayReader, Provider: auth.ProviderGitHub, ProviderUserID: uPlayReader, Login: uPlayReader})
	require.NoError(t, err)
	require.NoError(t, f.store.Roles.Create(ctx, &roles.Role{ID: "role-play-reader", WorkspaceID: "workspace-default", Name: "Play reader", Permissions: grant("plays:read"), CreatedAt: now, UpdatedAt: now}))
	require.NoError(t, f.store.WorkspaceMembers.AddMember(ctx, &tenancy.Member{UserID: uPlayReader, WorkspaceID: "workspace-default", RoleID: "role-play-reader", CreatedAt: now}))
	require.NoError(t, f.store.Access.Set(ctx, "play", "play-1", uPlain, grant("plays:read"), nil))
	require.NoError(t, f.store.Access.SetRole(ctx, "play", "play-3", "role-play-reader", nil, grant("plays:read")))
	a := liveAudience{access: f.svc.accessSvc}
	cases := []struct {
		topic   string
		payload any
		want    map[string]bool
	}{
		{plays.TopicCreated, plays.CreatedEvent{Play: plays.Play{ID: "play-1", WorkspaceID: "workspace-default"}}, map[string]bool{uOwner: true, uPlayReader: true, uPlain: true, uReader: false, uOutsider: false}},
		{plays.TopicUpdated, plays.UpdatedEvent{Play: plays.Play{ID: "play-2", WorkspaceID: "workspace-default"}}, map[string]bool{uPlayReader: true, uPlain: false, uReader: false}},
		{plays.TopicUpdated, plays.UpdatedEvent{Play: plays.Play{ID: "play-3", WorkspaceID: "workspace-default"}}, map[string]bool{uOwner: true, uPlayReader: false}},
		{plays.TopicDeleted, plays.DeletedEvent{ID: "play-1", Label: "Ship it", WorkspaceID: "workspace-default"}, map[string]bool{uPlayReader: true, uPlain: true, uReader: false, uOutsider: false}},
		{plays.TopicDeleted, plays.DeletedEvent{ID: "play-1", Label: "Ship it"}, map[string]bool{uOwner: false}},
	}
	for _, tc := range cases {
		raw, err := json.Marshal(tc.payload)
		require.NoError(t, err)
		for user, want := range tc.want {
			assert.Equal(t, want, a.allows(as(user), tc.topic, json.RawMessage(raw)), "%s as %s", tc.topic, user)
		}
	}
}

// TestLiveAudience_AutoPlayFramesReachTheirReaders: an auto play reaches whoever holds autoplays:read in its workspace
// and can see its play, not a play reader without it, and a frame naming no workspace reaches nobody.
func TestLiveAudience_AutoPlayFramesReachTheirReaders(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	ctx := t.Context()
	now := time.Now()
	const uAutoReader, uPlayReader = "u-auto-reader", "u-play-reader"
	for user, perm := range map[string][]string{uAutoReader: {"autoplays:read", "plays:read"}, uPlayReader: {"plays:read"}} {
		_, _, err := f.store.Users.UpsertUser(ctx, &auth.Identity{UserID: user, Provider: auth.ProviderGitHub, ProviderUserID: user, Login: user})
		require.NoError(t, err)
		require.NoError(t, f.store.Roles.Create(ctx, &roles.Role{ID: "role-" + user, WorkspaceID: "workspace-default", Name: user, Permissions: grant(perm...), CreatedAt: now, UpdatedAt: now}))
		require.NoError(t, f.store.WorkspaceMembers.AddMember(ctx, &tenancy.Member{UserID: user, WorkspaceID: "workspace-default", RoleID: "role-" + user, CreatedAt: now}))
	}
	require.NoError(t, f.store.Access.Set(ctx, "play", "play-hidden", uAutoReader, nil, grant("plays:read")))
	a := liveAudience{access: f.svc.accessSvc}
	auto := plays.AutoPlay{ID: "ap-1", PlayID: "play-1", WorkspaceID: "workspace-default"}
	cases := []struct {
		topic   string
		payload any
		want    map[string]bool
	}{
		{plays.TopicAutoPlayCreated, plays.AutoPlayEvent{AutoPlay: auto}, map[string]bool{uOwner: true, uAutoReader: true, uPlayReader: false, uOutsider: false}},
		{plays.TopicAutoPlayUpdated, plays.AutoPlayEvent{AutoPlay: auto}, map[string]bool{uAutoReader: true, uPlayReader: false}},
		{plays.TopicAutoPlayDeleted, plays.AutoPlayDeletedEvent{ID: "ap-1", PlayID: "play-1", WorkspaceID: "workspace-default"}, map[string]bool{uAutoReader: true, uPlayReader: false, uOutsider: false}},
		{plays.TopicAutoPlayDeleted, plays.AutoPlayDeletedEvent{ID: "ap-1", PlayID: "play-1"}, map[string]bool{uOwner: false}},
		{plays.TopicAutoPlayUpdated, plays.AutoPlayEvent{AutoPlay: plays.AutoPlay{ID: "ap-2", PlayID: "play-hidden", WorkspaceID: "workspace-default"}}, map[string]bool{uOwner: true, uAutoReader: false}},
		{plays.TopicAutoPlayLimitsUpdated, plays.AutoPlayLimitsEvent{WorkspaceID: "workspace-default", DailyCapPerTicket: 3}, map[string]bool{uAutoReader: true, uPlayReader: false, uOutsider: false}},
	}
	for _, tc := range cases {
		raw, err := json.Marshal(tc.payload)
		require.NoError(t, err)
		for user, want := range tc.want {
			assert.Equal(t, want, a.allows(as(user), tc.topic, json.RawMessage(raw)), "%s as %s", tc.topic, user)
		}
	}
}

// TestLiveAudience_InstanceAndDeletedTicketFrames: the upgrade card follows instance:read, held in any workspace,
// a deleted ticket's title reaches only readers of its project's tickets,
// a moved ticket's frame reaches readers of either project, and a new notice only its recipients.
func TestLiveAudience_InstanceAndDeletedTicketFrames(t *testing.T) {
	parallel(t)
	f := newPermFixture(t)
	a := liveAudience{access: f.svc.accessSvc}
	cases := []struct {
		topic   string
		payload any
		want    map[string]bool
	}{
		{runner.TopicInstanceUpgradeChanged, runner.Upgrade{ID: "upgrade-1", ToVersion: "v0.3.0", Status: runner.UpgradeStatusPending}, map[string]bool{uOwner: true, uSteward: true, uReader: false, uPlain: false, uOutsider: false}},
		{tickets.TopicDeleted, tickets.DeletedEvent{ID: "t-1", Title: "Login times out", ProjectID: "project-general"}, map[string]bool{uReader: true, uPlain: false, uOutsider: false}},
		{tickets.TopicDeleted, tickets.DeletedEvent{ID: "t-1", Title: "Login times out"}, map[string]bool{uOwner: false}},
		{workspace.TopicTicketProjectChanged, workspace.TicketProjectChangedEvent{TicketID: "t-1", ProjectID: "project-general", PreviousProjectID: "project-elsewhere"}, map[string]bool{uReader: true, uPlain: false, uOutsider: false}},
		{workspace.TopicTicketProjectChanged, workspace.TicketProjectChangedEvent{TicketID: "t-1", ProjectID: "project-elsewhere", PreviousProjectID: "project-general"}, map[string]bool{uReader: true, uPlain: false, uOutsider: false}},
		{workspace.TopicNotificationCreated, workspace.NotificationCreatedEvent{UserIDs: []string{uPlain, uReader}, WorkspaceID: "workspace-default"}, map[string]bool{uPlain: true, uReader: true, uOwner: false, uOutsider: false}},
	}
	for _, tc := range cases {
		raw, err := json.Marshal(tc.payload)
		require.NoError(t, err)
		for user, want := range tc.want {
			assert.Equal(t, want, a.allows(as(user), tc.topic, json.RawMessage(raw)), "%s as %s", tc.topic, user)
		}
	}
}

// TestLiveAudience_InstallationFramesReachWhoSeesTheWorkspacesInstallations: a link or detach reaches who may create
// projects in the workspace, whose installations card names it, and nobody outside the workspace.
func TestLiveAudience_InstallationFramesReachWhoSeesTheWorkspacesInstallations(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	ctx := t.Context()
	now := time.Now()
	const uConnectors, uProjects, uTickets = "u-connectors", "u-projects", "u-tickets"
	for user, perm := range map[string]string{uConnectors: "connectors:read", uProjects: "projects:create", uTickets: "projects:read"} {
		_, _, err := f.store.Users.UpsertUser(ctx, &auth.Identity{UserID: user, Provider: auth.ProviderGitHub, ProviderUserID: user, Login: user})
		require.NoError(t, err)
		require.NoError(t, f.store.Roles.Create(ctx, &roles.Role{ID: "role-" + user, WorkspaceID: "workspace-default", Name: user, Permissions: grant(perm), CreatedAt: now, UpdatedAt: now}))
		require.NoError(t, f.store.WorkspaceMembers.AddMember(ctx, &tenancy.Member{UserID: user, WorkspaceID: "workspace-default", RoleID: "role-" + user, CreatedAt: now}))
	}
	a := liveAudience{access: f.svc.accessSvc}
	for _, topic := range []string{repository.TopicInstallationAssigned, repository.TopicInstallationUnassigned} {
		raw, err := json.Marshal(repository.InstallationEvent{AccountID: 11, AccountLogin: "acme", WorkspaceID: "workspace-default"})
		require.NoError(t, err)
		for user, want := range map[string]bool{uOwner: true, uProjects: true, uConnectors: false, uTickets: false, uOutsider: false} {
			assert.Equal(t, want, a.allows(as(user), topic, json.RawMessage(raw)), "%s as %s", topic, user)
		}
		raw, err = json.Marshal(repository.InstallationEvent{AccountID: 11, AccountLogin: "acme"})
		require.NoError(t, err)
		assert.False(t, a.allows(as(uOwner), topic, json.RawMessage(raw)), "a frame naming no workspace reaches nobody")
	}
}

// A frame held for a socket still opening is told apart as a live one is: a quoted comment reaches its reader once, quote
// included, not also as the copy made for someone who can't read the doc.
func TestLiveAudience_AHeldCommentReachesItsReaderOnce(t *testing.T) {
	t.Parallel()
	f := newPermFixture(t)
	thread, err := f.svc.chatSvc.GetOrCreateDocThread(as(uOwner), wsDefault, f.doc, uOwner)
	require.NoError(t, err)
	hub := live.New(nil)
	audience, _ := liveAudienceMemo(f.svc)
	hub.SetAudience(audience)
	mark := hub.Mark(time.Minute)
	raw, err := json.Marshal(chat.MessageCreatedEvent{Message: chat.Message{ID: "m-1", ConversationID: thread.ID, Body: "fix", Anchor: "Quoted."}})
	require.NoError(t, err)
	for _, frame := range liveFrames(eventbus.Event{Topic: chat.TopicMessageCreated, Payload: raw}) {
		require.NoError(t, hub.Publish(t.Context(), chat.TopicMessageCreated, frame))
	}
	require.NoError(t, hub.Publish(t.Context(), auth.TopicAccountRestored, nil))
	srv := httptest.NewServer(opensockettest.Hold(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hub.ServeHTTP(w, r.WithContext(live.WithMark(identity.WithActor(r.Context(), identity.Actor{ID: uOwner}), mark)))
	})))
	t.Cleanup(srv.Close)

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.CloseNow() }) //nolint:errcheck // a close error says nothing about what the test checks
	var got []string
	for range 2 {
		_, data, err := conn.Read(ctx)
		require.NoError(t, err)
		got = append(got, string(data))
	}
	assert.Contains(t, got[0], `"anchor":"Quoted."`)
	assert.Contains(t, got[1], auth.TopicAccountRestored, "nothing between the comment and the next frame")
}

// TestLiveFrames_ADeletedProjectIsNotNamed: the frame goes to the whole workspace, some of whom never could open it.
func TestLiveFrames_ADeletedProjectIsNotNamed(t *testing.T) {
	t.Parallel()
	raw, err := json.Marshal(workspace.ProjectDeletedEvent{ProjectID: "project-hidden", WorkspaceID: "workspace-default", ActorID: uOwner})
	require.NoError(t, err)
	frames, err := json.Marshal(liveFrames(eventbus.Event{Topic: workspace.TopicProjectDeleted, Payload: raw, Audience: []string{uOwner}}))
	require.NoError(t, err)
	assert.JSONEq(t, `[{"workspace_id":"workspace-default"}]`, string(frames))
}
