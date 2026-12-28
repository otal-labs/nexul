package install

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/hostcred"
)

// sudoFromAlice makes the test host root under sudo, typed by alice (uid 1000, home th.Home), whose T3 Code answers
// on its own port. What root deletes as alice through runuser is really deleted.
func (th *testHost) sudoFromAlice(t *testing.T) {
	t.Helper()
	th.Getuid = func() int { return 0 }
	t.Setenv("SUDO_USER", "alice")
	withVersion(t, "v0.3.1")
	th.missing("t3")
	th.t3.up.Store(true)
	th.aliceHas(t, ".t3/userdata/server-runtime.json", fmt.Sprintf(`{"version":1,"port":%d}`, th.t3.port()), 0o600)
	th.exec.onRun = func(line string) {
		for _, rm := range []string{"runuser -u alice -- rm -rf ", "runuser -u alice -- rm -f "} {
			if paths, ok := strings.CutPrefix(line, rm); ok {
				for _, path := range strings.Fields(paths) {
					require.NoError(t, os.RemoveAll(path))
				}
			}
		}
	}
}

// aliceHas puts a file of alice's own in her home, owned by her as everything she made is.
func (th *testHost) aliceHas(t *testing.T, rel, content string, mode os.FileMode) {
	t.Helper()
	path := filepath.Join(th.Home, rel)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(content), mode))
	for p := path; p != th.Home; p = filepath.Dir(p) {
		th.chowned[p] = "1000:1000"
	}
}

// computerToken is a token as Add a computer signs it, naming server; the installer reads it but never checks it.
func computerToken(t *testing.T, server string) string {
	t.Helper()
	token, err := hostcred.SignToken(map[string]any{"server": server, "code": "nxe_code", "computer": "c-laptop", "exp": 4102444800}, []byte("instance key"))
	require.NoError(t, err)
	return token
}

func (th *testHost) installComputer(t *testing.T) error {
	t.Helper()
	return th.runInstall(t.Context(), []string{"computer", "--token", computerToken(t, th.web.URL+"/")})
}

// assertHomeIsAlices fails for anything under alice's home the install made and left root's.
func assertHomeIsAlices(t *testing.T, th *testHost) {
	t.Helper()
	err := filepath.WalkDir(th.Home, func(path string, _ fs.DirEntry, err error) error {
		if err != nil || path == th.Home {
			return err
		}
		assert.Equal(t, "1000:1000", th.chowned[path], path)
		return nil
	})
	if !os.IsNotExist(err) {
		require.NoError(t, err)
	}
}

func TestInstallComputer_RunsTheRunnerAsASystemServiceOfThePersonWhoTypedSudo(t *testing.T) {
	th := newTestHost(t)
	th.sudoFromAlice(t)

	require.NoError(t, th.installComputer(t))

	enroll := th.instance.calls("/api/runners/enroll")
	require.Len(t, enroll, 1)
	assert.Equal(t, map[string]string{"token": computerToken(t, th.web.URL+"/"), "os": "linux", "arch": "amd64", "version": "v0.3.1", "machine": "box-1"}, enroll[0].body,
		"the whole token goes to the instance it names, which checks it; the code names the runner, so no name is sent")
	dir := filepath.Join(th.Home, ".local", "share", "nexul", "computer")
	ctl := filepath.Join(th.Home, ".local", "bin", "nexul")
	assert.Equal(t, "this-binary", readFile(t, ctl), "the nexul command lands in alice's ~/.local/bin")
	assert.Equal(t, "nexul-runner-binary", readFile(t, filepath.Join(dir, "nexul-runner")))
	assert.Equal(t, "cred-laptop\n", readFile(t, filepath.Join(dir, "credential")))
	for _, f := range []string{"credential", "env"} {
		assertMode(t, 0o600, filepath.Join(dir, f), f)
	}
	env, err := readEnvFile(filepath.Join(dir, "env"))
	require.NoError(t, err)
	assert.Equal(t, map[string]string{
		"NEXUL_SERVER_URL":      th.web.URL,
		"NEXUL_CREDENTIAL_FILE": filepath.Join(dir, "credential"),
		"NEXUL_CTL":             ctl,
		"NEXUL_RUNNER_NAME":     "computer-ab12cd34",
		"NEXUL_RUNNER_MODE":     "personal",
	}, env)
	unitFile := filepath.Join(th.Paths.Services, "nexul-computer.service")
	assert.Equal(t, `[Unit]
Description=Nexul computer runner
Wants=network-online.target
After=network-online.target

[Service]
User=alice
EnvironmentFile=`+filepath.Join(dir, "env")+`
WorkingDirectory=`+dir+`
ExecStart=`+filepath.Join(dir, "nexul-runner")+`
RestartPreventExitStatus=0
Restart=always
RestartSec=5

[Install]
WantedBy=multi-user.target
`, readFile(t, unitFile))
	assert.Equal(t, []string{"systemctl daemon-reload", "systemctl enable --now nexul-computer-cleanup.path",
		"systemctl daemon-reload", "systemctl enable nexul-computer.service", "systemctl restart nexul-computer.service"},
		th.exec.callsTo("systemctl"))
	assertHomeIsAlices(t, th)
	assert.NotContains(t, th.chowned, unitFile, "the service definition stays root's")
	requests := filepath.Join(th.root, "var-lib-nexul-computer")
	assert.Equal(t, `[Unit]
Description=Remove the Nexul computer runner when it asks

[Path]
PathExists=`+filepath.Join(requests, "remove-requested")+`
Unit=nexul-computer-cleanup.service

[Install]
WantedBy=multi-user.target
`, readFile(t, filepath.Join(th.Paths.Services, "nexul-computer-cleanup.path")))
	cleanupExe := filepath.Join(th.root, "libexec", "nexul-computer-uninstall")
	assert.Equal(t, `[Unit]
Description=Remove the Nexul computer runner

[Service]
Type=oneshot
ExecStart=`+cleanupExe+` uninstall computer --cleanup-for alice
`, readFile(t, filepath.Join(th.Paths.Services, "nexul-computer-cleanup.service")))
	assert.Equal(t, "this-binary", readFile(t, cleanupExe), "the cleanup runs root's own copy, never the one in alice's home")
	assert.NotContains(t, th.chowned, cleanupExe)
	assert.Equal(t, "1000:1000", th.chowned[requests], "only the request folder is alice's to write in")
	assert.False(t, th.exec.ran("loginctl"), "a system service needs no lingering")
	assert.False(t, th.exec.ran("docker"), "a computer needs no Docker")
	assert.NoDirExists(t, filepath.Join(th.root, "opt"), "nothing goes where the deploy services live")
	assert.Contains(t, th.out.String(), "Remove it      nexul uninstall computer")
}

func TestInstallComputer_InstallsOnlyForAPersonWhoTypedSudo(t *testing.T) {
	tests := []struct {
		name     string
		uid      int
		sudoUser string
		wantErr  string
	}{
		{"run without sudo", 1000, "", "run this with sudo"},
		{"a root login, with no SUDO_USER", 0, "", "from your own account with sudo, not as root"},
		{"sudo from root", 0, "root", "from your own account with sudo, not as root"},
		{"an account this machine cannot look up", 0, "bob", "look up bob"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			th := newTestHost(t)
			withVersion(t, "v0.3.1")
			th.Getuid = func() int { return tt.uid }
			t.Setenv("SUDO_USER", tt.sudoUser)

			require.ErrorContains(t, th.installComputer(t), tt.wantErr)

			assert.Empty(t, th.exec.calls)
			assert.Empty(t, th.instance.calls("/api/runners/enroll"), "the code is not spent")
			assert.NoDirExists(t, th.Home)
			assert.NoFileExists(t, filepath.Join(th.Paths.Services, "nexul-computer.service"))
		})
	}
}

func TestInstallComputer_Failures(t *testing.T) {
	tests := []struct {
		name    string
		setup   func(th *testHost)
		args    []string
		wantErr string
	}{
		{"neither Linux, macOS nor Windows", func(th *testHost) { th.GOOS = "freebsd" }, nil, "runs on Linux, macOS and Windows, not freebsd"},
		{"no token", func(*testHost) {}, []string{"computer"}, "not a computer token"},
		{"a token that is no JWT", func(*testHost) {}, []string{"computer", "--token", "nxe_code"}, "not a computer token"},
		{"a token naming no address", func(*testHost) {}, []string{"computer", "--token", computerToken(t, "nexul.example.com")}, "names no instance address"},
		{"a used code", func(th *testHost) { th.instance.status["/api/runners/enroll"] = http.StatusUnauthorized }, nil, "make a new one with Add a computer"},
		{"a runner's code", func(th *testHost) {
			th.instance.status["/api/runners/enroll"] = http.StatusConflict
			th.instance.body = map[string]string{"/api/runners/enroll": `{"message":"conflict: this code enrolls a runner, not a computer","code":"runner_code"}`}
		}, nil, "refused the enrollment code: conflict: this code enrolls a runner, not a computer"},
		{"a conflict from an instance that gives no reason", func(th *testHost) {
			th.instance.status["/api/runners/enroll"] = http.StatusConflict
		}, nil, "it does not add a computer"},
		{"another account's runner on this computer", func(th *testHost) {
			require.NoError(t, os.WriteFile(filepath.Join(th.Paths.Services, "nexul-computer.service"), []byte("[Unit]\n"), 0o644))
		}, nil, "installed for another account"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			th := newTestHost(t)
			th.sudoFromAlice(t)
			tt.setup(th)
			args := tt.args
			if args == nil {
				args = []string{"computer", "--token", computerToken(t, th.web.URL)}
			}

			require.ErrorContains(t, th.runInstall(t.Context(), args), tt.wantErr)

			assert.NoDirExists(t, filepath.Join(th.Home, ".local", "share", "nexul", "computer"), "a failed install leaves no runner behind")
			assertHomeIsAlices(t, th)
		})
	}
}

// The code is spent by then, and the instance refuses a new one for a computer that has a runner.
func TestInstallComputer_ThatFailsOnceItsCodeIsSpent_CanBeAddedAgain(t *testing.T) {
	for name, tt := range map[string]struct {
		setUp func(t *testing.T, th *testHost)
		fails string
	}{
		"enable":        {setUp: func(t *testing.T, th *testHost) { th.sudoFromAlice(t) }, fails: "systemctl enable nexul-computer"},
		"restart":       {setUp: func(t *testing.T, th *testHost) { th.sudoFromAlice(t) }, fails: "systemctl restart nexul-computer"},
		"enable, a Mac": {setUp: func(t *testing.T, th *testHost) { th.onAMac(t) }, fails: "launchctl enable system/io.nexul.nexul-computer"},
	} {
		t.Run(name, func(t *testing.T) {
			th := newTestHost(t)
			tt.setUp(t, th)
			th.exec.answers[tt.fails] = fakeAnswer{err: errors.New("exit status 1")}

			require.Error(t, th.installComputer(t))

			assert.Len(t, th.instance.calls("/api/runners/self/remove"), 1)
			assert.NoFileExists(t, th.computerService())
			delete(th.exec.answers, tt.fails)
			require.NoError(t, th.installComputer(t))
			assert.Len(t, th.instance.calls("/api/runners/enroll"), 2)
		})
	}
}

func TestInstallComputer_ThatFailsAndCannotTellTheInstance_SaysWhatIsLeftToDo(t *testing.T) {
	th := newTestHost(t)
	th.sudoFromAlice(t)
	th.exec.answers["systemctl enable nexul-computer"] = fakeAnswer{err: errors.New("exit status 1")}
	th.instance.status = map[string]int{"/api/runners/self/remove": 500}

	require.ErrorContains(t, th.installComputer(t), "remove this computer there before you add it again")
}

func TestInstallComputer_ConnectsTheRunnerBeforeInstallingT3Code(t *testing.T) {
	tests := []struct {
		name       string
		windows    bool
		installsT3 string
		startsRun  string
	}{
		{"linux", false, "install.sh", "systemctl restart nexul-computer.service"},
		{"windows", true, "winget install", "schtasks.exe /run /tn nexul-computer"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			th := newTestHost(t)
			th.sudoFromAlice(t)
			dir := filepath.Join(th.Home, ".local", "share", "nexul", "computer")
			if tt.windows {
				th.onWindows(t)
				dir = filepath.Join(th.Home, "AppData", "Local", "Nexul", "computer")
			}
			t3Nothing(t, th)
			actAsAlice(t, th)
			installT3, record := th.exec.onRun, map[string]bool{}
			th.exec.onRun = func(line string) {
				if strings.Contains(line, tt.installsT3) {
					record["runner started first"] = th.exec.ran(tt.startsRun)
					record["marked while installing"] = fileExists(filepath.Join(dir, "t3-installing"))
				}
				installT3(line)
			}

			require.NoError(t, th.installComputer(t))

			assert.Equal(t, map[string]bool{"runner started first": true, "marked while installing": true}, record)
			assert.NoFileExists(t, filepath.Join(dir, "t3-installing"), "the marker goes once T3 Code is installed")
			out := th.out.String()
			assert.Less(t, strings.Index(out, "Runner ...."), strings.Index(out, "T3 Code ...."), out)
		})
	}

	t.Run("a T3 Code it finds leaves no marker", func(t *testing.T) {
		th := newTestHost(t)
		th.sudoFromAlice(t)
		marked := false
		th.exec.onRun = func(string) {
			marked = marked || fileExists(filepath.Join(th.Home, ".local", "share", "nexul", "computer", "t3-installing"))
		}

		require.NoError(t, th.installComputer(t))

		assert.False(t, marked)
	})

	t.Run("T3 Code failing to install leaves the runner connected and no marker", func(t *testing.T) {
		th := newTestHost(t)
		th.onWindows(t)
		t3Nothing(t, th)
		th.exec.set("winget install", "", errors.New("exit status 0x80070005"))
		dir := filepath.Join(th.Home, "AppData", "Local", "Nexul", "computer")

		require.ErrorContains(t, th.installComputer(t), "0x80070005")

		assert.FileExists(t, filepath.Join(dir, "unit.json"), "the runner stays; running the command again keeps it")
		assert.True(t, th.exec.ran("schtasks.exe /run /tn nexul-computer"))
		assert.NoFileExists(t, filepath.Join(dir, "t3-installing"))
	})
}

func TestInstallComputer_Again_KeepsTheRunnerAndPutsBackWhatIsGone(t *testing.T) {
	const (
		taskQuery = "schtasks.exe /query /tn nexul-computer /fo csv /nh"
		taskRun   = "schtasks.exe /run /tn nexul-computer"
		restart   = "systemctl restart nexul-computer.service"
	)
	tests := []struct {
		name     string
		windows  bool
		between  func(t *testing.T, th *testHost, dir string)
		wantRan  []string
		wantSkip []string
		wantOut  string
	}{
		{"linux, running: left as it is", false, func(_ *testing.T, th *testHost, _ string) {
			th.exec.set("systemctl is-active nexul-computer.service", "active", nil)
		}, nil, []string{restart}, "already installed and running"},
		{"linux, running, cut short while it was put back: finished", false, func(t *testing.T, th *testHost, dir string) {
			record := filepath.Join(dir, "unit.json")
			marked := strings.Replace(readFile(t, record), "{", `{"pending": true,`, 1)
			require.NoError(t, os.WriteFile(record, []byte(marked), 0o600))
			th.exec.set("systemctl is-active nexul-computer.service", "active", nil)
		}, []string{"systemctl enable --now " + cleanupUnit + ".path", restart}, nil, "already installed, started again"},
		{"linux, stopped: started again", false, func(_ *testing.T, th *testHost, _ string) {
			th.exec.set("systemctl is-active nexul-computer.service", "inactive", errors.New("exit status 3"))
		}, []string{restart}, nil, "already installed, started again"},
		{"windows, running: left as it is", true, func(_ *testing.T, th *testHost, _ string) {
			th.exec.set(taskQuery, `"\nexul-computer","N/A","Running"`, nil)
		}, nil, []string{taskRun}, "already installed and running"},
		{"windows, its task and command deleted: both put back and started", true, func(t *testing.T, th *testHost, dir string) {
			require.NoError(t, os.Remove(filepath.Join(filepath.Dir(dir), "nexul.exe")))
			th.exec.set(taskQuery, "", errors.New("exit status 1"))
		}, []string{taskRun}, nil, "already installed, started again"},
		{"windows, its runner deleted: downloaded again and started", true, func(t *testing.T, th *testHost, dir string) {
			require.NoError(t, os.Remove(filepath.Join(dir, "nexul-runner.exe")))
			th.exec.set(taskQuery, `"\nexul-computer","N/A","Ready"`, nil)
		}, []string{taskRun}, nil, "already installed, started again"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			th := newTestHost(t)
			th.sudoFromAlice(t)
			dir := filepath.Join(th.Home, ".local", "share", "nexul", "computer")
			runner := filepath.Join(dir, "nexul-runner")
			if tt.windows {
				th.onWindows(t)
				dir = filepath.Join(th.Home, "AppData", "Local", "Nexul", "computer")
				runner = filepath.Join(dir, "nexul-runner.exe")
			}
			require.NoError(t, th.installComputer(t))
			tt.between(t, th, dir)
			th.exec.calls = nil
			th.out.Reset()

			require.NoError(t, th.installComputer(t))

			assert.Len(t, th.instance.calls("/api/runners/enroll"), 1, "the second token is not spent")
			assert.Equal(t, "cred-laptop\n", readFile(t, filepath.Join(dir, "credential")), "the runner keeps its credential")
			assert.FileExists(t, runner)
			if tt.windows {
				assert.FileExists(t, filepath.Join(filepath.Dir(dir), "nexul.exe"), "the command step puts the command back")
			}
			for _, c := range tt.wantRan {
				assert.True(t, th.exec.ran(c), c)
			}
			for _, c := range tt.wantSkip {
				assert.False(t, th.exec.ran(c), c)
			}
			assert.Contains(t, th.out.String(), "nexul-computer, computer-ab12cd34, "+tt.wantOut)
		})
	}

	refusals := []struct {
		name    string
		change  func(t *testing.T, dir string)
		wantErr string
	}{
		{"enrolled with another instance", func(t *testing.T, dir string) {
			path := filepath.Join(dir, "unit.json")
			var u Unit
			require.NoError(t, json.Unmarshal([]byte(readFile(t, path)), &u))
			u.Env["NEXUL_SERVER_URL"] = "https://other.example.com"
			data, err := json.Marshal(u)
			require.NoError(t, err)
			require.NoError(t, os.WriteFile(path, data, 0o600))
		}, "already has its runner, for https://other.example.com"},
		{"its credential gone", func(t *testing.T, dir string) {
			require.NoError(t, os.Remove(filepath.Join(dir, "credential")))
		}, "has lost its credential"},
	}
	for _, tt := range refusals {
		t.Run(tt.name, func(t *testing.T) {
			th := newTestHost(t)
			th.sudoFromAlice(t)
			require.NoError(t, th.installComputer(t))
			dir := filepath.Join(th.Home, ".local", "share", "nexul", "computer")
			tt.change(t, dir)

			require.ErrorContains(t, th.installComputer(t), tt.wantErr)

			assert.Len(t, th.instance.calls("/api/runners/enroll"), 1, "the second token is not spent")
			assert.FileExists(t, filepath.Join(dir, "unit.json"), "the runner already there stays")
		})
	}
}

// userServiceInstall lays out a runner as an earlier release installed it: its record under alice's home and a
// systemd user unit, with no system service.
func userServiceInstall(t *testing.T, th *testHost) (dir, userUnit string) {
	t.Helper()
	dir = filepath.Join(th.Home, ".local", "share", "nexul", "computer")
	require.NoError(t, os.MkdirAll(dir, 0o700))
	cred := filepath.Join(dir, "credential")
	require.NoError(t, os.WriteFile(cred, []byte("cred-laptop\n"), 0o600))
	u := Unit{Name: "nexul-computer", Kind: kindComputer, Host: "computer-ab12cd34", Version: "v0.3.0", Dir: dir, WorkDir: dir,
		Exec: filepath.Join(dir, "nexul-runner"), Env: map[string]string{"NEXUL_SERVER_URL": th.web.URL, "NEXUL_CREDENTIAL_FILE": cred}}
	data, err := json.Marshal(u)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "unit.json"), data, 0o600))
	userUnit = filepath.Join(th.Home, ".config", "systemd", "user", "nexul-computer.service")
	require.NoError(t, os.MkdirAll(filepath.Dir(userUnit), 0o755))
	require.NoError(t, os.WriteFile(userUnit, []byte("[Unit]\n"), 0o644))
	return dir, userUnit
}

func TestInstallComputer_MovesAUserServiceToTheSystemServiceKeepingItsRunner(t *testing.T) {
	th := newTestHost(t)
	th.sudoFromAlice(t)
	dir, userUnit := userServiceInstall(t, th)

	require.NoError(t, th.installComputer(t))

	assert.Empty(t, th.instance.calls("/api/runners/enroll"), "the runner keeps its credential, so the computer keeps its row")
	assert.Equal(t, "cred-laptop\n", readFile(t, filepath.Join(dir, "credential")))
	assert.True(t, th.exec.ran("runuser -u alice -- env XDG_RUNTIME_DIR=/run/user/1000 systemctl --user disable --now nexul-computer.service"))
	assert.NoFileExists(t, userUnit)
	assert.Contains(t, readFile(t, filepath.Join(th.Paths.Services, "nexul-computer.service")), "\nUser=alice\n")
	assert.Contains(t, readFile(t, filepath.Join(dir, "unit.json")), `"user": "alice"`)
	assert.Equal(t, "1000:1000", th.chowned[filepath.Join(dir, "unit.json")], "the rewritten record stays alice's")
	assert.Contains(t, th.out.String(), "moved from your user service")
	assert.FileExists(t, filepath.Join(th.Paths.Services, "nexul-computer-cleanup.path"), "a moved runner can ask for its removal too")
}

// assertNothingLeft fails for any piece of a computer's install still on the machine.
func assertNothingLeft(t *testing.T, th *testHost) {
	t.Helper()
	for _, path := range []string{
		filepath.Join(th.Paths.Services, "nexul-computer.service"),
		filepath.Join(th.Paths.Services, "nexul-computer-cleanup.path"),
		filepath.Join(th.Paths.Services, "nexul-computer-cleanup.service"),
		filepath.Join(th.root, "libexec", "nexul-computer-uninstall"),
		filepath.Join(th.root, "var-lib-nexul-computer"),
		filepath.Join(th.Home, ".local", "share", "nexul", "computer"),
		filepath.Join(th.Home, ".local", "bin", "nexul"),
		filepath.Join(th.Home, ".config", "systemd", "user", "nexul-computer.service"),
	} {
		assert.NoFileExists(t, path)
		assert.NoDirExists(t, path)
	}
}

func TestUninstallComputer_UnderSudo_RemovesEverythingAndTellsTheInstance(t *testing.T) {
	th := newTestHost(t)
	th.sudoFromAlice(t)
	require.NoError(t, th.installComputer(t))

	require.NoError(t, th.runUninstall(t.Context(), []string{"computer", "--yes"}))

	remove := th.instance.calls("/api/runners/self/remove")
	require.Len(t, remove, 1)
	assert.Equal(t, "Bearer cred-laptop", remove[0].auth)
	assertNothingLeft(t, th)
	assert.True(t, th.exec.ran("runuser -u alice -- rm -rf"), "alice's files go as alice, so a link in her home leads root nowhere")
	assert.Contains(t, th.out.String(), "the instance was told")
}

func TestUninstallComputer_RemovesAUserServiceAnEarlierReleaseLeft(t *testing.T) {
	th := newTestHost(t)
	th.sudoFromAlice(t)
	userServiceInstall(t, th)

	require.NoError(t, th.runUninstall(t.Context(), []string{"computer", "--yes"}))

	assert.True(t, th.exec.ran("runuser -u alice -- env XDG_RUNTIME_DIR=/run/user/1000 systemctl --user disable --now nexul-computer.service"))
	assertNothingLeft(t, th)
}

func TestUninstallComputer_TheCleanupRemovesOnlyTheInstallWhateverTheRequestSays(t *testing.T) {
	th := newTestHost(t)
	th.sudoFromAlice(t)
	require.NoError(t, th.installComputer(t))
	elsewhere := filepath.Join(th.root, "etc", "precious")
	require.NoError(t, os.MkdirAll(elsewhere, 0o755))
	request := filepath.Join(th.root, "var-lib-nexul-computer", "remove-requested")
	require.NoError(t, os.WriteFile(request, []byte(elsewhere+"\n--cleanup-for bob\n"), 0o600))
	secret := filepath.Join(elsewhere, "secret")
	require.NoError(t, os.WriteFile(secret, []byte("root's secret"), 0o600))
	record := filepath.Join(th.Home, ".local", "share", "nexul", "computer", "unit.json")
	require.NoError(t, os.WriteFile(record, []byte(`{"name":"nexul-computer","dir":"`+elsewhere+`","env":{"NEXUL_CREDENTIAL_FILE":"`+secret+`","NEXUL_SERVER_URL":"`+th.web.URL+`"}}`), 0o600))
	t.Setenv("SUDO_USER", "")
	th.exec.calls = nil

	require.NoError(t, th.runUninstall(t.Context(), []string{"computer", "--cleanup-for", "alice"}))

	assertNothingLeft(t, th)
	assert.FileExists(t, secret, "neither the request nor alice's record steers what root removes")
	assert.Empty(t, th.instance.calls("/api/runners/self/remove"), "root sends no credential anywhere alice's record names")
	require.NoError(t, th.runUninstall(t.Context(), []string{"computer", "--cleanup-for", "alice"}), "a second run finds nothing left and is fine")
}

func TestUninstallComputer_AsThePerson_AsksTheCleanup(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		wantTold int
	}{
		{"a removed runner, with --detach", []string{"computer", "--detach"}, 0},
		{"the person, without sudo", []string{"computer", "--yes"}, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			th := newTestHost(t)
			th.sudoFromAlice(t)
			require.NoError(t, th.installComputer(t))
			th.Getuid = func() int { return 1000 }
			th.exec.calls = nil

			require.NoError(t, th.runUninstall(t.Context(), tt.args))

			assert.FileExists(t, filepath.Join(th.root, "var-lib-nexul-computer", "remove-requested"))
			assert.Empty(t, th.exec.calls, "no sudo is tried: the root path unit does the removal")
			assert.Len(t, th.instance.calls("/api/runners/self/remove"), tt.wantTold)
		})
	}
}

func TestUninstallComputer_Refusals(t *testing.T) {
	th := newTestHost(t)
	withVersion(t, "v0.3.1")
	t.Setenv("SUDO_USER", "")
	require.ErrorContains(t, th.runUninstall(t.Context(), []string{"computer", "--yes"}), "not as root")
	require.ErrorContains(t, th.runUninstall(t.Context(), []string{"computer", "--cleanup-for", "bob"}), "look up bob")
	th.Getuid = func() int { return 1000 }
	require.ErrorContains(t, th.runUninstall(t.Context(), []string{"computer", "--cleanup-for", "alice"}), "runs as root")
	require.ErrorContains(t, th.runUninstall(t.Context(), []string{"computer", "--detach"}), "sudo ~/.local/bin/nexul uninstall computer",
		"a computer installed without the cleanup says how to remove it")
	th.sudoFromAlice(t)
	require.ErrorContains(t, th.runUninstall(t.Context(), []string{"computer", "--yes"}), "no Nexul runner installed for alice")
	require.ErrorContains(t, th.runUninstall(t.Context(), []string{"computer", "extra"}), `"extra"`)
	require.NoError(t, th.installComputer(t))
	require.ErrorContains(t, th.runUninstall(t.Context(), []string{"computer"}), "--yes")
	assert.FileExists(t, filepath.Join(th.Home, ".local", "share", "nexul", "computer", "unit.json"))
}

func TestInstallHost_AComputersCodeIsRefusedInTheInstancesWords(t *testing.T) {
	th := newTestHost(t)
	withVersion(t, "v0.3.1")
	th.instance.status["/api/runners/enroll"] = http.StatusConflict
	th.instance.body = map[string]string{"/api/runners/enroll": `{"message":"conflict: this code adds a computer; run it with nexul install computer","code":"computer_code"}`}

	err := th.InstallHost(t.Context(), HostOptions{Kind: kindRunner, Server: th.web.URL, Name: "edge", Code: "nxe_code"})

	require.ErrorContains(t, err, "this code adds a computer; run it with nexul install computer")
}

// onAMac makes the test host a Mac under sudo from alice. What root deletes as alice through sudo is really deleted.
func (th *testHost) onAMac(t *testing.T) {
	t.Helper()
	th.GOOS, th.GOARCH = "darwin", "arm64"
	th.sudoFromAlice(t)
	mine := []string{
		filepath.Join(th.Home, "Library", "Application Support", "nexul", "computer"),
		filepath.Join(th.Home, ".local", "bin", "nexul"),
		filepath.Join(th.Home, ".nexul", "run-rules"),
		filepath.Join(th.Home, ".nexul", "run-tokens"),
		filepath.Join(th.Home, "Library", "Logs", "nexul", "nexul-computer.log"),
	}
	th.exec.onRun = func(line string) {
		if line == "sudo -u alice rm -rf "+strings.Join(mine, " ") {
			for _, path := range mine {
				require.NoError(t, os.RemoveAll(path))
			}
		}
	}
}

func TestInstallComputer_OnAMac_RunsTheRunnerAsALaunchDaemonOfThePersonWhoTypedSudo(t *testing.T) {
	th := newTestHost(t)
	th.onAMac(t)

	require.NoError(t, th.installComputer(t))

	dir := filepath.Join(th.Home, "Library", "Application Support", "nexul", "computer")
	ctl := filepath.Join(th.Home, ".local", "bin", "nexul")
	log := filepath.Join(th.Home, "Library", "Logs", "nexul", "nexul-computer.log")
	assert.Equal(t, "this-binary", readFile(t, ctl))
	assert.Equal(t, "nexul-runner-binary", readFile(t, filepath.Join(dir, "nexul-runner")))
	daemon := filepath.Join(th.Paths.Daemons, "io.nexul.nexul-computer.plist")
	assert.Equal(t, `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key>
  <string>io.nexul.nexul-computer</string>
  <key>ProgramArguments</key>
  <array>
    <string>`+filepath.Join(dir, "nexul-runner")+`</string>
  </array>
  <key>EnvironmentVariables</key>
  <dict>
    <key>HOME</key>
    <string>`+th.Home+`</string>
    <key>NEXUL_CREDENTIAL_FILE</key>
    <string>`+filepath.Join(dir, "credential")+`</string>
    <key>NEXUL_CTL</key>
    <string>`+ctl+`</string>
    <key>NEXUL_RUNNER_MODE</key>
    <string>personal</string>
    <key>NEXUL_RUNNER_NAME</key>
    <string>computer-ab12cd34</string>
    <key>NEXUL_SERVER_URL</key>
    <string>`+th.web.URL+`</string>
    <key>PATH</key>
    <string>/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin</string>
  </dict>
  <key>WorkingDirectory</key>
  <string>`+dir+`</string>
  <key>UserName</key>
  <string>alice</string>
  <key>RunAtLoad</key>
  <true/>
  <key>KeepAlive</key>
  <dict>
    <key>SuccessfulExit</key>
    <false/>
  </dict>
  <key>StandardOutPath</key>
  <string>`+log+`</string>
  <key>StandardErrorPath</key>
  <string>`+log+`</string>
</dict>
</plist>
`, readFile(t, daemon), "a daemon starts at boot and runs as alice; a removed runner's clean exit is not restarted")
	requests := filepath.Join(th.root, "var-lib-nexul-computer")
	cleanup := filepath.Join(th.Paths.Daemons, "io.nexul.nexul-computer-cleanup.plist")
	cleanupExe := filepath.Join(th.root, "libexec", "nexul-computer-uninstall")
	assert.Equal(t, `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key>
  <string>io.nexul.nexul-computer-cleanup</string>
  <key>ProgramArguments</key>
  <array>
    <string>`+cleanupExe+`</string>
    <string>uninstall</string>
    <string>computer</string>
    <string>--cleanup-for</string>
    <string>alice</string>
  </array>
  <key>WatchPaths</key>
  <array>
    <string>`+requests+`</string>
  </array>
</dict>
</plist>
`, readFile(t, cleanup), "the cleanup runs as root, for the person named here, when alice's request folder changes")
	assert.Equal(t, []string{
		"launchctl bootout system/io.nexul.nexul-computer-cleanup", "launchctl bootstrap system " + cleanup,
		"launchctl bootout system/io.nexul.nexul-computer", "launchctl enable system/io.nexul.nexul-computer", "launchctl bootstrap system " + daemon,
	}, th.exec.callsTo("launchctl"))
	assertHomeIsAlices(t, th)
	assert.Equal(t, "1000:1000", th.chowned[log], "launchd, as root, appends to a log that is already alice's")
	assert.Equal(t, "1000:1000", th.chowned[requests])
	for _, rootOnly := range []string{daemon, cleanup, cleanupExe} {
		assert.NotContains(t, th.chowned, rootOnly)
	}
	assert.False(t, th.exec.ran("systemctl"))
	assert.False(t, th.exec.ran("docker"), "a computer needs no Docker")
	assert.Contains(t, th.out.String(), "Logs           "+log)
	assert.Contains(t, th.out.String(), "T3 Code        runs only while alice is logged in at this Mac")
}

func TestUninstallComputer_OnAMac_TheCleanupRemovesEverythingOnlyOnceAsked(t *testing.T) {
	th := newTestHost(t)
	th.onAMac(t)
	require.NoError(t, th.installComputer(t))
	t.Setenv("SUDO_USER", "")
	installed := []string{
		filepath.Join(th.Paths.Daemons, "io.nexul.nexul-computer.plist"),
		filepath.Join(th.Paths.Daemons, "io.nexul.nexul-computer-cleanup.plist"),
		filepath.Join(th.root, "libexec", "nexul-computer-uninstall"),
		filepath.Join(th.root, "var-lib-nexul-computer"),
		filepath.Join(th.Home, "Library", "Application Support", "nexul", "computer"),
		filepath.Join(th.Home, ".local", "bin", "nexul"),
		filepath.Join(th.Home, "Library", "Logs", "nexul", "nexul-computer.log"),
	}

	require.NoError(t, th.runUninstall(t.Context(), []string{"computer", "--cleanup-for", "alice"}))
	for _, path := range installed {
		_, err := os.Stat(path)
		assert.NoError(t, err, "the folder watch fires for any change; without a request nothing is removed")
	}

	th.Getuid = func() int { return 1000 }
	require.NoError(t, th.runUninstall(t.Context(), []string{"computer", "--detach"}))
	th.Getuid = func() int { return 0 }
	th.exec.calls = nil
	require.NoError(t, th.runUninstall(t.Context(), []string{"computer", "--cleanup-for", "alice"}))

	for _, path := range installed {
		assert.NoFileExists(t, path)
		assert.NoDirExists(t, path)
	}
	launchctl := th.exec.callsTo("launchctl")
	assert.Equal(t, []string{"launchctl bootout system/io.nexul.nexul-computer", "launchctl bootout system/io.nexul.nexul-computer-cleanup"}, launchctl,
		"the cleanup unloads itself last, since that ends its own process")
	assert.Empty(t, th.instance.calls("/api/runners/self/remove"))
}

// onWindows makes the test host a Windows PC where alice runs the install in her own PowerShell, with no administrator.
func (th *testHost) onWindows(t *testing.T) {
	t.Helper()
	th.sudoFromAlice(t)
	th.exec.onRun = nil
	th.GOOS = "windows"
	th.Getuid = func() int { return -1 }
	t.Setenv("SUDO_USER", "")
	t.Setenv("LOCALAPPDATA", filepath.Join(th.Home, "AppData", "Local"))
	th.CurrentUser = func() (*user.User, error) {
		return &user.User{Username: `PC\alice`, Uid: "S-1-5-21-1-2-3-1001", HomeDir: th.Home}, nil
	}
}

// readUTF16 reads a file written as Task Scheduler reads one: UTF-16LE behind a byte order mark.
func readUTF16(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, []byte{0xff, 0xfe}, data[:2], "a byte order mark")
	units := make([]uint16, 0, len(data)/2-1)
	for i := 2; i+1 < len(data); i += 2 {
		units = append(units, binary.LittleEndian.Uint16(data[i:]))
	}
	return string(utf16.Decode(units))
}

func TestInstallComputer_OnWindows_RunsTheRunnerAsThePersonsOwnLogonTask(t *testing.T) {
	th := newTestHost(t)
	th.onWindows(t)

	require.NoError(t, th.installComputer(t))

	root := filepath.Join(th.Home, "AppData", "Local", "Nexul")
	dir := filepath.Join(root, "computer")
	ctl := filepath.Join(root, "nexul.exe")
	assert.Equal(t, "this-binary", readFile(t, ctl), "the nexul command lands in alice's %LOCALAPPDATA%\\Nexul")
	assert.Equal(t, "nexul-runner-binary", readFile(t, filepath.Join(dir, "nexul-runner.exe")))
	assert.Equal(t, "cred-laptop\n", readFile(t, filepath.Join(dir, "credential")))
	assert.Equal(t, "windows", th.instance.calls("/api/runners/enroll")[0].body["os"])
	task := filepath.Join(dir, "task.xml")
	assert.Equal(t, `<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <RegistrationInfo>
    <Description>Nexul computer runner</Description>
  </RegistrationInfo>
  <Triggers>
    <LogonTrigger>
      <UserId>PC\alice</UserId>
    </LogonTrigger>
  </Triggers>
  <Principals>
    <Principal id="Author">
      <UserId>PC\alice</UserId>
      <LogonType>InteractiveToken</LogonType>
      <RunLevel>LeastPrivilege</RunLevel>
    </Principal>
  </Principals>
  <Settings>
    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>
    <DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>
    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>
    <ExecutionTimeLimit>PT0S</ExecutionTimeLimit>
    <RestartOnFailure>
      <Interval>PT1M</Interval>
      <Count>3</Count>
    </RestartOnFailure>
  </Settings>
  <Actions Context="Author">
    <Exec>
      <Command>&#34;`+ctl+`&#34;</Command>
      <Arguments>service-host nexul-computer</Arguments>
      <WorkingDirectory>`+dir+`</WorkingDirectory>
    </Exec>
  </Actions>
</Task>
`, readUTF16(t, task), "alice's own task, started at her log on in her session without elevation, never stopped for time or battery")
	assert.Equal(t, []string{"schtasks.exe /create /tn nexul-computer /xml " + task + " /f", "schtasks.exe /run /tn nexul-computer"}, th.exec.calls,
		"no service, no cleanup, nothing run as anyone else")
	for path := range th.chowned {
		assert.NotContains(t, path, root, "what alice's own install makes is hers already")
	}
	assert.NoDirExists(t, filepath.Join(th.root, "var-lib-nexul-computer"))
	assert.Contains(t, th.out.String(), `runs as PC\alice under the nexul-computer task, from when you log on until you log off`)
	assert.Contains(t, th.out.String(), "Logs           "+filepath.Join(dir, "service.log"))
}

func TestInstallComputer_OnWindows_SaysSoWhenWindowsSecurityDeletesTheCommandAsItStarts(t *testing.T) {
	th := newTestHost(t)
	th.onWindows(t)
	ctl := filepath.Join(th.Home, "AppData", "Local", "Nexul", "nexul.exe")
	th.exec.onRun = func(line string) {
		if line == "schtasks.exe /run /tn nexul-computer" {
			require.NoError(t, os.Remove(ctl))
		}
	}

	err := th.installComputer(t)

	require.ErrorContains(t, err, ctl+" was deleted as the runner started, which is Windows Security quarantining it")
	require.ErrorContains(t, err, "then run the command again")
	dir := filepath.Join(th.Home, "AppData", "Local", "Nexul", "computer")
	assert.FileExists(t, filepath.Join(dir, "credential"), "the runner stays for the next run to put back")

	th.exec.onRun = nil
	require.NoError(t, th.installComputer(t), "the same command, once the file is allowed")
	assert.FileExists(t, ctl)
	assert.Len(t, th.instance.calls("/api/runners/enroll"), 1)
}

func TestInstallComputer_OnWindows_RefusesTheSystemAccount(t *testing.T) {
	th := newTestHost(t)
	th.onWindows(t)
	th.CurrentUser = func() (*user.User, error) {
		return &user.User{Username: `NT AUTHORITY\SYSTEM`, Uid: "S-1-5-18", HomeDir: th.Home}, nil
	}

	require.ErrorContains(t, th.installComputer(t), "not as SYSTEM")

	assert.Empty(t, th.exec.calls)
	assert.Empty(t, th.instance.calls("/api/runners/enroll"), "the code is not spent")
}

func TestUninstallComputer_OnWindows_ThePersonRemovesItThemselves(t *testing.T) {
	root := func(th *testHost) string { return filepath.Join(th.Home, "AppData", "Local", "Nexul") }
	t.Run("nexul uninstall computer ends and deletes the task, tells the instance and deletes the folder once it exits", func(t *testing.T) {
		th := newTestHost(t)
		th.onWindows(t)
		require.NoError(t, th.installComputer(t))
		th.exec.calls = nil

		require.NoError(t, th.runUninstall(t.Context(), []string{"computer", "--yes"}))

		assert.Equal(t, []string{"schtasks.exe /query /tn nexul-computer", "schtasks.exe /end /tn nexul-computer", "schtasks.exe /delete /tn nexul-computer /f"}, th.exec.calls)
		assert.Len(t, th.instance.calls("/api/runners/self/remove"), 1)
		require.Len(t, th.detached, 1)
		removal := th.detached[0]
		assert.Equal(t, []string{"powershell.exe", removalLog(), "-NoProfile", "-NonInteractive", "-Command"}, removal[:5])
		assert.Contains(t, removal[5], "$d = '"+root(th)+"';", "the folder, the running nexul command in it included, goes once this exits")
		assert.Contains(t, removal[5], "SetEnvironmentVariable('Path'", "and off alice's Path")
		assert.Contains(t, th.out.String(), root(th)+" goes once this command ends")
	})
	t.Run("a removed runner's --detach starts that removal outside its task and touches nothing", func(t *testing.T) {
		th := newTestHost(t)
		th.onWindows(t)
		require.NoError(t, th.installComputer(t))
		th.exec.calls = nil

		require.NoError(t, th.runUninstall(t.Context(), []string{"computer", "--detach"}))

		self, err := th.Executable()
		require.NoError(t, err)
		assert.Equal(t, [][]string{{self, removalLog(), "uninstall", "computer", "--yes"}}, th.detached)
		assert.Empty(t, th.exec.calls)
		assert.Empty(t, th.instance.calls("/api/runners/self/remove"))
		assert.FileExists(t, filepath.Join(root(th), "computer", "unit.json"))
	})
}
