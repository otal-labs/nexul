// Package mirrortest reads client-core/testdata/mirrored.json: answers a Go function and the client's copy of it must
// both give. The web's tests read the same file.
package mirrortest

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// Answer is one input and what both sides make of it: a body for snippets and titles, a text for slugs.
type Answer struct {
	Name string `json:"name"`
	Body string `json:"body"`
	Text string `json:"text"`
	Want string `json:"want"`
}

// EditorSize is a markdown body and how many bytes it takes once the web editor saves it.
type EditorSize struct {
	Name string `json:"name"`
	Body string `json:"body"`
	Size int    `json:"size"`
}

// MessageAuthor is who posted a message and how it arrived, and whether that means no member wrote it.
type MessageAuthor struct {
	AuthorKind string `json:"author_kind"`
	Via        string `json:"via"`
	Stranger   bool   `json:"stranger"`
}

// Cases are the shared answers, by what they are answers to.
type Cases struct {
	Snippets       []Answer        `json:"snippets"`
	Slugs          []Answer        `json:"slugs"`
	WorkspaceSlugs []Answer        `json:"workspaceSlugs"`
	MessageTitles  []Answer        `json:"messageTitles"`
	ReservedSlugs  []string        `json:"reservedSlugs"`
	MessageAuthors []MessageAuthor `json:"messageAuthors"`
	EditorSizes    []EditorSize    `json:"editorSizes"`
}

// Load reads the shared answers.
func Load(t testing.TB) Cases {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(Testdata(t), "mirrored.json"))
	require.NoError(t, err)
	var c Cases
	require.NoError(t, json.Unmarshal(raw, &c))
	return c
}

// Testdata is client-core's testdata folder, which both languages' tests read.
func Testdata(t testing.TB) string {
	t.Helper()
	dir, err := os.Getwd()
	require.NoError(t, err)
	// The test runs in its package's folder, somewhere under the module's root.
	for ; ; dir = filepath.Dir(dir) {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return filepath.Join(dir, "client-core", "testdata")
		}
		require.NotEqual(t, dir, filepath.Dir(dir), "no go.mod above the test")
	}
}
