package repohost

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

func TestValidate_RefusesWhatWouldReachAnotherPathOrHost(t *testing.T) {
	for _, bad := range []string{"", ".", "..", "acme/x", "acme@", "@git.example.com", "acme@git.example.com/x", "acme@a@b", "acme@-x", "acme@GIT.example.com", "acme%2f"} {
		assert.ErrorIs(t, Validate(bad, "widgets"), apperrs.ErrInvalid, bad)
	}
	assert.ErrorIs(t, Validate("acme@git.example.com", "../x"), apperrs.ErrInvalid)
	require.NoError(t, Validate("acme", "widgets"))
	require.NoError(t, Validate("acme@git.example.com:3000", "widgets"))
}

func TestIsFullName(t *testing.T) {
	for full, want := range map[string]bool{"acme/widgets": true, "acme@git.example.com:3000/widgets": true, "acme": false, "acme/a/b": false, "acme@/widgets": false, "a b/c": false} {
		assert.Equal(t, want, IsFullName(full), full)
	}
}

func TestParseAddress(t *testing.T) {
	for _, bad := range []string{"", "git.example.com", "ftp://git.example.com", "file:///etc/passwd", "https://", "https://bot:tok@git.example.com", "https://git.example.com/?a=1", "https://git.example.com/#x", "https:git.example.com", "https://git.example.com/a/../b", "https://git.example.com/a%2fb", "https://git.example.com//a", "https://git.example.com/a~b", "https://git.example.com/Gitea"} {
		_, _, err := ParseAddress(bad)
		assert.ErrorIs(t, err, apperrs.ErrInvalid, bad)
	}
	for raw, want := range map[string][2]string{
		"https://Git.Example.com/":          {"https://git.example.com", "git.example.com"},
		"https://git.example.com:443":       {"https://git.example.com", "git.example.com"},
		"http://git.example.com:3000/":      {"http://git.example.com:3000", "git.example.com:3000"},
		"http://git.example.com":            {"http://git.example.com", "git.example.com:80"},
		"https://example.com/gitea/":        {"https://example.com/gitea", "example.com~gitea"},
		"http://[fd00::1]:3000":             {"http://[fd00::1]:3000", "[fd00::1]:3000"},
		"http://[fd00::1]":                  {"http://[fd00::1]", "[fd00::1]:80"},
		"  https://git.example.com  \n":     {"https://git.example.com", "git.example.com"},
		"https://git.example.com:3000/a/b/": {"https://git.example.com:3000/a/b", "git.example.com:3000~a~b"},
	} {
		address, key, err := ParseAddress(raw)
		require.NoError(t, err, raw)
		assert.Equal(t, want, [2]string{address, key}, raw)
		assert.NoError(t, Validate(Join("acme", key), "widgets"), raw)
	}
}

func TestRemote_IsHowACheckoutsRemoteIsNamed(t *testing.T) {
	for owner, want := range map[string]string{
		"Acme": "github.com/acme/widgets", "acme@git.example.com": "git.example.com/acme/widgets", "acme@git.example.com:3000~a~b": "git.example.com/a/b/acme/widgets",
		"acme@[fd00::1]:3000": "[fd00::1]/acme/widgets", "acme@[fd00::1]": "[fd00::1]/acme/widgets",
	} {
		assert.Equal(t, want, Remote(owner, "Widgets"), owner)
	}
}
