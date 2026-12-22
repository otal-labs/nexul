package gitprovider

import (
	"context"
	"fmt"
	"strings"

	apperrors "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/repohost"
)

// PRFile is one file a pull request changes. Everything in it is its author's text: shown as text, never run or rendered.
type PRFile struct {
	Path string `json:"path"`
	// PreviousPath is where a renamed file was.
	PreviousPath string `json:"previous_path,omitempty"`
	Status       string `json:"status"`
	Additions    int    `json:"additions"`
	Deletions    int    `json:"deletions"`
	// Patch is the file's unified diff, empty for a binary file and for one its git host gives no diff of.
	Patch string `json:"patch"`
	// Cut marks a patch shortened, or left out, to keep the answer within its bounds or because no patch carries the file's name.
	Cut bool `json:"cut,omitempty"`
}

// PRDiff is what a pull request changes at its head commit.
type PRDiff struct {
	HeadSHA string   `json:"head_sha"`
	Files   []PRFile `json:"files"`
	// Cut marks a diff with a shortened patch, more files than MaxDiffFiles, or a change under a name the host couldn't list.
	Cut bool `json:"cut,omitempty"`
}

// PRFilesReader is a GitProvider that can read a pull request's changed files, at most MaxDiffFiles of them and whether
// there are more.
type PRFilesReader interface {
	PRFiles(ctx context.Context, owner, name string, number int) (files []PRFile, more bool, err error)
}

// DiffBounds is how much of a diff an answer carries, in bytes of patch.
type DiffBounds struct{ File, Total int }

// MaxDiffFiles is how many of a pull request's files a diff holds.
const MaxDiffFiles = 300

// PageDiff is what the browser draws; AgentDiff what one tool answer may take of an agent's context.
var (
	PageDiff  = DiffBounds{File: 200 << 10, Total: 1 << 20}
	AgentDiff = DiffBounds{File: 64 << 10, Total: 64 << 10}
)

// AllFiles asks GetPRDiff for every changed file rather than one.
const AllFiles = "all"

// GetPRDiff reads a pull request's diff from its git host, every file with AllFiles or the one at path, within bounds. It
// takes repos:code beside the pull request's own read, since it is the source code itself.
func GetPRDiff(ctx context.Context, g Gate, p GitProvider, owner, name string, number int, path string, bounds DiffBounds) (*PRDiff, error) {
	if err := repohost.Validate(owner, name); err != nil {
		return nil, err
	}
	if err := requireAction(ctx, g, owner, name, permissions.ReposCode); err != nil {
		return nil, err
	}
	// The head is read first, so a push in between makes a comment read as made on an older commit, never on a newer one.
	pr, err := GetPR(ctx, g, p, owner, name, number)
	if err != nil {
		return nil, err
	}
	reader, ok := p.(PRFilesReader)
	if !ok {
		return nil, fmt.Errorf("%w: %s/%s's git host cannot show a pull request's diff", apperrors.ErrInvalid, owner, name)
	}
	files, more, err := reader.PRFiles(ctx, owner, name, number)
	if err != nil {
		return nil, err
	}
	d := &PRDiff{HeadSHA: pr.HeadSHA, Files: make([]PRFile, 0, len(files)), Cut: more}
	left := bounds.Total
	for _, f := range files {
		if path != AllFiles && f.Path != path {
			continue
		}
		whole := len(f.Patch)
		f.Patch = cutLines(f.Patch, min(bounds.File, left))
		left -= len(f.Patch)
		f.Cut = f.Cut || len(f.Patch) < whole
		d.Cut = d.Cut || f.Cut
		d.Files = append(d.Files, f)
	}
	if path != AllFiles && len(d.Files) == 0 {
		return nil, fmt.Errorf("%w: pull request %s/%s#%d changes no file %q", apperrors.ErrNotFound, owner, name, number, path)
	}
	return d, nil
}

// cutLines keeps the whole lines of s that fit in most bytes: a piece of a line would read as code the file does not hold.
func cutLines(s string, most int) string {
	if len(s) <= most {
		return s
	}
	return s[:max(strings.LastIndexByte(s[:most], '\n'), 0)]
}
