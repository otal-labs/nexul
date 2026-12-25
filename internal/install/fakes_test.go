package install

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"cmp"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/release"
	"github.com/otal-labs/nexul/internal/platform/version"
)

// fakeExec records every command and answers from canned results keyed by the command line's prefix.
type fakeExec struct {
	mu      sync.Mutex
	calls   []string
	answers map[string]fakeAnswer
	// onRun lets a test change the world when a command runs, e.g. make `docker` appear after the install script.
	onRun func(line string)
}

type fakeAnswer struct {
	out string
	err error
}

func (f *fakeExec) Run(_ context.Context, name string, args ...string) (string, error) {
	line := strings.TrimSpace(name + " " + strings.Join(args, " "))
	f.mu.Lock()
	f.calls = append(f.calls, line)
	onRun := f.onRun
	f.mu.Unlock()
	if onRun != nil {
		onRun(line)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	answer, longest := fakeAnswer{}, -1
	for prefix, a := range f.answers {
		if strings.HasPrefix(line, prefix) && len(prefix) > longest {
			answer, longest = a, len(prefix)
		}
	}
	return answer.out, answer.err
}

// RunAttached records the command like Run; the attached terminal makes no difference to a fake.
func (f *fakeExec) RunAttached(ctx context.Context, name string, args ...string) error {
	_, err := f.Run(ctx, name, args...)
	return err
}

func (f *fakeExec) ran(prefix string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.calls {
		if strings.HasPrefix(c, prefix) {
			return true
		}
	}
	return false
}

func (f *fakeExec) set(prefix, out string, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.answers == nil {
		f.answers = map[string]fakeAnswer{}
	}
	f.answers[prefix] = fakeAnswer{out: out, err: err}
}

// fakeRelease serves a fake GitHub release: /<tag>/<file> from files, checksums.txt computed from them.
type fakeRelease struct {
	files    map[string][]byte
	checksum map[string]string
	// unavailable answers 503 to that many requests for a file before serving it.
	unavailable map[string]int
	// signKey signs the checksums; unset, the release has no signature, like one from before signing.
	signKey ed25519.PrivateKey
	// alter changes a file on its way out, as whoever holds the release page could.
	alter func(name string, data []byte) []byte
	mu    sync.Mutex
}

// checksums is the release's checksums.txt, the same bytes every time so a signature of it holds.
func (r *fakeRelease) checksums(tag string) []byte {
	var b strings.Builder
	sum := sha256.Sum256([]byte(tag + "\n"))
	fmt.Fprintf(&b, "%s  %s\n", hex.EncodeToString(sum[:]), release.VersionFile)
	for _, n := range slices.Sorted(maps.Keys(r.files)) {
		digest := sha256.Sum256(r.files[n])
		fmt.Fprintf(&b, "%s  %s\n", cmp.Or(r.checksum[n], hex.EncodeToString(digest[:])), n)
	}
	return []byte(b.String())
}

func (r *fakeRelease) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		name := filepath.Base(req.URL.Path)
		r.mu.Lock()
		down := r.unavailable[name] > 0
		r.unavailable[name]--
		r.mu.Unlock()
		if down {
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		}
		data, ok := r.files[name]
		tag := filepath.Base(filepath.Dir(req.URL.Path))
		if name == release.ChecksumsFile {
			data, ok = r.checksums(tag), true
		}
		if name == release.SignatureFile && r.signKey != nil {
			data, ok = ed25519.Sign(r.signKey, r.checksums(tag)), true
		}
		if !ok {
			http.NotFound(w, req)
			return
		}
		if r.alter != nil {
			data = r.alter(name, data)
		}
		_, _ = w.Write(data) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
	})
}

// fakeInstance is the instance's enroll and self-remove endpoints plus the health check on /.
type fakeInstance struct {
	mu       sync.Mutex
	requests []instanceRequest
	// status overrides the answer for a path, with body as its body if set; unset paths answer 200.
	status map[string]int
	body   map[string]string
	// get answers a GET of a path with its body, recording the request, under status if set; other GETs answer 200 empty.
	get map[string]string
	// codes is the file a kind's enrollment code is in, by the path it is enrolled at; the instance removes it once used.
	codes map[string]string
}

type instanceRequest struct {
	path, auth, query string
	body              map[string]string
}

func (f *fakeInstance) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		answer, answers := f.get[r.URL.Path]
		f.mu.Unlock()
		if r.Method == http.MethodGet && answers {
			f.mu.Lock()
			f.requests = append(f.requests, instanceRequest{path: r.URL.Path, auth: r.Header.Get("Authorization"), query: r.URL.RawQuery})
			status, ok := f.status[r.URL.Path]
			f.mu.Unlock()
			if ok {
				w.WriteHeader(status)
			}
			_, _ = fmt.Fprint(w, answer) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
			return
		}
		if r.Method == http.MethodGet {
			return
		}
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body) //nolint:errcheck // a body-less request records an empty body
		f.mu.Lock()
		f.requests = append(f.requests, instanceRequest{path: r.URL.Path, auth: r.Header.Get("Authorization"), body: body})
		status, ok := f.status[r.URL.Path]
		f.mu.Unlock()
		if ok {
			w.WriteHeader(status)
			_, _ = fmt.Fprint(w, f.body[r.URL.Path]) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
			return
		}
		if strings.HasSuffix(r.URL.Path, "/enroll") && body["token"] != "" {
			_, _ = fmt.Fprint(w, `{"id":"id-laptop","name":"computer-ab12cd34","credential":"cred-laptop"}`) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
			return
		}
		if strings.HasSuffix(r.URL.Path, "/enroll") {
			_ = os.Remove(f.codes[r.URL.Path])                                                                                 //nolint:errcheck // only a bundled host's code is in a file
			_, _ = fmt.Fprintf(w, `{"id":"id-%s","name":%q,"credential":"cred-%s"}`, body["name"], body["name"], body["name"]) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
		}
	})
}

// answer makes a GET of path answer status with body.
func (f *fakeInstance) answer(path string, status int, body string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.get[path] = body
	f.status[path] = status
}

func (f *fakeInstance) calls(path string) []instanceRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []instanceRequest
	for _, r := range f.requests {
		if r.path == path {
			out = append(out, r)
		}
	}
	return out
}

// testHost is a Host rooted in a temp dir, with a fake exec, fake release, OpenObserve and instance servers, and an
// out buffer.
type testHost struct {
	*Host
	exec     *fakeExec
	out      *bytes.Buffer
	root     string
	release  *fakeRelease
	instance *fakeInstance
	web      *httptest.Server
	reexec   []string
	detached [][]string
	// chowned is each path a computer's install handed over, with the uid:gid it got.
	chowned map[string]string
	t3      *fakeT3
}

// fakeT3 is T3 Code's descriptor on a loopback port of its own, answering only while up.
type fakeT3 struct {
	srv *httptest.Server
	up  atomic.Bool
}

func newFakeT3(t *testing.T) *fakeT3 {
	t.Helper()
	f := &fakeT3{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !f.up.Load() || r.URL.Path != "/.well-known/t3/environment" {
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		}
		_, _ = fmt.Fprint(w, `{"serverVersion":"0.0.46"}`) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeT3) port() int {
	return f.srv.Listener.Addr().(*net.TCPAddr).Port
}

var testTargets = []string{"linux-amd64", "darwin-arm64", "windows-amd64"}

// memoryDir is a folder in memory where the system has one: the installer flushes every record it writes, which on a
// busy disk is most of what a test that installs hundreds of times waits for.
func memoryDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/dev/shm", "nexul-install-test-")
	if err != nil {
		return t.TempDir()
	}
	t.Cleanup(func() { assert.NoError(t, os.RemoveAll(dir)) })
	return dir
}

func newTestHost(t *testing.T) *testHost {
	t.Helper()
	root := memoryDir(t)
	rel := &fakeRelease{files: map[string][]byte{}, unavailable: map[string]int{}}
	for _, target := range testTargets {
		ext := ""
		if strings.HasPrefix(target, "windows") {
			ext = ".exe"
		}
		for _, bin := range []string{"nexul", "nexul-server", "nexul-runner", "nexul-automations"} {
			rel.files[bin+"-"+target+ext] = []byte(bin + "-binary")
		}
	}
	srv := httptest.NewServer(rel.handler())
	t.Cleanup(srv.Close)
	inst := &fakeInstance{status: map[string]int{}, get: map[string]string{}}
	web := httptest.NewServer(inst.handler())
	t.Cleanup(web.Close)
	oo := newFakeOpenObserve(t, "v1.0.4")

	systemd := filepath.Join(root, "run-systemd")
	for _, dir := range []string{systemd, filepath.Join(root, "bin"), filepath.Join(root, "systemd"), filepath.Join(root, "sudoers.d"), filepath.Join(root, "LaunchDaemons")} {
		require.NoError(t, os.MkdirAll(dir, 0o755))
	}
	self := filepath.Join(root, "downloads", "nexul")
	require.NoError(t, os.MkdirAll(filepath.Dir(self), 0o755))
	require.NoError(t, os.WriteFile(self, []byte("this-binary"), 0o755))

	fe := &fakeExec{}
	out := &bytes.Buffer{}
	rel.files["t3-install.sh"] = []byte("#!/bin/sh\necho T3 Code's installer\n")
	th := &testHost{exec: fe, out: out, root: root, release: rel, instance: inst, web: web, chowned: map[string]string{}, t3: newFakeT3(t)}
	nextPort := 15080
	th.Host = &Host{
		Exec:           fe,
		HTTP:           srv.Client(),
		Out:            out,
		In:             bufio.NewReader(strings.NewReader("")),
		ReleaseURL:     srv.URL,
		T3InstallerURL: srv.URL + "/t3/t3-install.sh",
		Paths: Paths{
			Config:       filepath.Join(root, "etc", "nexul.conf"),
			BinDir:       filepath.Join(root, "bin"),
			UnitRoot:     filepath.Join(root, "opt"),
			Services:     filepath.Join(root, "systemd"),
			Daemons:      filepath.Join(root, "LaunchDaemons"),
			Sudoers:      filepath.Join(root, "sudoers.d"),
			Logs:         filepath.Join(root, "home", "Library", "Logs", "nexul"),
			ComposePlugs: filepath.Join(root, "cli-plugins"),
			SystemdProbe: systemd,
			UserPlugins:  filepath.Join(root, "home", ".docker", "cli-plugins"),
			DockerApp:    filepath.Join(root, "Applications", "Docker.app"),
			Libexec:      filepath.Join(root, "libexec"),
			Requests:     filepath.Join(root, "var-lib-nexul-computer"),
		},
		Home:        filepath.Join(root, "home"),
		PrependPath: func(string) {},
		GOOS:        "linux",
		GOARCH:      "amd64",
		Getuid:      func() int { return 0 },
		Hostname:    func() (string, error) { return "box-1", nil },
		PortFree:    func(int) bool { return true },
		DiskFree:    func(string) (int64, error) { return 1 << 40, nil },
		LookPath:    func(file string) (string, error) { return "/usr/bin/" + file, nil },
		Executable:  func() (string, error) { return self, nil },
		LookupUser: func(name string) (*user.User, error) {
			if name != "alice" {
				return nil, user.UnknownUserError(name)
			}
			return &user.User{Username: "alice", Uid: "1000", Gid: "1000", HomeDir: filepath.Join(root, "home")}, nil
		},
		CurrentUser: func() (*user.User, error) {
			return &user.User{Username: "alice", Uid: "1000", Gid: "1000", HomeDir: filepath.Join(root, "home")}, nil
		},
		LocalPort: func() (int, error) {
			nextPort++
			return nextPort - 1, nil
		},
		OpenObserve:   oo,
		HealthTimeout: time.Second,
		SteadyFor:     time.Millisecond,
		PollInterval:  time.Millisecond,
	}
	th.T3Port = th.t3.port()
	th.Reexec = func(path string, args []string) error {
		th.reexec = args
		return nil
	}
	th.Chown = func(path string, uid, gid int) error {
		th.chowned[path] = fmt.Sprintf("%d:%d", uid, gid)
		return nil
	}
	th.StartDetached = func(name string, args []string, logPath string) error {
		th.detached = append(th.detached, append([]string{name, logPath}, args...))
		return nil
	}
	th.set("docker version", "29.1.3", nil)
	th.set("docker compose version", "2.40.0", nil)
	th.set("sc.exe query", "", errors.New("does not exist"))
	return th
}

// newFakeOpenObserve serves an archive per test target holding a fake openobserve binary, pinned by its real sum.
func newFakeOpenObserve(t *testing.T, v string) OpenObserve {
	t.Helper()
	archives := map[string][]byte{}
	sums := map[string]string{}
	for _, target := range []string{"linux-amd64-musl", "darwin-arm64", "windows-amd64"} {
		name := fmt.Sprintf("openobserve-%s-%s.tar.gz", v, target)
		data := tarGz(t, "openobserve", []byte("openobserve-"+v))
		if strings.HasPrefix(target, "windows") {
			name = fmt.Sprintf("openobserve-%s-%s.zip", v, target)
			data = zipped(t, "openobserve.exe", []byte("openobserve-"+v))
		}
		archives["/"+v+"/"+name] = data
		sum := sha256.Sum256(data)
		sums[target] = hex.EncodeToString(sum[:])
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, ok := archives[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(data) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
	}))
	t.Cleanup(srv.Close)
	return OpenObserve{URL: srv.URL, Version: v, SHA256: sums}
}

func tarGz(t *testing.T, name string, data []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	require.NoError(t, tw.WriteHeader(&tar.Header{Name: "LICENSE", Mode: 0o644, Size: 2, Typeflag: tar.TypeReg}))
	_, err := tw.Write([]byte("no"))
	require.NoError(t, err)
	require.NoError(t, tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(data)), Typeflag: tar.TypeReg}))
	_, err = tw.Write(data)
	require.NoError(t, err)
	require.NoError(t, tw.Close())
	require.NoError(t, gz.Close())
	return buf.Bytes()
}

func zipped(t *testing.T, name string, data []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create(name)
	require.NoError(t, err)
	_, err = w.Write(data)
	require.NoError(t, err)
	require.NoError(t, zw.Close())
	return buf.Bytes()
}

func (th *testHost) set(prefix, out string, err error) { th.exec.set(prefix, out, err) }

// webPort is the fake instance's port; options using it pass the health check and reach its enroll endpoints.
func (th *testHost) webPort(t *testing.T) int {
	t.Helper()
	var port int
	_, err := fmt.Sscanf(th.web.URL[strings.LastIndex(th.web.URL, ":")+1:], "%d", &port)
	require.NoError(t, err)
	return port
}

// withVersion stamps version.Version for the rest of the test.
func withVersion(t *testing.T, v string) {
	t.Helper()
	orig := version.Version
	version.Version = v
	t.Cleanup(func() { version.Version = orig })
}

// missing makes LookPath fail for the named commands.
func (th *testHost) missing(names ...string) {
	th.LookPath = func(file string) (string, error) {
		for _, n := range names {
			if n == file {
				return "", errors.New("not found")
			}
		}
		return "/usr/bin/" + file, nil
	}
}

// bootedServer makes the fake server write the bundled hosts' enrollment codes, as a real one does at boot.
func (th *testHost) bootedServer(t *testing.T, dir string) {
	t.Helper()
	enroll := filepath.Join(dir, "data", "enroll")
	require.NoError(t, os.MkdirAll(enroll, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(enroll, "runner-instance"), []byte("nxe_runner\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(enroll, "automations-instance"), []byte("nxe_automations\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(enroll, "setup"), []byte("nxs_setup\n"), 0o600))
	th.instance.codes = map[string]string{
		"/api/runners/enroll": filepath.Join(enroll, "runner-instance"), "/api/automation-hosts/enroll": filepath.Join(enroll, "automations-instance"),
	}
}

// readFile is os.ReadFile for tests, as a string.
func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	return string(data)
}

// callsTo lists the recorded commands starting with prefix, in order.
func (f *fakeExec) callsTo(prefix string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, c := range f.calls {
		if strings.HasPrefix(c, prefix) {
			out = append(out, c)
		}
	}
	return out
}

// skipOnWindows skips a test of the Linux or macOS installer that cannot run on a Windows machine, saying why.
func skipOnWindows(t *testing.T, why string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip(why)
	}
}

// assertMode checks a file's permission bits; Windows has none to check, so every file reads 0666 there.
func assertMode(t *testing.T, want os.FileMode, path string, msgAndArgs ...any) {
	t.Helper()
	info, err := os.Stat(path)
	require.NoError(t, err)
	if runtime.GOOS == "windows" {
		return
	}
	assert.Equal(t, want, info.Mode().Perm(), msgAndArgs...)
}
