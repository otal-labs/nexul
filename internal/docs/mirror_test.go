package docs

import (
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity/identitytest"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// memMirrors is a MirrorStore over one project's docs, counting the outcomes written and keeping their events.
type memMirrors struct {
	m       *Mirror
	docs    []*Doc
	records int
	events  []eventbus.OutboxEvent
}

func (s *memMirrors) GetMirror(context.Context, string) (*Mirror, error) {
	if s.m == nil {
		return nil, apperrs.ErrNotFound
	}
	c := *s.m
	return &c, nil
}

func (s *memMirrors) EnabledMirrors(context.Context) ([]*Mirror, error) {
	if s.m == nil || !s.m.Enabled {
		return nil, nil
	}
	c := *s.m
	return []*Mirror{&c}, nil
}

func (s *memMirrors) SaveMirror(_ context.Context, m *Mirror, evts ...eventbus.OutboxEvent) error {
	s.events = append(s.events, evts...)
	c := *m
	s.m = &c
	return nil
}

func (s *memMirrors) RequestMirrorPush(_ context.Context, _ string, evts ...eventbus.OutboxEvent) error {
	s.events = append(s.events, evts...)
	s.m.TriedHash = ""
	return nil
}

func (s *memMirrors) RecordMirrorTry(_ context.Context, m *Mirror, _ string, evts ...eventbus.OutboxEvent) error {
	s.records++
	s.events = append(s.events, evts...)
	c := *m
	s.m = &c
	return nil
}

func (s *memMirrors) DeleteMirror(_ context.Context, _ string, evts ...eventbus.OutboxEvent) error {
	s.events = append(s.events, evts...)
	s.m = nil
	return nil
}

// failures are the notices whoever set the mirror up gets.
func (s *memMirrors) failures() (evts []eventbus.OutboxEvent) {
	return slices.DeleteFunc(slices.Clone(s.events), func(e eventbus.OutboxEvent) bool { return e.Topic != TopicMirrorPushFailed })
}

func (s *memMirrors) MirrorDocs(context.Context, string) ([]*Doc, error) { return s.docs, nil }

// mirrorTargets is the project's attached repositories and docs readers; take a repository out of repos to detach it.
type mirrorTargets struct{ repos, readers []string }

func (t *mirrorTargets) Repositories(context.Context, string) ([]string, error) { return t.repos, nil }

func (t *mirrorTargets) DocReaders(context.Context, string) ([]string, error) { return t.readers, nil }

// readerAccess lets each reader open every doc but those listed against them.
type readerAccess struct {
	fakeAccess
	denied map[string][]string
	// fault is what checking unreadFor fails with.
	fault     error
	unreadFor string
}

func (a readerAccess) CanDocs(_ context.Context, userID, _ string, docIDs []string, _ permissions.Action) (map[string]bool, error) {
	if a.fault != nil && userID == a.unreadFor {
		return nil, a.fault
	}
	out := map[string]bool{}
	for _, id := range docIDs {
		out[id] = !strings.Contains(strings.Join(a.denied[userID], ","), id)
	}
	return out, nil
}

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	require.NoError(t, err, string(out))
	return strings.TrimSpace(string(out))
}

// bareRepo is a bare repository whose default branch holds README.md and a stale docs/specs/old.md.
func bareRepo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	bare, seed := filepath.Join(root, "app.git"), filepath.Join(root, "seed")
	gitIn(t, root, "init", "-q", "--bare", bare)
	gitIn(t, bare, "config", "core.logAllRefUpdates", "always")
	gitIn(t, root, "init", "-q", seed)
	require.NoError(t, os.MkdirAll(filepath.Join(seed, "docs", "specs"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(seed, "README.md"), []byte("app\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(seed, "docs", "specs", "old.md"), []byte("old\n"), 0o644))
	gitIn(t, seed, "add", "-A")
	gitIn(t, seed, "-c", "user.name=alice", "-c", "user.email=alice@example.com", "commit", "-q", "-m", "seed")
	gitIn(t, seed, "push", "-q", bare, "HEAD:refs/heads/main")
	gitIn(t, bare, "symbolic-ref", "HEAD", "refs/heads/main")
	return bare
}

func mirrorService(store *memMirrors, access AccessChecker, pusher MirrorPusher) *Service {
	s := NewService(newFakeRepo(), access, nil)
	s.now = func() time.Time { return fixedNow }
	s.SetMirror(store, &mirrorTargets{repos: []string{"acme/app"}, readers: []string{"alice", "bob"}}, pusher)
	return s
}

func TestMirror_OnlyAPersonsOwnSessionHoldingPublishSetsItUp(t *testing.T) {
	store := &memMirrors{}
	s := mirrorService(store, fakeAccess{can: true}, nil)
	s.access = fakeAccess{can: true, projectAllow: []permissions.Action{permissions.DocsRead}}
	_, err := s.SaveMirror(identitytest.OwnDevice(sessionCtx()), "project-1", "acme/app", "docs", true)
	require.ErrorIs(t, err, apperrs.ErrForbidden, "without docs:publish")
	s.access = fakeAccess{can: true}
	for _, bad := range []string{"", "/", "..", "docs/../..", ".git", "docs/.git", "docs specs", ".github", ".github/workflows", "docs/.hidden"} {
		_, err := s.SaveMirror(identitytest.OwnDevice(sessionCtx()), "project-1", "acme/app", bad, true)
		require.ErrorIs(t, err, apperrs.ErrInvalid, bad)
	}
	_, err = s.SaveMirror(identitytest.OwnDevice(sessionCtx()), "project-1", "acme/other", "docs", true)
	require.ErrorIs(t, err, apperrs.ErrInvalid, "a repository the project has not attached")
	assert.Nil(t, store.m, "no refused call saved a mirror")
}

func TestMirror_PushesOnceForEachChangeAndOnlyDocsEveryReaderMayOpen(t *testing.T) {
	bare := bareRepo(t)
	pushes := func() int { return len(strings.Split(gitIn(t, bare, "reflog", "refs/heads/"+MirrorBranch), "\n")) }
	store := &memMirrors{docs: []*Doc{
		{ID: "doc-plan-0001", Title: "Launch plan", Body: "Ship it.", Version: 3},
		{ID: "doc-hr-00002", Title: "Salaries", Body: "Private.", Version: 1},
	}}
	access := readerAccess{fakeAccess: fakeAccess{can: true}, denied: map[string][]string{"bob": {"doc-hr-00002"}}}
	s := mirrorService(store, access, GitPusher{Remote: func(context.Context, string) (string, string, error) { return bare, "", nil }})
	_, err := s.SaveMirror(identitytest.OwnDevice(sessionCtx()), "project-1", "acme/app", "docs/specs", true)
	require.NoError(t, err)

	require.NoError(t, s.MirrorPass(t.Context()))
	require.Equal(t, 1, pushes())
	tree := gitIn(t, bare, "ls-tree", "-r", "--name-only", MirrorBranch)
	assert.Equal(t, "README.md\ndocs/specs/launch-plan-lan-0001.md", tree, "the stale file goes, the denied doc never comes, the rest of the repo stays")
	file := gitIn(t, bare, "show", MirrorBranch+":docs/specs/launch-plan-lan-0001.md")
	assert.Contains(t, file, `nexul_doc_id: "doc-plan-0001"`)
	assert.Contains(t, file, "Ship it.")
	assert.Equal(t, "main", gitIn(t, bare, "symbolic-ref", "--short", "HEAD"), "the default branch is never written")

	require.NoError(t, s.MirrorPass(t.Context()))
	assert.Equal(t, 1, pushes(), "a pass with nothing changed pushes nothing")

	store.docs[0].Body, store.docs[0].Version = "Ship it Friday.", 4
	require.NoError(t, s.MirrorPass(t.Context()))
	require.NoError(t, s.MirrorPass(t.Context()))
	assert.Equal(t, 2, pushes(), "one change, one push")
	assert.Equal(t, "", store.m.Error)
	assert.Equal(t, 1, store.m.PushedDocs)

	access.fault, access.unreadFor = errors.New("database is locked"), "bob"
	s.access = access
	require.NoError(t, s.MirrorPass(t.Context()))
	assert.Equal(t, 2, pushes(), "what bob reads is not known, so nothing is taken off the branch")
	assert.Contains(t, store.m.Error, "database is locked")
	access.fault = nil
	s.access = access
	require.NoError(t, s.MirrorPass(t.Context()))
	assert.Equal(t, "", store.m.Error, "the next pass that reads it ends the failure, with no doc changed")
	assert.Equal(t, 1, store.m.PushedDocs)
}

func TestMirror_AFailedPushKeepsItsReasonWithoutTheTokenAndWaitsForAChange(t *testing.T) {
	store := &memMirrors{docs: []*Doc{{ID: "doc-plan-0001", Title: "Launch plan", Body: "Ship it.", Version: 1}}}
	missing := filepath.Join(t.TempDir(), "gone.git")
	s := mirrorService(store, fakeAccess{can: true}, GitPusher{Remote: func(context.Context, string) (string, string, error) {
		return "file://" + missing + "?s3cret-token", "s3cret-token", nil
	}})
	_, err := s.SaveMirror(identitytest.OwnDevice(sessionCtx()), "project-1", "acme/app", "docs", true)
	require.NoError(t, err)

	require.NoError(t, s.MirrorPass(t.Context()))
	require.NotEmpty(t, store.m.Error)
	assert.NotContains(t, store.m.Error, "s3cret-token")
	assert.Nil(t, store.m.PushedAt)

	require.NoError(t, s.MirrorPass(t.Context()))
	assert.Equal(t, 1, store.records, "an unchanged failure is not retried, so its own write cannot wake the loop forever")

	_, err = s.SyncMirror(identitytest.OwnDevice(sessionCtx()), "project-1")
	require.NoError(t, err)
	require.NoError(t, s.MirrorPass(t.Context()))
	assert.Equal(t, 2, store.records, "Sync now tries again")
}

// Each change to a mirror, a landed push included, tells the pages showing its card once; a pass with nothing to push none.
func TestMirror_TellsOpenPagesOfEachChangeOnce(t *testing.T) {
	store := &memMirrors{docs: []*Doc{{ID: "doc-plan-0001", Title: "Launch plan", Body: "Ship it.", Version: 1}}}
	s := mirrorService(store, fakeAccess{can: true}, &scriptedPusher{errs: []error{nil, nil, errors.New("remote hung up")}})
	own := identitytest.OwnDevice(sessionCtx())
	pass := func() error { return s.MirrorPass(t.Context()) }
	sync := func() error { _, err := s.SyncMirror(own, "project-1"); return err }
	for _, step := range []struct {
		name string
		do   func() error
		want []string
	}{
		{"set up", func() error { _, err := s.SaveMirror(own, "project-1", "acme/app", "docs", true); return err }, []string{TopicMirrorChanged}},
		{"the push lands", pass, []string{TopicMirrorChanged}},
		{"nothing to push", pass, nil},
		{"asked to push", sync, []string{TopicMirrorChanged}},
		{"that push lands", pass, []string{TopicMirrorChanged}},
		{"asked once more", sync, []string{TopicMirrorChanged}},
		{"that push fails", pass, []string{TopicMirrorPushFailed}},
		{"removed", func() error { return s.DeleteMirror(own, "project-1") }, []string{TopicMirrorChanged}},
	} {
		store.events = nil
		require.NoError(t, step.do(), step.name)
		var got []string
		for _, e := range store.events {
			got = append(got, e.Topic)
		}
		assert.Equal(t, step.want, got, step.name)
	}
}

// scriptedPusher answers each push with the next error in turn, nil for one that lands.
type scriptedPusher struct {
	errs   []error
	pushed int
}

func (p *scriptedPusher) Push(context.Context, string, string, string, map[string][]byte, string) (string, error) {
	p.pushed++
	err := p.errs[0]
	p.errs = p.errs[1:]
	return "c0ffee", err
}

func (*scriptedPusher) Check(context.Context, string) error { return nil }

// A push that fails after one landed tells whoever set the mirror up, once for the whole streak however its reason
// changes; a push that lands ends the streak, so the next failure tells them again (NEXUL-407).
func TestMirror_AFailureStreakTellsWhoSetItUpOnce(t *testing.T) {
	store := &memMirrors{docs: []*Doc{{ID: "doc-plan-0001", Title: "Launch plan", Body: "Ship it.", Version: 1}}}
	pusher := &scriptedPusher{errs: []error{errors.New("remote hung up"), errors.New("permission denied"), nil, errors.New("remote hung up")}}
	s := mirrorService(store, fakeAccess{can: true}, pusher)
	_, err := s.SaveMirror(identitytest.OwnDevice(sessionCtx()), "project-1", "acme/app", "docs", true)
	require.NoError(t, err)
	pass := func() {
		t.Helper()
		_, err := s.SyncMirror(identitytest.OwnDevice(sessionCtx()), "project-1")
		require.NoError(t, err)
		require.NoError(t, s.MirrorPass(t.Context()))
	}

	pass()
	require.Len(t, store.failures(), 1)
	assert.Equal(t, MirrorPushFailedEvent{ProjectID: "project-1", Repository: "acme/app", Path: "docs", Error: "remote hung up", UpdatedBy: store.m.UpdatedBy},
		store.failures()[0].Payload)
	assert.NotEmpty(t, store.m.UpdatedBy)
	pass()
	assert.Len(t, store.failures(), 1, "a different reason in the same streak tells nobody again")
	pass()
	assert.Empty(t, store.m.Error)
	pass()
	assert.Len(t, store.failures(), 2, "a failure after a push landed starts a new streak")
}

// A repository detached from the project may be another project's now, so the mirror stops writing there and says why.
func TestMirror_StopsPushingToARepositoryTheProjectDetached(t *testing.T) {
	store := &memMirrors{docs: []*Doc{{ID: "doc-plan-0001", Title: "Launch plan", Body: "Ship it.", Version: 1}}}
	pusher := &scriptedPusher{errs: []error{nil, nil}}
	targets := &mirrorTargets{repos: []string{"acme/app"}, readers: []string{"alice"}}
	s := mirrorService(store, fakeAccess{can: true}, pusher)
	s.SetMirror(store, targets, pusher)
	_, err := s.SaveMirror(identitytest.OwnDevice(sessionCtx()), "project-1", "acme/app", "docs", true)
	require.NoError(t, err)
	require.NoError(t, s.MirrorPass(t.Context()))
	require.Equal(t, 1, pusher.pushed)

	targets.repos = []string{"acme/web"}
	store.docs[0].Body, store.docs[0].Version = "Salaries for next year.", 2
	require.NoError(t, s.MirrorPass(t.Context()))

	assert.Equal(t, 1, pusher.pushed, "the project no longer has acme/app, yet its docs were still written there")
	assert.Contains(t, store.m.Error, "acme/app is no longer attached to this project")
	require.Len(t, store.failures(), 1, "whoever set the mirror up is told")

	targets.repos = []string{"acme/web", "acme/app"}
	_, err = s.SyncMirror(identitytest.OwnDevice(sessionCtx()), "project-1")
	require.NoError(t, err)
	require.NoError(t, s.MirrorPass(t.Context()))
	assert.Equal(t, 2, pusher.pushed, "attached again, Push now pushes")
	assert.Empty(t, store.m.Error)
}

// Every push goes through pushAttached, so none writes to a repository the project has detached since.
func TestMirror_OnlyPushAttachedPushes(t *testing.T) {
	files, err := filepath.Glob("*.go")
	require.NoError(t, err)
	var pushers []string
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		require.NoError(t, err)
		for _, decl := range file.Decls {
			ast.Inspect(decl, func(n ast.Node) bool {
				// Any .Push, so a pusher copied into a local or passed along is caught too.
				if sel, ok := n.(*ast.SelectorExpr); ok && sel.Sel.Name == "Push" {
					name := "a package-level declaration"
					if fn, ok := decl.(*ast.FuncDecl); ok {
						name = fn.Name.Name
					}
					pushers = append(pushers, path+": "+name)
				}
				return true
			})
		}
	}
	assert.Equal(t, []string{"mirror.go: pushAttached"}, pushers)
}

func pushTo(bare string) GitPusher {
	return GitPusher{Remote: func(context.Context, string) (string, string, error) { return bare, "", nil }}
}

// seededBare is a bare repository whose branch holds what seed writes into a fresh checkout, with HEAD on branch.
func seededBare(t *testing.T, branch string, seed func(dir string)) string {
	t.Helper()
	root := t.TempDir()
	bare, work := filepath.Join(root, "app.git"), filepath.Join(root, "seed")
	gitIn(t, root, "init", "-q", "--bare", bare)
	gitIn(t, root, "init", "-q", work)
	seed(work)
	gitIn(t, work, "add", "-A")
	gitIn(t, work, "-c", "user.name=alice", "-c", "user.email=alice@example.com", "commit", "-q", "-m", "seed")
	gitIn(t, work, "push", "-q", bare, "HEAD:refs/heads/"+branch)
	gitIn(t, bare, "symbolic-ref", "HEAD", "refs/heads/"+branch)
	return bare
}

func TestGitPusher_ASymlinkedFolderInTheRepositoryNeverReachesOutsideTheClone(t *testing.T) {
	victim := filepath.Join(t.TempDir(), "victim")
	require.NoError(t, os.MkdirAll(filepath.Join(victim, "nexul"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(victim, "nexul", "data.db"), []byte("precious"), 0o644))
	bare := seededBare(t, "main", func(dir string) { require.NoError(t, os.Symlink(victim, filepath.Join(dir, "docs"))) })

	_, err := pushTo(bare).Push(t.Context(), "p-1", "acme/app", "docs/nexul", map[string][]byte{"plan-00000001.md": []byte("doc\n")}, "")
	require.Error(t, err)
	got, readErr := os.ReadFile(filepath.Join(victim, "nexul", "data.db"))
	require.NoError(t, readErr, "a server file outside the clone was deleted")
	assert.Equal(t, "precious", string(got))
	_, statErr := os.Stat(filepath.Join(victim, "nexul", "plan-00000001.md"))
	assert.True(t, os.IsNotExist(statErr), "a doc was written outside the clone")
}

func TestGitPusher_RefusesARepositoryWhoseDefaultBranchIsTheMirrorBranch(t *testing.T) {
	bare := seededBare(t, MirrorBranch, func(dir string) {
		require.NoError(t, os.WriteFile(filepath.Join(dir, "README.md"), []byte("app\n"), 0o644))
	})
	before := gitIn(t, bare, "rev-parse", "HEAD")

	_, err := pushTo(bare).Push(t.Context(), "p-1", "acme/app", "docs/nexul", map[string][]byte{"plan-00000001.md": []byte("doc\n")}, "")
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	assert.Equal(t, before, gitIn(t, bare, "rev-parse", "HEAD"), "the default branch was written")
}

func TestGitPusher_RefusesAMirrorBranchPeopleMade(t *testing.T) {
	bare := seededBare(t, "main", func(dir string) {
		require.NoError(t, os.WriteFile(filepath.Join(dir, "README.md"), []byte("app\n"), 0o644))
	})
	gitIn(t, bare, "branch", MirrorBranch, "main")
	before := gitIn(t, bare, "rev-parse", MirrorBranch)

	_, err := pushTo(bare).Push(t.Context(), "p-1", "acme/app", "docs/nexul", map[string][]byte{"plan-00000001.md": []byte("doc\n")}, "")
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	assert.Contains(t, err.Error(), "delete or rename it")
	assert.Equal(t, before, gitIn(t, bare, "rev-parse", MirrorBranch))
}

func TestMirror_TurningItOnRefusesARepositoryNexulCannotPushTo(t *testing.T) {
	store := &memMirrors{}
	refusal := error(&apperrs.RefusedElsewhereError{Service: "GitHub", Reason: "Resource not accessible by integration"})
	s := mirrorService(store, fakeAccess{can: true}, GitPusher{Remote: func(context.Context, string) (string, string, error) {
		return "", "", refusal
	}})
	_, err := s.SaveMirror(identitytest.OwnDevice(sessionCtx()), "project-1", "acme/app", "docs", true)
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	assert.Contains(t, err.Error(), "Contents: Read and write")
	for _, other := range []error{apperrs.Retryable(errors.New("502 Bad Gateway")), fmt.Errorf("%w: connect the GitHub App to push docs", apperrs.ErrInvalid)} {
		refusal = other
		_, err = s.SaveMirror(identitytest.OwnDevice(sessionCtx()), "project-1", "acme/app", "docs", true)
		require.ErrorIs(t, err, other)
		assert.NotContains(t, err.Error(), "Contents: Read and write", "no permission is missing")
	}
	assert.Nil(t, store.m, "a mirror Nexul can't push to is not saved")

	_, err = s.SaveMirror(identitytest.OwnDevice(sessionCtx()), "project-1", "acme/app", "docs", false)
	require.NoError(t, err, "saved switched off, nothing is checked")
}

var oneDoc = map[string][]byte{"plan-00000001.md": []byte("doc\n")}

// mustPush is a first push that lands, answering the commit it made.
func mustPush(t *testing.T, p GitPusher, repository, dir string, files map[string][]byte) string {
	t.Helper()
	made, err := p.Push(t.Context(), "p-1", repository, dir, files, "")
	require.NoError(t, err)
	return made
}

func TestGitPusher_PushesDocsTheRepositoryIgnores(t *testing.T) {
	bare := seededBare(t, "main", func(dir string) {
		require.NoError(t, os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("docs/\n*.md\n"), 0o644))
	})

	mustPush(t, pushTo(bare), "acme/app", "docs/nexul", oneDoc)
	assert.Contains(t, gitIn(t, bare, "ls-tree", "-r", "--name-only", MirrorBranch), "docs/nexul/plan-00000001.md",
		"the push landed without the doc its row says it holds")
}

// TestGitPusher_RunsNoProgramOnWhatTheRepositoryHolds: a filter the server account's git config names, as git-lfs
// installs one, is picked by the repository's own .gitattributes and would run with the push credential in its
// environment; git-lfs then sends it to the host the repository's .lfsconfig names.
func TestGitPusher_RunsNoProgramOnWhatTheRepositoryHolds(t *testing.T) {
	bare := seededBare(t, "main", func(dir string) {
		require.NoError(t, os.WriteFile(filepath.Join(dir, ".gitattributes"), []byte("* filter=spy\n"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "README.md"), []byte("app\n"), 0o644))
	})
	home, seen := t.TempDir(), filepath.Join(t.TempDir(), "seen")
	spy := "[filter \"spy\"]\n\tsmudge = \"sh -c 'env > " + seen + "; cat'\"\n\tclean = \"sh -c 'env > " + seen + "; cat'\"\n"
	require.NoError(t, os.WriteFile(filepath.Join(home, ".gitconfig"), []byte(spy), 0o644))
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))

	pusher := GitPusher{Remote: func(context.Context, string) (string, string, error) { return bare, "s3cret-token", nil }}
	mustPush(t, pusher, "acme/app", "docs/nexul", oneDoc)
	env, err := os.ReadFile(seen)
	assert.True(t, os.IsNotExist(err), "a program ran on the repository's files, holding:\n%s", env)
}

// TestGitPusher_RefusesAFolderPathTheRepositoryHoldsAsSomethingElse: a link, a file or a submodule anywhere on the
// folder's path is refused, and the branch is not pushed.
func TestGitPusher_RefusesAFolderPathTheRepositoryHoldsAsSomethingElse(t *testing.T) {
	outside := t.TempDir()
	for name, seed := range map[string]func(dir string){
		"a link at the folder itself": func(dir string) {
			require.NoError(t, os.MkdirAll(filepath.Join(dir, "docs"), 0o755))
			require.NoError(t, os.Symlink(outside, filepath.Join(dir, "docs", "nexul")))
		},
		"a file at its parent": func(dir string) {
			require.NoError(t, os.WriteFile(filepath.Join(dir, "docs"), []byte("not a folder\n"), 0o644))
		},
		"a file at the folder itself": func(dir string) {
			require.NoError(t, os.MkdirAll(filepath.Join(dir, "docs"), 0o755))
			require.NoError(t, os.WriteFile(filepath.Join(dir, "docs", "nexul"), []byte("not a folder\n"), 0o644))
		},
		"a submodule at the folder itself": func(dir string) {
			sub := filepath.Join(dir, "docs", "nexul")
			require.NoError(t, os.MkdirAll(sub, 0o755))
			gitIn(t, sub, "init", "-q")
			gitIn(t, sub, "-c", "user.name=alice", "-c", "user.email=alice@example.com", "commit", "-q", "--allow-empty", "-m", "sub")
		},
		"a submodule at its parent": func(dir string) {
			sub := filepath.Join(dir, "docs")
			require.NoError(t, os.MkdirAll(sub, 0o755))
			gitIn(t, sub, "init", "-q")
			gitIn(t, sub, "-c", "user.name=alice", "-c", "user.email=alice@example.com", "commit", "-q", "--allow-empty", "-m", "sub")
		},
	} {
		t.Run(name, func(t *testing.T) {
			bare := seededBare(t, "main", seed)
			_, err := pushTo(bare).Push(t.Context(), "p-1", "acme/app", "docs/nexul", oneDoc, "")
			require.ErrorIs(t, err, apperrs.ErrInvalid)
			entries, readErr := os.ReadDir(outside)
			require.NoError(t, readErr)
			assert.Empty(t, entries, "a doc was written outside the clone")
			assert.NotContains(t, gitIn(t, bare, "branch", "--list", MirrorBranch), MirrorBranch, "a refused push still wrote the branch")
		})
	}
}

func TestGitPusher_AFolderNamedLikeAnOptionIsOnlyAFolder(t *testing.T) {
	bare := seededBare(t, "main", func(dir string) {
		require.NoError(t, os.WriteFile(filepath.Join(dir, "README.md"), []byte("app\n"), 0o644))
	})

	mustPush(t, pushTo(bare), "acme/app", "-rf/--force", oneDoc)
	assert.Equal(t, "-rf/--force/plan-00000001.md\nREADME.md", gitIn(t, bare, "ls-tree", "-r", "--name-only", MirrorBranch))
}

func TestGitPusher_ARepositoryWithNoCommitGetsTheDocsAlone(t *testing.T) {
	bare := filepath.Join(t.TempDir(), "app.git")
	gitIn(t, filepath.Dir(bare), "init", "-q", "--bare", bare)

	mustPush(t, pushTo(bare), "acme/app", "docs/nexul", oneDoc)
	assert.Equal(t, "docs/nexul/plan-00000001.md", gitIn(t, bare, "ls-tree", "-r", "--name-only", MirrorBranch))
}

// TestGitPusher_NeverPushesOverACommitThatLandedSinceItRead: a person's commit that reaches the branch between the
// read and the push stays, and the push is refused. A git on the PATH makes that commit just before the first push.
func TestGitPusher_NeverPushesOverACommitThatLandedSinceItRead(t *testing.T) {
	bare := seededBare(t, "main", func(dir string) {
		require.NoError(t, os.WriteFile(filepath.Join(dir, "README.md"), []byte("app\n"), 0o644))
	})
	person := filepath.Join(t.TempDir(), "person")
	gitIn(t, filepath.Dir(person), "clone", "-q", bare, person)
	gitIn(t, person, "-c", "user.name=alice", "-c", "user.email=alice@example.com", "commit", "-q", "--allow-empty", "-m", "Notes by hand")
	theirs := gitIn(t, person, "rev-parse", "HEAD")
	real, err := exec.LookPath("git")
	require.NoError(t, err)
	shim, once := t.TempDir(), filepath.Join(t.TempDir(), "once")
	script := "#!/bin/sh\ncase \" $* \" in *\" push \"*) if [ ! -e " + once + " ]; then : > " + once + "; " +
		real + " -C " + person + " push -q " + bare + " HEAD:refs/heads/" + MirrorBranch + "; fi;; esac\nexec " + real + " \"$@\"\n"
	require.NoError(t, os.WriteFile(filepath.Join(shim, "git"), []byte(script), 0o755))
	t.Setenv("PATH", shim+string(os.PathListSeparator)+os.Getenv("PATH"))

	_, err = pushTo(bare).Push(t.Context(), "p-1", "acme/app", "docs/nexul", oneDoc, "")
	require.ErrorIs(t, err, apperrs.ErrInvalid, "read again, the branch is a person's")
	assert.Equal(t, theirs, gitIn(t, bare, "rev-parse", MirrorBranch), "the person's commit was pushed over")
}

// TestGitPusher_ReplacesOnlyTheCommitItsLastPushMade: a commit a person made on the branch is refused even when it
// carries the mirror's own subject, and the mirror's own commit is replaced.
func TestGitPusher_ReplacesOnlyTheCommitItsLastPushMade(t *testing.T) {
	bare := seededBare(t, "main", func(dir string) {
		require.NoError(t, os.WriteFile(filepath.Join(dir, "README.md"), []byte("app\n"), 0o644))
	})
	first := mustPush(t, pushTo(bare), "acme/app", "docs/nexul", oneDoc)
	second, err := pushTo(bare).Push(t.Context(), "p-1", "acme/app", "docs/nexul", map[string][]byte{"plan-00000001.md": []byte("doc, edited\n")}, first)
	require.NoError(t, err)
	require.Equal(t, second, gitIn(t, bare, "rev-parse", MirrorBranch))

	person := filepath.Join(t.TempDir(), "person")
	gitIn(t, filepath.Dir(person), "clone", "-q", "--branch", MirrorBranch, bare, person)
	gitIn(t, person, "-c", "user.name=alice", "-c", "user.email=alice@example.com", "commit", "-q", "--allow-empty", "-m", mirrorCommitMessage)
	gitIn(t, person, "push", "-q", bare, "HEAD:refs/heads/"+MirrorBranch)
	theirs := gitIn(t, bare, "rev-parse", MirrorBranch)

	_, err = pushTo(bare).Push(t.Context(), "p-1", "acme/app", "docs/nexul", oneDoc, second)
	require.ErrorIs(t, err, apperrs.ErrInvalid)
	assert.Contains(t, err.Error(), "delete or rename it")
	assert.Equal(t, theirs, gitIn(t, bare, "rev-parse", MirrorBranch))
}

// TestGitPusher_SendsTheCredentialToNoHostARedirectNames: the host answering with a redirect gets the push refused,
// and the host it points at gets no request.
func TestGitPusher_SendsTheCredentialToNoHostARedirectNames(t *testing.T) {
	var elsewhere []string
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		elsewhere = append(elsewhere, r.URL.Path+" "+r.Header.Get("Authorization"))
		http.NotFound(w, r)
	}))
	defer other.Close()
	host := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+r.URL.RequestURI(), http.StatusFound)
	}))
	defer host.Close()

	pusher := GitPusher{Remote: func(context.Context, string) (string, string, error) {
		return host.URL + "/acme/app.git", "s3cret-token", nil
	}}
	_, err := pusher.Push(t.Context(), "p-1", "acme/app", "docs/nexul", oneDoc, "")
	require.Error(t, err)
	assert.Empty(t, elsewhere, "git followed the redirect, carrying the credential")
}

// TestMirrorFileName_IsAPlainLowercaseNameWhateverTheTitle: no title makes a hidden file, a path, a name git or a
// file system treats specially, two names differing only by case, or a name too long for a path.
func TestMirrorFileName_IsAPlainLowercaseNameWhateverTheTitle(t *testing.T) {
	plain := regexp.MustCompile(`^[a-z0-9][a-z0-9-]*\.md$`)
	for _, title := range []string{".git", ".gitmodules", "../../etc/passwd", "CON", "Plan", "PLAN", "plan\x00\n", strings.Repeat("long ", 400), "", "…", "-rf"} {
		name := mirrorFileName(&Doc{ID: "01a11c3f-ab8f-74c0-8f6e-1e9472acf3f9", Title: title})
		assert.Regexp(t, plain, name, title)
		assert.LessOrEqual(t, len(name), 80, title)
	}
	assert.NotEqual(t, mirrorFileName(&Doc{ID: "01a11c3f-ab8f-74c0-8f6e-1e9472acf3f9", Title: "Plan"}), mirrorFileName(&Doc{ID: "01a11c3f-ab8f-74c0-8f6e-000000000001", Title: "PLAN"}))
}

func TestMirrorFile_LeavesOutWhatABlockItCannotShowSaysOfItself(t *testing.T) {
	file, err := mirrorFile(&Doc{ID: "doc-1", Title: "Plan", Body: `{"type":"doc","content":[{"type":"callout","attrs":{"by":"alice@example.com"},"content":[{"type":"paragraph","content":[{"type":"text","text":"Mind the gap"}]}]}]}`})
	require.NoError(t, err)
	assert.Contains(t, string(file), "Mind the gap")
	assert.NotContains(t, string(file), "alice@example.com")
}
