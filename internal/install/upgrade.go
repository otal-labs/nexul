package install

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/otal-labs/nexul/internal/platform/release"
	"github.com/otal-labs/nexul/internal/platform/version"
)

func (h *Host) runUpgrade(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("upgrade", flag.ContinueOnError)
	target := fs.String("version", "", "release to upgrade or roll back to (default: the newest on this install's channel)")
	detach := fs.Bool("detach", false, "run the upgrade outside the calling service and return at once")
	report := fs.String("report", "", "write the upgrade's outcome to this file when it ends: empty on success, else the error")
	fs.Bool("yes", false, "accepted for scripts; upgrade never asks")
	if err := h.parse(fs, args); err != nil {
		return err
	}
	if *detach {
		return h.detach(ctx, append([]string{"upgrade"}, args...))
	}
	if *report == "" {
		return h.Upgrade(ctx, *target)
	}
	h.upgradeReport = *report
	return writeUpgradeReport(*report, h.Upgrade(ctx, *target))
}

// writeUpgradeReport tells whoever started a detached upgrade how it ended; the rename keeps a reader from seeing
// half a message.
func writeUpgradeReport(path string, upgradeErr error) error {
	var exitErr *ExitCodeError
	if errors.As(upgradeErr, &exitErr) {
		// Windows re-runs a switched binary as a child, which already wrote the report with the real error.
		return upgradeErr
	}
	msg := ""
	if upgradeErr != nil {
		msg = upgradeErr.Error()
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(msg), 0o644); err != nil {
		return errors.Join(upgradeErr, fmt.Errorf("write %s: %w", tmp, err))
	}
	return errors.Join(upgradeErr, wrapInstall(path, os.Rename(tmp, path)))
}

// Upgrade moves every unit on this machine to target, or to the newest release on this binary's channel. A
// different release swaps this binary for that release's first and re-runs the upgrade with it, so the new
// version's installer does the rest. Rolling back is the same call with an older target.
func (h *Host) Upgrade(ctx context.Context, target string) error {
	if err := h.checkUser(); err != nil {
		return err
	}
	units, err := h.loadUnits()
	if err != nil {
		return err
	}
	if len(units) == 0 {
		return errors.New("nothing of Nexul is installed on this machine; run nexul install")
	}
	release, err := h.onlyOne(ctx, "nexul upgrade")
	if err != nil {
		return err
	}
	defer release()
	if units, err = h.loadUnits(); err != nil { // as the command that had the services before this one left them
		return err
	}
	tag, err := h.resolveTarget(ctx, target)
	if err != nil {
		return err
	}
	if tag != version.Version {
		return h.switchBinary(ctx, tag, release)
	}

	h.printf("Upgrading Nexul to %s\n\n", tag)
	fetched := map[string]string{}
	for _, u := range units {
		if err := h.step(u.Name, func() (string, error) { return h.upgradeUnit(ctx, u, tag, fetched) }); err != nil {
			return err
		}
	}
	if err := h.recordVersion(tag); err != nil {
		return err
	}
	h.printf("\nNexul %s is running.\n", tag)
	return nil
}

// upgradeUnit replaces a unit's binary with the target's and restarts it; a unit already there is left running.
// Each release binary is downloaded once and copied to every further unit of its kind.
func (h *Host) upgradeUnit(ctx context.Context, u Unit, tag string, fetched map[string]string) (string, error) {
	if u.Kind == kindServer {
		return h.upgradeServer(ctx, u, tag)
	}
	want := tag
	if u.Kind == kindLogs {
		want = h.OpenObserve.Version
	}
	if u.Version == want && !u.Pending {
		return want + ", already", nil
	}
	if err := h.fetchBinary(ctx, u, tag, fetched); err != nil {
		return "", err
	}
	u.Version = want
	return want, h.apply(ctx, u)
}

const (
	// previousSuffix names the release before beside the server's binary, from just before the swap until the new one answers.
	previousSuffix = ".previous"
	// goingBackSuffix is what that file is renamed to once the upgrade has decided to go back to it.
	goingBackSuffix = ".going-back"
)

// unconfirmed is how the record of a server left for a person to put right names its release: without the v. An installer
// that reads there the very release it is told to install calls the server already done, and released ones never look
// further. They repeat it in the command they advise, which takes a release either way.
func unconfirmed(release string) string { return strings.TrimPrefix(release, "v") }

// goBackWithin bounds how long after its first start an upgrade that was cut short still goes back by itself. Past it
// people may have worked on the new release, and going back would take what they wrote out of service.
const goBackWithin = time.Hour

// upgradeServer puts tag's server in service only once it has migrated a copy of the database cleanly, so a
// migration that fails leaves the running release serving. A new server that still never answers is replaced by the
// release and the database from before, without anyone at the host. The record names the release before until the new
// one answers, and the binary before stays beside it, so the next run can tell where this one was cut short.
func (h *Host) upgradeServer(ctx context.Context, u Unit, tag string) (string, error) {
	if err := h.refreshServerEnv(&u); err != nil {
		return "", err
	}
	resumed, err := h.settleServer(ctx, &u)
	if err != nil {
		return "", err
	}
	if u.Version == tag && !resumed {
		return h.serverAlready(ctx, u)
	}
	dbPath := u.Env["NEXUL_DB_PATH"]
	next := u.Exec + ".next"
	if err := h.fetchNext(ctx, tag, dbPath, next); err != nil {
		return "", h.stopped(ctx, u, resumed, err)
	}
	defer func() { _ = os.Remove(next) }() //nolint:errcheck // already renamed into place unless the upgrade stopped before
	started := time.Now()
	rehearsed, err := h.rehearse(ctx, u, next, dbPath)
	// The start snapshots, migrates and compacts what the rehearsal copied and migrated: a database whose start
	// rightly takes longer than the usual wait must not be rolled back for it.
	wait := max(h.HealthTimeout, 3*time.Since(started))
	if err != nil && !resumed {
		return "", fmt.Errorf("%w\nNothing was changed; %s is still running", err, u.Version)
	}
	if err != nil {
		return "", h.goBack(ctx, u, err)
	}
	if !resumed {
		if err := copyFile(u.Exec, u.Exec+previousSuffix); err != nil {
			return "", err
		}
	}
	err = h.startServer(ctx, u, next, wait)
	if err != nil && rehearsed == "" { // a release from before rehearsals has no rollback, and may still be migrating
		return "", fmt.Errorf("%w. %s", err, h.byHand(ctx, u, u.Version))
	}
	if err != nil {
		return "", h.goBack(ctx, u, err)
	}
	return tag + rehearsed, h.settled(u, tag)
}

// fetchNext downloads tag's server to next, on a disk that has room for the whole upgrade.
func (h *Host) fetchNext(ctx context.Context, tag, dbPath, next string) error {
	if err := h.checkUpgradeRoom(dbPath); err != nil {
		return err
	}
	return h.releaseAsset(ctx, tag, h.assetName(binaryFor(kindServer)), next)
}

// stopped is err for an upgrade that ended before it touched the server. Over one that was cut short that is no comfort,
// so there it says what state the server is in and both ways out of it.
func (h *Host) stopped(ctx context.Context, u Unit, resumed bool, err error) error {
	if !resumed {
		return fmt.Errorf("%w; nothing was changed", err)
	}
	return fmt.Errorf("%w\nThe server is halfway through an upgrade that was cut short: %s is in place, but the server does not answer as it. "+
		"Once that is put right, run nexul upgrade again to finish it. %s",
		err, cmp.Or(h.binaryVersion(ctx, u.Exec), "the new release"), h.byHand(ctx, u, u.Version))
}

// startServer puts the binary at next in the server's place, restarts the service on it and waits until it answers.
func (h *Host) startServer(ctx context.Context, u Unit, next string, wait time.Duration) error {
	if err := replaceFile(next, u.Exec); err != nil {
		return err
	}
	if err := h.saveUnit(u); err != nil {
		return err
	}
	if err := h.services().install(ctx, u); err != nil {
		return err
	}
	return h.serverAnswers(ctx, u, wait)
}

// settled records the release the server answered on. The binary before goes last: left behind, the next upgrade finds
// the server answering on the recorded release and clears it.
func (h *Host) settled(u Unit, version string) error {
	u.Version, u.Pending = version, false
	if err := h.saveUnit(u); err != nil {
		return err
	}
	return forgetBefore(u)
}

// forgetBefore removes the release from before an upgrade, once the server answers on what is in place: left there, a
// later upgrade that finds the server down would take it for one that was cut short.
func forgetBefore(u Unit) error {
	for _, suffix := range []string{previousSuffix, goingBackSuffix} {
		if err := os.Remove(u.Exec + suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("remove the release from before: %w", err)
		}
	}
	return nil
}

// serverAlready is the answer for a server recorded on the target: it is only true of one that answers.
func (h *Host) serverAlready(ctx context.Context, u Unit) (string, error) {
	if u.Pending {
		if err := h.apply(ctx, u); err != nil {
			return "", err
		}
	}
	if err := h.serverAnswers(ctx, u, h.HealthTimeout); err != nil {
		return "", fmt.Errorf("%s is installed, but %w", u.Version, err)
	}
	return u.Version + ", already", nil
}

// settleServer finishes what an upgrade that was cut short left, which the binary kept beside the server's gives away.
// A server that answers as the binary in place only lacked its record. One on its way back goes all the way back. For
// any other it reports resumed: u names the release before, and the upgrade is made again over the one cut short.
func (h *Host) settleServer(ctx context.Context, u *Unit) (resumed bool, err error) {
	if u.Version != "" && u.Version[0] >= '0' && u.Version[0] <= '9' {
		u.Version, u.Pending = "v"+u.Version, true
	}
	kept, goingBack := u.Exec+previousSuffix, false
	if fileExists(u.Exec + goingBackSuffix) {
		kept, goingBack = u.Exec+goingBackSuffix, true
	}
	if !fileExists(kept) {
		return false, nil
	}
	inPlace := h.binaryVersion(ctx, u.Exec)
	if inPlace != "" && h.answersAs(ctx, *u, inPlace) {
		u.Version, u.Pending = inPlace, false
		return false, h.settled(*u, inPlace)
	}
	if before := h.binaryVersion(ctx, kept); before != "" {
		u.Version = before
	}
	// A rollback by an earlier installer left no such name, only the snapshot it was about to rename into place.
	dbPath := u.Env["NEXUL_DB_PATH"]
	swapping := !fileExists(dbPath) && fileExists(dbPath+".rollback")
	if goingBack && !swapping {
		if goingBack, err = h.stillGoesBack(ctx, *u, kept); err != nil {
			return false, err
		}
	}
	if goingBack || swapping {
		return false, h.rollBack(ctx, *u, errors.New("an earlier upgrade was cut short while it went back"))
	}
	return true, nil
}

// stillGoesBack reports whether a rollback that was cut short may be finished without asking: within the hour, or with
// the database put back already. An older one still on the new release's database may have been put in service since.
func (h *Host) stillGoesBack(ctx context.Context, u Unit, before string) (bool, error) {
	began, err := h.upgradeBegan(u)
	if err != nil {
		return false, err
	}
	if time.Since(began) <= goBackWithin {
		return true, nil
	}
	opened, err := h.rehearse(ctx, u, before, u.Env["NEXUL_DB_PATH"])
	return err == nil && opened != "", nil //nolint:nilerr // a release that can't open the database is the answer
}

// binaryVersion asks a server binary which release it is, "" when it does not say.
func (h *Host) binaryVersion(ctx context.Context, bin string) string {
	out, err := h.Exec.Run(ctx, bin, "version")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

// answersAs reports whether the running server is release version and ready. The process may be older than the binary
// on disk, when an upgrade was cut short before the restart, so the server itself is asked.
func (h *Host) answersAs(ctx context.Context, u Unit, version string) bool {
	prev, err := h.loadInstall()
	if err != nil || prev == nil {
		return false
	}
	port := prev.intEnv("NEXUL_PORT", defaultPort)
	if h.runningVersion(ctx, port) != version {
		return false
	}
	return h.waitSteady(ctx, port, u, min(h.HealthTimeout, 5*time.Second)) == nil
}

// checkUpgradeRoom refuses an upgrade the disk cannot hold: the snapshot before the migrations, the rehearsal's copy
// and the compaction after them each take up to the database's size, and running out halfway turns an upgrade into an
// outage. A backups folder on another disk holds the first two there, and the database an upgrade that fails sets aside.
func (h *Host) checkUpgradeRoom(dbPath string) error {
	var size int64
	for _, suffix := range []string{"", "-wal"} {
		if info, err := os.Stat(dbPath + suffix); err == nil {
			size += info.Size()
		}
	}
	if size == 0 {
		return nil
	}
	need := 3*size + 64<<20
	dirs := []string{filepath.Dir(dbPath)}
	if backups := filepath.Join(dirs[0], "backups"); fileExists(backups) {
		dirs = append(dirs, backups)
	}
	for _, dir := range dirs {
		free, err := h.DiskFree(dir)
		if err != nil {
			return fmt.Errorf("read the free space in %s: %w", dir, err)
		}
		if free < need {
			return fmt.Errorf("the upgrade needs %s free in %s, for the copies of the database it makes, and %s is free",
				humanBytes(need), dir, humanBytes(free))
		}
	}
	return nil
}

// rehearse has the new release migrate a copy of the database while the running one keeps serving, and returns
// what it reported, empty for a release from before rehearsals, which is let through as it always was.
func (h *Host) rehearse(ctx context.Context, u Unit, bin, dbPath string) (string, error) {
	if _, err := os.Stat(dbPath); err != nil {
		return "", nil // a server that never started has no database to migrate
	}
	if help, _ := h.Exec.Run(ctx, bin, "help"); !strings.Contains(help, "rehearse") { //nolint:errcheck // help's exit code says nothing
		return "", nil
	}
	if err := h.giveServerFiles(ctx, u); err != nil {
		return "", err
	}
	out, err := h.Exec.Run(ctx, bin, "rehearse", "--db", dbPath)
	if cerr := h.giveServerFiles(ctx, u); cerr != nil { // an older release, going back to one, rehearses as root
		return "", errors.Join(err, cerr)
	}
	if err != nil {
		return "", fmt.Errorf("the new release could not migrate a copy of the database: %w", err)
	}
	return ", rehearsed: " + strings.ReplaceAll(out, "\n", "\n    "), nil
}

// serverAnswers waits up to wait for the restarted server, which migrates its database before it serves, and sees it stay up.
func (h *Host) serverAnswers(ctx context.Context, u Unit, wait time.Duration) error {
	prev, err := h.loadInstall()
	if err != nil || prev == nil {
		return err
	}
	return h.waitSteady(ctx, prev.intEnv("NEXUL_PORT", defaultPort), u, wait)
}

// goBack goes back after the new server failed with cause, unless the upgrade was first started too long ago for that
// to be safe without asking.
func (h *Host) goBack(ctx context.Context, u Unit, cause error) error {
	began, err := h.upgradeBegan(u)
	if err != nil {
		return errors.Join(cause, err)
	}
	if time.Since(began) > goBackWithin {
		return fmt.Errorf("%w\nThis upgrade was first started on %s and people may have used the instance since, so it did not go back to %s by itself. %s",
			cause, began.UTC().Format("2 January 15:04 MST"), u.Version, h.byHand(ctx, u, u.Version))
	}
	return h.rollBack(ctx, u, cause)
}

// upgradeBegan is when the upgrade first set the release before aside, just before it swapped the new one in.
func (h *Host) upgradeBegan(u Unit) (time.Time, error) {
	for _, suffix := range []string{goingBackSuffix, previousSuffix} {
		if info, err := os.Stat(u.Exec + suffix); err == nil {
			return info.ModTime(), nil
		}
	}
	return time.Time{}, fmt.Errorf("the release from before is missing beside %s", u.Exec)
}

// rollBack puts back the server release u names and the database from before an upgrade whose new server failed, and
// says so in the error it returns. When it cannot, the error says how to do it by hand. Each step may be run again:
// the binary before keeps the name that says the upgrade is on its way back until its service is installed.
func (h *Host) rollBack(ctx context.Context, u Unit, cause error) error {
	dbPath := u.Env["NEXUL_DB_PATH"]
	from, previous, goingBack := u.Version, u.Exec+previousSuffix, u.Exec+goingBackSuffix
	fail := func(err error) error {
		return fmt.Errorf("%w\nGoing back to %s failed too: %w\n%s", cause, from, err, h.byHand(ctx, u, from))
	}
	began, err := h.upgradeBegan(u)
	if err != nil {
		return fail(err)
	}
	if !fileExists(goingBack) {
		if err := os.Rename(previous, goingBack); err != nil {
			return fail(err)
		}
	}
	if err := h.services().remove(ctx, u); err != nil {
		return fail(err)
	}
	if h.unitRuns(ctx, u) {
		return fail(fmt.Errorf("%s did not stop, and its database cannot be swapped under it", u.Name))
	}
	if err := h.saveUnit(u); err != nil {
		return fail(err)
	}
	if err := h.giveServerFiles(ctx, u); err != nil {
		return fail(err)
	}
	undone, err := h.Exec.Run(ctx, u.Exec, "rollback", "--db", dbPath, "--since", strconv.FormatInt(began.Unix(), 10))
	if gerr := h.giveServerFiles(ctx, u); gerr != nil {
		return fail(errors.Join(err, gerr))
	}
	if err != nil {
		// The new release goes back in service, so the host is no worse off than before the attempt.
		return errors.Join(fail(err), os.Rename(goingBack, previous), h.services().install(ctx, u))
	}
	if err := copyFile(goingBack, u.Exec); err != nil {
		return fail(err)
	}
	if err := h.services().install(ctx, u); err != nil {
		return fail(err)
	}
	if err := h.settled(u, from); err != nil {
		return fail(err)
	}
	if err := h.serverAnswers(ctx, u, h.HealthTimeout); err != nil {
		return fmt.Errorf("%w\nWent back to %s (%s), but it does not answer either: %w\n%s", cause, from, undone, err, h.byHand(ctx, u, from))
	}
	return fmt.Errorf("%w\nRolled back: %s is running again (%s)", cause, from, undone)
}

// byHand says how to go back to from when the upgrade could not do it itself, and makes the record one that lets it.
func (h *Host) byHand(ctx context.Context, u Unit, from string) string {
	dbPath, own := u.Env["NEXUL_DB_PATH"], ""
	if u.User != "" { // root's copy would be read-only to the server
		own = fmt.Sprintf(", run chown %s:%s %s", u.User, u.User, dbPath)
	}
	advice := fmt.Sprintf("To go back, copy the newest snapshot in %s over the database%s and run nexul upgrade --version %s (see the Upgrade guide)",
		filepath.Join(filepath.Dir(dbPath), "backups"), own, from)
	u.Version = unconfirmed(cmp.Or(h.binaryVersion(ctx, u.Exec), from))
	if err := h.saveUnit(u); err != nil {
		return fmt.Sprintf("%s. That command may answer \"already\", because the server's record could not be written: %v", advice, err)
	}
	return advice
}

// giveServerFiles hands the database and what is beside it to the server's user. The commands that work on them run as
// that user, but a release from before that ran them as root, and may have been cut short before it handed them over.
func (h *Host) giveServerFiles(ctx context.Context, u Unit) error {
	if u.User == "" {
		return nil
	}
	dbPath := u.Env["NEXUL_DB_PATH"]
	return h.giveExisting(ctx, dbPath, dbPath+"-wal", dbPath+"-shm", dbPath+".rollback", filepath.Join(filepath.Dir(dbPath), "backups"))
}

// giveExisting hands the paths that are on disk to the service user.
func (h *Host) giveExisting(ctx context.Context, paths ...string) error {
	paths = slices.DeleteFunc(paths, func(p string) bool {
		_, err := os.Stat(p)
		return err != nil
	})
	if len(paths) == 0 {
		return nil
	}
	return h.giveToServiceUser(ctx, paths...)
}

// humanBytes writes a size for a person to read.
func humanBytes(n int64) string {
	if n >= 1<<30 {
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	}
	return fmt.Sprintf("%d MB", n>>20)
}

// refreshServerEnv gives the server unit what serverEnv sets today, so an install made before a setting existed
// gets it on upgrade; any other variable the unit holds stays.
func (h *Host) refreshServerEnv(u *Unit) error {
	if u.Kind != kindServer {
		return nil
	}
	prev, err := h.loadInstall()
	if err != nil || prev == nil {
		return err
	}
	if u.Env == nil {
		u.Env = map[string]string{}
	}
	maps.Copy(u.Env, serverEnv(prev.Dir, prev.intEnv("NEXUL_PORT", defaultPort), prev.Env, h.desktop()))
	return nil
}

func (h *Host) fetchBinary(ctx context.Context, u Unit, tag string, fetched map[string]string) error {
	if u.Kind == kindLogs {
		return h.installOpenObserve(ctx, u.Exec)
	}
	asset := h.assetName(binaryFor(u.Kind))
	if src, ok := fetched[asset]; ok {
		return copyFile(src, u.Exec)
	}
	if err := h.releaseAsset(ctx, tag, asset, u.Exec); err != nil {
		return err
	}
	fetched[asset] = u.Exec
	return nil
}

// recordVersion keeps the server install's .env in step with the release it now runs.
func (h *Host) recordVersion(tag string) error {
	prev, err := h.loadInstall()
	if err != nil || prev == nil || prev.Env == nil {
		return err
	}
	prev.Env["NEXUL_VERSION"] = strings.TrimPrefix(tag, "v")
	return writeEnvFile(filepath.Join(prev.Dir, ".env"), prev.Env)
}

func (h *Host) resolveTarget(ctx context.Context, target string) (string, error) {
	if target != "" {
		return "v" + strings.TrimPrefix(target, "v"), nil
	}
	channel := version.Channel()
	if channel == "dev" {
		channel = "stable"
	}
	rel, err := release.New(release.Config{HTTP: h.HTTP, APIBase: h.ReleaseAPI}).Latest(ctx, channel)
	if err != nil {
		return "", fmt.Errorf("find the newest %s release: %w", channel, err)
	}
	if rel.Tag != version.Version && !version.Newer(rel.Tag, version.Version) {
		return "", fmt.Errorf("the newest %s release is %s, older than this one (%s); to go back to it, run nexul upgrade --version %s",
			channel, rel.Tag, version.Version, rel.Tag)
	}
	return rel.Tag, nil
}

// switchBinary replaces this binary with tag's and re-executes the upgrade under it, which takes the services again
// for itself.
func (h *Host) switchBinary(ctx context.Context, tag string, release func()) error {
	exe, err := h.executable()
	if err != nil {
		return err
	}
	h.printf("Downloading nexul %s\n", tag)
	if err := h.releaseAsset(ctx, tag, h.assetName("nexul"), exe); err != nil {
		return fmt.Errorf("%w; nothing was changed", err)
	}
	args := []string{exe, "upgrade", "--version", tag}
	if h.upgradeReport != "" {
		args = append(args, "--report", h.upgradeReport)
	}
	release()
	return h.Reexec(exe, args)
}

func (h *Host) runUninstall(ctx context.Context, args []string) error {
	if len(args) > 0 && (args[0] == kindRunner || args[0] == kindAutomations) {
		return h.runUninstallHost(ctx, args[0], args[1:])
	}
	if len(args) > 0 && args[0] == kindComputer {
		return h.runUninstallComputer(ctx, args[1:])
	}
	fs := flag.NewFlagSet("uninstall", flag.ContinueOnError)
	purge := fs.Bool("purge", false, "also delete the install directory: the database, logs and stack checkouts")
	yes := fs.Bool("yes", false, "do not ask for confirmation")
	if err := h.parse(fs, args); err != nil {
		return err
	}
	return h.Uninstall(ctx, *purge, *yes)
}

// loadAll is the units load reads and the server install, nil when it has none; it refuses a machine with neither.
func (h *Host) loadAll(load func() ([]Unit, error)) ([]Unit, *installed, error) {
	units, err := load()
	if err != nil {
		return nil, nil, err
	}
	prev, err := h.loadInstall()
	if err == nil && len(units) == 0 && prev == nil {
		err = errors.New("nexul is not installed on this host; run nexul install")
		if h.hasComputer() {
			err = errors.New("only this computer's runner is installed here; its commands are nexul install computer and nexul uninstall computer")
		}
	}
	return units, prev, err
}

// hasComputer is whether a computer's runner lies beside the server's units, as it does on a Mac.
func (h *Host) hasComputer() bool {
	return fileExists(filepath.Join(h.unitDir(computerUnit), "unit.json"))
}

// Uninstall removes every unit on this machine, the server's settings and the nexul command. The install directory
// stays unless purge is set, so `nexul install --dir <dir>` brings the same instance back.
func (h *Host) Uninstall(ctx context.Context, purge, yes bool) error {
	if err := h.checkUser(); err != nil {
		return err
	}
	units, prev, err := h.loadAll(h.loadUnits)
	if err != nil {
		return err
	}
	h.printUninstallPlan(prev, purge)
	if err := h.confirm(yes); err != nil {
		return err
	}
	h.printf("\n")
	release, err := h.onlyOne(ctx, "nexul uninstall")
	if err != nil {
		return err
	}
	defer release()
	// Hosts first, while the server they tell about their removal is still up.
	for _, u := range slices.Backward(units) {
		if err := h.step(u.Name, func() (string, error) { return h.removeUnit(ctx, u) }); err != nil {
			return err
		}
	}
	if purge {
		if err := h.deleteLeftovers(); err != nil {
			return err
		}
	}
	dir := ""
	if prev != nil {
		dir = prev.Dir
	}
	if err := h.step("Files", func() (string, error) { return h.removeFiles(dir, purge) }); err != nil {
		return err
	}
	// Kept data is still owned by the service user, so only a purge removes it.
	if purge && h.GOOS == "linux" {
		if err := h.step("User", func() (string, error) { return h.removeServiceUser(ctx) }); err != nil {
			return err
		}
	}
	h.printf("\nNexul is uninstalled.\n")
	return nil
}

// deleteLeftovers deletes the folders of hosts whose install ended before their first record. Every host with one is gone
// by now.
func (h *Host) deleteLeftovers() error {
	entries, err := os.ReadDir(h.Paths.UnitRoot)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("look for installs that were cut short: %w", err)
	}
	for _, e := range entries {
		kind, name, _ := strings.Cut(e.Name(), "-")
		dir := filepath.Join(h.Paths.UnitRoot, e.Name())
		// The folder may hold other people's things too, and a link is never one of ours.
		if !e.IsDir() || name == "" || (kind != kindRunner && kind != kindAutomations) || !fileExists(credentialPath(dir)) {
			continue
		}
		err := h.step(unitName(kind, name), func() (string, error) {
			return "removed", errors.Join(h.deleteLeftover(credentialPath(dir), name), os.RemoveAll(dir))
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func (h *Host) printUninstallPlan(prev *installed, purge bool) {
	h.printf("This stops and removes every Nexul service on this machine. Stacks you deployed keep running.\n")
	if h.hasComputer() {
		h.printf("This computer's own runner stays; remove it with `nexul uninstall computer`.\n")
	}
	if prev != nil && purge {
		h.printf("It also DELETES %s and the database, the logs and every stack checkout.\n", prev.Dir)
	}
	if prev != nil && !purge {
		h.printf("The data is kept; `nexul install --dir %s` brings this instance back.\n", prev.Dir)
	}
}

func (h *Host) confirm(yes bool) error {
	if yes {
		return nil
	}
	if !h.Interactive {
		return errors.New("pass --yes to uninstall without a terminal to confirm on")
	}
	answer, err := h.prompt("Continue? (y/N)", "N")
	if err != nil {
		return err
	}
	if !strings.EqualFold(answer, "y") && !strings.EqualFold(answer, "yes") {
		return errors.New("cancelled")
	}
	return nil
}

func (h *Host) removeFiles(dir string, purge bool) (string, error) {
	paths := []string{h.Paths.Config}
	// Windows cannot delete the executable that is running this uninstall; the summary names it instead.
	if h.GOOS != "windows" {
		paths = append(paths, filepath.Join(h.Paths.BinDir, h.commandName()))
	}
	for _, path := range paths {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("remove %s: %w", path, err)
		}
	}
	_ = os.Remove(filepath.Dir(h.Paths.Config)) //nolint:errcheck // removes the config directory only when nothing else lives in it
	_ = os.Remove(h.lockPath())                 //nolint:errcheck // still held; whoever waits on it sees it gone and takes a new one
	_ = os.Remove(h.Paths.UnitRoot)             //nolint:errcheck // removes the unit root only when nothing else lives in it
	kept := ""
	if h.GOOS == "windows" {
		kept = "; delete " + filepath.Join(h.Paths.BinDir, h.commandName()) + " yourself"
	}
	if dir == "" {
		return "removed" + kept, nil
	}
	if !purge {
		return "kept " + dir + kept, nil
	}
	if err := os.RemoveAll(dir); err != nil {
		return "", fmt.Errorf("remove %s: %w", dir, err)
	}
	return "deleted " + dir + kept, nil
}

// Status prints every Nexul unit on this machine with its kind, state and version, plus the server install's
// directory and address when there is one.
func (h *Host) Status(ctx context.Context) error {
	// Unit records hold each service's credentials, so on a server only root can read them.
	if err := h.checkUser(); err != nil {
		return err
	}
	units, prev, err := h.loadAll(h.everyUnit)
	if err != nil {
		return err
	}
	h.printf("nexul %s\n", version.Version)
	if prev != nil {
		h.printf("  Directory   %s\n", prev.Dir)
		h.printf("  Web UI      %s\n", siteURL(h.PublicIP(), prev.intEnv("NEXUL_PORT", defaultPort)))
		if code := readCode(setupCodePath(prev.Dir)); code != "" {
			h.printf("  Setup code  %s\n", code)
		}
	}
	h.printf("\n")
	tw := tabwriter.NewWriter(h.Out, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "  KIND\tNAME\tSTATE\tVERSION\t") //nolint:errcheck // terminal writes have nowhere to report failure
	for _, u := range units {
		_, _ = fmt.Fprintf(tw, "  %s\t%s\t%s\t%s\t%s\n", u.Kind, u.Name, h.services().state(ctx, u), u.Version, u.tokenNote()) //nolint:errcheck // terminal writes have nowhere to report failure
	}
	_ = tw.Flush() //nolint:errcheck // terminal writes have nowhere to report failure
	return nil
}
