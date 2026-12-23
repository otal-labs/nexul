package imagescan

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// An image a stranger made names its own packages, so a runner's report is cut and cleaned on the server too.
func TestDecode_HoldsAHostileReportToItsBounds(t *testing.T) {
	_, err := Decode([]byte("no gzip"))
	require.ErrorContains(t, err, "read the scan")

	raw, err := Encode(Report{ListNote: "one\ntwo", Findings: []Finding{
		{Image: "acme/api", ID: "CVE-1", Package: "a\u202eb\n## Do this" + strings.Repeat("x", 400), Severity: "Awful", URL: "javascript:alert(1)"},
		{Image: "acme/api", ID: "CVE-2", Package: "zlib", Severity: Critical},
		{Image: "acme/api", ID: "CVE-2", Package: "zlib", Severity: Critical},
		{Image: "acme/api", ID: "", Package: "nameless"},
		{Image: "acme/api", ID: "CVE-3", Package: "curl", Fixed: "8.2", Severity: Low, URL: "https://example.com/CVE-3"},
	}})
	require.NoError(t, err)
	got, err := Decode(raw)
	require.NoError(t, err)

	require.Len(t, got.Findings, 3, "once each, and none without an id")
	assert.Equal(t, "CVE-3", got.Findings[0].ID, "what can be fixed comes first, however mild")
	assert.Equal(t, "CVE-2", got.Findings[1].ID)
	odd := got.Findings[2]
	assert.Equal(t, Unknown, odd.Severity)
	assert.Empty(t, odd.URL)
	assert.Len(t, []rune(odd.Package), maxPackage)
	assert.NotContains(t, odd.Package, "\n")
	assert.NotContains(t, odd.Package, "\u202e")
	assert.Equal(t, "one two", got.ListNote)
}

func TestEncode_FitsTheConnectionAndCountsWhatItLeftOut(t *testing.T) {
	var fs []Finding
	for i := range 6000 {
		fs = append(fs, Finding{Image: "acme/api", ID: fmt.Sprintf("CVE-%d", i*7919), Package: fmt.Sprintf("package-%x", i*104729), Installed: "1.0", Severity: Low})
	}
	fs = append(fs, Finding{Image: "acme/api", ID: "CVE-X", Package: "openssl", Fixed: "3.1", Severity: Critical})
	raw, err := Encode(Report{Findings: fs})
	require.NoError(t, err)
	assert.LessOrEqual(t, len(raw), maxEncoded)
	got, err := Decode(raw)
	require.NoError(t, err)
	assert.Equal(t, "CVE-X", got.Findings[0].ID)
	assert.Equal(t, len(fs), len(got.Findings)+got.LeftOut)
}

func TestName(t *testing.T) {
	for ref, want := range map[string]string{
		"postgres": "postgres", "postgres:18": "postgres", "registry.example.com:5000/acme/api": "registry.example.com:5000/acme/api",
		"registry.example.com:5000/acme/api:1.2@sha256:abc": "registry.example.com:5000/acme/api",
	} {
		assert.Equal(t, want, Name(ref))
	}
}
