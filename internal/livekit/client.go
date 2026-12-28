// Package livekit is a minimal, stdlib-only LiveKit client; only the notetaker package beside it uses LiveKit's SDK.
package livekit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/netguard"
)

// tokenTTL is a join token's lifetime ("short-lived").
const tokenTTL = 6 * time.Hour

// listenTokenTTL is a lobby listener's token lifetime, short because it is only presented once, to connect; LiveKit refreshes a connected participant's token itself.
const listenTokenTTL = 5 * time.Minute

// listenerPrefix starts the identity of a hidden lobby listener, which is never a person's presence.
const listenerPrefix = "listen:"

// serviceTokenTTL is a Twirp API token's lifetime; used once and discarded, never handed to a browser.
const serviceTokenTTL = 5 * time.Minute

// httpClient is a package var since Client is built fresh per call; the URL is admin-set, so netguard dials (ADR 0329).
var httpClient = netguard.Client(15*time.Second, netguard.SetByAdmin)

// Client talks to one LiveKit server, identified by its WebSocket URL and API key/secret pair.
type Client struct {
	WSURL     string
	APIKey    string
	APISecret string
	// Reresolve answers a rejected API secret with its fresh value when its secret manager has one; nil keeps it.
	Reresolve func(ctx context.Context, stale string) (string, bool)
}

// MintToken builds a short-lived room-join token; grants are a fixed shape for a Discord-style channel (ADR 0030).
func (c *Client) MintToken(identity, name, room string) (string, error) {
	now := time.Now().UTC()
	claims := map[string]any{
		"iss":  c.APIKey,
		"sub":  identity,
		"name": name,
		"nbf":  now.Unix(),
		"exp":  now.Add(tokenTTL).Unix(),
		"video": map[string]any{
			"room":              room,
			"roomJoin":          true,
			"roomCreate":        true,
			"canSubscribe":      true,
			"canPublishSources": []string{"microphone", "camera", "screen_share", "screen_share_audio"},
		},
	}
	return signJWT(claims, c.APISecret)
}

// ListenerIdentity is the identity userID's lobby listener joins a room under, distinct from the userID of a real join.
func ListenerIdentity(userID string) string {
	return listenerPrefix + userID
}

// IsListener reports whether identity belongs to a lobby listener, which occupancy never counts.
func IsListener(identity string) bool {
	return strings.HasPrefix(identity, listenerPrefix)
}

// MintListenToken builds a token for a hidden participant that publishes nothing and cannot create the room: it is
// there for LiveKit's speaker updates, which reach only a participant subscribed to the speaker (ADR 0175).
func (c *Client) MintListenToken(userID, room string) (string, error) {
	return c.mintHidden(ListenerIdentity(userID), "Listener", room, false)
}

// NoteTakerIdentity is the hidden participant that hears a call for its notes. It is a listener, so occupancy never counts it.
const NoteTakerIdentity = listenerPrefix + "notes"

// MintNoteTakerToken builds the note taker's token: hidden, publishing nothing, and marked a recorder, which LiveKit
// tells everyone in the room.
func (c *Client) MintNoteTakerToken(room string) (string, error) {
	return c.mintHidden(NoteTakerIdentity, "Call notes", room, true)
}

// mintHidden builds the token of a hidden participant that hears the room, publishes nothing and cannot create it.
func (c *Client) mintHidden(identity, name, room string, recorder bool) (string, error) {
	now := time.Now().UTC()
	grant := map[string]any{
		"room": room, "roomJoin": true, "hidden": true, "canPublish": false, "canPublishData": false, "canSubscribe": true,
	}
	if recorder {
		grant["recorder"] = true
	}
	return signJWT(map[string]any{
		"iss": c.APIKey, "sub": identity, "name": name, "nbf": now.Unix(), "exp": now.Add(listenTokenTTL).Unix(), "video": grant,
	}, c.APISecret)
}

// Room is one active LiveKit room and who's in it.
type Room struct {
	Name         string
	Participants []Participant
}

// Participant is one room occupant's identity and display name.
type Participant struct {
	Identity string
	Name     string
}

// ListRooms lists every active room with who is in it; the listed participant count lags on LiveKit Cloud, so each
// room's participants are always fetched. A room whose participants can't be read is left out and its error returned with
// the rest; the rooms are nil only when the listing itself failed.
func (c *Client) ListRooms(ctx context.Context) ([]Room, error) {
	var resp struct {
		Rooms []struct {
			Name string `json:"name"`
		} `json:"rooms"`
	}
	if err := c.call(ctx, "ListRooms", map[string]any{"roomList": true}, map[string]any{}, &resp); err != nil {
		return nil, err
	}
	rooms := make([]Room, 0, len(resp.Rooms))
	var errs []error
	for _, r := range resp.Rooms {
		participants, err := c.ListParticipants(ctx, r.Name)
		if err != nil {
			errs = append(errs, fmt.Errorf("room %s: %w", r.Name, err))
			continue
		}
		rooms = append(rooms, Room{Name: r.Name, Participants: participants})
	}
	return rooms, errors.Join(errs...)
}

// RoomSID is the id of the room that has this name now, another once the server closed it or came back without it; a room
// it does not have is ErrNotFound.
func (c *Client) RoomSID(ctx context.Context, room string) (string, error) {
	var resp struct {
		Rooms []struct {
			SID string `json:"sid"`
		} `json:"rooms"`
	}
	if err := c.call(ctx, "ListRooms", map[string]any{"roomList": true}, map[string]any{"names": []string{room}}, &resp); err != nil {
		return "", err
	}
	if len(resp.Rooms) == 0 || resp.Rooms[0].SID == "" {
		return "", fmt.Errorf("%w: LiveKit lists no room %s", apperrs.ErrNotFound, room)
	}
	return resp.Rooms[0].SID, nil
}

// ListParticipants lists who's currently in room; a room LiveKit no longer has has nobody in it.
func (c *Client) ListParticipants(ctx context.Context, room string) ([]Participant, error) {
	var resp struct {
		Participants []struct {
			Identity string `json:"identity"`
			Name     string `json:"name"`
		} `json:"participants"`
	}
	err := c.call(ctx, "ListParticipants", map[string]any{"roomAdmin": true, "room": room}, map[string]any{"room": room}, &resp)
	if errors.Is(err, apperrs.ErrNotFound) {
		return []Participant{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := make([]Participant, 0, len(resp.Participants))
	for _, p := range resp.Participants {
		out = append(out, Participant{Identity: p.Identity, Name: p.Name})
	}
	return out, nil
}

// DeleteRoom ends room, disconnecting everyone in it; a room LiveKit no longer has counts as already gone.
func (c *Client) DeleteRoom(ctx context.Context, room string) error {
	err := c.call(ctx, "DeleteRoom", map[string]any{"roomCreate": true}, map[string]any{"room": room}, nil)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil
	}
	return err
}

// RemoveParticipant disconnects identity from room; someone LiveKit no longer has there counts as already gone.
func (c *Client) RemoveParticipant(ctx context.Context, room, identity string) error {
	err := c.call(ctx, "RemoveParticipant", map[string]any{"roomAdmin": true, "room": room},
		map[string]any{"room": room, "identity": identity}, nil)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil
	}
	return err
}

// call issues one Twirp RoomService request; grants are per-method (roomList vs roomAdmin). A rejected request asks
// Reresolve for a fresh API secret once and sends again signed with it.
func (c *Client) call(ctx context.Context, method string, grant map[string]any, body any, out any) error {
	err := c.callWith(ctx, c.APISecret, method, grant, body, out)
	if !errors.Is(err, apperrs.ErrUnauthorized) || c.Reresolve == nil {
		return err
	}
	fresh, ok := c.Reresolve(ctx, c.APISecret)
	if !ok {
		return err
	}
	return c.callWith(ctx, fresh, method, grant, body, out)
}

func (c *Client) callWith(ctx context.Context, secret, method string, grant map[string]any, body any, out any) (err error) {
	now := time.Now().UTC()
	token, err := signJWT(map[string]any{
		"iss":   c.APIKey,
		"nbf":   now.Unix(),
		"exp":   now.Add(serviceTokenTTL).Unix(),
		"video": grant,
	}, secret)
	if err != nil {
		return err
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("marshal livekit %s request: %w", method, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		httpBase(c.WSURL)+"/twirp/livekit.RoomService/"+method, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := httpClient.Do(req)
	if rule := netguard.RuleOf(err); rule != "" {
		return fmt.Errorf("livekit %s: %w: the server's address is %s", method, netguard.ErrRefused, rule)
	}
	if err != nil {
		return fmt.Errorf("livekit %s: %w", method, apperrs.Retryable(err))
	}
	defer func() {
		err = errors.Join(err, resp.Body.Close())
	}()
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("read livekit %s response: %w", method, apperrs.Retryable(err))
	}
	if resp.StatusCode >= 500 {
		return apperrs.Retryable(fmt.Errorf("livekit %s: status %d", method, resp.StatusCode))
	}
	if resp.StatusCode == http.StatusNotFound {
		return fmt.Errorf("%w: livekit %s: %s", apperrs.ErrNotFound, method, strings.TrimSpace(string(respBody)))
	}
	reason := fmt.Sprintf("%s: status %d: %s", method, resp.StatusCode, strings.TrimSpace(string(respBody)))
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return &apperrs.RefusedElsewhereError{Service: "LiveKit", Reason: reason}
	}
	if resp.StatusCode >= 400 {
		return fmt.Errorf("%w: livekit %s", apperrs.ErrInvalid, reason)
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(respBody, out); err != nil {
		return fmt.Errorf("decode livekit %s response: %w", method, apperrs.Retryable(err))
	}
	return nil
}

// httpBase converts a ws(s):// URL to the http(s) base the Twirp API lives at; an http(s) URL passes through.
func httpBase(wsURL string) string {
	switch {
	case strings.HasPrefix(wsURL, "wss://"):
		wsURL = "https://" + strings.TrimPrefix(wsURL, "wss://")
	case strings.HasPrefix(wsURL, "ws://"):
		wsURL = "http://" + strings.TrimPrefix(wsURL, "ws://")
	}
	return strings.TrimRight(wsURL, "/")
}
