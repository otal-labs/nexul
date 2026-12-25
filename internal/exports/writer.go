package exports

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/jsonx"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/version"
)

// Format names the zip's layout in its manifest; a reader checks it before anything else.
const Format = "nexul.project-export"

// FormatVersion changes only when a line's existing fields change meaning; a new field keeps it.
const FormatVersion = 1

// attachmentsRead is the permission the files in an export take, beside the tickets and docs they hang on.
const attachmentsRead permissions.Action = "attachments:read"

// manifest is the zip's manifest.json: what it is, who wrote it from where, and what it holds.
type manifest struct {
	Format       string    `json:"format"`
	Version      int       `json:"version"`
	NexulVersion string    `json:"nexul_version"`
	ExportedAt   time.Time `json:"exported_at"`
	ExportedBy   string    `json:"exported_by"`
	Workspace    string    `json:"workspace"`
	Project      struct {
		ID     string `json:"id"`
		Name   string `json:"name"`
		Prefix string `json:"prefix"`
	} `json:"project"`
	Counts Counts `json:"counts"`
	// Files is false when the person exporting could not read attachments, so none were written.
	Files bool `json:"files"`
}

// archive is one zip being written: binary entries go straight in, and the three NDJSON streams wait in temporary
// files, since a zip takes one entry at a time.
type archive struct {
	s      *Service
	zip    *zip.Writer
	lines  map[string]*os.File
	counts Counts
	files  bool
}

var streams = []string{"tickets.ndjson", "comments.ndjson", "docs.ndjson"}

// writeZip writes e's project into the file at part, reading as e's creator, and returns what it holds.
func (s *Service) writeZip(ctx context.Context, e *Export, part string) (Counts, int64, error) {
	p, err := s.read.Project(ctx, e.ProjectID)
	if err != nil {
		return Counts{}, 0, err
	}
	if err := s.allowed(ctx, p); err != nil {
		return Counts{}, 0, err
	}
	reach, err := s.gate.DocsWith(ctx, e.CreatedBy, p.ID, permissions.DocsRead)
	if err != nil {
		return Counts{}, 0, err
	}
	if err := s.roomToWrite(); err != nil {
		return Counts{}, 0, err
	}
	files := s.gate.RequireProject(ctx, p.ID, attachmentsRead)
	if files != nil && !permissions.Refused(files) {
		return Counts{}, 0, files
	}
	f, err := os.OpenFile(part, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return Counts{}, 0, fmt.Errorf("create export file: %w", err)
	}
	defer func() { _ = f.Close() }() //nolint:errcheck // the Sync below already reports whether the bytes reached the disk
	a := &archive{s: s, zip: zip.NewWriter(f), lines: map[string]*os.File{}, files: files == nil}
	defer a.dropLines()
	for _, name := range streams {
		tmp, err := os.CreateTemp(s.dir, e.ID+".*.part")
		if err != nil {
			return Counts{}, 0, fmt.Errorf("create %s: %w", name, err)
		}
		a.lines[name] = tmp
	}
	if err := a.tickets(ctx, p.ID); err != nil {
		return Counts{}, 0, err
	}
	if err := a.docs(ctx, p.ID, reach); err != nil {
		return Counts{}, 0, err
	}
	if err := a.finish(e, p); err != nil {
		return Counts{}, 0, err
	}
	if err := f.Sync(); err != nil {
		return Counts{}, 0, fmt.Errorf("sync export file: %w", err)
	}
	info, err := f.Stat()
	if err != nil {
		return Counts{}, 0, fmt.Errorf("stat export file: %w", err)
	}
	return a.counts, info.Size(), nil
}

// tickets writes the project's tickets page by page, each page's comments and files with it.
func (a *archive) tickets(ctx context.Context, projectID string) error {
	after := Cursor{}
	for {
		page, next, err := a.s.read.Tickets(ctx, projectID, after, a.s.pageSize)
		if err != nil {
			return fmt.Errorf("read tickets: %w", err)
		}
		if len(page) == 0 {
			return nil
		}
		ticketIDs, threads, ticketOf := make([]string, 0, len(page)), make([]string, 0, len(page)), map[string]string{}
		for _, t := range page {
			ticketIDs = append(ticketIDs, t.SourceID)
			if t.Conversation != "" {
				threads = append(threads, t.Conversation)
				ticketOf[t.Conversation] = t.SourceID
			}
		}
		files, err := a.attachments(ctx, ticketIDs, nil, threads)
		if err != nil {
			return err
		}
		for _, t := range page {
			t.Files = append(files[t.SourceID], files[t.Conversation]...)
			if err := a.line("tickets.ndjson", t); err != nil {
				return err
			}
			a.counts.Tickets++
		}
		if err := a.comments(ctx, threads, ticketOf); err != nil {
			return err
		}
		if len(page) < a.s.pageSize {
			return nil
		}
		after = next
	}
}

func (a *archive) comments(ctx context.Context, threads []string, ticketOf map[string]string) error {
	if len(threads) == 0 {
		return nil
	}
	after := Cursor{}
	for {
		page, next, err := a.s.read.Comments(ctx, threads, after, a.s.pageSize)
		if err != nil {
			return fmt.Errorf("read comments: %w", err)
		}
		for _, c := range page {
			c.TicketSourceID = ticketOf[c.Conversation]
			if err := a.line("comments.ndjson", c); err != nil {
				return err
			}
			a.counts.Comments++
		}
		if len(page) < a.s.pageSize {
			return nil
		}
		after = next
	}
}

// docs writes each live doc the reader may read as markdown under its folder path, and its line in docs.ndjson.
func (a *archive) docs(ctx context.Context, projectID string, reach permissions.DocReach) error {
	folders, err := a.s.read.Folders(ctx, projectID)
	if err != nil {
		return fmt.Errorf("read doc folders: %w", err)
	}
	paths := folderPaths(folders)
	after := Cursor{}
	for {
		page, next, err := a.s.read.Docs(ctx, projectID, reach, after, a.s.pageSize)
		if err != nil {
			return fmt.Errorf("read docs: %w", err)
		}
		docIDs := make([]string, 0, len(page))
		for _, d := range page {
			docIDs = append(docIDs, d.SourceID)
		}
		files, err := a.attachments(ctx, nil, docIDs, nil)
		if err != nil {
			return err
		}
		for _, d := range page {
			d.Folder = paths[d.FolderID]
			d.Path = path.Join("docs", d.Folder, safeName(d.Title)+" "+tail(d.SourceID)+".md")
			d.Files = files[d.SourceID]
			if err := a.entry(d.Path, strings.NewReader(d.Body)); err != nil {
				return err
			}
			if err := a.line("docs.ndjson", d); err != nil {
				return err
			}
			a.counts.Docs++
		}
		if len(page) < a.s.pageSize {
			return nil
		}
		after = next
	}
}

// attachments writes the files on the records named, one file's bytes in memory at a time, and returns them by the
// record they are on; without attachments:read it writes none.
func (a *archive) attachments(ctx context.Context, ticketIDs, docIDs, threads []string) (map[string][]File, error) {
	out := map[string][]File{}
	if !a.files || len(ticketIDs)+len(docIDs)+len(threads) == 0 {
		return out, nil
	}
	list, err := a.s.read.Files(ctx, ticketIDs, docIDs, threads)
	if err != nil {
		return nil, fmt.Errorf("list files: %w", err)
	}
	for _, f := range list {
		data, err := a.s.read.FileData(ctx, f.ID)
		// Deleted since the list was read, it is no more part of the project than one deleted a moment earlier.
		if errors.Is(err, apperrs.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("read file %s: %w", f.ID, err)
		}
		f.Path = path.Join("files", f.ID, safeName(f.Name))
		if err := a.entry(f.Path, bytes.NewReader(data)); err != nil {
			return nil, err
		}
		a.counts.Files++
		out[f.Owner] = append(out[f.Owner], f)
	}
	return out, nil
}

func (a *archive) line(stream string, v any) error {
	b, err := jsonx.Marshal(v)
	if err != nil {
		return fmt.Errorf("encode %s line: %w", stream, err)
	}
	if _, err := a.lines[stream].Write(append(b, '\n')); err != nil {
		return fmt.Errorf("write %s: %w", stream, err)
	}
	return nil
}

func (a *archive) entry(name string, r io.Reader) error {
	w, err := a.zip.Create(name)
	if err != nil {
		return fmt.Errorf("add %s: %w", name, err)
	}
	if _, err := io.Copy(w, r); err != nil {
		return fmt.Errorf("write %s: %w", name, err)
	}
	return nil
}

// finish copies the NDJSON streams into the zip, then the manifest, and closes it.
func (a *archive) finish(e *Export, p Project) error {
	for _, name := range streams {
		tmp := a.lines[name]
		if _, err := tmp.Seek(0, io.SeekStart); err != nil {
			return fmt.Errorf("rewind %s: %w", name, err)
		}
		if err := a.entry(name, tmp); err != nil {
			return err
		}
	}
	m := manifest{
		Format: Format, Version: FormatVersion, NexulVersion: version.Version, ExportedAt: a.s.now().UTC(),
		ExportedBy: e.CreatedBy, Workspace: p.WorkspaceName, Counts: a.counts, Files: a.files,
	}
	m.Project.ID, m.Project.Name, m.Project.Prefix = p.ID, p.Name, p.Prefix
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return fmt.Errorf("encode manifest: %w", err)
	}
	if err := a.entry("manifest.json", strings.NewReader(string(b))); err != nil {
		return err
	}
	if err := a.zip.Close(); err != nil {
		return fmt.Errorf("close export zip: %w", err)
	}
	return nil
}

func (a *archive) dropLines() {
	for _, tmp := range a.lines {
		_ = tmp.Close() //nolint:errcheck // scratch files removed right after; their lines are already in the archive or not needed
		removeQuietly(tmp.Name())
	}
}

// folderPaths is each folder's path from the project's root, by id.
func folderPaths(folders []Folder) map[string]string {
	byID := make(map[string]Folder, len(folders))
	for _, f := range folders {
		byID[f.ID] = f
	}
	out := make(map[string]string, len(folders))
	for _, f := range folders {
		parts := []string{}
		// The depth cap stops a corrupt parent loop from spinning.
		for at, depth := f, 0; depth < 32; depth++ {
			parts = append([]string{safeName(at.Name)}, parts...)
			parent, ok := byID[at.ParentID]
			if !ok {
				break
			}
			at = parent
		}
		out[f.ID] = path.Join(parts...)
	}
	return out
}

// maxNameBytes leaves room under the common 255-byte file name limit for a doc's id tail and extension.
const maxNameBytes = 200

// safeName is name as one path segment every file system takes: no separators, control characters or dots alone.
func safeName(name string) string {
	clean := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || strings.ContainsRune(`/\:*?"<>|`, r) {
			return '-'
		}
		return r
	}, name)
	clean = strings.Trim(strings.TrimSpace(clean), ".")
	if len(clean) > maxNameBytes {
		cut := maxNameBytes
		for cut > 0 && !utf8.RuneStart(clean[cut]) {
			cut--
		}
		clean = strings.TrimSpace(clean[:cut])
	}
	if clean == "" {
		return "untitled"
	}
	return clean
}

// tail is the end of an id, enough to tell two docs of one title apart in a file name.
func tail(id string) string {
	if len(id) <= 8 {
		return id
	}
	return id[len(id)-8:]
}
