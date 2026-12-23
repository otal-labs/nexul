package release

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newKey(t *testing.T) (ed25519.PublicKey, ed25519.PrivateKey) {
	t.Helper()
	public, private, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)
	return public, private
}

func checksumsFor(tag string) []byte {
	sum := sha256.Sum256([]byte(tag + "\n"))
	return []byte(hex.EncodeToString(sum[:]) + "  version.txt\naaa111  nexul-linux-amd64\n")
}

func TestVerifyChecksums(t *testing.T) {
	oldKey, oldPrivate := newKey(t)
	nextKey, nextPrivate := newKey(t)
	_, stranger := newKey(t)
	checksums := checksumsFor("v1.0.0")
	byOld, byNext := ed25519.Sign(oldPrivate, checksums), ed25519.Sign(nextPrivate, checksums)
	both := append(append([]byte{}, byNext...), byOld...)

	for name, tt := range map[string]struct {
		keys      []ed25519.PublicKey
		tag       string
		signature []byte
		wantErr   string
	}{
		"no signature":                              {[]ed25519.PublicKey{oldKey}, "v1.0.0", nil, "is not a signature"},
		"a cut-off signature":                       {[]ed25519.PublicKey{oldKey}, "v1.0.0", byOld[:63], "is not a signature"},
		"a stranger's key":                          {[]ed25519.PublicKey{oldKey, nextKey}, "v1.0.0", ed25519.Sign(stranger, checksums), "does not match"},
		"a build with no key":                       {nil, "v1.0.0", byOld, "does not match"},
		"another release's checksums":               {[]ed25519.PublicKey{oldKey}, "v1.0.1", byOld, "signed for another release"},
		"the key":                                   {[]ed25519.PublicKey{oldKey}, "v1.0.0", byOld, ""},
		"a second key, once the first is retired":   {[]ed25519.PublicKey{oldKey, nextKey}, "v1.0.0", byNext, ""},
		"both keys, for a build that knows the old": {[]ed25519.PublicKey{oldKey}, "v1.0.0", both, ""},
	} {
		t.Run(name, func(t *testing.T) {
			sums, err := VerifyChecksums(tt.keys, tt.tag, checksums, tt.signature)
			if tt.wantErr != "" {
				require.ErrorIs(t, err, ErrUntrusted)
				require.ErrorContains(t, err, tt.wantErr)
				assert.Nil(t, sums)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, "aaa111", sums["nexul-linux-amd64"])
		})
	}
}

func TestSigned(t *testing.T) {
	for tag, want := range map[string]bool{
		"v0.0.1-smoke": false, "v0.3.99-beta": false, LastUnsigned: false,
		"v0.3.124": true, "v0.3.125-beta": true, "v1.0.0": true, "nonsense": true, "": true,
	} {
		assert.Equal(t, want, Signed(tag), tag)
	}
}

// The install scripts repeat the keys and the last unsigned release; one left behind would refuse every release.
func TestInstallScripts_KnowTheSameKeys(t *testing.T) {
	require.Len(t, Keys(), len(publicKeys), "a compiled key is not 32 bytes of base64")
	for _, script := range []string{"install.sh", "install.ps1"} {
		data, err := os.ReadFile(filepath.Join("..", "..", "..", "website", "public", script))
		require.NoError(t, err)
		assert.Contains(t, string(data), LastUnsigned, script)
		for _, key := range publicKeys {
			assert.Contains(t, string(data), key, script)
		}
	}
}

func TestClient_Checksums_Signature(t *testing.T) {
	public, private := newKey(t)
	checksums := checksumsFor("v9.0.0")
	files := map[string][]byte{ChecksumsFile: checksums, SignatureFile: ed25519.Sign(private, checksums)}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(files[path.Base(r.URL.Path)]) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
	}))
	t.Cleanup(srv.Close)
	rel := &Release{Tag: "v9.0.0", Assets: []Asset{{Name: ChecksumsFile, URL: srv.URL + "/" + ChecksumsFile}}}

	_, err := New(Config{Keys: []ed25519.PublicKey{public}}).Checksums(t.Context(), rel)
	require.ErrorIs(t, err, ErrUntrusted, "a release that lost its signature")

	rel.Assets = append(rel.Assets, Asset{Name: SignatureFile, URL: srv.URL + "/" + SignatureFile})
	_, err = New(Config{}).Checksums(t.Context(), rel)
	require.ErrorIs(t, err, ErrUntrusted, "a key that is not compiled in")

	sums, err := New(Config{Keys: []ed25519.PublicKey{public}}).Checksums(t.Context(), rel)
	require.NoError(t, err)
	assert.Equal(t, "aaa111", sums["nexul-linux-amd64"])
}
