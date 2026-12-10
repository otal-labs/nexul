package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/redact"
)

func TestEncryptDecrypt_RoundTrip(t *testing.T) {
	key := DeriveKey("dev-secret")
	got, err := Encrypt(key, []byte("cf-access-token"))
	require.NoError(t, err)
	assert.NotContains(t, got, "cf-access-token", "ciphertext must not leak the plaintext")

	dec, err := Decrypt(key, got)
	require.NoError(t, err)
	assert.Equal(t, "cf-access-token", string(dec))
}

func TestEncrypt_LearnsTheSecretItSeals(t *testing.T) {
	_, err := Encrypt(DeriveKey("dev-secret"), []byte("acme-fresh-secret-7f3a"))
	require.NoError(t, err)
	assert.Equal(t, "printed "+redact.Masked, redact.Tokens("printed acme-fresh-secret-7f3a"), "a secret is masked from the moment it is sealed")
}

func TestDecrypt_LearnsTheSecretItOpens(t *testing.T) {
	key := DeriveKey("dev-secret")
	block, err := aes.NewCipher(key)
	require.NoError(t, err)
	gcm, err := cipher.NewGCM(block)
	require.NoError(t, err)
	nonce := make([]byte, gcm.NonceSize())
	// Sealed by hand so only Decrypt can have learned it, as after a restart.
	sealed := base64.RawStdEncoding.EncodeToString(gcm.Seal(nonce, nonce, []byte("acme-opened-secret-9b2c"), nil))

	_, err = Decrypt(key, sealed)
	require.NoError(t, err)
	assert.Equal(t, "printed "+redact.Masked, redact.Tokens("printed acme-opened-secret-9b2c"))
}

func TestEncrypt_ProducesFreshCiphertext(t *testing.T) {
	key := DeriveKey("dev-secret")
	a, err := Encrypt(key, []byte("same-token"))
	require.NoError(t, err)
	b, err := Encrypt(key, []byte("same-token"))
	require.NoError(t, err)
	assert.NotEqual(t, a, b, "the same token must not encrypt to the same value twice")
}

func TestDecrypt_WrongKeyFails(t *testing.T) {
	enc, err := Encrypt(DeriveKey("secret-a"), []byte("token"))
	require.NoError(t, err)
	_, err = Decrypt(DeriveKey("secret-b"), enc)
	require.Error(t, err)
	assert.True(t, errors.Is(err, ErrDecrypt))
}

func TestDecrypt_TamperedCiphertextFails(t *testing.T) {
	key := DeriveKey("dev-secret")
	enc, err := Encrypt(key, []byte("token"))
	require.NoError(t, err)
	b := []byte(enc)
	b[len(b)/2] ^= 0x01
	_, err = Decrypt(key, string(b))
	require.Error(t, err)
	assert.True(t, errors.Is(err, ErrDecrypt))
}

func TestDecrypt_GarbageInputFails(t *testing.T) {
	_, err := Decrypt(DeriveKey("dev-secret"), "!!!not-base64!!!")
	require.Error(t, err)
	assert.True(t, errors.Is(err, ErrDecrypt))
}

func TestDecrypt_EmptyInputFails(t *testing.T) {
	_, err := Decrypt(DeriveKey("dev-secret"), "")
	require.Error(t, err)
	assert.True(t, errors.Is(err, ErrDecrypt))
}

func TestInvalidKeyLength(t *testing.T) {
	short := []byte("too-short-key")
	_, err := Encrypt(short, []byte("x"))
	require.Error(t, err)
	_, err = Decrypt(short, "c2lnaHRleHQ")
	require.Error(t, err)
}
