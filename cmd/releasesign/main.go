// Command releasesign signs a release's checksums.txt; GoReleaser runs it before it publishes anything (ADR 0560).
package main

import (
	"crypto/ed25519"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"os"

	"github.com/otal-labs/nexul/internal/platform/release"
)

// keyEnv holds the private key as PKCS8 PEM; while the key changes, the old one and the new one, one after the other.
const keyEnv = "RELEASE_SIGNING_KEY"

func main() {
	if err := run(os.Args[1:], os.Getenv(keyEnv), release.Keys()); err != nil {
		fmt.Fprintln(os.Stderr, "releasesign:", err)
		os.Exit(1)
	}
}

// run signs the checksums file and checks what it wrote the way an upgrade will: a release that fails there would leave
// every instance unable to move on.
func run(args []string, key string, trusted []ed25519.PublicKey) error {
	if len(args) != 3 {
		return errors.New("usage: releasesign <tag> <checksums.txt> <signature file>")
	}
	tag, checksumsPath, signaturePath := args[0], args[1], args[2]
	checksums, err := os.ReadFile(checksumsPath)
	if err != nil {
		return fmt.Errorf("read the checksums: %w", err)
	}
	signatures, err := sign([]byte(key), checksums, trusted)
	if err != nil {
		return err
	}
	if err := os.WriteFile(signaturePath, signatures, 0o644); err != nil {
		return fmt.Errorf("write the signature: %w", err)
	}
	written, err := os.ReadFile(signaturePath)
	if err != nil {
		return fmt.Errorf("read the signature back: %w", err)
	}
	if _, err := release.VerifyChecksums(trusted, tag, checksums, written); err != nil {
		return err
	}
	fmt.Printf("signed %s for %s and checked it with the key in the code\n", checksumsPath, tag)
	return nil
}

// sign returns a signature by each private key in keys, back to back, refusing a key whose public half is not trusted.
func sign(keys, message []byte, trusted []ed25519.PublicKey) ([]byte, error) {
	var signatures []byte
	for block, rest := pem.Decode(keys); block != nil; block, rest = pem.Decode(rest) {
		parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("%s is not a PKCS8 key", keyEnv) // the parser's error could quote the key
		}
		private, ok := parsed.(ed25519.PrivateKey)
		if !ok {
			return nil, fmt.Errorf("%s is not an Ed25519 key", keyEnv)
		}
		signature := ed25519.Sign(private, message)
		if !verifies(trusted, message, signature) {
			return nil, fmt.Errorf("%s does not belong to a public key in internal/platform/release/signature.go", keyEnv)
		}
		signatures = append(signatures, signature...)
	}
	if len(signatures) == 0 {
		return nil, fmt.Errorf("%s holds no key: a release is never published unsigned", keyEnv)
	}
	return signatures, nil
}

func verifies(trusted []ed25519.PublicKey, message, signature []byte) bool {
	for _, key := range trusted {
		if ed25519.Verify(key, message, signature) {
			return true
		}
	}
	return false
}
