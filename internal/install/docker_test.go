package install

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEnsureDocker(t *testing.T) {
	t.Run("a running docker reports its version", func(t *testing.T) {
		th := newTestHost(t)
		v, err := th.ensureDocker(t.Context())
		require.NoError(t, err)
		assert.Equal(t, "29.1.3", v)
		assert.False(t, th.exec.ran("systemctl"))
	})

	t.Run("a missing docker is installed with Docker's script", func(t *testing.T) {
		th := newTestHost(t)
		th.missing("docker")
		script := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("echo installing docker")) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
		}))
		t.Cleanup(script.Close)
		th.DockerScriptURL = script.URL

		v, err := th.ensureDocker(t.Context())

		require.NoError(t, err)
		assert.Equal(t, "installed 29.1.3", v)
		assert.True(t, th.exec.ran("sh "+filepath.Join(os.TempDir(), "nexul-get-docker.sh")))
	})

	t.Run("a failing install script is reported", func(t *testing.T) {
		th := newTestHost(t)
		th.missing("docker")
		script := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
		t.Cleanup(script.Close)
		th.DockerScriptURL = script.URL
		th.set("sh ", "", errors.New("unsupported distribution"))

		_, err := th.ensureDocker(t.Context())
		require.ErrorContains(t, err, "unsupported distribution")
	})

	t.Run("docker from snap is refused", func(t *testing.T) {
		th := newTestHost(t)
		th.LookPath = func(string) (string, error) { return "/snap/bin/docker", nil }
		_, err := th.ensureDocker(t.Context())
		require.ErrorContains(t, err, "snap remove docker")
	})

	t.Run("a stopped daemon is started", func(t *testing.T) {
		th := newTestHost(t)
		th.set("docker info", "", errors.New("cannot connect to the docker daemon"))
		_, err := th.ensureDocker(t.Context())
		require.NoError(t, err)
		assert.True(t, th.exec.ran("systemctl enable --now docker"))
	})

	t.Run("a daemon that will not start is reported", func(t *testing.T) {
		th := newTestHost(t)
		th.set("docker info", "", errors.New("cannot connect"))
		th.set("systemctl enable --now docker", "", errors.New("unit not found"))
		_, err := th.ensureDocker(t.Context())
		require.ErrorContains(t, err, "daemon is not running")
	})
}

// An install that ends while Docker is being set up leaves its packages unpacked and not configured, and apt then refuses
// to install anything. This host is in that state until the two commands that finish it have run.
func halfInstalledPackages(t *testing.T, th *testHost) (mended func() bool) {
	t.Helper()
	configured, done := false, false
	refused := errors.New("dpkg was interrupted, you must manually run 'dpkg --configure -a' to correct the problem")
	th.set("dpkg --audit", `The following packages have been unpacked but not yet configured.
They must be configured using dpkg --configure or the configure
menu option in dselect for them to work:
 docker-ce            Docker: the open-source application container engine
 libgdbm6t64:amd64    GNU dbm database routines (runtime version)
`, nil)
	th.set("docker info", "", errors.New("cannot connect to the docker daemon"))
	th.set("systemctl enable --now docker", "", errors.New("unit docker.service not found"))
	th.set("apt-get", "", refused)
	th.set("sh ", "", refused)
	th.exec.onRun = func(line string) {
		if line == "dpkg --force-confdef --force-confold --configure -a" {
			configured = true
			assert.Contains(t, th.out.String(), "Finishing packages an earlier install left half set up: docker-ce, libgdbm6t64:amd64\n", "said before it is done")
		}
		if configured && line == "apt-get -o Dpkg::Options::=--force-confdef -o Dpkg::Options::=--force-confold install -y -qq --no-remove -f" {
			done = true
			for _, command := range []string{"dpkg --audit", "docker info", "systemctl enable --now docker", "apt-get", "sh "} {
				th.set(command, "", nil)
			}
		}
	}
	return func() bool { return done }
}

func TestEnsureDocker_AnInstallCutShortWhileItWasSetUp_IsFinished(t *testing.T) {
	for _, tt := range []struct {
		name       string
		missing    []string
		wantScript bool
	}{
		{name: "everything unpacked"},
		{name: "the engine had not come yet", missing: []string{"dockerd"}, wantScript: true},
		{name: "docker had not come yet", missing: []string{"docker", "dockerd"}, wantScript: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			th := newTestHost(t)
			th.missing(tt.missing...)
			script := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
			t.Cleanup(script.Close)
			th.DockerScriptURL = script.URL
			mended := halfInstalledPackages(t, th)

			v, err := th.ensureDocker(t.Context())

			require.NoError(t, err)
			assert.Contains(t, v, "29.1.3")
			assert.True(t, mended())
			assert.Equal(t, tt.wantScript, th.exec.ran("sh "))
		})
	}
}

func TestEnsurePackage_OverPackagesLeftHalfSetUp_FinishesThemFirst(t *testing.T) {
	th := newTestHost(t)
	th.missing("git")
	mended := halfInstalledPackages(t, th)

	_, err := th.ensurePackage(t.Context(), "git")

	require.NoError(t, err)
	assert.True(t, mended())
	assert.True(t, th.exec.ran("apt-get install -y -qq git"))
}

func TestMendPackages_ThatCannotBeFinished_SaysSo(t *testing.T) {
	th := newTestHost(t)
	halfInstalledPackages(t, th)
	th.exec.onRun = nil

	_, err := th.ensureDocker(t.Context())

	require.ErrorContains(t, err, "finish the packages an earlier install left half set up")
	assert.False(t, th.exec.ran("sh "))
}

func TestEnsureCompose(t *testing.T) {
	t.Run("an installed plugin reports its version", func(t *testing.T) {
		th := newTestHost(t)
		v, err := th.ensureCompose(t.Context())
		require.NoError(t, err)
		assert.Equal(t, "2.40.0", v)
	})

	t.Run("Ubuntu's docker.io gets docker-compose-v2 after Docker's package is not found", func(t *testing.T) {
		th := newTestHost(t)
		installed := false
		th.set("docker compose version", "", errors.New("'compose' is not a docker command"))
		th.set("apt-get install -y -qq docker-compose-plugin", "", errors.New("Unable to locate package"))
		th.exec.onRun = func(line string) {
			if line == "apt-get install -y -qq docker-compose-v2" {
				installed = true
				th.set("docker compose version", "2.37.1", nil)
			}
		}

		v, err := th.ensureCompose(t.Context())

		require.NoError(t, err)
		assert.True(t, installed)
		assert.Equal(t, "installed 2.37.1 (docker-compose-v2)", v)
		assert.Equal(t, 1, strings.Count(strings.Join(th.exec.calls, "\n"), "apt-get update"), "apt-get update runs once")
	})

	t.Run("no package works, so the plugin is downloaded and verified", func(t *testing.T) {
		th := newTestHost(t)
		th.missing("apt-get", "dnf", "yum", "zypper", "pacman", "apk")
		th.set("docker compose version", "", errors.New("missing"))
		plugin := []byte("compose-plugin")
		sum := sha256.Sum256(plugin)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, ".sha256") {
				_, _ = fmt.Fprintf(w, "%s *docker-compose-linux-x86_64\n", hex.EncodeToString(sum[:])) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
				return
			}
			_, _ = w.Write(plugin) //nolint:errcheck // a fake peer's failed write reaches the test as the client's error
		}))
		t.Cleanup(srv.Close)
		th.ComposeURL = srv.URL
		th.exec.onRun = func(line string) {
			if _, err := os.Stat(filepath.Join(th.Paths.ComposePlugs, "docker-compose")); err == nil {
				th.set("docker compose version", "2.40.0", nil)
			}
		}

		v, err := th.ensureCompose(t.Context())

		require.NoError(t, err)
		assert.Equal(t, "installed 2.40.0", v)
		got, err := os.ReadFile(filepath.Join(th.Paths.ComposePlugs, "docker-compose"))
		require.NoError(t, err)
		assert.Equal(t, plugin, got)
	})

	t.Run("a CPU without a compose build is reported", func(t *testing.T) {
		th := newTestHost(t)
		th.GOARCH = "riscv64"
		th.missing("apt-get", "dnf", "yum", "zypper", "pacman", "apk")
		th.set("docker compose version", "", errors.New("missing"))
		_, err := th.ensureCompose(t.Context())
		require.ErrorContains(t, err, "riscv64")
	})
}

func TestEnsurePackage(t *testing.T) {
	t.Run("a present command is left alone", func(t *testing.T) {
		th := newTestHost(t)
		v, err := th.ensurePackage(t.Context(), "git")
		require.NoError(t, err)
		assert.Equal(t, "present", v)
		assert.Empty(t, th.exec.calls)
	})
	t.Run("a missing command is installed with the host's package manager", func(t *testing.T) {
		th := newTestHost(t)
		th.missing("git", "apt-get")
		v, err := th.ensurePackage(t.Context(), "git")
		require.NoError(t, err)
		assert.Equal(t, "installed", v)
		assert.True(t, th.exec.ran("dnf install -y -q git"))
	})
	t.Run("no package manager is an error naming the command", func(t *testing.T) {
		th := newTestHost(t)
		th.missing("git", "apt-get", "dnf", "yum", "zypper", "pacman", "apk")
		_, err := th.ensurePackage(t.Context(), "git")
		require.ErrorContains(t, err, "git is missing")
	})
	t.Run("a failing apt-get update stops the install", func(t *testing.T) {
		th := newTestHost(t)
		th.missing("git")
		th.set("apt-get update", "", errors.New("temporary failure resolving"))
		_, err := th.ensurePackage(t.Context(), "git")
		require.ErrorContains(t, err, "temporary failure")
	})
}

func TestReleaseAsset(t *testing.T) {
	t.Run("a checksum mismatch keeps the old file", func(t *testing.T) {
		th := newTestHost(t)
		th.release.checksum = map[string]string{"nexul-runner-linux-amd64": strings.Repeat("0", 64)}
		dest := filepath.Join(th.root, "bin", "nexul-runner")
		require.NoError(t, os.WriteFile(dest, []byte("old"), 0o755))

		err := th.releaseAsset(t.Context(), "v0.2.1", "nexul-runner-linux-amd64", dest)

		require.ErrorContains(t, err, "checksum mismatch")
		got, readErr := os.ReadFile(dest)
		require.NoError(t, readErr)
		assert.Equal(t, "old", string(got))
		assert.NoFileExists(t, dest+".download")
	})
	t.Run("a file the checksums do not list is refused", func(t *testing.T) {
		th := newTestHost(t)
		err := th.releaseAsset(t.Context(), "v0.2.1", "nexul-runner-linux-arm64", filepath.Join(th.root, "x"))
		require.ErrorContains(t, err, "lists no checksum")
	})
	t.Run("a missing release is an HTTP error", func(t *testing.T) {
		th := newTestHost(t)
		th.ReleaseURL += "/missing"
		srv := httptest.NewServer(http.NotFoundHandler())
		t.Cleanup(srv.Close)
		th.ReleaseURL = srv.URL
		err := th.releaseAsset(t.Context(), "v9.9.9", "nexul-linux-amd64", filepath.Join(th.root, "x"))
		require.ErrorContains(t, err, "404")
	})
}
