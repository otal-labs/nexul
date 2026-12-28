package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/chat"
	"github.com/otal-labs/nexul/internal/connectors"
	"github.com/otal-labs/nexul/internal/docs"
	"github.com/otal-labs/nexul/internal/livekit"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/roles"
	"github.com/otal-labs/nexul/internal/tenancy"
	"github.com/otal-labs/nexul/internal/voice"
	"github.com/otal-labs/nexul/internal/workspace"
)

// voiceConversations adapts chat.Service to voice's ConversationChecker seam: voice never imports chat's internals.
type voiceConversations struct {
	svc   *chat.Service
	repo  *storage.ChatRepo
	users *storage.UsersRepo
}

// WorkspaceOf reads the conversation's workspace as the server, with no caller's access.
func (v voiceConversations) WorkspaceOf(ctx context.Context, conversationID string) (string, error) {
	return fieldOf(ctx, conversationID, v.repo.GetConversation, func(c *chat.Conversation) string { return c.WorkspaceID })
}

func (v voiceConversations) IsVoiceChannel(ctx context.Context, conversationID string) (bool, error) {
	c, err := v.svc.GetConversation(ctx, conversationID)
	if err != nil {
		return false, err
	}
	return c.Kind == chat.KindVoiceChannel, nil
}

// Reads asks chat's own read rule as userID, the same answer their next join token would get.
func (v voiceConversations) Reads(ctx context.Context, conversationID, userID string) (bool, error) {
	// A disabled or removed account keeps its roles, so chat's rule alone would leave it in a call it joined before.
	u, err := v.users.GetUserByID(ctx, userID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if u.AccountStatus == auth.AccountDisabled || u.AccountStatus == auth.AccountRemoved {
		return false, nil
	}
	_, err = v.svc.GetConversation(identity.WithActor(ctx, identity.Actor{ID: userID}), conversationID)
	if errors.Is(err, apperrs.ErrNotFound) || errors.Is(err, apperrs.ErrForbidden) {
		return false, nil
	}
	return err == nil, err
}

func (v voiceConversations) Posts(ctx context.Context, conversationID, userID string) (bool, error) {
	return v.svc.Posts(ctx, conversationID, userID)
}

func (v voiceConversations) MembersOnly(ctx context.Context, conversationID string) (bool, error) {
	return v.svc.MembersOnly(ctx, conversationID)
}

// voiceCredentials adapts ManualCredentials to voice's CredentialSource seam; built fresh per call, never cached.
type voiceCredentials struct {
	svc       *connectors.Service
	reresolve func(ctx context.Context, stale string) (string, bool)
}

func (v voiceCredentials) LiveKit(ctx context.Context) (livekit.Client, error) {
	fields, err := v.svc.ManualCredentials(ctx, "livekit")
	if err != nil {
		return livekit.Client{}, err
	}
	return livekit.Client{WSURL: fields["ws_url"], APIKey: fields["api_key"], APISecret: fields["api_secret"], Reresolve: v.reresolve}, nil
}

// voiceUserNames adapts auth users to voice's UserNames seam: manual profile name, then provider name, then login.
type voiceUserNames struct {
	users *storage.UsersRepo
}

func (v voiceUserNames) DisplayName(ctx context.Context, userID string) (string, error) {
	return fieldOf(ctx, userID, v.users.GetUserByID, personName)
}

// voiceRoomCloseHandler ends a deleted voice channel's call, so nobody stays connected to a channel that is gone.
func voiceRoomCloseHandler(svc *voice.Service) eventbus.Handler {
	return func(ctx context.Context, ev eventbus.Event) error {
		var e chat.ConversationDeletedEvent
		if err := json.Unmarshal(ev.Payload, &e); err != nil {
			return apperrs.Fatal(fmt.Errorf("parse %s: %w", chat.TopicConversationDeleted, err))
		}
		if e.Kind != chat.KindVoiceChannel && !svc.InCall(e.ConversationID) {
			return nil
		}
		return svc.CloseRoom(ctx, e.ConversationID)
	}
}

// huddleLineHandler leaves a huddle's closing line in its thread; a thread deleted since has nowhere to take it.
func huddleLineHandler(chatSvc *chat.Service) eventbus.Handler {
	return func(ctx context.Context, ev eventbus.Event) error {
		var e voice.HuddleEndedEvent
		if err := json.Unmarshal(ev.Payload, &e); err != nil {
			return apperrs.Fatal(fmt.Errorf("parse %s: %w", voice.TopicHuddleEnded, err))
		}
		key := "huddle\x00" + e.StartedAt.Format(time.RFC3339Nano)
		err := chatSvc.PostNamesNotice(ctx, e.ConversationID, e.StartedBy, key, e.Line())
		if errors.Is(err, apperrs.ErrNotFound) {
			return nil
		}
		return err
	}
}

// voiceGoneRoomsHandler ends the huddle of a ticket's or doc's thread deleted with it, which publishes no conversation event.
func voiceGoneRoomsHandler(svc *voice.Service) eventbus.Handler {
	return func(ctx context.Context, _ eventbus.Event) error {
		return svc.CloseGoneRooms(ctx)
	}
}

// voiceCallRemoveHandler takes the people a voice channel's membership change removed out of its call.
func voiceCallRemoveHandler(svc *voice.Service) eventbus.Handler {
	return func(ctx context.Context, ev eventbus.Event) error {
		var e chat.ConversationMembersChangedEvent
		if err := json.Unmarshal(ev.Payload, &e); err != nil {
			return apperrs.Fatal(fmt.Errorf("parse %s: %w", chat.TopicConversationMembersChanged, err))
		}
		if len(e.RemovedUserIDs) == 0 {
			return nil
		}
		return svc.RemoveFromCall(ctx, e.ConversationID, e.RemovedUserIDs)
	}
}

// voiceAccessTopics change who reads a conversation without naming it: a rule or a role, a member's roles, a member or
// an account gone, a ticket, a doc or a folder of them moved to where other rules hold, or a doc trashed or a workspace archived, which open
// to nobody.
var voiceAccessTopics = []string{access.TopicGrantChanged, roles.TopicUpdated, tenancy.TopicWorkspaceMemberUpdated,
	tenancy.TopicWorkspaceMemberRemoved, tenancy.TopicWorkspaceArchived, auth.TopicAccountDisabled, auth.TopicAccountRemoved,
	workspace.TopicTicketProjectChanged, docs.TopicMoved, docs.TopicTrashed,
	docs.TopicFolderUpdated, docs.TopicFolderDeleted}

// voiceSweeps reads what an access change can reach, so a sweep reads only the calls it can change.
type voiceSweeps struct {
	chat     *storage.ChatRepo
	projects *storage.ProjectsRepo
	docs     *storage.DocsRepo
}

// voiceAccessSweepHandler queues a sweep of the calls an access change can reach; RunSweeps takes whoever lost the read
// of a call's conversation out of it, such as a ticket thread's huddle when their role leaves the ticket's project.
func voiceAccessSweepHandler(svc *voice.Service, v voiceSweeps) eventbus.Handler {
	return func(ctx context.Context, ev eventbus.Event) error {
		sw, ok, err := v.reach(ctx, ev)
		if err != nil || !ok {
			return err
		}
		svc.RequestSweep(sw)
		return nil
	}
}

// voiceAccessEvent is the fields of every voiceAccessTopics payload the sweep reads.
type voiceAccessEvent struct {
	ResourceType string              `json:"resource_type"`
	ResourceID   string              `json:"resource_id"`
	Target       string              `json:"target"`
	UserID       string              `json:"user_id"`
	AccountID    string              `json:"account_id"`
	WorkspaceID  string              `json:"workspace_id"`
	TicketID     string              `json:"ticket_id"`
	ID           string              `json:"id"`
	Doc          struct{ ID string } `json:"doc"`
	Folder       docs.Folder         `json:"folder"`
	// PreviousParentID is the folder's parent before the change, the same one for a rename.
	PreviousParentID string `json:"previous_parent_id"`
}

// reach is the sweep ev calls for; false for a change no conversation's read follows, such as a machine's rule.
func (v voiceSweeps) reach(ctx context.Context, ev eventbus.Event) (voice.Sweep, bool, error) {
	var e voiceAccessEvent
	if err := json.Unmarshal(ev.Payload, &e); err != nil {
		return voice.Sweep{}, false, apperrs.Fatal(fmt.Errorf("parse %s: %w", ev.Topic, err))
	}
	switch ev.Topic {
	case auth.TopicAccountDisabled, auth.TopicAccountRemoved:
		return voice.Sweep{UserIDs: []string{e.AccountID}}, true, nil
	case tenancy.TopicWorkspaceMemberUpdated, tenancy.TopicWorkspaceMemberRemoved:
		return voice.Sweep{WorkspaceID: e.WorkspaceID, UserIDs: []string{e.UserID}}, true, nil
	case roles.TopicUpdated, tenancy.TopicWorkspaceArchived:
		return voice.Sweep{WorkspaceID: e.WorkspaceID}, true, nil
	case workspace.TopicTicketProjectChanged:
		return v.thread(v.chat.GetTicketThread(ctx, e.TicketID))
	case docs.TopicTrashed:
		return v.thread(v.chat.GetDocThread(ctx, e.ID))
	case docs.TopicMoved:
		return v.thread(v.chat.GetDocThread(ctx, e.Doc.ID))
	case docs.TopicFolderUpdated:
		if e.PreviousParentID == e.Folder.ParentID {
			return voice.Sweep{}, false, nil
		}
		return v.project(ctx, e.Folder.ProjectID, voice.Sweep{})
	case docs.TopicFolderDeleted:
		return v.project(ctx, e.Folder.ProjectID, voice.Sweep{})
	}
	return v.grant(ctx, e)
}

// thread is a sweep of one ticket's or doc's thread, none when it has no thread.
func (voiceSweeps) thread(c *chat.Conversation, err error) (voice.Sweep, bool, error) {
	if errors.Is(err, apperrs.ErrNotFound) {
		return voice.Sweep{}, false, nil
	}
	if err != nil {
		return voice.Sweep{}, false, err
	}
	return voice.Sweep{Rooms: []string{c.ID}}, true, nil
}

// grant is the sweep a rule reaches: its channel or its doc's thread, or its workspace, kept to its person.
func (v voiceSweeps) grant(ctx context.Context, e voiceAccessEvent) (voice.Sweep, bool, error) {
	var sw voice.Sweep
	if e.Target == access.TargetPerson {
		sw.UserIDs = []string{e.UserID}
	}
	switch e.ResourceType {
	case "channel":
		sw.Rooms = []string{e.ResourceID}
		return sw, true, nil
	case "doc":
		c, err := v.chat.GetDocThread(ctx, e.ResourceID)
		if err != nil {
			return v.thread(c, err)
		}
		sw.Rooms = []string{c.ID}
		return sw, true, nil
	case "workspace":
		sw.WorkspaceID = e.ResourceID
		return sw, true, nil
	case "folder":
		f, err := v.docs.GetFolder(ctx, e.ResourceID)
		if err != nil {
			return voice.Sweep{}, false, ignoreGone(err)
		}
		e.ResourceID = f.ProjectID
	case "project":
	default:
		return voice.Sweep{}, false, nil
	}
	return v.project(ctx, e.ResourceID, sw)
}

// project widens sw to the calls of one project's workspace, none when the project is gone.
func (v voiceSweeps) project(ctx context.Context, projectID string, sw voice.Sweep) (voice.Sweep, bool, error) {
	p, err := v.projects.Get(ctx, projectID)
	if err != nil {
		return voice.Sweep{}, false, ignoreGone(err)
	}
	sw.WorkspaceID = p.WorkspaceID
	return sw, true, nil
}

// ignoreGone drops not found: what a rule sat on went since, and with it whatever its rule reached.
func ignoreGone(err error) error {
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil
	}
	return err
}
