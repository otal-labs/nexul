package auth

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

// TestHandleCredentialGone_EndsOnlyTheSocketsOfWhatWasRevoked: a revoked session, a revoked token and a closed account
// each end their own sockets and no one else's, and a payload that cannot be read is fatal, not retried.
func TestHandleCredentialGone_EndsOnlyTheSocketsOfWhatWasRevoked(t *testing.T) {
	s := &Service{}
	hold := func(userID, credential string) context.Context {
		ctx, release := s.sockets.hold(t.Context(), userID, credential)
		t.Cleanup(release)
		return ctx
	}
	onSession, otherSession := hold("u-alice", sessionCredential("s-1")), hold("u-alice", sessionCredential("s-2"))
	onToken, bob := hold("u-alice", tokenCredential("t-1")), hold("u-bob", sessionCredential("s-3"))
	gone := func(topic, payload string) {
		require.NoError(t, s.HandleCredentialGone(t.Context(), eventbus.Event{Topic: topic, Payload: []byte(payload)}))
	}

	gone(TopicSessionRevoked, `{"session_id":"s-1","user_id":"u-alice"}`)
	require.Error(t, onSession.Err())
	require.NoError(t, otherSession.Err())
	require.NoError(t, onToken.Err(), "a token named like nothing revoked")

	gone(TopicTokenRevoked, `{"token_id":"t-1","user_id":"u-alice"}`)
	require.Error(t, onToken.Err())
	require.NoError(t, otherSession.Err(), "a token's event names its person too, and ends only the token's sockets")

	gone(TopicAccountDisabled, `{"account_id":"u-alice"}`)
	require.Error(t, otherSession.Err())
	assert.NoError(t, bob.Err())

	assert.Error(t, s.HandleCredentialGone(t.Context(), eventbus.Event{Topic: TopicSessionRevoked, Payload: []byte("{")}))
}
