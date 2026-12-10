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
	"github.com/otal-labs/nexul/internal/livekit"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/roles"
	"github.com/otal-labs/nexul/internal/tenancy"
	"github.com/otal-labs/nexul/internal/voice"
)

// voiceConversations adapts chat.Service to voice's ConversationChecker seam: voice never imports chat's internals.
type voiceConversations struct {
	svc *chat.Service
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
	_, err := v.svc.GetConversation(identity.WithActor(ctx, identity.Actor{ID: userID}), conversationID)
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
	u, err := v.users.GetUserByID(ctx, userID)
	if err != nil {
		return "", err
	}
	if u.DisplayName != nil && *u.DisplayName != "" {
		return *u.DisplayName, nil
	}
	if u.Name != "" {
		return u.Name, nil
	}
	return u.Login, nil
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

// voiceAccessTopics change who reads a conversation without naming it: a rule or a role, a member's roles, or a member
// or an account gone.
var voiceAccessTopics = []string{access.TopicGrantChanged, roles.TopicUpdated, tenancy.TopicWorkspaceMemberUpdated,
	tenancy.TopicWorkspaceMemberRemoved, auth.TopicAccountDisabled, auth.TopicAccountRemoved}

// voiceAccessSweepHandler takes whoever lost the read of a call's conversation out of the call, such as a ticket thread's
// huddle when their role leaves the ticket's project.
func voiceAccessSweepHandler(svc *voice.Service) eventbus.Handler {
	return func(ctx context.Context, _ eventbus.Event) error {
		return svc.SweepCalls(ctx)
	}
}
