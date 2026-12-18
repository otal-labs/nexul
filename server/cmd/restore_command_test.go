package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
)

// The command stages a restore only after the word is typed, or --yes says so; any other answer leaves nothing
// staged, and a file that is no backup is refused before the question.
func TestRestoreCommand_StagesOnlyAfterTheConfirmation(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		args    []string
		answer  string
		bad     bool
		wantErr string
		staged  bool
	}{
		{name: "the word typed", answer: "restore\n", staged: true},
		{name: "--yes", args: []string{"--yes"}, staged: true},
		{name: "a stray y", answer: "y\n", wantErr: "nothing was changed"},
		{name: "no answer at all", answer: "", wantErr: "nothing was changed"},
		{name: "a file that is no backup", args: []string{"--yes"}, bad: true, wantErr: "not a readable SQLite database"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dbPath := filepath.Join(t.TempDir(), "data", "nexul.db")
			file := filepath.Join(t.TempDir(), "nexul-v1.0.0-20260301T020000.db")
			migrated.Copy(t, file)
			if tt.bad {
				require.NoError(t, os.WriteFile(file, []byte("not a database"), 0o600))
			}
			var out bytes.Buffer

			err := restoreCommand(append(tt.args, "--db", dbPath, file), strings.NewReader(tt.answer), &out)

			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
			}
			if tt.wantErr == "" {
				require.NoError(t, err)
			}
			entries, _ := os.ReadDir(filepath.Join(filepath.Dir(dbPath), "restore")) //nolint:errcheck // a missing directory holds nothing staged
			names := []string{}
			for _, e := range entries {
				names = append(names, e.Name())
			}
			if tt.staged {
				assert.ElementsMatch(t, []string{"pending.db", "pending.json"}, names)
				return
			}
			assert.Empty(t, names)
		})
	}
}
