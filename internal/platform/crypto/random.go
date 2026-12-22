package crypto

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/base64"
	"encoding/hex"
	"strings"
)

// Random is n bytes nobody can guess. It returns no error because crypto/rand has none to give: it ends the program instead.
func Random(n int) []byte {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return b
}

// RandomToken is n random bytes as URL-safe text, for a credential or an address that is its own key.
func RandomToken(n int) string { return base64.RawURLEncoding.EncodeToString(Random(n)) }

// RandomHex is n random bytes in hex.
func RandomHex(n int) string { return hex.EncodeToString(Random(n)) }

// RandomLower is n random bytes in lower-case letters and digits, for a mail address, where case may be lost.
func RandomLower(n int) string {
	return strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(Random(n)))
}

// Digest is raw's sha256 in hex, what is stored in place of a credential: one this long and random needs no key or salt.
func Digest(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}
