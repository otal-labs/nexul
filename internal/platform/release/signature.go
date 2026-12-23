package release

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"

	"github.com/otal-labs/nexul/internal/platform/version"
)

const (
	// ChecksumsFile lists the sha256 of every file of a release.
	ChecksumsFile = "checksums.txt"
	// SignatureFile holds one or more raw 64-byte Ed25519 signatures of ChecksumsFile, back to back.
	SignatureFile = "checksums.txt.sig"
	// VersionFile holds the release's tag and a newline, so the signed checksums belong to one release.
	VersionFile = "version.txt"
	// LastUnsigned is the newest release published before releases were signed; install.sh and install.ps1 repeat it.
	LastUnsigned = "v0.3.124-beta"
)

// publicKeys are the raw Ed25519 keys a release may be signed with, in base64; install.sh and install.ps1 repeat them.
// A second one here is how the key changes, and a fork puts its own here (ADR 0560).
var publicKeys = []string{"Pex7nlGT6piwbHnc3m4hv3vUM+IKYQRdz4mE1J65AnU="}

// ErrUntrusted is a release whose signature is missing or matches no key this build knows.
var ErrUntrusted = errors.New("refusing the release")

// Keys returns the public keys compiled into this build.
func Keys() []ed25519.PublicKey {
	keys := make([]ed25519.PublicKey, 0, len(publicKeys))
	for _, encoded := range publicKeys {
		if raw, err := base64.StdEncoding.DecodeString(encoded); err == nil && len(raw) == ed25519.PublicKeySize {
			keys = append(keys, raw)
		}
	}
	return keys
}

// Signed reports whether the release tagged tag must carry a signature. A tag that is no version must.
func Signed(tag string) bool {
	return version.Newer(tag, LastUnsigned)
}

// VerifyChecksums returns the sums in checksums, keyed by file name, once signature proves them signed by one of keys for
// the release tagged tag.
func VerifyChecksums(keys []ed25519.PublicKey, tag string, checksums, signature []byte) (map[string]string, error) {
	if len(signature) == 0 || len(signature)%ed25519.SignatureSize != 0 {
		return nil, fmt.Errorf("%w %s: %s is not a signature", ErrUntrusted, tag, SignatureFile)
	}
	if !signedByAny(keys, checksums, signature) {
		return nil, fmt.Errorf("%w %s: %s does not match %s under any release key this version knows", ErrUntrusted, tag, SignatureFile, ChecksumsFile)
	}
	sums := ParseChecksums(string(checksums))
	want := sha256.Sum256([]byte(tag + "\n"))
	if sums[VersionFile] != hex.EncodeToString(want[:]) {
		return nil, fmt.Errorf("%w %s: its %s was signed for another release", ErrUntrusted, tag, ChecksumsFile)
	}
	return sums, nil
}

func signedByAny(keys []ed25519.PublicKey, message, signatures []byte) bool {
	for ; len(signatures) > 0; signatures = signatures[ed25519.SignatureSize:] {
		for _, key := range keys {
			if ed25519.Verify(key, message, signatures[:ed25519.SignatureSize]) {
				return true
			}
		}
	}
	return false
}
