package voice

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/livekit"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
)

// Config wires Service's seams (ADR 0017); adapters live in the composition root, never imported here directly.
type Config struct {
	Conversations ConversationChecker
	Credentials   CredentialSource
	Users         UserNames
	Bus           Publisher
	// Now is the clock a huddle's length is read from; nil is time.Now.
	Now func() time.Time
}

// Service is voice's use-case layer: token minting and occupancy tracking against one LiveKit server.
type Service struct {
	conversations ConversationChecker
	credentials   CredentialSource
	users         UserNames
	bus           Publisher
	occupancy     *occupancyStore
	huddles       *huddleStore
	now           func() time.Time
}

// NewService wires voice's use-cases over the given seams.
func NewService(cfg Config) *Service {
	s := &Service{
		conversations: cfg.Conversations,
		credentials:   cfg.Credentials,
		users:         cfg.Users,
		bus:           cfg.Bus,
		occupancy:     newOccupancyStore(),
		huddles:       &huddleStore{running: map[string]*huddle{}},
		now:           time.Now,
	}
	if cfg.Now != nil {
		s.now = cfg.Now
	}
	return s
}

// JoinToken is what POST /api/voice/{conversationID}/token returns: a short-lived token and its WS URL.
type JoinToken struct {
	WSURL string `json:"ws_url"`
	Token string `json:"token"`
}

// Join mints a room-join token for userID; an unconfigured LiveKit connector is ErrInvalid, not ErrNotFound.
func (s *Service) Join(ctx context.Context, conversationID, userID string) (JoinToken, error) {
	t, err := s.voiceTarget(ctx, conversationID, userID)
	if err != nil {
		return JoinToken{}, err
	}
	// Being in a huddle is a person present, so only their own web or phone session joins one (ADR 0289).
	if a, _ := identity.ActorFromCtx(ctx); t.huddle && !a.OnOwnDevice() {
		return JoinToken{}, fmt.Errorf("%w: joining a huddle takes your own signed-in web or phone session; a token, a bot or an automation is never present in a call", apperrs.ErrForbidden)
	}
	name, err := s.users.DisplayName(ctx, t.userID)
	if err != nil {
		return JoinToken{}, fmt.Errorf("resolve display name for user %s: %w", t.userID, err)
	}
	token, err := t.client.MintToken(t.userID, name, t.conversationID)
	if err != nil {
		return JoinToken{}, fmt.Errorf("mint livekit token for conversation %s: %w", t.conversationID, err)
	}
	// Optimistic presence: register now, don't wait on the webhook/poll; a publish failure must not fail the join.
	occupants, changed := s.occupancy.joinConnecting(t.conversationID, Occupant{Identity: t.userID, Name: name}, s.now())
	_ = s.publishIfChanged(ctx, t.conversationID, occupants, changed)
	return JoinToken{WSURL: t.client.WSURL, Token: token}, nil
}

// Listen mints a token for userID's hidden lobby listener under Join's checks; a listener is never presence (ADR 0175).
func (s *Service) Listen(ctx context.Context, conversationID, userID string) (JoinToken, error) {
	t, err := s.voiceTarget(ctx, conversationID, userID)
	if err != nil {
		return JoinToken{}, err
	}
	// A hidden listener hears a call without showing in it; a huddle's people are only those its row shows (ADR 0289).
	if t.huddle {
		return JoinToken{}, fmt.Errorf("%w: a huddle has no lobby listener; join it to hear it", apperrs.ErrInvalid)
	}
	token, err := t.client.MintListenToken(t.userID, t.conversationID)
	if err != nil {
		return JoinToken{}, fmt.Errorf("mint livekit listen token for conversation %s: %w", t.conversationID, err)
	}
	return JoinToken{WSURL: t.client.WSURL, Token: token}, nil
}

// target is what Join and Listen both resolve: trimmed ids, a voice channel the caller reads or a thread they post in
// (a huddle, ADR 0289), and a configured connector.
type target struct {
	conversationID, userID string
	huddle                 bool
	client                 livekit.Client
}

func (s *Service) voiceTarget(ctx context.Context, conversationID, userID string) (target, error) {
	conversationID = strings.TrimSpace(conversationID)
	if conversationID == "" {
		return target{}, fmt.Errorf("%w: conversation id is required", apperrs.ErrInvalid)
	}
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return target{}, fmt.Errorf("%w: user id is required", apperrs.ErrInvalid)
	}
	ok, err := s.conversations.IsVoiceChannel(ctx, conversationID)
	if err != nil {
		return target{}, fmt.Errorf("check voice channel %s: %w", conversationID, err)
	}
	if !ok {
		posts, err := s.conversations.Posts(ctx, conversationID, userID)
		if err != nil {
			return target{}, fmt.Errorf("check %s posts in %s: %w", userID, conversationID, err)
		}
		if !posts {
			return target{}, fmt.Errorf("%w: a huddle is joined by whoever can post in its thread", apperrs.ErrForbidden)
		}
	}
	client, err := s.credentials.LiveKit(ctx)
	if err != nil {
		return target{}, fmt.Errorf("%w: voice channels need a LiveKit connector configured by the workspace owner: %v", apperrs.ErrInvalid, err)
	}
	return target{conversationID: conversationID, userID: userID, huddle: !ok, client: client}, nil
}

// Leave removes userID from the occupant list immediately, Join's optimistic-presence counterpart.
func (s *Service) Leave(ctx context.Context, conversationID, userID string) error {
	conversationID = strings.TrimSpace(conversationID)
	if conversationID == "" {
		return fmt.Errorf("%w: conversation id is required", apperrs.ErrInvalid)
	}
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return fmt.Errorf("%w: user id is required", apperrs.ErrInvalid)
	}
	occupants, changed := s.occupancy.leave(conversationID, userID)
	return s.publishIfChanged(ctx, conversationID, occupants, changed)
}

// CloseRoom ends a deleted voice channel's call: LiveKit disconnects everyone still in it and its occupancy empties.
func (s *Service) CloseRoom(ctx context.Context, conversationID string) error {
	if s.occupancy.clear(conversationID) {
		if err := s.publish(ctx, conversationID, []Occupant{}); err != nil {
			return err
		}
	}
	client, err := s.credentials.LiveKit(ctx)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil // no LiveKit connector, so no room to close
	}
	if err != nil {
		return fmt.Errorf("livekit credentials: %w", err)
	}
	if err := client.DeleteRoom(ctx, conversationID); err != nil {
		return fmt.Errorf("close livekit room %s: %w", conversationID, err)
	}
	return nil
}

// RemoveFromCall disconnects each of userIDs who can no longer read the voice channel, so leaving a private channel
// or being removed from one ends their part in its call; anyone who still reads it, the Owner included, stays.
func (s *Service) RemoveFromCall(ctx context.Context, conversationID string, userIDs []string) error {
	ok, err := s.conversations.IsVoiceChannel(ctx, conversationID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil // deleted since, and CloseRoom ends its call
	}
	if err != nil {
		return fmt.Errorf("check voice channel %s: %w", conversationID, err)
	}
	if !ok && !s.InCall(conversationID) {
		return nil
	}
	var gone []string
	for _, userID := range userIDs {
		reads, err := s.conversations.Reads(ctx, conversationID, userID)
		if err != nil {
			return fmt.Errorf("check %s still reads %s: %w", userID, conversationID, err)
		}
		if !reads {
			gone = append(gone, userID)
		}
	}
	if len(gone) == 0 {
		return nil
	}
	client, err := s.credentials.LiveKit(ctx)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil // no LiveKit connector, so nobody is in a call
	}
	if err != nil {
		return fmt.Errorf("livekit credentials: %w", err)
	}
	for _, userID := range gone {
		for _, identity := range []string{userID, livekit.ListenerIdentity(userID)} {
			if err := client.RemoveParticipant(ctx, conversationID, identity); err != nil {
				return fmt.Errorf("remove %s from livekit room %s: %w", identity, conversationID, err)
			}
		}
		occupants, changed := s.occupancy.leave(conversationID, userID)
		if err := s.publishIfChanged(ctx, conversationID, occupants, changed); err != nil {
			return err
		}
	}
	return nil
}

// SweepCalls takes out of every call whoever can no longer read its conversation, after a change to rules, roles or
// membership that names no conversation; one read per person in a call.
func (s *Service) SweepCalls(ctx context.Context) error {
	for room, occupants := range s.occupancy.snapshot() {
		userIDs := make([]string, 0, len(occupants))
		for _, o := range occupants {
			if id := strings.TrimPrefix(o.Identity, livekit.ListenerIdentity("")); !slices.Contains(userIDs, id) {
				userIDs = append(userIDs, id)
			}
		}
		if err := s.RemoveFromCall(ctx, room, userIDs); err != nil {
			return err
		}
	}
	return nil
}

// Occupancy returns the current occupant list of every voice channel and huddle the caller may read, the
// initial-render data source; a conversation of a workspace they are not in is left out.
func (s *Service) Occupancy(ctx context.Context) map[string][]Occupant {
	all := s.occupancy.snapshot()
	if identity.Internal(ctx) {
		return all
	}
	for id := range all {
		if _, err := s.conversations.IsVoiceChannel(ctx, id); err != nil {
			delete(all, id)
		}
	}
	return all
}

// HandleWebhook applies one verified LiveKit delivery to occupancy and publishes a delta if it changed.
func (s *Service) HandleWebhook(ctx context.Context, ev livekit.Event) error {
	switch ev.Type {
	case "participant_joined":
		if removed, err := s.refuseLostRead(ctx, ev.Room, ev.ParticipantIdentity); err != nil || removed {
			return err
		}
		occupants, changed := s.occupancy.join(ev.Room, Occupant{Identity: ev.ParticipantIdentity, Name: ev.ParticipantName})
		return s.publishIfChanged(ctx, ev.Room, occupants, changed)
	case "participant_left":
		occupants, changed := s.occupancy.leave(ev.Room, ev.ParticipantIdentity)
		return s.publishIfChanged(ctx, ev.Room, occupants, changed)
	case "room_finished":
		if s.occupancy.clear(ev.Room) {
			return s.publish(ctx, ev.Room, []Occupant{})
		}
	}
	return nil
}

// refuseLostRead takes a participant who can no longer read the room's conversation straight back out, before they count
// as in the call: a client that kept its media token can reconnect after being taken out, asking for no new token.
func (s *Service) refuseLostRead(ctx context.Context, room, participant string) (bool, error) {
	reads, err := s.conversations.Reads(ctx, room, strings.TrimPrefix(participant, livekit.ListenerIdentity("")))
	if err != nil || reads {
		return false, err
	}
	client, err := s.credentials.LiveKit(ctx)
	if err != nil {
		return false, fmt.Errorf("livekit credentials: %w", err)
	}
	if err := client.RemoveParticipant(ctx, room, participant); err != nil {
		return false, fmt.Errorf("remove %s from livekit room %s: %w", participant, room, err)
	}
	return true, nil
}

func (s *Service) publishIfChanged(ctx context.Context, room string, occupants []Occupant, changed bool) error {
	if !changed {
		return nil
	}
	return s.publish(ctx, room, occupants)
}

func (s *Service) publish(ctx context.Context, room string, occupants []Occupant) error {
	if s.bus == nil {
		return nil
	}
	// A failed lookup, a just-deleted channel's included, counts as private: the call stays off the outbound feeds.
	membersOnly, err := s.conversations.MembersOnly(ctx, room)
	membersOnly = membersOnly || err != nil
	if err := s.bus.Publish(ctx, TopicOccupancyChanged, OccupancyChangedEvent{
		ConversationID: room, Occupants: occupants, MembersOnly: membersOnly,
	}); err != nil {
		return err
	}
	return s.huddleChanged(ctx, room, occupants, membersOnly)
}
