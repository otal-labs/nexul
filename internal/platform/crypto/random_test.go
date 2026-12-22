package crypto

import (
	"encoding/base64"
	"encoding/hex"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRandom_IsAsLongAsAskedAndNeverTheSame(t *testing.T) {
	assert.Len(t, Random(12), 12)
	assert.NotEqual(t, Random(16), Random(16))

	token, err := base64.RawURLEncoding.DecodeString(RandomToken(32))
	require.NoError(t, err)
	assert.Len(t, token, 32)

	raw, err := hex.DecodeString(RandomHex(16))
	require.NoError(t, err)
	assert.Len(t, raw, 16)

	assert.Regexp(t, "^[a-z2-7]{16}$", RandomLower(10), "a mail address keeps nothing but these")
}

// Stored credentials are looked up by it, so it never changes.
func TestDigest_IsSHA256InHex(t *testing.T) {
	assert.Equal(t, "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad", Digest("abc"))
}
