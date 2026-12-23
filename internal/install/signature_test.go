package install

import (
	"bytes"
	"crypto/ed25519"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/release"
)

// signedHost runs a signed release of its own key, with a server on it, about to move to another one.
func signedHost(t *testing.T) (*testHost, string, *[]string) {
	t.Helper()
	public, private, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)
	th := newTestHost(t)
	th.serverBefore(t)
	withVersion(t, "v9.0.1")
	th.unsignedSaid = false // said by the install above
	th.release.signKey, th.ReleaseKeys = private, []ed25519.PublicKey{public}
	exe, err := th.executable()
	require.NoError(t, err)
	var ran []string
	th.Reexec = func(_ string, args []string) error {
		ran = args
		return nil
	}
	return th, exe, &ran
}

func TestUpgrade_ReleaseThatDoesNotCheckOut_LeavesTheRunningOne(t *testing.T) {
	flip := func(name string) func(string, []byte) []byte {
		return func(got string, data []byte) []byte {
			if got != name {
				return data
			}
			changed := bytes.Clone(data)
			changed[0] ^= 1
			return changed
		}
	}
	for name, tt := range map[string]struct {
		tamper func(*testHost)
		want   string
	}{
		"one byte of the checksums": {func(th *testHost) { th.release.alter = flip(release.ChecksumsFile) }, "checksums.txt.sig does not match checksums.txt"},
		"one byte of the signature": {func(th *testHost) { th.release.alter = flip(release.SignatureFile) }, "checksums.txt.sig does not match checksums.txt"},
		"no signature":              {func(th *testHost) { th.release.signKey = nil }, "checksums.txt.sig: 404"},
		"one byte of the binary":    {func(th *testHost) { th.release.alter = flip("nexul-linux-amd64") }, "checksum mismatch"},
	} {
		t.Run(name, func(t *testing.T) {
			th, exe, ran := signedHost(t)
			tt.tamper(th)

			err := th.Upgrade(t.Context(), "v9.0.2")

			require.ErrorContains(t, err, tt.want)
			require.ErrorContains(t, err, "nothing was changed")
			assert.Equal(t, "this-binary", readFile(t, exe))
			assert.Empty(t, *ran)
			assert.NoFileExists(t, exe+".download")
		})
	}
}

func TestUpgrade_SignedRelease_IsTaken(t *testing.T) {
	th, exe, ran := signedHost(t)
	require.NoError(t, th.Upgrade(t.Context(), "v9.0.2"))
	assert.Equal(t, string(th.release.files["nexul-linux-amd64"]), readFile(t, exe))
	assert.Equal(t, []string{exe, "upgrade", "--version", "v9.0.2"}, *ran)
}

func TestUpgrade_BackToAReleaseFromBeforeSigning_IsAllowedByNameAndSaid(t *testing.T) {
	th, _, ran := signedHost(t)
	th.release.signKey = nil
	require.NoError(t, th.Upgrade(t.Context(), release.LastUnsigned))
	assert.Contains(t, th.out.String(), release.LastUnsigned+" is from before releases were signed")
	assert.Contains(t, *ran, release.LastUnsigned)
}

// Whoever can publish could offer an old release, unsigned or with an old flaw, as the newest.
func TestResolveTarget_NewestIsOlderThanThisOne_AsksForItByName(t *testing.T) {
	th := newTestHost(t)
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"tag_name": "v0.3.1"}`)) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
	}))
	t.Cleanup(api.Close)
	th.ReleaseAPI = api.URL
	withVersion(t, "v9.0.1")
	_, err := th.resolveTarget(t.Context(), "")
	require.ErrorContains(t, err, "nexul upgrade --version v0.3.1")
}
