package livekit

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/netguard"
)

func TestHTTPBase(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"wss to https", "wss://lk.example.com/", "https://lk.example.com"},
		{"ws to http", "ws://localhost:7880", "http://localhost:7880"},
		{"already http passthrough", "http://lk.internal/", "http://lk.internal"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := httpBase(tt.in); got != tt.want {
				t.Errorf("httpBase(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

// TestMintToken_ClaimStructure asserts the exact claim shape LiveKit expects:
// standard iss/sub/name/nbf/exp fields plus a video grant with roomJoin,
// roomCreate, canSubscribe, and canPublishSources limited to
// microphone/camera/screen_share/screen_share_audio.
func TestMintToken_ClaimStructure(t *testing.T) {
	c := &Client{WSURL: "wss://lk.example.com", APIKey: "APIkey1", APISecret: "secret1"}
	token, err := c.MintToken("user-1", "Ada Lovelace", "room-42")
	if err != nil {
		t.Fatalf("MintToken: %v", err)
	}

	claims, err := parseJWT(token, "secret1")
	if err != nil {
		t.Fatalf("parseJWT(minted token): %v", err)
	}
	assertStandardClaims(t, claims)
	assertVideoGrant(t, claims)
}

// assertStandardClaims checks the non-video claims MintToken sets: iss/sub/name plus an exp-nbf window
// matching tokenTTL.
func assertStandardClaims(t *testing.T, claims map[string]any) {
	t.Helper()
	if claims["iss"] != "APIkey1" {
		t.Errorf("iss = %v, want APIkey1", claims["iss"])
	}
	if claims["sub"] != "user-1" {
		t.Errorf("sub = %v, want user-1", claims["sub"])
	}
	if claims["name"] != "Ada Lovelace" {
		t.Errorf("name = %v, want Ada Lovelace", claims["name"])
	}
	exp, ok := claims["exp"].(float64)
	nbf, ok2 := claims["nbf"].(float64)
	if !ok || !ok2 {
		t.Fatalf("exp/nbf missing or not numeric: %+v", claims)
	}
	if got := exp - nbf; got != tokenTTL.Seconds() {
		t.Errorf("exp-nbf = %v seconds, want %v (tokenTTL)", got, tokenTTL.Seconds())
	}
}

// assertVideoGrant checks the video grant's room, roomJoin/roomCreate/canSubscribe flags, and the exact
// canPublishSources list the research doc pins down.
func assertVideoGrant(t *testing.T, claims map[string]any) {
	t.Helper()
	video, ok := claims["video"].(map[string]any)
	if !ok {
		t.Fatalf("video claim missing or wrong type: %+v", claims)
	}
	if video["room"] != "room-42" {
		t.Errorf("video.room = %v, want room-42", video["room"])
	}
	if video["roomJoin"] != true {
		t.Errorf("video.roomJoin = %v, want true", video["roomJoin"])
	}
	if video["roomCreate"] != true {
		t.Errorf("video.roomCreate = %v, want true", video["roomCreate"])
	}
	if video["canSubscribe"] != true {
		t.Errorf("video.canSubscribe = %v, want true", video["canSubscribe"])
	}
	sourcesAny, ok := video["canPublishSources"].([]any)
	if !ok {
		t.Fatalf("video.canPublishSources missing or wrong type: %+v", video)
	}
	var sources []string
	for _, s := range sourcesAny {
		sources = append(sources, s.(string))
	}
	want := []string{"microphone", "camera", "screen_share", "screen_share_audio"}
	if !reflect.DeepEqual(sources, want) {
		t.Errorf("video.canPublishSources = %v, want %v", sources, want)
	}
}

// twirpStub is a table-driven stub RoomService server for ListRooms/
// ListParticipants tests: routes by the Twirp method path, decodes the JSON
// body, and asserts the bearer token verifies against apiSecret.
func twirpStub(t *testing.T, apiSecret string, handlers map[string]func(t *testing.T, body map[string]any) any) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		const prefix = "Bearer "
		if len(auth) < len(prefix) || auth[:len(prefix)] != prefix {
			t.Fatalf("request missing bearer token: %q", auth)
		}
		if _, err := parseJWT(auth[len(prefix):], apiSecret); err != nil {
			t.Fatalf("request token failed verification: %v", err)
		}
		method := r.URL.Path[len("/twirp/livekit.RoomService/"):]
		h, ok := handlers[method]
		if !ok {
			t.Fatalf("unexpected twirp method %q", method)
		}
		var body map[string]any
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatalf("read request body: %v", err)
		}
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &body); err != nil {
				t.Fatalf("decode request body: %v", err)
			}
		}
		resp := h(t, body)
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(resp); err != nil {
			t.Fatalf("encode stub response: %v", err)
		}
	}))
}

func TestListRooms(t *testing.T) {
	tests := []struct {
		name    string
		handler map[string]func(t *testing.T, body map[string]any) any
		want    []Room
	}{
		{
			// The listed count lags or reads 0 on LiveKit Cloud; trusting it emptied everyone's presence.
			name: "a room listed with no participant count still fetches its participants",
			handler: map[string]func(t *testing.T, body map[string]any) any{
				"ListRooms": func(t *testing.T, body map[string]any) any {
					return map[string]any{"rooms": []map[string]any{{"name": "cloud-room"}}}
				},
				"ListParticipants": func(t *testing.T, body map[string]any) any {
					return map[string]any{"participants": []map[string]any{{"identity": "u1", "name": "Ada"}}}
				},
			},
			want: []Room{{Name: "cloud-room", Participants: []Participant{{Identity: "u1", Name: "Ada"}}}},
		},
		{
			name: "occupied room fetches participants",
			handler: map[string]func(t *testing.T, body map[string]any) any{
				"ListRooms": func(t *testing.T, body map[string]any) any {
					return map[string]any{"rooms": []map[string]any{{"name": "busy-room", "numParticipants": 2}}}
				},
				"ListParticipants": func(t *testing.T, body map[string]any) any {
					if body["room"] != "busy-room" {
						t.Fatalf("ListParticipants body = %+v, want room=busy-room", body)
					}
					return map[string]any{"participants": []map[string]any{
						{"identity": "u1", "name": "Ada"},
						{"identity": "u2", "name": "Grace"},
					}}
				},
			},
			want: []Room{{Name: "busy-room", Participants: []Participant{
				{Identity: "u1", Name: "Ada"},
				{Identity: "u2", Name: "Grace"},
			}}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := twirpStub(t, "secret1", tt.handler)
			defer srv.Close()
			c := &Client{WSURL: srv.URL, APIKey: "key1", APISecret: "secret1"}
			got, err := c.ListRooms(context.Background())
			if err != nil {
				t.Fatalf("ListRooms: %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("ListRooms() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestRoomSID(t *testing.T) {
	rooms := []map[string]any{{"name": "c-1", "sid": "RM_2"}}
	srv := twirpStub(t, "secret", map[string]func(t *testing.T, body map[string]any) any{
		"ListRooms": func(t *testing.T, body map[string]any) any {
			if names, _ := body["names"].([]any); len(names) != 1 || names[0] != "c-1" {
				t.Errorf("asked for %v, want c-1 alone", body)
			}
			return map[string]any{"rooms": rooms}
		},
	})
	defer srv.Close()
	c := &Client{WSURL: srv.URL, APIKey: "key", APISecret: "secret"}
	if sid, err := c.RoomSID(context.Background(), "c-1"); err != nil || sid != "RM_2" {
		t.Errorf("RoomSID() = %q, %v, want RM_2", sid, err)
	}
	rooms = nil
	if _, err := c.RoomSID(context.Background(), "c-1"); !errors.Is(err, apperrs.ErrNotFound) {
		t.Errorf("RoomSID() of no room = %v, want ErrNotFound", err)
	}
}

func TestListRooms_ServerError_Retryable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	c := &Client{WSURL: srv.URL, APIKey: "key1", APISecret: "secret1"}
	_, err := c.ListRooms(context.Background())
	if !errors.Is(err, apperrs.ErrRetryable) {
		t.Fatalf("ListRooms (500) = %v, want ErrRetryable", err)
	}
}

func TestListRooms_Unauthorized_NotRetryable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"msg":"invalid api key"}`)) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
	}))
	defer srv.Close()
	c := &Client{WSURL: srv.URL, APIKey: "key1", APISecret: "secret1"}
	_, err := c.ListRooms(context.Background())
	if !errors.Is(err, apperrs.ErrUnauthorized) {
		t.Fatalf("ListRooms (401) = %v, want ErrUnauthorized", err)
	}
	if errors.Is(err, apperrs.ErrRetryable) {
		t.Fatalf("ListRooms (401) = %v, must not be retryable (bad credential, not transient)", err)
	}
}

func TestDeleteRoom(t *testing.T) {
	t.Run("asks LiveKit to end the room with a room-create grant", func(t *testing.T) {
		var gotRoom any
		var gotGrant map[string]any
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			claims, err := parseJWT(r.Header.Get("Authorization")[len("Bearer "):], "secret1")
			if err != nil {
				t.Fatalf("request token failed verification: %v", err)
			}
			gotGrant, _ = claims["video"].(map[string]any)
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatalf("decode request body: %v", err)
			}
			if r.URL.Path != "/twirp/livekit.RoomService/DeleteRoom" {
				t.Fatalf("path = %s, want DeleteRoom", r.URL.Path)
			}
			gotRoom = body["room"]
			_, _ = w.Write([]byte(`{}`)) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
		}))
		defer srv.Close()
		c := &Client{WSURL: srv.URL, APIKey: "key1", APISecret: "secret1"}
		if err := c.DeleteRoom(context.Background(), "conv-1"); err != nil {
			t.Fatalf("DeleteRoom: %v", err)
		}
		if gotRoom != "conv-1" || gotGrant["roomCreate"] != true {
			t.Fatalf("DeleteRoom sent room=%v grant=%v", gotRoom, gotGrant)
		}
	})
	t.Run("a room LiveKit no longer has is already gone", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"code":"not_found","msg":"requested room does not exist"}`)) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
		}))
		defer srv.Close()
		c := &Client{WSURL: srv.URL, APIKey: "key1", APISecret: "secret1"}
		if err := c.DeleteRoom(context.Background(), "conv-1"); err != nil {
			t.Fatalf("DeleteRoom (404) = %v, want nil", err)
		}
	})
}

func TestListParticipants_RoomGoneIsEmpty(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"code":"not_found","msg":"requested room does not exist"}`)) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
	}))
	defer srv.Close()
	c := &Client{WSURL: srv.URL, APIKey: "key1", APISecret: "secret1"}
	got, err := c.ListParticipants(t.Context(), "conv-1")
	require.NoError(t, err)
	assert.Empty(t, got)
}

func TestRemoveParticipant(t *testing.T) {
	t.Run("asks LiveKit to disconnect the identity with a room-admin grant for that room", func(t *testing.T) {
		var gotPath string
		var gotBody, gotGrant map[string]any
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			claims, err := parseJWT(r.Header.Get("Authorization")[len("Bearer "):], "secret1")
			if err != nil {
				t.Errorf("request token failed verification: %v", err)
			}
			gotGrant, _ = claims["video"].(map[string]any)
			gotPath = r.URL.Path
			_ = json.NewDecoder(r.Body).Decode(&gotBody) //nolint:errcheck // a bad request fails the test's checks on what the fake received
			_, _ = w.Write([]byte(`{}`))                 //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
		}))
		defer srv.Close()
		c := &Client{WSURL: srv.URL, APIKey: "key1", APISecret: "secret1"}
		require.NoError(t, c.RemoveParticipant(t.Context(), "conv-1", "u-1"))
		assert.Equal(t, "/twirp/livekit.RoomService/RemoveParticipant", gotPath)
		assert.Equal(t, map[string]any{"room": "conv-1", "identity": "u-1"}, gotBody)
		assert.Equal(t, map[string]any{"roomAdmin": true, "room": "conv-1"}, gotGrant)
	})
	t.Run("someone LiveKit no longer has in the room is already gone", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"code":"not_found","msg":"participant not found"}`)) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
		}))
		defer srv.Close()
		c := &Client{WSURL: srv.URL, APIKey: "key1", APISecret: "secret1"}
		require.NoError(t, c.RemoveParticipant(t.Context(), "conv-1", "u-1"))
	})
}

func TestMintListenToken_ClaimStructure(t *testing.T) {
	c := &Client{WSURL: "wss://lk.example.com", APIKey: "APIkey1", APISecret: "secret1"}
	token, err := c.MintListenToken("user-1", "room-42")
	require.NoError(t, err)

	claims, err := parseJWT(token, "secret1")
	require.NoError(t, err)
	assert.Equal(t, "APIkey1", claims["iss"])
	assert.Equal(t, "listen:user-1", claims["sub"], "a listener never shares the person's own identity")
	assert.Equal(t, listenTokenTTL.Seconds(), claims["exp"].(float64)-claims["nbf"].(float64))
	assert.Equal(t, map[string]any{
		"room":           "room-42",
		"roomJoin":       true,
		"hidden":         true,
		"canPublish":     false,
		"canPublishData": false,
		"canSubscribe":   true,
	}, claims["video"], "hidden, publishes nothing, cannot create the room, and keeps canSubscribe for speaker updates")
}

func TestIsListener(t *testing.T) {
	tests := []struct {
		name, identity string
		want           bool
	}{
		{"a listener's identity", ListenerIdentity("user-1"), true},
		{"a person's identity", "user-1", false},
		{"the prefix inside an identity", "user-listen:1", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, IsListener(tt.identity))
		})
	}
}

func TestListRooms_RejectedSecret_IsReplacedByItsFreshValueAndSentOnceMore(t *testing.T) {
	var signedWith []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if _, err := parseJWT(token, "fresh-secret"); err != nil {
			signedWith = append(signedWith, "stale")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		signedWith = append(signedWith, "fresh")
		_, _ = w.Write([]byte(`{"rooms":[]}`)) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
	}))
	defer srv.Close()
	c := &Client{WSURL: srv.URL, APIKey: "key1", APISecret: "stale-secret", Reresolve: func(_ context.Context, stale string) (string, bool) {
		return "fresh-secret", stale == "stale-secret"
	}}

	_, err := c.ListRooms(t.Context())

	if err != nil {
		t.Fatalf("ListRooms = %v, want the retry with the fresh secret to succeed", err)
	}
	if len(signedWith) != 2 || signedWith[0] != "stale" || signedWith[1] != "fresh" {
		t.Fatalf("requests were signed with %v, want [stale fresh]", signedWith)
	}
}

// TestCall_RefusesALinkLocalServerAtTheDial: the admin-set server URL dials through netguard (ADR 0329), so the metadata
// service's address is refused, and a refusal is final rather than retried every reconciliation.
func TestCall_RefusesALinkLocalServerAtTheDial(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	_, err := (&Client{WSURL: "ws://169.254.169.254", APIKey: "k", APISecret: "s"}).ListRooms(ctx)
	require.ErrorIs(t, err, netguard.ErrRefused)
	assert.Contains(t, err.Error(), "link-local")
	assert.NotErrorIs(t, err, apperrs.ErrRetryable)
}
