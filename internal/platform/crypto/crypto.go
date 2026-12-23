// Package crypto provides authenticated-encryption helpers for secrets at rest.
package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"

	"github.com/otal-labs/nexul/internal/platform/redact"
)

// DeriveKey stretches secret (high-entropy material, not a user password) into a 32-byte AES-256 key.
func DeriveKey(secret string) []byte {
	sum := sha256.Sum256([]byte(secret))
	return sum[:]
}

// Encrypt is Seal for a secret: it is sealed as it is created, which can be before anything opens it again, so run
// transcripts mask it from here on.
func Encrypt(key, plaintext []byte) (string, error) {
	sealed, err := Seal(key, plaintext)
	if err == nil {
		redact.Learn(string(plaintext))
	}
	return sealed, err
}

// Seal seals plaintext with AES-256-GCM and a fresh nonce, returning base64(nonce || ciphertext). Nothing masks a value
// sealed here, for one that is no secret as a whole, such as an address.
func Seal(key, plaintext []byte) (string, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", fmt.Errorf("new cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("new gcm: %w", err)
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("generate nonce: %w", err)
	}
	sealed := gcm.Seal(nonce, nonce, plaintext, nil)
	return base64.RawStdEncoding.EncodeToString(sealed), nil
}

// Decrypt is Open for a secret: every secret at rest is opened here, so a value learned before a restart is learned
// again on its first read.
func Decrypt(key []byte, encoded string) ([]byte, error) {
	plaintext, err := Open(key, encoded)
	if err == nil {
		redact.Learn(string(plaintext))
	}
	return plaintext, err
}

// Open opens a value produced by Seal or Encrypt; a wrong key or tampered ciphertext fails with ErrDecrypt.
func Open(key []byte, encoded string) ([]byte, error) {
	sealed, err := base64.RawStdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, fmt.Errorf("%w: not valid base64", ErrDecrypt)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("new cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("new gcm: %w", err)
	}
	nonceSize := gcm.NonceSize()
	if len(sealed) < nonceSize {
		return nil, ErrDecrypt
	}
	nonce, ciphertext := sealed[:nonceSize], sealed[nonceSize:]
	plaintext, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrDecrypt, err)
	}
	return plaintext, nil
}

var ErrDecrypt = errors.New("decrypt failed")
