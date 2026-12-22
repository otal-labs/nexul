package gitea

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/otal-labs/nexul/internal/gitprovider"
)

var _ gitprovider.PRFilesReader = (*Client)(nil)

type apiFile struct {
	Filename         string `json:"filename"`
	PreviousFilename string `json:"previous_filename"`
	Status           string `json:"status"`
	Additions        int    `json:"additions"`
	Deletions        int    `json:"deletions"`
}

// fileStatus is GitHub's word for what these hosts call a file's change.
var fileStatus = map[string]string{"changed": "modified", "deleted": "removed"}

// maxDiff bounds what is read of a pull request's diff; the files past it show without theirs.
const maxDiff = 8 << 20

// PRFiles implements gitprovider.PRFilesReader: the host lists the files, and their patches are in its one diff.
func (c *Client) PRFiles(ctx context.Context, owner, name string, number int) ([]gitprovider.PRFile, bool, error) {
	var out []gitprovider.PRFile
	for page := 1; len(out) <= gitprovider.MaxDiffFiles; page++ {
		var files []apiFile
		if err := c.repo(ctx, http.MethodGet, owner, name, "/pulls/"+strconv.Itoa(number)+"/files", paged(page), nil, &files); err != nil {
			return nil, false, err
		}
		if len(files) == 0 {
			break
		}
		for _, f := range files {
			out = append(out, gitprovider.PRFile{
				Path: f.Filename, PreviousPath: f.PreviousFilename, Status: cmp.Or(fileStatus[f.Status], f.Status), Additions: f.Additions, Deletions: f.Deletions,
			})
		}
	}
	more := len(out) > gitprovider.MaxDiffFiles
	out = out[:min(len(out), gitprovider.MaxDiffFiles)]
	text, cut, err := c.pullDiff(ctx, owner, name, number)
	if err != nil {
		return nil, false, err
	}
	patches, changed := splitDiff(text)
	rows := map[string]int{}
	for _, f := range out {
		rows[f.Path]++
	}
	// These hosts leave a name that isn't UTF-8 out of their list or garble it, so its patch has no file to show with.
	hidden := changed > len(rows)
	for path := range patches {
		hidden = hidden || rows[path] == 0
	}
	for i := range out {
		f := &out[i]
		patch, found := patches[f.Path]
		f.Patch = patch
		// A file the read stopped before is cut, and so is one with changed lines the diff doesn't show under its name. Two
		// under one name may be another file garbled into it, and nothing says whose the patch is.
		f.Cut = rows[f.Path] > 1 || (!found && (cut || f.Additions+f.Deletions > 0))
	}
	return out, more || cut || hidden, nil
}

// pullDiff reads a pull request's unified diff, whole files of it when it is longer than maxDiff.
func (c *Client) pullDiff(ctx context.Context, owner, name string, number int) (string, bool, error) {
	base, err := c.repoPath(owner, name)
	if err != nil {
		return "", false, err
	}
	resp, err := c.send(ctx, http.MethodGet, base+"/pulls/"+strconv.Itoa(number)+".diff", nil, nil)
	if err != nil {
		return "", false, fmt.Errorf("%s/%s#%d: %w", owner, name, number, err)
	}
	defer func() { _ = resp.Body.Close() }() //nolint:errcheck // the body was read or is not needed
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxDiff+1))
	if err != nil {
		return "", false, c.unanswered(err)
	}
	if len(body) <= maxDiff {
		return string(body), false, nil
	}
	text := string(body[:maxDiff])
	return text[:max(strings.LastIndex(text, "\n"+diffHeader), 0)], true, nil
}

const diffHeader = "diff --git "

// splitDiff is each file's hunks by the path the file has after the change, or had when it is removed, and how many files
// the diff changes, those without hunks included. A line of a file starts with a sign inside a hunk, so only a header
// starts with diffHeader. A link replaced by a file is two blocks under one header, a removal and an addition.
func splitDiff(text string) (patches map[string]string, files int) {
	patches, headers := map[string]string{}, map[string]bool{}
	for part := range strings.SplitSeq("\n"+text, "\n"+diffHeader) {
		if part == "" {
			continue
		}
		header, _, _ := strings.Cut(part, "\n")
		headers[header] = true
		head, hunks, ok := strings.Cut(part, "\n@@ ")
		if !ok {
			continue
		}
		var before, after string
		for line := range strings.SplitSeq(head, "\n") {
			if p, ok := strings.CutPrefix(line, "--- "); ok {
				before = diffPath(p, "a/")
			}
			if p, ok := strings.CutPrefix(line, "+++ "); ok {
				after = diffPath(p, "b/")
			}
		}
		// A path that can't be read keeps its patch under the header, which no file is called.
		path := cmp.Or(after, before, diffHeader+header)
		patch := strings.TrimSuffix("@@ "+hunks, "\n")
		if first, ok := patches[path]; ok {
			patch = first + "\n" + patch
		}
		patches[path] = patch
	}
	return patches, len(headers)
}

// diffPath reads a path as git writes it: quoted when it holds other than plain characters, with a tab after one that has
// a space; "" for /dev/null.
func diffPath(raw, side string) string {
	raw = strings.TrimSuffix(raw, "\t")
	if strings.HasPrefix(raw, `"`) {
		if plain, err := strconv.Unquote(raw); err == nil {
			raw = plain
		}
	}
	path, ok := strings.CutPrefix(raw, side)
	if !ok {
		return ""
	}
	return path
}
