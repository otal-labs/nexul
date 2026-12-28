package docs

import (
	"bytes"
	"context"
	"crypto/hmac"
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
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/richtext"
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
	// PushedSHA is the commit the last push put on the branch. A tip that is another one is a person's, unless it
	// has the mirror's mark (GitPusher.Key).
	PushedSHA string `json:"-"`
}

// MirrorStore keeps each project's docs mirror.
type MirrorStore interface {
	GetMirror(ctx context.Context, projectID string) (*Mirror, error)
	EnabledMirrors(ctx context.Context) ([]*Mirror, error)
	SaveMirror(ctx context.Context, m *Mirror, evts ...eventbus.OutboxEvent) error
	RequestMirrorPush(ctx context.Context, projectID string, evts ...eventbus.OutboxEvent) error
	// RecordMirrorTry stores a try's outcome with its events in one transaction; a push asked for since the row held began
	// is still made.
	RecordMirrorTry(ctx context.Context, m *Mirror, began string, evts ...eventbus.OutboxEvent) error
	DeleteMirror(ctx context.Context, projectID string, evts ...eventbus.OutboxEvent) error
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

// MirrorPusher replaces dir's contents on MirrorBranch of repository with files, keyed by path under dir, for the project.
// last is the commit its previous push made, empty before one; it answers the commit this push made.
type MirrorPusher interface {
	Push(ctx context.Context, projectID, repository, dir string, files map[string][]byte, last string) (string, error)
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

var errMirrorOnOwnDevice = fmt.Errorf("%w: set up the docs mirror in the web app, or sync it in the web or phone app, signed in as yourself; a token, an agent's sign-in or viewing as someone can't", apperrs.ErrForbidden)

// requireMirrorOwner is a person on their own web or phone session (ADR 0309) holding docs:publish; no token, agent or view-as sends docs out.
func (s *Service) requireMirrorOwner(ctx context.Context, projectID string) error {
	if s.mirrors == nil {
		return fmt.Errorf("%w: docs mirroring is not available", apperrs.ErrInvalid)
	}
	return s.requireProject(ctx, projectID, permissions.DocsPublish)
}

// SaveMirror sets where the project's docs go and whether they go; any change pushes on the next pass.
func (s *Service) SaveMirror(own identity.OwnDevice, projectID, repository, dir string, enabled bool) (*Mirror, error) {
	ctx := own.Context()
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
		err := s.pusher.Check(ctx, repository)
		// A host that is down, or an App not connected, is no missing permission.
		if permissions.Unread(err) || errors.Is(err, apperrs.ErrInvalid) {
			return nil, fmt.Errorf("check that Nexul can push to %s: %w", repository, err)
		}
		if err != nil {
			return nil, fmt.Errorf("%w: Nexul can't push to %s: give the App Contents: Read and write, then approve it on the installation", apperrs.ErrInvalid, repository)
		}
	}
	m := &Mirror{ProjectID: projectID, Repository: repository, Path: dir, Branch: MirrorBranch, Enabled: enabled, UpdatedBy: identity.ActorID(ctx), UpdatedAt: s.now().UTC()}
	if err := s.mirrors.SaveMirror(ctx, m, mirrorChanged(projectID)); err != nil {
		return nil, err
	}
	return s.mirrors.GetMirror(ctx, projectID)
}

// SyncMirror asks for a push now, even when nothing changed since the last one.
func (s *Service) SyncMirror(own identity.OwnDevice, projectID string) (*Mirror, error) {
	ctx := own.Context()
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
	if err := s.mirrors.RequestMirrorPush(ctx, projectID, mirrorChanged(projectID)); err != nil {
		return nil, err
	}
	return m, nil
}

// DeleteMirror stops mirroring the project; the files already pushed stay in the repository.
func (s *Service) DeleteMirror(own identity.OwnDevice, projectID string) error {
	ctx := own.Context()
	if err := s.requireMirrorOwner(ctx, projectID); err != nil {
		return err
	}
	return s.mirrors.DeleteMirror(ctx, projectID, mirrorChanged(projectID))
}

func mirrorChanged(projectID string) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicMirrorChanged, Payload: MirrorChangedEvent{ProjectID: projectID}}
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
		// Under no hash, so the pass that can read the files again pushes, and takes the error off, with nothing changed since.
		s.recordTry(ctx, m, "", 0, err)
		return
	}
	hash := filesHash(m, files)
	if hash == m.TriedHash {
		return
	}
	pushed, err := s.pushAttached(ctx, m, files)
	if err == nil {
		m.PushedSHA = pushed
	}
	s.recordTry(ctx, m, hash, len(files), err)
}

// pushAttached is the mirror's only push: a repository the project detached since it was set up may be another project's now.
func (s *Service) pushAttached(ctx context.Context, m *Mirror, files map[string][]byte) (string, error) {
	repos, err := s.mirrorTargets.Repositories(ctx, m.ProjectID)
	if err != nil {
		return "", err
	}
	if !slices.Contains(repos, m.Repository) {
		return "", fmt.Errorf("%w: %s is no longer attached to this project: attach it again, or pick another repository", apperrs.ErrInvalid, m.Repository)
	}
	return s.pusher.Push(ctx, m.ProjectID, m.Repository, m.Path, files, m.PushedSHA)
}

// recordTry writes only a changed outcome, as the write wakes the loop again; a failure after a landed push, or after
// the mirror was set up, tells whoever set it up, since a push that should have removed a restricted doc may be the one.
func (s *Service) recordTry(ctx context.Context, m *Mirror, hash string, n int, err error) {
	msg := ""
	if err != nil {
		msg = err.Error()
	}
	if hash == m.TriedHash && msg == m.Error {
		return
	}
	evt := mirrorChanged(m.ProjectID)
	if msg != "" && m.Error == "" {
		evt.Topic, evt.Payload = TopicMirrorPushFailed, MirrorPushFailedEvent{
			ProjectID: m.ProjectID, Repository: m.Repository, Path: m.Path, Error: msg, UpdatedBy: m.UpdatedBy,
		}
	}
	began := m.TriedHash
	m.TriedHash, m.Error = hash, msg
	if err == nil {
		at := s.now().UTC()
		m.PushedAt, m.PushedDocs = &at, n
	}
	if werr := s.mirrors.RecordMirrorTry(ctx, m, began, evt); werr != nil {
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
		can, err := s.access.CanDocs(ctx, u, m.ProjectID, ids, permissions.DocsRead)
		if err != nil {
			return nil, err
		}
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
	md := richtext.ToMarkdown(d.Body)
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
	_, _ = fmt.Fprintf(h, "%s\x00%s\x00", m.Repository, m.Path) //nolint:errcheck // a hash never fails a write
	for _, name := range slices.Sorted(maps.Keys(files)) {
		_, _ = fmt.Fprintf(h, "%s\x00%d\x00", name, len(files[name])) //nolint:errcheck // a hash never fails a write
		_, _ = h.Write(files[name])
	}
	return hex.EncodeToString(h.Sum(nil))
}

// GitPusher pushes with the git command, reaching each repository at the remote Remote names.
type GitPusher struct {
	// Remote is where repository is fetched from and pushed to, with a token for it or empty for none.
	Remote func(ctx context.Context, repository string) (url, token string, err error)
	// Key marks the commits; without one only the commit last recorded is the mirror's.
	Key []byte
}

// mark is what only this server can write of a tree of the project's docs; anybody can copy a subject or an author.
func (g GitPusher) mark(projectID, tree string) string {
	mac := hmac.New(sha256.New, g.Key)
	mac.Write([]byte(projectID + "\x00" + tree))
	return mirrorMark + hex.EncodeToString(mac.Sum(nil))
}

const (
	mirrorCommitMessage = "Mirror docs from Nexul"
	// mirrorMark starts the line that proves a commit the project's mirror's own, also when the server stopped before it noted
	// that its push had landed.
	mirrorMark = "Nexul-Mirror: "
)

// errBranchMoved is a push refused because MirrorBranch changed after it was read.
var errBranchMoved = errors.New("the branch changed while the docs were being pushed; the next change or Push now tries again")

// Check mints the credential a push would use, so a repository Nexul can't write to is refused up front.
func (g GitPusher) Check(ctx context.Context, repository string) error {
	_, _, err := g.Remote(ctx, repository)
	return err
}

// Push builds one commit on top of the repository's default branch that replaces dir with files, and pushes it to
// MirrorBranch, so a pull request from it changes dir alone. It replaces only the commit its last push made: a branch
// that moved since it was read is read again, once, and one a person committed to is refused.
func (g GitPusher) Push(ctx context.Context, projectID, repository, dir string, files map[string][]byte, last string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	made, err := g.push(ctx, projectID, repository, dir, files, last)
	if errors.Is(err, errBranchMoved) {
		made, err = g.push(ctx, projectID, repository, dir, files, last)
	}
	return made, err
}

// push is one try. Nothing the repository holds is checked out: the commit is built in the index from blobs written
// here, so no link, ignore rule, attribute or filter in it has any say.
func (g GitPusher) push(ctx context.Context, projectID, repository, dir string, files map[string][]byte, last string) (string, error) {
	url, token, err := g.Remote(ctx, repository)
	if err != nil {
		return "", err
	}
	work, err := os.MkdirTemp("", "nexul-docs-mirror-")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.RemoveAll(work) }() //nolint:errcheck // best-effort: a leftover clone holds no token and sits in the system's temp dir
	git := gitRunner(ctx, work, token)
	if _, err := git(nil, "init", "-q"); err != nil {
		return "", err
	}
	hasBase, tip, err := g.mirrorBase(git, url, last, projectID)
	if err != nil {
		return "", err
	}
	commit := []string{"-c", "user.name=Nexul", "-c", "user.email=docs@nexul.invalid", "commit-tree", "-m", mirrorCommitMessage}
	if hasBase {
		if err := stageBase(git, url, dir); err != nil {
			return "", err
		}
		commit = append(commit, "-p", "FETCH_HEAD")
	}
	if err := stageMirrorFiles(git, dir, files); err != nil {
		return "", err
	}
	// --missing-ok: the tree names the default branch's files, which were never fetched.
	tree, err := git(nil, "write-tree", "--missing-ok")
	if err != nil {
		return "", err
	}
	if len(g.Key) > 0 {
		commit = append(commit, "-m", g.mark(projectID, tree))
	}
	made, err := git(nil, append(commit, tree)...)
	if err != nil {
		return "", err
	}
	// The lease is the tip read above, or no branch at all: a commit that landed since is never pushed over.
	ref := "refs/heads/" + MirrorBranch
	if _, err = git(nil, "push", "-q", "--force-with-lease="+ref+":"+tip, url, made+":"+ref); err != nil {
		if strings.Contains(err.Error(), "stale info") {
			return "", errBranchMoved
		}
		return "", err
	}
	return made, nil
}

// fetchTip fetches one commit of ref with its folders and none of its files, where the host can leave them out.
func fetchTip(git gitRun, url, ref string) error {
	_, err := git(nil, "fetch", "-q", "--depth=1", "--filter=blob:none", url, ref)
	return err
}

// stageBase puts the default branch's tree in the index without dir, refusing a dir that is not a folder there.
func stageBase(git gitRun, url, dir string) error {
	if err := fetchTip(git, url, "HEAD"); err != nil {
		return err
	}
	if _, err := git(nil, "read-tree", "FETCH_HEAD"); err != nil {
		return err
	}
	at := ""
	for part := range strings.SplitSeq(dir, "/") {
		at = path.Join(at, part)
		entry, err := git(nil, "ls-tree", "FETCH_HEAD", "--", at)
		if err != nil {
			return err
		}
		if kind := strings.Fields(entry); len(kind) > 1 && kind[1] != "tree" {
			return fmt.Errorf("%w: %s in the repository is a link, a file or a submodule, not a folder; pick another folder", apperrs.ErrInvalid, at)
		}
	}
	_, err := git(nil, "rm", "-r", "-q", "--cached", "--ignore-unmatch", "--", dir)
	return err
}

// stageMirrorFiles writes each file as a blob and names it under dir in the index.
func stageMirrorFiles(git gitRun, dir string, files map[string][]byte) error {
	var entries bytes.Buffer
	for _, name := range slices.Sorted(maps.Keys(files)) {
		blob, err := git(files[name], "hash-object", "-w", "--stdin")
		if err != nil {
			return err
		}
		fmt.Fprintf(&entries, "100644 %s\t%s\n", blob, path.Join(dir, name))
	}
	_, err := git(entries.Bytes(), "update-index", "--add", "--index-info")
	return err
}

// gitRun runs one git command in the push's own repository with stdin, answering what it printed.
type gitRun func(stdin []byte, args ...string) (string, error)

func gitRunner(ctx context.Context, work, token string) gitRun {
	return func(stdin []byte, args ...string) (string, error) {
		cmd := exec.CommandContext(ctx, "git", append([]string{"-C", work}, args...)...)
		cmd.Env = gitEnv(token)
		cmd.Stdin = bytes.NewReader(stdin)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if err != nil {
			text := strings.TrimSpace(stderr.String())
			if token != "" {
				text = strings.ReplaceAll(text, token, "***")
			}
			return "", fmt.Errorf("git %s: %s", args[0], text)
		}
		return strings.TrimSpace(string(out)), nil
	}
}

// mirrorBase refuses a repository whose default branch is MirrorBranch, and a MirrorBranch whose tip is not a commit the
// project's mirror made; it reports whether there is a default branch to build on, and the branch's tip, empty when absent.
func (g GitPusher) mirrorBase(git gitRun, url, last, projectID string) (hasBase bool, tip string, err error) {
	out, err := git(nil, "ls-remote", "--symref", url, "HEAD", "refs/heads/"+MirrorBranch)
	if err != nil {
		return false, "", err
	}
	for line := range strings.SplitSeq(out, "\n") {
		switch {
		case line == "ref: refs/heads/"+MirrorBranch+"\tHEAD":
			return false, "", fmt.Errorf("%w: the repository's default branch is %s, which the mirror would overwrite; rename it or pick another repository", apperrs.ErrInvalid, MirrorBranch)
		case strings.HasSuffix(line, "\tHEAD") && !strings.HasPrefix(line, "ref: "):
			hasBase = true
		case strings.HasSuffix(line, "\trefs/heads/"+MirrorBranch):
			tip, _, _ = strings.Cut(line, "\t")
		}
	}
	if tip == "" || tip == last {
		return hasBase, tip, nil
	}
	ours, err := g.madeByMirror(git, url, tip, projectID)
	if err != nil {
		return false, "", err
	}
	if !ours {
		return false, "", fmt.Errorf("%w: the repository's %s branch holds a commit the mirror did not make; delete or rename it", apperrs.ErrInvalid, MirrorBranch)
	}
	return hasBase, tip, nil
}

// madeByMirror reports whether tip, MirrorBranch's, holds the project's mirror's mark for just the files it has. The record of
// the last push does not name it when the server stopped before writing that, or the mirror was elsewhere meanwhile.
func (g GitPusher) madeByMirror(git gitRun, url, tip, projectID string) (bool, error) {
	if len(g.Key) == 0 {
		return false, nil
	}
	if err := fetchTip(git, url, "refs/heads/"+MirrorBranch); err != nil {
		return false, err
	}
	out, err := git(nil, "show", "-s", "--format=%H%n%T%n%B", "FETCH_HEAD")
	if err != nil {
		return false, err
	}
	lines := strings.Split(out, "\n")
	if lines[0] != tip {
		return false, errBranchMoved
	}
	return len(lines) > 2 && slices.Contains(lines[2:], g.mark(projectID, lines[1])), nil
}

// gitEnv hands the token to git in its environment, never its arguments, so no process list or error shows it.
func gitEnv(token string) []string {
	// No config of the server's account or machine applies: a filter or helper named there would run holding the token.
	// No redirect is followed: the header below would go with it to whatever host the answer names.
	env := append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull,
		"GIT_CONFIG_KEY_0=http.followRedirects", "GIT_CONFIG_VALUE_0=false")
	if token == "" {
		return append(env, "GIT_CONFIG_COUNT=1")
	}
	basic := base64.StdEncoding.EncodeToString([]byte("x-access-token:" + token))
	return append(env, "GIT_CONFIG_COUNT=2", "GIT_CONFIG_KEY_1=http.extraHeader", "GIT_CONFIG_VALUE_1=Authorization: Basic "+basic)
}
