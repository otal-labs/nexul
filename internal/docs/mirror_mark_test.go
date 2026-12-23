package docs

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// The server can stop once a push has landed and before it has stored which commit that made.
func TestGitPusher_APushThatLandedUnrecorded_IsItsOwn(t *testing.T) {
	t.Parallel()
	bare := seededBare(t, "main", func(dir string) {
		require.NoError(t, os.WriteFile(filepath.Join(dir, "README.md"), []byte("app\n"), 0o644))
	})
	p := pushTo(bare)
	p.Key = []byte("server-key")
	edited := map[string][]byte{"plan-00000001.md": []byte("doc, edited\n")}
	_, err := p.Push(t.Context(), "p-1", "acme/app", "docs/nexul", oneDoc, "")
	require.NoError(t, err)

	second, err := p.Push(t.Context(), "p-1", "acme/app", "docs/nexul", edited, "")
	require.NoError(t, err)
	assert.Equal(t, second, gitIn(t, bare, "rev-parse", MirrorBranch))

	_, err = p.Push(t.Context(), "p-2", "acme/app", "docs/nexul", oneDoc, "")
	require.ErrorIs(t, err, apperrs.ErrInvalid, "another project's docs")

	person := filepath.Join(t.TempDir(), "person")
	gitIn(t, filepath.Dir(person), "clone", "-q", "--branch", MirrorBranch, bare, person)
	require.NoError(t, os.WriteFile(filepath.Join(person, "notes.md"), []byte("mine\n"), 0o644))
	gitIn(t, person, "add", "-A")
	gitIn(t, person, "-c", "user.name=Nexul", "-c", "user.email=docs@nexul.invalid", "commit", "-q", "--amend", "--no-edit")
	gitIn(t, person, "push", "-q", "--force", bare, "HEAD:refs/heads/"+MirrorBranch)
	theirs := gitIn(t, bare, "rev-parse", MirrorBranch)
	_, err = p.Push(t.Context(), "p-1", "acme/app", "docs/nexul", oneDoc, second)
	require.ErrorIs(t, err, apperrs.ErrInvalid, "a person's files under the mirror's own message")
	assert.Equal(t, theirs, gitIn(t, bare, "rev-parse", MirrorBranch))
}
