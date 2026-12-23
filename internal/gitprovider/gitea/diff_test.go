package gitea

import (
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/gitprovider"
)

const pullDiffText = `diff --git a/Dockerfile b/Dockerfile
index 03738de..7fa5520 100644
--- a/Dockerfile
+++ b/Dockerfile
@@ -1,2 +1,2 @@
 FROM nginx:alpine
--- a comment, not a header
+diff --git a/x b/x
diff --git a/old name.txt b/new name.txt
similarity index 90%
rename from old name.txt
rename to new name.txt
--- a/old name.txt	
+++ b/new name.txt	
@@ -1 +1 @@
-a
+b
diff --git "a/caf\303\251.md" "b/caf\303\251.md"
deleted file mode 100644
--- "a/caf\303\251.md"
+++ /dev/null
@@ -1 +0,0 @@
-gone
diff --git a/logo.png b/logo.png
Binary files a/logo.png and b/logo.png differ
`

// diffHost serves pull request 1 of acme/widgets with files and text.
func diffHost(t *testing.T, text string, files ...map[string]any) *Client {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/repos/acme/widgets/pulls/1.diff", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(text)) }) //nolint:errcheck // a stub's write
	mux.HandleFunc("GET /api/v1/repos/acme/widgets/pulls/1/files", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") != "1" {
			files = nil
		}
		answer(http.StatusOK, files)(w, r)
	})
	return newHost(t, mux)
}

func TestPRFiles_GivesEachFileItsOwnPatchInGitHubsWords(t *testing.T) {
	c := diffHost(t, pullDiffText,
		map[string]any{"filename": "Dockerfile", "status": "changed", "additions": 1, "deletions": 1},
		map[string]any{"filename": "new name.txt", "previous_filename": "old name.txt", "status": "renamed"},
		map[string]any{"filename": "café.md", "status": "deleted"}, map[string]any{"filename": "logo.png", "status": "added"})
	files, more, err := c.PRFiles(t.Context(), owner, "widgets", 1)
	require.NoError(t, err)
	assert.False(t, more)
	assert.Equal(t, []gitprovider.PRFile{
		{Path: "Dockerfile", Status: "modified", Additions: 1, Deletions: 1, Patch: "@@ -1,2 +1,2 @@\n FROM nginx:alpine\n--- a comment, not a header\n+diff --git a/x b/x"},
		{Path: "new name.txt", PreviousPath: "old name.txt", Status: "renamed", Patch: "@@ -1 +1 @@\n-a\n+b"},
		{Path: "café.md", Status: "removed", Patch: "@@ -1 +0,0 @@\n-gone"},
		{Path: "logo.png", Status: "added"},
	}, files)

	_, _, err = c.PRFiles(t.Context(), "acme", "widgets", 1)
	require.Error(t, err, "a GitHub repository is not read here")
}

func TestPRFiles_ADiffPastTheLimitSaysWhichFilesItLeftOut(t *testing.T) {
	big := "diff --git a/big b/big\n--- a/big\n+++ b/big\n@@ -0,0 +1 @@\n+" + strings.Repeat("x", maxDiff) + "\n"
	c := diffHost(t, pullDiffText+big, map[string]any{"filename": "Dockerfile", "status": "changed"}, map[string]any{"filename": "big", "status": "added"})
	files, more, err := c.PRFiles(t.Context(), owner, "widgets", 1)
	require.NoError(t, err)
	assert.True(t, more)
	assert.False(t, files[0].Cut)
	assert.NotEmpty(t, files[0].Patch)
	assert.True(t, files[1].Cut)
	assert.Empty(t, files[1].Patch)
}

// An author picks the names in a pull request, so one these hosts can't list must not leave a change unseen.
func TestPRFiles_AChangeTheHostCantNameMarksTheDiffCut(t *testing.T) {
	const listed = "diff --git a/a.txt b/a.txt\n--- a/a.txt\n+++ b/a.txt\n@@ -1 +1 @@\n-a\n+b\n"
	const unnamed = "diff --git \"a/ev\\377il.sh\" \"b/ev\\377il.sh\"\n--- /dev/null\n+++ \"b/ev\\377il.sh\"\n@@ -0,0 +1 @@\n+x\n"
	const unnamedBinary = "diff --git \"a/ev\\377il.bin\" \"b/ev\\377il.bin\"\nBinary files /dev/null and \"b/ev\\377il.bin\" differ\n"
	a := map[string]any{"filename": "a.txt", "status": "changed", "additions": 1, "deletions": 1}
	garbled := map[string]any{"filename": "ev\ufffdil.sh", "status": "added", "additions": 1}

	_, cut, err := diffHost(t, listed, a).PRFiles(t.Context(), owner, "widgets", 1)
	require.NoError(t, err)
	assert.False(t, cut)
	for name, text := range map[string]string{"left out": listed + unnamed, "left out, without lines": listed + unnamedBinary} {
		_, cut, err = diffHost(t, text, a).PRFiles(t.Context(), owner, "widgets", 1)
		require.NoError(t, err)
		assert.True(t, cut, name)
	}
	files, cut, err := diffHost(t, listed+unnamed, a, garbled).PRFiles(t.Context(), owner, "widgets", 1)
	require.NoError(t, err)
	assert.True(t, cut)
	assert.False(t, files[0].Cut)
	assert.True(t, files[1].Cut, "listed with a line added, which no patch shows")

	// The garbled name is the name of a harmless file as well, whose patch both rows find.
	const twin = "diff --git \"a/ev\\357\\277\\275il.sh\" \"b/ev\\357\\277\\275il.sh\"\n--- /dev/null\n+++ \"b/ev\\357\\277\\275il.sh\"\n@@ -0,0 +1 @@\n+harmless\n"
	files, cut, err = diffHost(t, unnamed+twin, garbled, garbled).PRFiles(t.Context(), owner, "widgets", 1)
	require.NoError(t, err)
	assert.True(t, cut)
	for _, f := range files {
		assert.Equal(t, "@@ -0,0 +1 @@\n+harmless", f.Patch)
		assert.True(t, f.Cut)
	}
}

func TestPRFiles_ALinkReplacedByAFileShowsBothHalves(t *testing.T) {
	const text = "diff --git a/run b/run\ndeleted file mode 120000\n--- a/run\n+++ /dev/null\n@@ -1 +0,0 @@\n-target\n" +
		"diff --git a/run b/run\nnew file mode 100755\n--- /dev/null\n+++ b/run\n@@ -0,0 +1 @@\n+echo hi\n"
	files, cut, err := diffHost(t, text, map[string]any{"filename": "run", "status": "changed", "additions": 1, "deletions": 1}).PRFiles(t.Context(), owner, "widgets", 1)
	require.NoError(t, err)
	assert.False(t, cut)
	assert.Equal(t, "@@ -1 +0,0 @@\n-target\n@@ -0,0 +1 @@\n+echo hi", files[0].Patch)

	// Listed as its two halves, it makes no room for a file the host left out.
	const unlisted = "diff --git \"a/ev\\377il.bin\" \"b/ev\\377il.bin\"\nBinary files /dev/null and \"b/ev\\377il.bin\" differ\n"
	files, cut, err = diffHost(t, text+unlisted, map[string]any{"filename": "run", "status": "deleted", "deletions": 1}, map[string]any{"filename": "run", "status": "added", "additions": 1}).
		PRFiles(t.Context(), owner, "widgets", 1)
	require.NoError(t, err)
	assert.True(t, cut)
	assert.True(t, files[0].Cut && files[1].Cut)
}
