package stacksync

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

const goodStack = "version: 1\nstacks:\n  - name: web\n    machine: m1\n"

// TestParseFile_RefusesAFileWithItsLineAndNeverItsValue: whoever may push writes the file, so what it can't say is
// refused whole, at a line, and the refusal never repeats what may be a secret.
func TestParseFile_RefusesAFileWithItsLineAndNeverItsValue(t *testing.T) {
	const secret = "hunter2hunter2"
	for name, tc := range map[string]struct{ text, want string }{
		"empty":                    {"", "empty"},
		"not yaml":                 {"version: 1\nstacks:\n  - name: [web\n", "line "},
		"no version":               {"stacks: []\n", "version: 1"},
		"another version":          {"version: 2\nstacks: []\n", "line 1"},
		"two documents":            {goodStack + "---\nversion: 1\n", "one YAML document"},
		"unknown key":              {goodStack + "    project: other\n", "line 5: unknown key"},
		"mounts":                   {goodStack + "    mounts: [\"/:/host\"]\n", "line 5: unknown key"},
		"network":                  {goodStack + "    docker_network: shop_default\n", "line 5: unknown key"},
		"a key twice":              {goodStack + "    machine: m2\n", "line 5: this key is there twice"},
		"an alias":                 {"version: 1\nstacks:\n  - name: &n web\n    machine: *n\n", "line 4: anchors"},
		"no machine":               {"version: 1\nstacks:\n  - name: web\n", "line 3: a stack needs"},
		"a value in env":           {goodStack + "    env:\n      DB_NAME: " + secret + "\n", "line 6: env is a list"},
		"a value beside a name":    {goodStack + "    env:\n      - DB_NAME\n      - DB_USER=" + secret + "\n", "line 7: env is a list"},
		"a secret by its name":     {goodStack + "    env:\n      - DB_PASSWORD=" + secret + "\n", "line 6: this looks like a secret"},
		"a secret by its shape":    {goodStack + "    branch: ghp_" + strings.Repeat("a1", 18) + "\n", "line 5: this looks like a secret"},
		"a path out of the repo":   {goodStack + "    compose_path: ../../shop/compose.yml\n", "line 5: compose_path must be a path inside"},
		"a path that climbs later": {goodStack + "    dockerfile: a/../../shop/Dockerfile\n", "line 5: dockerfile must be a path inside"},
		"an absolute path":         {goodStack + "    compose_path: /etc/passwd\n", "line 5: compose_path must be"},
		"a wildcard hostname":      {goodStack + "    hostnames:\n      - hostname: \"*.example.com\"\n        service: web\n        port: 80\n", "line 6: hostname"},
		"a port out of range":      {goodStack + "    hostnames:\n      - hostname: a.example.com\n        service: web\n        port: 70000\n", "line 8: port"},
		"a hostname twice": {goodStack + "    hostnames:\n      - {hostname: a.example.com, service: web, port: 80}\n      - {hostname: a.example.com, service: api, port: 80}\n",
			"there twice"},
		"too big": {goodStack + strings.Repeat("# filler\n", maxFile/8), "over 256 KiB"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := parseFile([]byte(tc.text))
			require.ErrorIs(t, err, apperrs.ErrInvalid)
			assert.Contains(t, err.Error(), tc.want)
			assert.NotContains(t, err.Error(), secret)
			assert.NotContains(t, err.Error(), "ghp_")
		})
	}
}

func FuzzParseFile(f *testing.F) {
	f.Add([]byte(goodStack))
	f.Add([]byte("version: 1\nstacks: [{name: a, machine: b, hostnames: [{}]}]\n"))
	f.Fuzz(func(t *testing.T, text []byte) {
		stacks, err := parseFile(text)
		if err != nil {
			require.ErrorIs(t, err, apperrs.ErrInvalid)
			return
		}
		for _, s := range stacks {
			assert.NotEmpty(t, s.edit.Name)
			assert.NotEmpty(t, s.edit.Machine)
		}
	})
}
