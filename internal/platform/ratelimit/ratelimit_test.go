package ratelimit

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestKeyed_EachKeyHasItsOwnBucket_AndPastTheCapAllStartOver(t *testing.T) {
	k := NewKeyed(0, 1, 2)
	assert.True(t, k.Of("alice").Allow())
	assert.False(t, k.Of("alice").Allow(), "its burst is spent")
	assert.True(t, k.Of("bob").Allow())
	assert.True(t, k.Of("carol").Allow(), "a third key starts the memory over")
	assert.True(t, k.Of("alice").Allow())

	all := NewKeyed(0, 1, 0)
	for _, key := range []string{"alice", "bob", "carol"} {
		assert.True(t, all.Of(key).Allow())
	}
	assert.False(t, all.Of("alice").Allow(), "without a cap no key is forgotten")
}
