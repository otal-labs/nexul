package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/release"
)

func newKey(t *testing.T) (ed25519.PublicKey, string) {
	t.Helper()
	public, private, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)
	der, err := x509.MarshalPKCS8PrivateKey(private)
	require.NoError(t, err)
	return public, string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
}

func TestRun(t *testing.T) {
	oldKey, oldPEM := newKey(t)
	nextKey, nextPEM := newKey(t)
	dir := t.TempDir()
	checksums, signature := filepath.Join(dir, "checksums.txt"), filepath.Join(dir, "checksums.txt.sig")
	sum := sha256.Sum256([]byte("v1.0.0\n"))
	require.NoError(t, os.WriteFile(checksums, []byte(hex.EncodeToString(sum[:])+"  version.txt\n"), 0o644))
	args := []string{"v1.0.0", checksums, signature}

	require.ErrorContains(t, run(args, "", []ed25519.PublicKey{oldKey}), "holds no key")
	require.ErrorContains(t, run(args, nextPEM, []ed25519.PublicKey{oldKey}), "does not belong to a public key")
	require.ErrorContains(t, run(args, oldPEM+nextPEM, []ed25519.PublicKey{oldKey}), "does not belong to a public key")
	assert.NoFileExists(t, signature)
	require.ErrorContains(t, run([]string{"v1.0.1", checksums, signature}, oldPEM, []ed25519.PublicKey{oldKey}), "signed for another release")

	require.NoError(t, run(args, oldPEM+nextPEM, []ed25519.PublicKey{oldKey, nextKey}))
	data, err := os.ReadFile(checksums)
	require.NoError(t, err)
	written, err := os.ReadFile(signature)
	require.NoError(t, err)
	for name, key := range map[string]ed25519.PublicKey{"the old key": oldKey, "the new key": nextKey} {
		_, err := release.VerifyChecksums([]ed25519.PublicKey{key}, "v1.0.0", data, written)
		assert.NoError(t, err, "while the key changes, a build that knows only %s must still upgrade", name)
	}
}
