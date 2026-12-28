package install

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/otal-labs/nexul/internal/platform/hostcred"
)

// A person's own computer runs one personal runner, as a system service that runs as that person, or on Windows as
// that person's own logon task (ADR 0146).
const (
	kindComputer = "computer"
	computerUnit = "nexul-computer"
	// cleanupUnit is the root path unit and oneshot service that remove the runner once it asks, through a file it
	// may write, with no sudo rule and no input from the person.
	cleanupUnit = "nexul-computer-cleanup"
	// removeRequest is the file whose existence asks for the removal; its contents are never read.
	removeRequest = "remove-requested"
	// localSystem is Windows' SYSTEM account, which is nobody's: a computer's runner runs as its person.
	localSystem = "S-1-5-18"
)

// ComputerOptions are the choices `nexul install computer` takes.
type ComputerOptions struct {
	// Token is the signed token Add a computer's command carries: the instance, the one-time code and the computer.
	Token   string
	Version string
	// NoT3 skips the T3 Code step; T3Port is the port T3 Code is installed on, when not its own 3773.
	NoT3   bool
	T3Port int
	// Foreground runs the runner and T3 Code under `nexul run computer` instead of as services; a Linux host that is
	// not running systemd does so on its own (ADR 0163).
	Foreground bool
	// NoShell installs the runner with commands from Nexul turned off; `nexul shell on` turns them on later.
	NoShell bool
}

// computerClaims is the part of a computer's token the installer reads: where to enroll. The token's signature is
// the instance's to check; a token whose server was swapped fails there, and its single-use code with it.
type computerClaims struct {
	Server string `json:"server"`
}

// person is the account a computer's runner is installed for and runs as: whoever typed sudo.
type person struct {
	name     string
	uid, gid int
	home     string
	// self is the account that runs the install itself, with no root to act as them.
	self bool
}

func (h *Host) runInstallComputer(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("install computer", flag.ContinueOnError)
	var o ComputerOptions
	fs.StringVar(&o.Token, "token", "", "the token Add a computer's command carries")
	fs.StringVar(&o.Version, "version", "", "release to install (default: this binary's version)")
	fs.BoolVar(&o.NoT3, "no-t3", false, "leave T3 Code alone: neither look for it nor install it")
	fs.IntVar(&o.T3Port, "t3-port", 0, "port T3 Code's service listens on when this installs it (default 3773)")
	fs.BoolVar(&o.Foreground, "foreground", false, "run the runner and T3 Code under `nexul run computer` in this terminal, not as services (the default with no systemd)")
	fs.BoolVar(&o.NoShell, "no-shell", false, "install with commands from Nexul turned off (nexul shell on turns them on)")
	fs.Bool("yes", false, "accepted for scripts; this install never asks")
	fs.Bool("y", false, "shorthand for --yes")
	if err := h.parse(fs, args); err != nil {
		return err
	}
	return h.InstallComputer(ctx, o)
}

// InstallComputer installs this computer's personal runner for the person who typed sudo: the nexul command, the
// runner and its credential under their home and owned by them, and a system service that runs it as them.
// With no systemd, or --foreground, it registers no service and ends by running the foreground supervisor (ADR 0163).
func (h *Host) InstallComputer(ctx context.Context, o ComputerOptions) error {
	foreground, err := h.runsForeground(o)
	if err != nil {
		return err
	}
	p, err := h.installerPerson(foreground)
	if err != nil {
		return err
	}
	var claims computerClaims
	if err := hostcred.PeekToken(strings.TrimSpace(o.Token), &claims); err != nil {
		return errors.New("--token is not a computer token: copy the whole command from Add a computer")
	}
	ho := HostOptions{Kind: kindComputer, Server: strings.TrimSuffix(claims.Server, "/"), Token: strings.TrimSpace(o.Token), NoShell: o.NoShell}
	if !strings.HasPrefix(ho.Server, "http://") && !strings.HasPrefix(ho.Server, "https://") {
		return errors.New("--token names no instance address: copy the whole command from Add a computer")
	}
	tag, err := installTag(o.Version)
	if err != nil {
		return err
	}
	h.Paths = h.computerPaths(p)
	h.printf("Nexul %s computer installer, for %s\n\n", tag, p.name)
	err = h.step("Command", func() (string, error) {
		ctl, err := h.installSelf()
		if err != nil {
			return "", err
		}
		return ctl, h.giveTo(p, ctl)
	})
	if err != nil {
		return err
	}
	if foreground {
		return h.installComputerForeground(ctx, ho, tag, p, o)
	}
	marker, err := h.markT3Installing(ctx, p, o)
	if err != nil {
		return err
	}
	if err := h.step("Runner", func() (string, error) { return h.installComputerRunner(ctx, ho, tag, p, nil, false) }); err != nil {
		return errors.Join(err, clearMarker(marker))
	}
	if h.GOOS == "windows" {
		if err := (logonTask{h}).survivesStart(ctx); err != nil {
			return errors.Join(err, clearMarker(marker))
		}
	}
	if err := errors.Join(h.installT3(ctx, p, o), clearMarker(marker)); err != nil {
		return err
	}
	h.printComputerInstalled(p, o, ho.Server)
	return nil
}

// installComputerForeground lays out T3 Code first, since the supervisor runs it with the runner, then runs both.
func (h *Host) installComputerForeground(ctx context.Context, ho HostOptions, tag string, p person, o ComputerOptions) error {
	t3, err := h.installT3Foreground(ctx, p, o)
	if err != nil {
		return err
	}
	if err := h.step("Runner", func() (string, error) { return h.installComputerRunner(ctx, ho, tag, p, t3, true) }); err != nil {
		return err
	}
	h.foregroundStarted(p, ho.Server)
	return h.RunComputer(ctx)
}

// markT3Installing leaves the runner's marker for T3 Code being installed before the runner starts, so the computer
// connects showing T3 Code installing rather than missing; "" when the install will find T3 Code instead.
func (h *Host) markT3Installing(ctx context.Context, p person, o ComputerOptions) (string, error) {
	found := h.findT3(ctx, p, cmp.Or(o.T3Port, h.T3Port))
	if o.NoT3 || found.answering || found.desktop || found.command != "" {
		return "", nil
	}
	dir := h.unitDir(computerUnit)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("create %s: %w", dir, err)
	}
	marker := filepath.Join(dir, t3InstallingMarker)
	if err := os.WriteFile(marker, nil, 0o600); err != nil {
		return "", fmt.Errorf("write %s: %w", marker, err)
	}
	return marker, h.giveTo(p, dir)
}

// clearMarker removes the T3 Code marker, and its folder when a failed install left nothing else in it.
func clearMarker(marker string) error {
	if marker == "" {
		return nil
	}
	if err := removeIfPresent(marker); err != nil {
		return fmt.Errorf("remove %s: %w", marker, err)
	}
	_ = os.Remove(filepath.Dir(marker)) //nolint:errcheck // fails while the runner's files are in it, which is when it stays
	return nil
}

// installerPerson is the account the runner is for: whoever typed sudo, or under the foreground supervisor whoever runs
// the command.
func (h *Host) installerPerson(foreground bool) (person, error) {
	if foreground {
		return h.foregroundPerson()
	}
	return h.computerPerson()
}

func (h *Host) printComputerInstalled(p person, o ComputerOptions, server string) {
	service, logs, when := computerUnit+" system service", "journalctl -u "+computerUnit, "from boot and after you log out"
	if h.GOOS == "darwin" {
		service, logs = computerUnit+" LaunchDaemon", launchd{h}.logPath(Unit{Name: computerUnit})
	}
	if h.GOOS == "windows" {
		service, logs, when = computerUnit+" task", filepath.Join(h.unitDir(computerUnit), "service.log"), "from when you log on until you log off"
	}
	h.printf("\nThis computer's runner runs as %s under the %s, %s; Nexul shows the computer connected once it reaches %s.\n", p.name, service, when, server)
	h.printf("  Remove it      nexul uninstall computer\n  Logs           %s\n", logs)
	if h.GOOS == "darwin" && !o.NoT3 {
		h.printf("  T3 Code        runs only while %s is logged in at this Mac, as T3 Code's macOS service does; until then the computer shows connected but its agents cannot run\n", p.name)
	}
}

// computerPerson is the person a computer's runner is for. The install runs as root under sudo only to place the
// service; a direct root login names nobody, and the runner must never run as root.
func (h *Host) computerPerson() (person, error) {
	if h.GOOS == "windows" {
		return h.windowsPerson()
	}
	if h.GOOS != "linux" && h.GOOS != "darwin" {
		return person{}, fmt.Errorf("nexul install computer runs on Linux, macOS and Windows, not %s", h.GOOS)
	}
	if h.Getuid() != 0 {
		return person{}, errors.New("run this with sudo: it installs a system service that runs the computer's runner as you")
	}
	name := os.Getenv("SUDO_USER")
	if name == "" || name == "root" {
		return person{}, errors.New("run this from your own account with sudo, not as root: the computer's runner runs as the person who typed sudo")
	}
	return h.lookupPerson(name)
}

// windowsPerson is whoever runs the install: on Windows it needs no administrator, so it runs as the person.
func (h *Host) windowsPerson() (person, error) {
	account, err := h.CurrentUser()
	if err != nil {
		return person{}, fmt.Errorf("look up this account: %w", err)
	}
	if account.Uid == localSystem {
		return person{}, errors.New("run this from your own account, not as SYSTEM: the computer's runner runs as the person who runs this")
	}
	return person{name: account.Username, home: account.HomeDir}, nil
}

func (h *Host) lookupPerson(name string) (person, error) {
	account, err := h.LookupUser(name)
	if err != nil {
		return person{}, fmt.Errorf("look up %s: %w", name, err)
	}
	return personOf(name, account)
}

func personOf(name string, account *user.User) (person, error) {
	uid, uidErr := strconv.Atoi(account.Uid)
	gid, gidErr := strconv.Atoi(account.Gid)
	if err := errors.Join(uidErr, gidErr); err != nil {
		return person{}, fmt.Errorf("look up %s: %w", name, err)
	}
	return person{name: name, uid: uid, gid: gid, home: account.HomeDir}, nil
}

// computerPaths keeps everything but the service in the person's home: the command in ~/.local/bin and the runner
// under ~/.local/share/nexul, or ~/Library/Application Support/nexul on macOS. The service itself is root's. On Windows
// both live in %LOCALAPPDATA%\Nexul, and the task is the person's too.
func (h *Host) computerPaths(p person) Paths {
	paths := h.Paths
	if h.GOOS == "windows" {
		root := filepath.Join(envOr(os.Getenv, "LOCALAPPDATA", filepath.Join(p.home, "AppData", "Local")), "Nexul")
		paths.BinDir, paths.UnitRoot = root, root
		return paths
	}
	paths.BinDir = filepath.Join(p.home, ".local", "bin")
	paths.UnitRoot = filepath.Join(p.home, ".local", "share", "nexul")
	if h.GOOS == "darwin" {
		paths.UnitRoot = filepath.Join(p.home, "Library", "Application Support", "nexul")
		paths.Services = paths.Daemons
		paths.Logs = filepath.Join(p.home, "Library", "Logs", "nexul")
	}
	return paths
}

// computerHost starts and removes a computer's runner.
type computerHost interface {
	install(ctx context.Context, u Unit) error
	remove(ctx context.Context, u Unit) error
}

// computerHost is the OS service manager, or on Windows the person's logon task.
func (h *Host) computerHost() computerHost {
	if h.GOOS == "windows" {
		return logonTask{h}
	}
	return h.services()
}

// computerService is the computer runner's service definition: a systemd unit, or a LaunchDaemon on macOS.
func (h *Host) computerService() string {
	if h.GOOS == "darwin" {
		return launchd{h}.path(Unit{Name: computerUnit})
	}
	return systemd{h}.path(Unit{Name: computerUnit})
}

// asPersonArgs is a command run by root as the person: runuser on Linux, sudo on macOS, which has no runuser.
func (h *Host) asPersonArgs(p person, args ...string) (string, []string) {
	if p.self {
		return args[0], args[1:]
	}
	if h.GOOS == "darwin" {
		return "sudo", append([]string{"-u", p.name}, args...)
	}
	return "runuser", append([]string{"-u", p.name, "--"}, args...)
}

// installComputerRunner downloads the runner, trades the code for its credential and starts it as a system service
// running as the person; under the foreground supervisor it only lays the runner out, with t3 as T3 Code's command
// line. A failure removes its directory again, so the next attempt starts clean.
func (h *Host) installComputerRunner(ctx context.Context, o HostOptions, tag string, p person, t3 []string, foreground bool) (string, error) {
	existing, err := h.loadUnit(computerUnit)
	if err != nil {
		return "", err
	}
	turnShellOff(existing, o.NoShell)
	if existing != nil && !foreground && fileExists(h.userUnitPath(p)) {
		return h.moveToSystemService(ctx, *existing, p)
	}
	if existing != nil && !foreground {
		return h.keepComputerRunner(ctx, *existing, o.Server, tag, p)
	}
	if existing != nil {
		return "", errors.New("this computer already has its runner; remove it first with: nexul uninstall computer")
	}
	if h.GOOS != "windows" && !foreground && fileExists(h.computerService()) {
		return "", errors.New("this computer's runner is installed for another account; that account removes it with: nexul uninstall computer")
	}
	dir := h.unitDir(computerUnit)
	u := Unit{Name: computerUnit, Kind: kindComputer, Version: tag, Dir: dir, WorkDir: dir, Exec: filepath.Join(dir, h.exeName(binaryFor(kindRunner))), User: p.name, Foreground: foreground, T3: t3}
	if err := h.setUpComputer(ctx, &u, o, tag, p); err != nil {
		ctx := context.WithoutCancel(ctx) // an install that was interrupted is cleaned up like any other
		// The code is spent once enrolled (u.Env set), and the instance gives no other while it lists the runner.
		var untold, service, cleanup error
		if u.Env != nil {
			_, untold = h.dropUnit(ctx, u)
			untold = stillListed(untold)
		}
		if !foreground {
			service, cleanup = h.computerHost().remove(ctx, u), h.removeCleanup(ctx)
		}
		return "", errors.Join(err, untold, service, cleanup, os.RemoveAll(u.Dir), h.giveTo(p, filepath.Dir(u.Dir)))
	}
	return u.Name + ", " + u.Host, nil
}

// stillListed says what is left to the person when the instance could not be told that the runner is gone.
func stillListed(untold error) error {
	if untold == nil {
		return nil
	}
	return fmt.Errorf("the instance was not told (%w), so remove this computer there before you add it again", untold)
}

// turnShellOff makes --no-shell hold for a runner that is here already, which has to restart to read it.
func turnShellOff(existing *Unit, noShell bool) {
	if existing == nil || !noShell || existing.Env[shellEnvKey] == shellOff {
		return
	}
	existing.Env[shellEnvKey], existing.Pending = shellOff, true
}

func (h *Host) setUpComputer(ctx context.Context, u *Unit, o HostOptions, tag string, p person) error {
	if err := os.MkdirAll(u.Dir, 0o700); err != nil {
		return fmt.Errorf("create %s: %w", u.Dir, err)
	}
	if err := h.releaseAsset(ctx, tag, h.assetName(binaryFor(kindRunner)), u.Exec); err != nil {
		return err
	}
	enrolled, err := h.enroll(ctx, o.Server, o, tag)
	if err != nil {
		return err
	}
	credFile, err := writeCredential(u.Dir, enrolled.Credential)
	if err != nil {
		_, derr := h.dropHost(ctx, kindComputer, o.Server, enrolled.Credential)
		return errors.Join(err, stillListed(derr))
	}
	u.Host = enrolled.Name
	u.Env = map[string]string{
		"NEXUL_SERVER_URL":      o.Server,
		"NEXUL_CREDENTIAL_FILE": credFile,
		"NEXUL_CTL":             h.ctlPath(),
		"NEXUL_RUNNER_NAME":     enrolled.Name,
		"NEXUL_RUNNER_MODE":     "personal",
	}
	if o.NoShell {
		u.Env[shellEnvKey] = shellOff
	}
	if h.GOOS == "darwin" {
		u.Env["HOME"] = p.home // launchd gives a daemon no HOME, and the runner finds T3 Code under it
		if err := h.daemonLog(p, *u); err != nil {
			return err
		}
	}
	if u.Foreground {
		return errors.Join(h.saveUnit(*u), h.giveTo(p, u.Dir))
	}
	return h.startComputer(ctx, *u, p)
}

// startComputer does what is left once the computer's runner holds its credential, whose token is spent by then: every
// step may be run again, so an install that was cut short is finished from its record.
func (h *Host) startComputer(ctx context.Context, u Unit, p person) error {
	u.Pending = true
	if err := h.saveUnit(u); err != nil {
		return err
	}
	if err := h.giveTo(p, u.Dir); err != nil {
		return err
	}
	if err := h.installCleanup(ctx, p); err != nil {
		return err
	}
	if err := h.computerHost().install(ctx, u); err != nil {
		return err
	}
	u.Pending = false
	return h.saveUnit(u)
}

// daemonLog makes the LaunchDaemon's log file the person's before launchd, as root, opens it.
func (h *Host) daemonLog(p person, u Unit) error {
	if err := os.MkdirAll(h.Paths.Logs, 0o755); err != nil {
		return fmt.Errorf("create %s: %w", h.Paths.Logs, err)
	}
	path := launchd{h}.logPath(u)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return fmt.Errorf("create %s: %w", path, err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("create %s: %w", path, err)
	}
	return h.giveTo(p, h.Paths.Logs)
}

// moveToSystemService takes over a runner an earlier release installed as the person's own user service: its
// credential stays, so the computer keeps its runner and its row, and the token goes unused.
func (h *Host) moveToSystemService(ctx context.Context, u Unit, p person) (string, error) {
	if err := h.dropUserUnit(ctx, p); err != nil {
		return "", err
	}
	u.User = p.name
	if err := h.startComputer(ctx, u, p); err != nil {
		return "", err
	}
	return u.Name + ", " + u.Host + ", moved from your user service", nil
}

// keepComputerRunner is a second run of the command on a computer whose runner the same instance enrolled: the runner
// keeps its credential and the token goes unused, and a runner whose program, task or service is gone, as when Windows
// Security deletes them, is put back and started.
func (h *Host) keepComputerRunner(ctx context.Context, u Unit, server, tag string, p person) (string, error) {
	enrolledWith := strings.TrimSuffix(u.Env["NEXUL_SERVER_URL"], "/")
	if enrolledWith != server {
		return "", fmt.Errorf("this computer already has its runner, for %s; remove it first with: nexul uninstall computer", enrolledWith)
	}
	if !fileExists(u.Env["NEXUL_CREDENTIAL_FILE"]) {
		return "", errors.New("this computer's runner has lost its credential; remove it with nexul uninstall computer, then run the command again")
	}
	restored := !fileExists(u.Exec)
	if restored {
		if err := h.releaseAsset(ctx, tag, h.assetName(binaryFor(kindRunner)), u.Exec); err != nil {
			return "", err
		}
		u.Version = tag
	}
	cutShort := u.Pending || !h.hasCleanup()
	if !restored && !cutShort && h.computerRunning(ctx, u) {
		return u.Name + ", " + u.Host + ", already installed and running", nil
	}
	if err := h.startComputer(ctx, u, p); err != nil {
		return "", err
	}
	return u.Name + ", " + u.Host + ", already installed, started again", nil
}

// computerRunning reports whether the OS runs the computer's runner right now. Windows words a task's status in its
// own language, so elsewhere a running task reads as stopped, and registering it again leaves it running.
func (h *Host) computerRunning(ctx context.Context, u Unit) bool {
	if h.GOOS == "windows" {
		return logonTask{h}.state(ctx, u) == "running"
	}
	return h.unitRuns(ctx, u)
}

// userUnitPath is where an earlier release put the runner's systemd user unit.
func (h *Host) userUnitPath(p person) string {
	return filepath.Join(p.home, ".config", "systemd", "user", computerUnit+".service")
}

// dropUserUnit stops and deletes an earlier release's user unit as the person, so it never runs beside the system
// service and a link in their home leads root nowhere.
func (h *Host) dropUserUnit(ctx context.Context, p person) error {
	path := h.userUnitPath(p)
	if !fileExists(path) {
		return nil
	}
	runtime := "XDG_RUNTIME_DIR=/run/user/" + strconv.Itoa(p.uid)
	_, _ = h.Exec.Run(ctx, "runuser", "-u", p.name, "--", "env", runtime, "systemctl", "--user", "disable", "--now", computerUnit+".service") //nolint:errcheck // a user manager that is not running has nothing running to stop
	_, err := h.Exec.Run(ctx, "runuser", "-u", p.name, "--", "rm", "-f", path)
	return err
}

// giveTo hands what root made under the person's home to them: each path, everything in it, and the folders above
// it up to their home, which the install may have created.
func (h *Host) giveTo(p person, paths ...string) error {
	if h.GOOS == "windows" || p.self { // the person runs this install, so what it makes is theirs already
		return nil
	}
	for _, path := range paths {
		if !strings.HasPrefix(path, p.home+string(filepath.Separator)) {
			continue
		}
		for dir := filepath.Dir(path); dir != p.home; dir = filepath.Dir(dir) {
			if err := h.Chown(dir, p.uid, p.gid); err != nil {
				return fmt.Errorf("give %s to %s: %w", dir, p.name, err)
			}
		}
		err := filepath.WalkDir(path, func(f string, _ fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			return h.Chown(f, p.uid, p.gid)
		})
		if err != nil {
			return fmt.Errorf("give %s to %s: %w", path, p.name, err)
		}
	}
	return nil
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// installCleanup lets the runner remove itself without sudo: root's own copy of nexul, a request folder only the
// person may write in, and a path unit (a LaunchDaemon watching the folder on macOS) that runs the copy's fixed
// removal once a request appears there.
func (h *Host) installCleanup(ctx context.Context, p person) error {
	if h.GOOS == "windows" { // the runner's task is the person's own, so the runner removes it itself
		return nil
	}
	exe, err := h.executable()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(h.Paths.Libexec, 0o755); err != nil {
		return fmt.Errorf("create %s: %w", h.Paths.Libexec, err)
	}
	if err := copyFile(exe, h.cleanupExe()); err != nil {
		return err
	}
	if err := os.RemoveAll(h.Paths.Requests); err != nil { // a request left from before would fire at once
		return fmt.Errorf("clear %s: %w", h.Paths.Requests, err)
	}
	if err := os.Mkdir(h.Paths.Requests, 0o700); err != nil {
		return fmt.Errorf("create %s: %w", h.Paths.Requests, err)
	}
	if err := h.Chown(h.Paths.Requests, p.uid, p.gid); err != nil {
		return fmt.Errorf("give %s to %s: %w", h.Paths.Requests, p.name, err)
	}
	if h.GOOS == "darwin" {
		return h.loadCleanupDaemon(ctx, p)
	}
	files := map[string]string{
		h.cleanupPath(".path"):    cleanupPathUnit(filepath.Join(h.Paths.Requests, removeRequest)),
		h.cleanupPath(".service"): cleanupServiceUnit(h.cleanupExe(), p.name),
	}
	for path, text := range files {
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			return fmt.Errorf("write %s: %w", path, err)
		}
	}
	for _, args := range [][]string{{"daemon-reload"}, {"enable", "--now", cleanupUnit + ".path"}} {
		if _, err := h.Exec.Run(ctx, "systemctl", args...); err != nil {
			return err
		}
	}
	return nil
}

// hasCleanup reports whether the cleanup is in place; an install cut short before it left a runner that can't remove
// itself, and an earlier installer did not mark that on the record.
func (h *Host) hasCleanup() bool {
	if h.GOOS == "windows" {
		return true
	}
	if h.GOOS == "darwin" {
		return fileExists(launchd{h}.path(Unit{Name: cleanupUnit}))
	}
	return fileExists(h.cleanupPath(".path"))
}

// loadCleanupDaemon is macOS's cleanup: a root LaunchDaemon that runs the copy's removal when the folder changes.
func (h *Host) loadCleanupDaemon(ctx context.Context, p person) error {
	path := launchd{h}.path(Unit{Name: cleanupUnit})
	if err := os.WriteFile(path, []byte(cleanupPlist(h.cleanupExe(), p.name, h.Paths.Requests)), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	_, _ = h.Exec.Run(ctx, "launchctl", "bootout", cleanupTarget) //nolint:errcheck // fails when it is not loaded yet, the first install
	_, err := h.Exec.Run(ctx, "launchctl", "bootstrap", "system", path)
	return err
}

// cleanupTarget is macOS's cleanup daemon in launchd's system domain.
const cleanupTarget = "system/io.nexul." + cleanupUnit

// removeCleanup takes the cleanup away again; any piece already gone is not an error. On macOS the daemon is unloaded
// last, because when the cleanup itself runs this, unloading it ends the process.
func (h *Host) removeCleanup(ctx context.Context) error {
	if h.GOOS == "windows" {
		return nil
	}
	if h.GOOS != "darwin" {
		_, _ = h.Exec.Run(ctx, "systemctl", "disable", "--now", cleanupUnit+".path") //nolint:errcheck // fails once the unit is gone
	}
	paths := []string{h.cleanupPath(".path"), h.cleanupPath(".service"), h.cleanupExe()}
	if h.GOOS == "darwin" {
		paths = []string{launchd{h}.path(Unit{Name: cleanupUnit}), h.cleanupExe()}
	}
	for _, path := range paths {
		if err := removeIfPresent(path); err != nil {
			return fmt.Errorf("remove %s: %w", path, err)
		}
	}
	if err := os.RemoveAll(h.Paths.Requests); err != nil {
		return fmt.Errorf("remove %s: %w", h.Paths.Requests, err)
	}
	if h.GOOS == "darwin" {
		_, _ = h.Exec.Run(ctx, "launchctl", "bootout", cleanupTarget) //nolint:errcheck // fails once it is unloaded
		return nil
	}
	_, err := h.Exec.Run(ctx, "systemctl", "daemon-reload")
	return err
}

func (h *Host) cleanupPath(ext string) string {
	return filepath.Join(h.Paths.Services, cleanupUnit+ext)
}

func (h *Host) cleanupExe() string { return filepath.Join(h.Paths.Libexec, "nexul-computer-uninstall") }

// cleanupPathUnit starts the cleanup once the request file exists; the path unit reads nothing from it.
func cleanupPathUnit(request string) string {
	return strings.Join([]string{
		"[Unit]",
		"Description=Remove the Nexul computer runner when it asks",
		"",
		"[Path]",
		"PathExists=" + request,
		"Unit=" + cleanupUnit + ".service",
		"",
		"[Install]",
		"WantedBy=multi-user.target",
		"",
	}, "\n")
}

// cleanupPlist is macOS's cleanup daemon: root's copy for the person named at install, run when the request folder
// changes; the removal itself checks that a request is there.
func cleanupPlist(exe, name, requests string) string {
	var b strings.Builder
	plistHead(&b, "io.nexul."+cleanupUnit, exe, "uninstall", "computer", "--cleanup-for", name)
	fmt.Fprintf(&b, "  <key>WatchPaths</key>\n  <array>\n    <string>%s</string>\n  </array>\n", xmlText(requests))
	b.WriteString("</dict>\n</plist>\n")
	return b.String()
}

// cleanupServiceUnit runs root's copy for the person named at install, so nothing the person can change steers it.
func cleanupServiceUnit(exe, name string) string {
	return strings.Join([]string{
		"[Unit]",
		"Description=Remove the Nexul computer runner",
		"",
		"[Service]",
		"Type=oneshot",
		"ExecStart=" + exe + " uninstall computer --cleanup-for " + name,
		"",
	}, "\n")
}

func (h *Host) runUninstallComputer(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("uninstall computer", flag.ContinueOnError)
	detach := fs.Bool("detach", false, "ask for the removal and return at once, as a removed runner does")
	cleanupFor := fs.String("cleanup-for", "", "the removal the cleanup service runs as root for this person")
	yes := fs.Bool("yes", false, "do not ask for confirmation")
	if err := h.parse(fs, args); err != nil {
		return err
	}
	if *cleanupFor != "" {
		return h.cleanUpComputer(ctx, *cleanupFor)
	}
	if *detach && h.GOOS == "windows" {
		return h.detachRemoval()
	}
	if _, u, err := h.foregroundInstall(); err == nil && u != nil {
		if *detach {
			return h.requestForegroundRemoval(*u)
		}
		return h.uninstallForeground(ctx, *u, *yes)
	}
	if *detach {
		if err := h.requestRemoval(); err != nil {
			return err
		}
		h.printf("Asked for this computer's runner to be removed; journalctl -u %s shows it.\n", cleanupUnit)
		return nil
	}
	return h.UninstallComputer(ctx, *yes)
}

// requestRemoval asks root's cleanup to remove this computer's runner, as the person: it is what a removed runner
// calls (`nexul uninstall computer --detach`), and it returns at once.
func (h *Host) requestRemoval() error {
	path := filepath.Join(h.Paths.Requests, removeRequest)
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		return fmt.Errorf("ask for this computer's runner to be removed: %w; remove it with: sudo ~/.local/bin/nexul uninstall computer", err)
	}
	return nil
}

// detachRemoval starts this computer's removal outside the runner's task, which the removal ends, and returns at once:
// it is what a removed runner calls on Windows (`nexul uninstall computer --detach`).
func (h *Host) detachRemoval() error {
	exe, err := h.executable()
	if err != nil {
		return err
	}
	log := removalLog()
	if err := h.StartDetached(exe, []string{"uninstall", kindComputer, "--yes"}, log); err != nil {
		return fmt.Errorf("start this computer's removal: %w", err)
	}
	h.printf("Started this computer's removal; %s shows its progress.\n", log)
	return nil
}

// removalLog is outside the folder the removal deletes.
func removalLog() string { return filepath.Join(os.TempDir(), "nexul-uninstall-computer.log") }

// UninstallComputer removes this computer's runner and tells the instance. Under sudo, or on Windows where the install
// is the person's own, it removes it at once; as the person elsewhere, it asks root's cleanup to, as a removed runner does.
func (h *Host) UninstallComputer(ctx context.Context, yes bool) error {
	if h.GOOS != "linux" && h.GOOS != "darwin" && h.GOOS != "windows" {
		return fmt.Errorf("nexul uninstall computer runs on Linux, macOS and Windows, not %s", h.GOOS)
	}
	direct := h.GOOS == "windows" || h.Getuid() == 0
	p := person{name: "your account", home: h.Home}
	if direct {
		var err error
		if p, err = h.computerPerson(); err != nil {
			return err
		}
	}
	h.Paths = h.computerPaths(p)
	u, err := h.loadUnit(computerUnit)
	if err != nil {
		return err
	}
	if u == nil {
		return fmt.Errorf("this computer has no Nexul runner installed for %s", p.name)
	}
	h.printf("This removes this computer's runner and tells the instance it is gone.\n")
	if err := h.confirm(yes); err != nil {
		return err
	}
	h.printf("\n")
	err = h.step(u.Name, func() (string, error) {
		told := h.tellInstance(ctx, *u)
		if !direct {
			return "removal asked for" + told, h.requestRemoval()
		}
		return "removed" + told, h.removeComputer(ctx, p)
	})
	if err != nil {
		return err
	}
	if !direct {
		h.printf("\nThis computer's cleanup service removes the runner in a moment; journalctl -u %s shows it.\n", cleanupUnit)
		return nil
	}
	if h.GOOS == "windows" {
		h.printf("\nThis computer's runner is uninstalled; %s goes once this command ends.\n", h.Paths.UnitRoot)
		return nil
	}
	h.printf("\nThis computer's runner is uninstalled.\n")
	return nil
}

// cleanUpComputer is the cleanup service's removal, run as root because the runner asked. It reads nothing the
// person can write, neither the request's contents nor the runner's own record, so asking can only ever remove the
// runner; with no request there, as when macOS's folder watch fires for anything else, it does nothing.
func (h *Host) cleanUpComputer(ctx context.Context, name string) error {
	if h.Getuid() != 0 {
		return errors.New("--cleanup-for is the cleanup service's, which runs as root")
	}
	p, err := h.lookupPerson(name)
	if err != nil {
		return err
	}
	if !fileExists(filepath.Join(h.Paths.Requests, removeRequest)) {
		return nil
	}
	h.Paths = h.computerPaths(p)
	return h.removeComputer(ctx, p)
}

// removeComputer removes everything the install made: the service, a user service an earlier release left, as the
// person, so a link in their home leads nowhere else, the runner's folder and the nexul command, then the cleanup.
func (h *Host) removeComputer(ctx context.Context, p person) error {
	if err := h.computerHost().remove(ctx, Unit{Name: computerUnit, User: p.name}); err != nil {
		return err
	}
	if h.GOOS == "windows" {
		return errors.Join(h.removeFolderAfterExit(), os.RemoveAll(runRulesDir(p)), os.RemoveAll(runTokensDir(p)))
	}
	if err := h.dropUserUnit(ctx, p); err != nil {
		return err
	}
	files := []string{"rm", "-rf", h.unitDir(computerUnit), filepath.Join(h.Paths.BinDir, "nexul"), runRulesDir(p), runTokensDir(p)}
	if h.GOOS == "darwin" {
		files = append(files, launchd{h}.logPath(Unit{Name: computerUnit}))
	}
	name, args := h.asPersonArgs(p, files...)
	if _, err := h.Exec.Run(ctx, name, args...); err != nil {
		return err
	}
	return h.removeCleanup(ctx)
}

// runRulesDir is where the runner keeps the rules of the runs going on (ADR 0510). Left behind, those of a run that was going
// as the app went would hold its thread to a check nobody answers any more.
func runRulesDir(p person) string { return filepath.Join(p.home, ".nexul", "run-rules") }

// runTokensDir is where it keeps the tokens of those runs (ADR 0606).
func runTokensDir(p person) string { return filepath.Join(p.home, ".nexul", "run-tokens") }

// removeFolderAfterExit deletes the install's folder, the running nexul command in it included, from a PowerShell that
// outlives this process, since Windows keeps a running program's file, then takes the folder off the person's Path.
func (h *Host) removeFolderAfterExit() error {
	dir := "'" + strings.ReplaceAll(h.Paths.UnitRoot, "'", "''") + "'"
	script := "$d = " + dir + "; for ($i = 0; $i -lt 60 -and (Test-Path -LiteralPath $d); $i++) { Start-Sleep 1; Remove-Item -LiteralPath $d -Recurse -Force -ErrorAction SilentlyContinue }; " +
		"$p = [Environment]::GetEnvironmentVariable('Path', 'User'); if ($p) { [Environment]::SetEnvironmentVariable('Path', ((($p -split ';') | Where-Object { $_ -and $_ -ne $d }) -join ';'), 'User') }"
	if err := h.StartDetached("powershell.exe", []string{"-NoProfile", "-NonInteractive", "-Command", script}, removalLog()); err != nil {
		return fmt.Errorf("start deleting %s: %w", h.Paths.UnitRoot, err)
	}
	return nil
}
