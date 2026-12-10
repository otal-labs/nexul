package docs

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/docs/richtext"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// MirrorBranch is the one branch the mirror writes; it is Nexul's, and every push replaces it (ADR 0301).
const MirrorBranch = "nexul/docs"

// Mirror writes a project's docs as markdown files under Path in Repository, on MirrorBranch (ADR 0301).
type Mirror struct {
	ProjectID  string `json:"project_id"`
	Repository string `json:"repository"`
	Path       string `json:"path"`
	Branch     string `json:"branch"`
	Enabled    bool   `json:"enabled"`
	// PushedAt is the last push that landed, nil before one; PushedDocs is how many docs it held.
	PushedAt   *time.Time `json:"pushed_at"`
	PushedDocs int        `json:"pushed_docs"`
	// Error is why the last try failed, empty once one lands.
	Error     string    `json:"error"`
	UpdatedBy string    `json:"updated_by"`
	UpdatedAt time.Time `json:"updated_at"`
	// TriedHash is the file set last tried, so a pass with nothing new pushes nothing.
	TriedHash string `json:"-"`
}

// MirrorStore keeps each project's docs mirror.
type MirrorStore interface {
	GetMirror(ctx context.Context, projectID string) (*Mirror, error)
	EnabledMirrors(ctx context.Context) ([]*Mirror, error)
	SaveMirror(ctx context.Context, m *Mirror) error
	RequestMirrorPush(ctx context.Context, projectID string) error
	RecordMirrorTry(ctx context.Context, m *Mirror) error
	DeleteMirror(ctx context.Context, projectID string) error
	// MirrorDocs is the project's live, unarchived docs with their bodies.
	MirrorDocs(ctx context.Context, projectID string) ([]*Doc, error)
}

// MirrorTargets is what the mirror reads from other domains, adapted in server/cmd (ADR 0017).
type MirrorTargets interface {
	// Repositories is the project's attached repositories as owner/name.
	Repositories(ctx context.Context, projectID string) ([]string, error)
	// DocReaders is every member who may read docs in the project; an error when there are too many to check.
	DocReaders(ctx context.Context, projectID string) ([]string, error)
}

// MirrorPusher replaces dir's contents on MirrorBranch of repository with files, keyed by path under dir.
type MirrorPusher interface {
	Push(ctx context.Context, repository, dir string, files map[string][]byte) error
	// Check reports whether Nexul may push to repository, before the mirror is switched on.
	Check(ctx context.Context, repository string) error
}

// SetMirror wires the docs mirror; without it every mirror call answers that mirroring is not available.
func (s *Service) SetMirror(store MirrorStore, targets MirrorTargets, pusher MirrorPusher) {
	s.mirrors, s.mirrorTargets, s.pusher = store, targets, pusher
}

var mirrorPathPart = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// cleanMirrorPath is a relative folder of plain names, never the repository root or anything inside .git.
func cleanMirrorPath(p string) (string, error) {
	p = strings.Trim(strings.TrimSpace(p), "/")
	bad := fmt.Errorf("%w: path must be a folder in the repository such as docs/specs, not its root or a folder starting with a dot", apperrs.ErrInvalid)
	if p == "" || len(p) > 200 {
		return "", bad
	}
	for part := range strings.SplitSeq(p, "/") {
		// A dot folder (.git, .github) holds what a branch must never replace: workflows, hooks, settings.
		if !mirrorPathPart.MatchString(part) || strings.HasPrefix(part, ".") {
			return "", bad
		}
	}
	return p, nil
}

// GetMirror is the project's docs mirror for a docs reader, nil when it has none.
func (s *Service) GetMirror(ctx context.Context, projectID string) (*Mirror, error) {
	if s.mirrors == nil {
		return nil, nil
	}
	if err := s.requireProject(ctx, projectID, permissions.DocsRead); err != nil {
		return nil, err
	}
	m, err := s.mirrors.GetMirror(ctx, projectID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return nil, nil
	}
	return m, err
}

// requireMirrorOwner is a person in their own browser session holding docs:publish: the mirror sends docs out of the
// instance, which no token, agent or view-as may switch on.
func (s *Service) requireMirrorOwner(ctx context.Context, projectID string) error {
	if s.mirrors == nil {
		return fmt.Errorf("%w: docs mirroring is not available", apperrs.ErrInvalid)
	}
	if !ownSession(ctx) {
		return fmt.Errorf("%w: set up the docs mirror in the web app, signed in as yourself; a token, an agent's sign-in or viewing as someone can't", apperrs.ErrForbidden)
	}
	return s.requireProject(ctx, projectID, permissions.DocsPublish)
}

// SaveMirror sets where the project's docs go and whether they go; any change pushes on the next pass.
func (s *Service) SaveMirror(ctx context.Context, projectID, repository, dir string, enabled bool) (*Mirror, error) {
	if err := s.requireMirrorOwner(ctx, projectID); err != nil {
		return nil, err
	}
	dir, err := cleanMirrorPath(dir)
	if err != nil {
		return nil, err
	}
	repos, err := s.mirrorTargets.Repositories(ctx, projectID)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(repos, repository) {
		return nil, fmt.Errorf("%w: repository must be one attached to this project", apperrs.ErrInvalid)
	}
	if enabled {
		if err := s.pusher.Check(ctx, repository); err != nil {
			return nil, fmt.Errorf("%w: Nexul can't push to %s: give the App Contents: Read and write, then approve it on the installation", apperrs.ErrInvalid, repository)
		}
	}
	m := &Mirror{ProjectID: projectID, Repository: repository, Path: dir, Branch: MirrorBranch, Enabled: enabled, UpdatedBy: actorID(ctx), UpdatedAt: s.now().UTC()}
	if err := s.mirrors.SaveMirror(ctx, m); err != nil {
		return nil, err
	}
	return s.mirrors.GetMirror(ctx, projectID)
}

// SyncMirror asks for a push now, even when nothing changed since the last one.
func (s *Service) SyncMirror(ctx context.Context, projectID string) (*Mirror, error) {
	if err := s.requireMirrorOwner(ctx, projectID); err != nil {
		return nil, err
	}
	m, err := s.mirrors.GetMirror(ctx, projectID)
	if err != nil {
		return nil, err
	}
	if !m.Enabled {
		return nil, fmt.Errorf("%w: turn the docs mirror on first", apperrs.ErrInvalid)
	}
	if err := s.mirrors.RequestMirrorPush(ctx, projectID); err != nil {
		return nil, err
	}
	return m, nil
}

// DeleteMirror stops mirroring the project; the files already pushed stay in the repository.
func (s *Service) DeleteMirror(ctx context.Context, projectID string) error {
	if err := s.requireMirrorOwner(ctx, projectID); err != nil {
		return err
	}
	return s.mirrors.DeleteMirror(ctx, projectID)
}

// RunMirrorLoop pushes each enabled mirror whose files changed, after every commit that wake names.
func (s *Service) RunMirrorLoop(ctx context.Context, wake func() <-chan struct{}, logger *slog.Logger) {
	for {
		committed := wake()
		if err := s.MirrorPass(ctx); err != nil {
			logger.Error("mirror docs", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-committed:
		}
	}
}

// MirrorPass tries every enabled mirror once; a mirror's own failure is kept on its row, not returned.
// ponytail: rebuilds every enabled mirror's file set per commit to the docs tables; key passes by project if many mirror.
func (s *Service) MirrorPass(ctx context.Context) error {
	if s.mirrors == nil {
		return nil
	}
	ms, err := s.mirrors.EnabledMirrors(ctx)
	if err != nil {
		return err
	}
	for _, m := range ms {
		s.mirrorOne(ctx, m)
	}
	return nil
}

func (s *Service) mirrorOne(ctx context.Context, m *Mirror) {
	files, err := s.mirrorFiles(ctx, m)
	if err != nil {
		s.recordTry(ctx, m, m.TriedHash, 0, err)
		return
	}
	hash := filesHash(m, files)
	if hash == m.TriedHash {
		return
	}
	s.recordTry(ctx, m, hash, len(files), s.pusher.Push(ctx, m.Repository, m.Path, files))
}

// recordTry writes only a changed outcome, as the write wakes the loop again.
func (s *Service) recordTry(ctx context.Context, m *Mirror, hash string, n int, err error) {
	msg := ""
	if err != nil {
		msg = err.Error()
	}
	if hash == m.TriedHash && msg == m.Error {
		return
	}
	m.TriedHash, m.Error = hash, msg
	if err == nil {
		at := s.now().UTC()
		m.PushedAt, m.PushedDocs = &at, n
	}
	if werr := s.mirrors.RecordMirrorTry(ctx, m); werr != nil {
		slog.Default().Error("record docs mirror try", "project_id", m.ProjectID, "error", werr)
	}
}

// mirrorFiles is the doc files every docs reader of the project may open: a doc under a deny, in the trash or
// archived stays out, and a proposed change stays out as it is not the doc's body.
func (s *Service) mirrorFiles(ctx context.Context, m *Mirror) (map[string][]byte, error) {
	ds, err := s.mirrors.MirrorDocs(ctx, m.ProjectID)
	if err != nil {
		return nil, err
	}
	readers, err := s.mirrorTargets.DocReaders(ctx, m.ProjectID)
	if err != nil {
		return nil, err
	}
	if len(readers) == 0 {
		return nil, fmt.Errorf("%w: nobody reads this project's docs, so none are mirrored", apperrs.ErrInvalid)
	}
	ids := make([]string, len(ds))
	for i, d := range ds {
		ids[i] = d.ID
	}
	all := map[string]bool{}
	for _, id := range ids {
		all[id] = true
	}
	for _, u := range readers {
		can := s.access.CanDocs(ctx, u, m.ProjectID, ids, permissions.DocsRead)
		for id := range all {
			if !can[id] {
				delete(all, id)
			}
		}
	}
	files := map[string][]byte{}
	for _, d := range ds {
		if !all[d.ID] {
			continue
		}
		f, err := mirrorFile(d)
		if err != nil {
			return nil, err
		}
		files[mirrorFileName(d)] = f
	}
	return files, nil
}

var slugJunk = regexp.MustCompile(`[^a-z0-9]+`)

// mirrorFileName keeps a readable title and the id's tail, so two docs of one title never share a file.
func mirrorFileName(d *Doc) string {
	slug := strings.Trim(slugJunk.ReplaceAllString(strings.ToLower(d.Title), "-"), "-")
	if len(slug) > 60 {
		slug = strings.TrimRight(slug[:60], "-")
	}
	tail := d.ID[max(0, len(d.ID)-8):]
	if slug == "" {
		return tail + ".md"
	}
	return slug + "-" + tail + ".md"
}

func mirrorFile(d *Doc) ([]byte, error) {
	md, err := richtext.ToMarkdown(d.Body)
	if err != nil {
		return nil, fmt.Errorf("render doc %s: %w", d.ID, err)
	}
	var b bytes.Buffer
	fmt.Fprintf(&b, "---\nnexul_doc_id: %s\ntitle: %s\nversion: %d\n---\n\n", strconv.Quote(d.ID), strconv.Quote(d.Title), d.Version)
	b.WriteString("<!-- Written by Nexul from the doc; edit it in Nexul, as the next push replaces this file. -->\n\n")
	b.WriteString(md)
	if !strings.HasSuffix(md, "\n") {
		b.WriteString("\n")
	}
	return b.Bytes(), nil
}

func filesHash(m *Mirror, files map[string][]byte) string {
	h := sha256.New()
	_, _ = fmt.Fprintf(h, "%s\x00%s\x00", m.Repository, m.Path)
	for _, name := range slices.Sorted(maps.Keys(files)) {
		_, _ = fmt.Fprintf(h, "%s\x00%d\x00", name, len(files[name]))
		_, _ = h.Write(files[name])
	}
	return hex.EncodeToString(h.Sum(nil))
}

// GitPusher pushes with the git command, reaching each repository at the remote Remote names.
type GitPusher struct {
	// Remote is where repository is fetched from and pushed to, with a token for it or empty for none.
	Remote func(ctx context.Context, repository string) (url, token string, err error)
}

// mirrorCommitMessage marks the commits the mirror makes, so a branch people made is never pushed over.
const mirrorCommitMessage = "Mirror docs from Nexul"

// Check mints the credential a push would use, so a repository Nexul can't write to is refused up front.
func (g GitPusher) Check(ctx context.Context, repository string) error {
	_, _, err := g.Remote(ctx, repository)
	return err
}

// Push builds one commit on top of the repository's default branch that replaces dir with files, and force-pushes it
// to MirrorBranch, so a pull request from it changes dir alone.
func (g GitPusher) Push(ctx context.Context, repository, dir string, files map[string][]byte) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	url, token, err := g.Remote(ctx, repository)
	if err != nil {
		return err
	}
	work, err := os.MkdirTemp("", "nexul-docs-mirror-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(work) }()
	git := gitRunner(ctx, work, token)
	// A link checked out as a plain file can't lead a write outside the clone.
	if err := runGit(git, [][]string{{"init", "-q"}, {"config", "core.symlinks", "false"}}); err != nil {
		return err
	}
	hasBase, err := mirrorBase(git, url)
	if err != nil {
		return err
	}
	if hasBase {
		if err := runGit(git, [][]string{{"fetch", "-q", "--depth=1", url, "HEAD"}, {"checkout", "-q", "FETCH_HEAD"}}); err != nil {
			return err
		}
	}
	target, err := insideClone(work, dir)
	if err != nil {
		return err
	}
	if err := writeMirrorFiles(target, files); err != nil {
		return err
	}
	return runGit(git, [][]string{
		{"add", "-A", "--", dir},
		{"-c", "user.name=Nexul", "-c", "user.email=docs@nexul.invalid", "commit", "-q", "--allow-empty", "-m", mirrorCommitMessage},
		{"push", "-q", "--force", url, "HEAD:refs/heads/" + MirrorBranch},
	})
}

func gitRunner(ctx context.Context, work, token string) func(...string) (string, error) {
	return func(args ...string) (string, error) {
		cmd := exec.CommandContext(ctx, "git", append([]string{"-C", work}, args...)...)
		cmd.Env = gitEnv(token)
		out, err := cmd.CombinedOutput()
		text := strings.TrimSpace(string(out))
		if token != "" {
			text = strings.ReplaceAll(text, token, "***")
		}
		if err != nil {
			return text, fmt.Errorf("git %s: %s", args[0], text)
		}
		return text, nil
	}
}

// mirrorBase refuses a repository whose default branch is MirrorBranch, and a MirrorBranch whose tip the mirror did not
// make; it reports whether there is a default branch to build on.
func mirrorBase(git func(...string) (string, error), url string) (bool, error) {
	out, err := git("ls-remote", "--symref", url, "HEAD", "refs/heads/"+MirrorBranch)
	if err != nil {
		return false, err
	}
	hasBase, hasBranch := false, false
	for line := range strings.SplitSeq(out, "\n") {
		switch {
		case line == "ref: refs/heads/"+MirrorBranch+"\tHEAD":
			return false, fmt.Errorf("%w: the repository's default branch is %s, which the mirror would overwrite; rename it or pick another repository", apperrs.ErrInvalid, MirrorBranch)
		case strings.HasSuffix(line, "\tHEAD") && !strings.HasPrefix(line, "ref: "):
			hasBase = true
		case strings.HasSuffix(line, "\trefs/heads/"+MirrorBranch):
			hasBranch = true
		}
	}
	if !hasBranch {
		return hasBase, nil
	}
	if _, err := git("fetch", "-q", "--depth=1", url, "refs/heads/"+MirrorBranch); err != nil {
		return false, err
	}
	if msg, err := git("log", "-1", "--format=%s", "FETCH_HEAD"); err != nil || msg != mirrorCommitMessage {
		return false, fmt.Errorf("%w: the repository already has a %s branch the mirror did not make; delete or rename it", apperrs.ErrInvalid, MirrorBranch)
	}
	return hasBase, nil
}

// insideClone is dir under work, refused when any part of it in the checkout is a link or a file, so nothing the
// repository holds can point a delete or a write outside the clone.
func insideClone(work, dir string) (string, error) {
	p := work
	for part := range strings.SplitSeq(dir, "/") {
		p = filepath.Join(p, part)
		fi, err := os.Lstat(p)
		if os.IsNotExist(err) {
			break
		}
		if err != nil {
			return "", err
		}
		if !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("%w: %s in the repository is a link or a file, not a folder; pick another folder", apperrs.ErrInvalid, strings.TrimPrefix(p, work+string(filepath.Separator)))
		}
	}
	target := filepath.Join(work, filepath.FromSlash(dir))
	if !strings.HasPrefix(target, work+string(filepath.Separator)) {
		return "", fmt.Errorf("%w: the folder leaves the repository", apperrs.ErrInvalid)
	}
	return target, nil
}

func runGit(git func(...string) (string, error), steps [][]string) error {
	for _, a := range steps {
		if _, err := git(a...); err != nil {
			return err
		}
	}
	return nil
}

// writeMirrorFiles replaces target with files, so a doc gone from the set leaves no file behind.
func writeMirrorFiles(target string, files map[string][]byte) error {
	if err := os.RemoveAll(target); err != nil {
		return err
	}
	for name, body := range files {
		p := filepath.Join(target, filepath.FromSlash(path.Clean(name)))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, body, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// gitEnv hands the token to git in its environment, never its arguments, so no process list or error shows it.
func gitEnv(token string) []string {
	env := append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_CONFIG_NOSYSTEM=1")
	if token == "" {
		return env
	}
	basic := base64.StdEncoding.EncodeToString([]byte("x-access-token:" + token))
	return append(env, "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=http.extraHeader", "GIT_CONFIG_VALUE_0=Authorization: Basic "+basic)
}
