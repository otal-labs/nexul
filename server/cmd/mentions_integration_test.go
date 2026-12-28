package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/calendar"
	"github.com/otal-labs/nexul/internal/chat"
	"github.com/otal-labs/nexul/internal/docs"
	"github.com/otal-labs/nexul/internal/mentions"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
	"github.com/otal-labs/nexul/internal/roles"
	"github.com/otal-labs/nexul/internal/tenancy"
	"github.com/otal-labs/nexul/internal/tickets"
	"github.com/otal-labs/nexul/internal/workspace"
)

func seedMentionsUser(t *testing.T, s *storage.Store, id string) {
	t.Helper()
	_, _, err := s.Users.UpsertUser(context.Background(), &auth.Identity{UserID: id, Provider: auth.ProviderGitHub, ProviderUserID: id, Login: id})
	require.NoError(t, err)
}

// TestIntegration_MentionsOverRealStorage covers ticket/doc chip resolution over real SQLite, access-aware.
func TestIntegration_MentionsOverRealStorage(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := migrated.DB(t)
	s := storage.New(db, []byte("0123456789abcdef0123456789abcdef"))

	seedMentionsUser(t, s, "u-alice")
	seedMentionsUser(t, s, "u-owner")

	aliceCtx := identity.WithActor(ctx, identity.Actor{ID: "u-alice"})
	ownerCtx := identity.WithActor(ctx, identity.Actor{ID: "u-owner"})

	// Two docs: one granted to alice, one she cannot open.
	require.NoError(t, s.Docs.Create(ctx, &docs.Doc{ID: "d-open", ProjectID: pGeneral, Title: "Architecture notes", Body: `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"hi"}]}]}`, Version: 1, CreatedAt: time.Now(), UpdatedAt: time.Now()}))
	require.NoError(t, s.Docs.Create(ctx, &docs.Doc{ID: "d-locked", ProjectID: pGeneral, Title: "Secret vault", Body: `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"hi"}]}]}`, Version: 1, CreatedAt: time.Now(), UpdatedAt: time.Now()}))
	require.NoError(t, s.Access.Set(ctx, "doc", "d-open", "u-alice", permissions.SetOf(permissions.DocsRead), nil))

	ticket := &tickets.Ticket{ID: "tk-1", ProjectID: "project-general", Title: "Fix the bug", Body: "body", Status: tickets.StatusOpen, TypeID: "ticket-type-task", Developer: "oscar97", DueOn: "2020-08-30", CreatedAt: time.Now(), UpdatedAt: time.Now()}
	require.NoError(t, s.Tickets.Create(ctx, ticket))
	require.NoError(t, s.Tickets.UpdateStatus(ctx, ticket.ID, tickets.StatusOpen, nil, nil))

	accessSvc := access.NewService(s.Access, accessUsers{users: s.Users})
	accessSvc.SetScopes(accessScopes{projects: s.Projects, members: s.WorkspaceMembers})
	accessSvc.SetRoles(s.WorkspaceMembers)
	now := time.Now()
	require.NoError(t, s.Roles.Create(ctx, &roles.Role{ID: "role-ticket-reader", WorkspaceID: "workspace-default", Name: "Reader", Permissions: permissions.SetOf(permissions.TicketsRead), CreatedAt: now, UpdatedAt: now}))
	for _, user := range []string{"u-alice", "u-owner"} {
		require.NoError(t, s.WorkspaceMembers.AddMember(ctx, &tenancy.Member{UserID: user, WorkspaceID: "workspace-default", RoleID: "role-ticket-reader", CreatedAt: now}))
	}
	require.NoError(t, s.Access.SetRole(ctx, "project", pGeneral, "role-ticket-reader", permissions.SetOf(permissions.ProjectsOpen), nil))
	ticketsSvc := tickets.NewService(s.Tickets, s.Statuses, nil)
	ticketsSvc.SetGate(accessSvc)
	svc := mentions.New(mentions.Config{
		Tickets:     mentionTicketSource{repo: s.Tickets, svc: ticketsSvc},
		Docs:        mentionDocSource{repo: s.Docs, svc: docs.NewService(s.Docs, accessSvc, nil)},
		Statuses:    mentionStatusSource{repo: s.Statuses},
		Access:      accessSvc,
		Projects:    mentionProjectSource{repo: s.Projects},
		TicketTypes: mentionTicketTypeSource{repo: s.TicketTypes},
	})

	t.Run("resolves chips with current title/status and access", func(t *testing.T) {
		chips, err := svc.Resolve(aliceCtx, "", []mentions.Ref{
			{Type: "ticket", ID: ticket.ID},
			{Type: "doc", ID: "d-open"},
			{Type: "doc", ID: "d-locked"},
		})
		require.NoError(t, err)
		require.Len(t, chips, 2, "the doc alice cannot open is left out, as one that does not exist is")

		assert.Equal(t, "Fix the bug", chips[0].Title)
		assert.Equal(t, "open", chips[0].Status)
		assert.Equal(t, "Open", chips[0].StatusLabel)
		assert.True(t, chips[0].CanOpen)
		// "project-general" has no prefix, so ProjectPrefix is empty though Number is real.
		assert.Equal(t, "", chips[0].ProjectPrefix)
		assert.Equal(t, 1, chips[0].ProjectNumber)
		assert.Equal(t, "task", chips[0].TypeLabel)
		assert.Equal(t, "oscar97", chips[0].DeveloperLabel)
		assert.Equal(t, "Aug 30, 2020", chips[0].DueLabel)

		assert.Equal(t, "Architecture notes", chips[1].Title)
		assert.True(t, chips[1].CanOpen)
	})

	t.Run("granted user opens the doc", func(t *testing.T) {
		// u-owner is no workspace's Owner here, so it proves access via an explicit grant like any other user.
		require.NoError(t, s.Access.Set(ctx, "doc", "d-locked", "u-owner", permissions.SetOf(permissions.DocsRead), nil))
		chips, err := svc.Resolve(ownerCtx, "", []mentions.Ref{{Type: "doc", ID: "d-locked"}})
		require.NoError(t, err)
		require.Len(t, chips, 1)
		assert.True(t, chips[0].CanOpen)
	})

	t.Run("an account outside the workspace resolves nothing", func(t *testing.T) {
		seedMentionsUser(t, s, "u-outsider")
		chips, err := svc.Resolve(identity.WithActor(ctx, identity.Actor{ID: "u-outsider"}), "", []mentions.Ref{
			{Type: "ticket", ID: ticket.ID}, {Type: "doc", ID: "d-open"}, {Type: "doc", ID: "d-locked"},
		})
		require.NoError(t, err)
		assert.Empty(t, chips, "nothing of a workspace they are not in")
	})

	t.Run("missing targets are omitted", func(t *testing.T) {
		chips, err := svc.Resolve(aliceCtx, "", []mentions.Ref{{Type: "ticket", ID: "nope"}})
		require.NoError(t, err)
		assert.Empty(t, chips)
	})

	t.Run("picker search excludes unreadable docs", func(t *testing.T) {
		results, err := svc.Search(aliceCtx, "vault", "", 10)
		require.NoError(t, err)
		for _, r := range results {
			assert.NotEqual(t, "d-locked", r.ID, "unreadable doc never appears in the picker")
		}
	})

	t.Run("picker search finds tickets with status label", func(t *testing.T) {
		results, err := svc.Search(aliceCtx, "fix", "", 10)
		require.NoError(t, err)
		var found *mentions.SearchResult
		for i := range results {
			if results[i].Type == "ticket" && results[i].ID == ticket.ID {
				found = &results[i]
			}
		}
		require.NotNil(t, found)
		assert.Equal(t, "Fix the bug", found.Title)
		assert.Equal(t, "Open", found.StatusLabel)
		assert.True(t, found.CanOpen)
	})

	t.Run("picker search resolves @PREFIX-NUMBER directly (ticket 06)", func(t *testing.T) {
		now := time.Now()
		require.NoError(t, s.Projects.Create(ctx, &workspace.Project{
			ID: "p-erf", Name: "Engineering", Prefix: "ERF", WorkspaceID: "workspace-default", CreatedAt: now, UpdatedAt: now,
		}))
		columns, err := s.Statuses.ListByProject(ctx, "p-erf")
		require.NoError(t, err)
		keyTicket := &tickets.Ticket{ID: "tk-erf-1", ProjectID: "p-erf", Title: "Ship the router rewrite", Body: "body", Status: tickets.Status(columns[0].ID), CreatedAt: now, UpdatedAt: now}
		require.NoError(t, s.Tickets.Create(ctx, keyTicket)) // first ticket in p-erf, so number 1 -> ERF-1
		require.NoError(t, s.Access.SetRole(ctx, "project", "p-erf", "role-ticket-reader", permissions.SetOf(permissions.ProjectsOpen), nil))

		results, err := svc.Search(aliceCtx, "ERF-1", "", 10)
		require.NoError(t, err)
		require.NotEmpty(t, results, "typing @ERF-1 must resolve the ticket directly, not just via title search")
		assert.Equal(t, "ticket", results[0].Type)
		assert.Equal(t, keyTicket.ID, results[0].ID, "exact key match sorts first")
		assert.Equal(t, "Ship the router rewrite", results[0].Title)

		// Resolve renders {ticket.Project} as PREFIX-NUMBER for a project with a prefix, unlike "project-general" above.
		chips, err := svc.Resolve(aliceCtx, "", []mentions.Ref{{Type: "ticket", ID: keyTicket.ID}})
		require.NoError(t, err)
		require.Len(t, chips, 1)
		assert.Equal(t, "ERF", chips[0].ProjectPrefix)
		assert.Equal(t, 1, chips[0].ProjectNumber)

		// An in-app ticket URL carries the key, so a body's link resolves by key inside its workspace.
		chips, err = svc.Resolve(aliceCtx, "workspace-default", []mentions.Ref{{Type: "ticket", ID: "ERF-1"}})
		require.NoError(t, err)
		require.Len(t, chips, 1)
		assert.Equal(t, "ERF-1", chips[0].ID)
		assert.Equal(t, "Ship the router rewrite", chips[0].Title)
	})
}

// seedMentionPeople makes oscar (writes docs and tickets), norwooddev (reads them), and sam ("Nora Stone", reads
// neither) members of the default workspace, and noroutsider an account outside it.
func seedMentionPeople(t *testing.T, store *storage.Store) {
	t.Helper()
	ctx := context.Background()
	for id, login := range map[string]string{"u-oscar": "oscar", "u-nor": "norwooddev", "u-sam": "sam", "u-out": "noroutsider"} {
		_, _, err := store.Users.UpsertUser(ctx, &auth.Identity{UserID: id, Provider: auth.ProviderGitHub, ProviderUserID: id, Login: login})
		require.NoError(t, err)
	}
	for id, name := range map[string]string{"u-sam": "Nora Stone", "u-oscar": "Oscar"} {
		require.NoError(t, store.Users.SetProfileOverride(ctx, id, &name, nil))
	}
	now := time.Now()
	for _, r := range []*roles.Role{
		{ID: "role-writer", Name: "Writer", Permissions: grant("docs:read", "docs:write", "docs:thread", "tickets:read", "tickets:write")},
		{ID: "role-reader", Name: "Reader", Permissions: grant("docs:read", "tickets:read")},
		{ID: "role-member", Name: "Member"},
	} {
		r.WorkspaceID, r.CreatedAt, r.UpdatedAt = "workspace-default", now, now
		require.NoError(t, store.Roles.Create(ctx, r))
		require.NoError(t, store.Access.SetRole(ctx, "project", pGeneral, r.ID, grant(string(permissions.ProjectsOpen)), nil))
	}
	for user, role := range map[string]string{"u-oscar": "role-writer", "u-nor": "role-reader", "u-sam": "role-member"} {
		require.NoError(t, store.WorkspaceMembers.AddMember(ctx, &tenancy.Member{UserID: user, WorkspaceID: "workspace-default", RoleID: role, CreatedAt: now}))
	}
}

// TestMentionSearch_FindsWorkspacePeople guards the doc and ticket @ picker finding the workspace's people, as the
// new-DM dialog does, by login and by display name, and never someone outside the workspace.
func TestMentionSearch_FindsWorkspacePeople(t *testing.T) {
	t.Parallel()
	svc, store := newWired(t)
	seedMentionPeople(t, store)
	routes := mentions.NewHandler(svc.mentionsSvc).Routes()

	for _, workspaceID := range []string{"", "workspace-default"} {
		t.Run("workspace "+workspaceID, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/mentions/search?q=nor&limit=8&workspace_id="+workspaceID, nil)
			req = req.WithContext(identity.WithActor(req.Context(), identity.Actor{ID: "u-oscar"}))
			rec := httptest.NewRecorder()
			routes.ServeHTTP(rec, req)
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

			var body struct {
				Results []struct {
					Type  string `json:"type"`
					ID    string `json:"id"`
					Title string `json:"title"`
				} `json:"results"`
			}
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
			got := map[string]string{}
			for _, r := range body.Results {
				if r.Type == "person" {
					got[r.ID] = r.Title
				}
			}
			assert.Equal(t, map[string]string{"u-nor": "norwooddev", "u-sam": "Nora Stone"}, got)
		})
	}
}

// deliverNotifications runs every unpublished doc, ticket, message and meeting event through the inbox's handlers, as the relay would.
func deliverNotifications(t *testing.T, svc *coreServices, store *storage.Store) {
	t.Helper()
	ctx := context.Background()
	handlers := map[string]func(context.Context, *workspace.NotificationService, eventbus.Event) error{
		docs.TopicCreated: workspace.HandleDocCreated, docs.TopicUpdated: workspace.HandleDocUpdated,
		tickets.TopicCreated: workspace.HandleTicketCreated, tickets.TopicUpdated: workspace.HandleTicketUpdated,
		calendar.TopicMeetingCreated: workspace.HandleMeetingChanged, calendar.TopicMeetingUpdated: workspace.HandleMeetingChanged,
		calendar.TopicMeetingRestored: workspace.HandleMeetingChanged, calendar.TopicMeetingCancelled: workspace.HandleMeetingCancelled,
		chat.TopicMessageCreated: workspace.HandleMessagePosted, chat.TopicMessageUpdated: workspace.HandleMessageEdited,
	}
	entries, err := store.Outbox.Unpublished(ctx, 500)
	require.NoError(t, err)
	for _, e := range entries {
		if handle, ok := handlers[e.Topic]; ok {
			require.NoError(t, handle(ctx, svc.notifSvc, eventbus.Event{ID: e.ID, Topic: e.Topic, Payload: e.Payload}))
		}
		require.NoError(t, store.Outbox.MarkPublished(ctx, e.ID))
	}
}

// pushedTo is whom each push not yet sent goes to, oldest first.
func pushedTo(t *testing.T, store *storage.Store) [][]string {
	t.Helper()
	entries, err := store.Outbox.Unpublished(t.Context(), 500)
	require.NoError(t, err)
	var out [][]string
	for _, e := range entries {
		if e.Topic != workspace.TopicNotificationPushRequested {
			continue
		}
		var p workspace.NotificationPushRequestedEvent
		require.NoError(t, json.Unmarshal(e.Payload, &p))
		var people []string
		for _, n := range p.Notifications {
			people = append(people, n.UserID)
		}
		out = append(out, people)
	}
	return out
}

// inbox lists a person's notifications of one kind as their titles.
func inbox(t *testing.T, svc *coreServices, userID string, kind workspace.Kind) []string {
	t.Helper()
	ns, _, err := svc.notifSvc.Page(context.Background(), userID, workspace.InboxFilter{}, paging.Window{Limit: 100})
	require.NoError(t, err)
	var titles []string
	for _, n := range ns {
		if n.Kind == kind {
			titles = append(titles, n.SubjectTitle)
		}
	}
	return titles
}

func personMentionBody(userIDs ...string) string {
	nodes := make([]string, 0, len(userIDs))
	for _, id := range userIDs {
		nodes = append(nodes, `{"type":"mention","attrs":{"type":"person","id":"`+id+`","label":"x"}}`)
	}
	return `{"type":"doc","content":[{"type":"paragraph","content":[` + strings.Join(nodes, ",") + `]}]}`
}

// TestPersonMentions_NotifyOnceAndOnlyReaders saves a doc and a ticket the way the editor does and checks the inbox:
// a newly mentioned reader is told once, never the author, never someone who cannot read it, never a non-member.
func TestPersonMentions_NotifyOnceAndOnlyReaders(t *testing.T) {
	t.Parallel()
	svc, store := newWired(t)
	seedMentionPeople(t, store)
	oscar := as("u-oscar")

	t.Run("doc", func(t *testing.T) {
		doc, err := svc.docsSvc.Create(oscar, "project-general", "Launch plan", personMentionBody("u-nor", "u-oscar"))
		require.NoError(t, err)
		deliverNotifications(t, svc, store)
		assert.Equal(t, []string{"Oscar mentioned you in Launch plan"}, inbox(t, svc, "u-nor", workspace.KindDocMentioned))
		assert.Empty(t, inbox(t, svc, "u-oscar", workspace.KindDocMentioned), "a self-mention notifies nobody")
		// Read, so the inbox's collapse of repeated unread rows cannot hide a second mention.
		require.NoError(t, svc.notifSvc.MarkAllRead(context.Background(), "u-nor", ""))

		_, err = svc.docsSvc.Update(oscar, doc.ID, "Launch plan", personMentionBody("u-nor", "u-oscar", "u-sam", "u-out"))
		require.NoError(t, err)
		deliverNotifications(t, svc, store)
		assert.Len(t, inbox(t, svc, "u-nor", workspace.KindDocMentioned), 1, "re-saving an existing mention does not notify again")
		assert.Empty(t, inbox(t, svc, "u-sam", workspace.KindDocMentioned), "sam cannot read docs")
		assert.Empty(t, inbox(t, svc, "u-out", workspace.KindDocMentioned), "noroutsider is not a member")
	})

	t.Run("ticket", func(t *testing.T) {
		ticket, err := svc.ticketsSvc.Create(oscar, "project-general", "Fix login", "", "", "")
		require.NoError(t, err)
		for range 2 {
			_, err = svc.ticketsSvc.UpdateTicket(oscar, ticket.ID, "Fix login", personMentionBody("u-nor"))
			require.NoError(t, err)
			deliverNotifications(t, svc, store)
			require.NoError(t, svc.notifSvc.MarkAllRead(context.Background(), "u-nor", ""))
		}
		assert.Equal(t, []string{"Oscar mentioned you in Fix login"}, inbox(t, svc, "u-nor", workspace.KindTicketMentioned))
	})
}

// TestThreadMentions_NotifyLikeTheBodyDoes posts and edits in a ticket's thread, a doc's and a channel: a mention tells a
// reader once per message whatever later edits do, never someone who can't read the record, and a channel stays silent.
func TestThreadMentions_NotifyLikeTheBodyDoes(t *testing.T) {
	t.Parallel()
	svc, store := newWired(t)
	seedMentionPeople(t, store)
	_, _, err := store.Users.UpsertUser(t.Context(), &auth.Identity{UserID: "u-mail", Provider: auth.ProviderGoogle, ProviderUserID: "u-mail", Login: "lena.r@example.com"})
	require.NoError(t, err)
	require.NoError(t, store.WorkspaceMembers.AddMember(t.Context(), &tenancy.Member{UserID: "u-mail", WorkspaceID: "workspace-default", RoleID: "role-reader", CreatedAt: time.Now()}))
	oscar := as("u-oscar")
	// A synced title is a stranger's, so the notice names it as every page shows it, without the override that turns it around.
	ticket := &tickets.Ticket{ID: "tk-synced", ProjectID: pGeneral, Title: "Fix\u202e login", Status: tickets.StatusOpen, TypeID: "ticket-type-task",
		Reporter: tickets.Reporter{Kind: tickets.ReporterKindGitHub, Login: "alice"}, CreatedAt: time.Now(), UpdatedAt: time.Now()}
	require.NoError(t, store.Tickets.Create(t.Context(), ticket))
	doc, err := svc.docsSvc.Create(oscar, pGeneral, "Launch plan", personMentionBody())
	require.NoError(t, err)
	ticketThread, err := svc.chatSvc.GetOrCreateTicketThread(oscar, "workspace-default", ticket.ID, "u-oscar")
	require.NoError(t, err)
	docThread, err := svc.chatSvc.GetOrCreateDocThread(oscar, "workspace-default", doc.ID, "u-oscar")
	require.NoError(t, err)

	for _, tc := range []struct {
		name, conversationID, title string
		kind                        workspace.Kind
	}{
		{"ticket", ticketThread.ID, "Oscar mentioned you in Fix login", workspace.KindTicketMentioned},
		{"doc", docThread.ID, "Oscar mentioned you in Launch plan", workspace.KindDocMentioned},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Every step is read before the next, so the inbox's collapse of unread rows cannot hide a second notice.
			step := func() {
				deliverNotifications(t, svc, store)
				for _, id := range []string{"u-nor", "u-mail"} {
					require.NoError(t, svc.notifSvc.MarkAllRead(t.Context(), id, ""))
				}
			}
			m, err := svc.chatSvc.PostMessage(oscar, tc.conversationID, "u-oscar", "@Norwooddev have a look, @oscar @sam @noroutsider @Agent")
			require.NoError(t, err)
			step()
			assert.Equal(t, []string{tc.title}, inbox(t, svc, "u-nor", tc.kind))
			for _, id := range []string{"u-oscar", "u-sam", "u-out"} {
				assert.Empty(t, inbox(t, svc, id, tc.kind), "%s wrote it or can't read the record", id)
			}
			for _, body := range []string{"nobody", "@norwooddev again", "@norwooddev again, and @lena.r@example.com."} {
				_, err = svc.chatSvc.EditMessage(oscar, m.ID, "u-oscar", body)
				require.NoError(t, err)
				step()
			}
			assert.Len(t, inbox(t, svc, "u-nor", tc.kind), 1, "one message tells someone once")
			assert.Equal(t, []string{tc.title}, inbox(t, svc, "u-mail", tc.kind), "an edit tells whoever it adds")

			_, err = svc.chatSvc.PostAgentMessage(oscar, tc.conversationID, "u-oscar", "@norwooddev wrote this", nil)
			require.NoError(t, err)
			step()
			assert.Len(t, inbox(t, svc, "u-nor", tc.kind), 1, "an agent's reply tells nobody")

			// Told by an earlier message and read, then by a later one and not: the earlier one adding him back again beside
			// someone new tells her alone.
			earlier, err := svc.chatSvc.PostMessage(oscar, tc.conversationID, "u-oscar", "@norwooddev first")
			require.NoError(t, err)
			step()
			_, err = svc.chatSvc.PostMessage(oscar, tc.conversationID, "u-oscar", "@norwooddev second")
			require.NoError(t, err)
			for _, body := range []string{"nobody", "@norwooddev @lena.r@example.com"} {
				_, err = svc.chatSvc.EditMessage(oscar, earlier.ID, "u-oscar", body)
				require.NoError(t, err)
			}
			deliverNotifications(t, svc, store)
			assert.Len(t, inbox(t, svc, "u-nor", tc.kind), 3)
			assert.Len(t, inbox(t, svc, "u-mail", tc.kind), 2)
			for id, want := range map[string]int{"u-nor": 1, "u-mail": 1} {
				unread, err := svc.notifSvc.UnreadByWorkspace(t.Context(), id, "")
				require.NoError(t, err)
				assert.Equal(t, map[string]int{"workspace-default": want}, unread, id)
			}
			assert.Equal(t, [][]string{{"u-nor"}, {"u-mail"}}, pushedTo(t, store), "one push for the second message, one for whom the edit added")
			step()
		})
	}

	channel := chat.Conversation{ID: "c-plans", WorkspaceID: "workspace-default", Kind: chat.KindChannel, Name: "plans", CreatedBy: "u-oscar", CreatedAt: time.Now(), UpdatedAt: time.Now()}
	require.NoError(t, store.Chat.CreateConversation(t.Context(), &channel, nil))
	posted := eventbus.Event{ID: "e-1", Topic: chat.TopicMessageCreated, Payload: []byte(`{"message":{"id":"m-1","conversation_id":"c-plans","author_id":"u-oscar","author_kind":"user","mentions":[{"kind":"user","handle":"norwooddev"}]}}`)}
	before, _, err := svc.notifSvc.Page(t.Context(), "u-nor", workspace.InboxFilter{}, paging.Window{Limit: 100})
	require.NoError(t, err)
	require.NoError(t, workspace.HandleMessagePosted(t.Context(), svc.notifSvc, posted))
	after, _, err := svc.notifSvc.Page(t.Context(), "u-nor", workspace.InboxFilter{}, paging.Window{Limit: 100})
	require.NoError(t, err)
	assert.Len(t, after, len(before), "a channel keeps to its unread counts")
}
