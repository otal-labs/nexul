package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/coder/websocket"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/imagescan"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/osfile"
	"github.com/otal-labs/nexul/internal/platform/version"
)

// ScanReport is what a scan answers.
type ScanReport = imagescan.Report

const (
	// lastWithoutImageScan is the newest release whose runner does not answer image_scan.
	lastWithoutImageScan = lastWithout0125
	// scannerImage is Grype 0.124.0 for every processor it is built for. The digest is the release: a tag can be moved.
	scannerImage = "anchore/grype@sha256:4a04a5aa499cf7b31034a7a64adc098d642ab35b76535db878503dfacf8e9a77"
	// scanLabel is on every container and volume of a scan and on nothing else, so a killed scan's can be told and removed.
	scanLabel = "io.nexul.scan"
	scanName  = "nexul-scan"
	// scanListPrefix starts the name of the volume with the list of known vulnerabilities; the time it was fetched ends it.
	scanListPrefix = "nexul-scan-list-"
	scanListEvery  = 24 * time.Hour

	// What a scan may take of the machine it runs on. The list is 4 GB on disk, and the old one stays until the new one is whole.
	// No size known beforehand bounds the disk: Docker may count an image packed, and the scanner unpacks what archives in it hold.
	// So the free disk is looked at every scanDiskEvery, and a scan ends when scanSpareDisk is no longer left.
	scanMemory     = 1 << 30
	scanListDisk   = 10 << 30
	scanMaxImage   = 10 << 30
	scanSpareDisk  = 2 << 30
	scanDiskEvery  = 250 * time.Millisecond
	scanOutput     = 64 << 20
	scanLimit      = 30 * time.Minute
	scanImageLimit = 10 * time.Minute
	scanCleanup    = 2 * time.Minute
	// scanDocker is the oldest Docker whose saved image is a layout the scanner reads from a folder.
	scanDocker = 25
	// savesPlatform is the first Docker that saves one platform of an image. Its containerd store otherwise saves an index of all
	// of them, which the scanner does not follow.
	savesPlatform = 28
)

var (
	errScanYields = errors.New("a deploy took the machine over")
	errScanTooBig = errors.New("the scanner's answer is too long")
	errScanLimit  = fmt.Errorf("the scan's %d minutes were over; the next one goes on from here", int(scanLimit.Minutes()))
)

// ---- runner side: the scan ----

// scanDocker, scanSaid and scanPipe run Docker for a scan. A person reads why one failed, so its error is what the command said
// last and not the command, whose arguments are long and say nothing to them.
func (e *ShellExecutor) scanDocker(ctx context.Context, args ...string) error {
	return lastSaid(e.cmd(ctx, "", discardLog, "docker", args...), args)
}

func (e *ShellExecutor) scanSaid(ctx context.Context, args ...string) (string, error) {
	said, err := e.output(ctx, "docker", args...)
	return said, lastSaid(err, args)
}

func (e *ShellExecutor) scanPipe(ctx context.Context, in io.Reader, out io.Writer, args ...string) error {
	return lastSaid(e.pipe(ctx, in, out, "docker", args...), args)
}

type saidError struct {
	line string
	err  error
}

func (e *saidError) Error() string { return e.line }
func (e *saidError) Unwrap() error { return e.err }

func lastSaid(err error, args []string) error {
	if err == nil {
		return nil
	}
	said := strings.TrimSpace(strings.TrimPrefix(err.Error(), cmdString("docker", args)+": "))
	return &saidError{line: logStamp.ReplaceAllString(said[strings.LastIndex(said, "\n")+1:], ""), err: err}
}

// logStamp is what the scanner starts a line of its log with, such as "[0002] ERROR ".
var logStamp = regexp.MustCompile(`^\[\d+\]\s+[A-Z]+\s+`)

// scanHost is what a scan asks of the machine besides Docker; tests set their own.
type scanHost struct {
	freeDisk   func(path string) (int64, error)
	freeMemory func() (free int64, known bool)
	now        func() time.Time
	// diskEvery is how often the free disk is looked at while something of a scan writes.
	diskEvery time.Duration
}

func realScanHost() scanHost {
	return scanHost{freeDisk: freeDisk, now: time.Now, diskEvery: scanDiskEvery, freeMemory: func() (int64, bool) {
		used, total := memoryUsage("/proc/meminfo")
		return total - used, total > 0
	}}
}

// ScanImages implements Executor.ScanImages. The scanner gets a copy of each image and the list of known vulnerabilities, and
// nothing else: no network, no Docker socket, no volume and no variable of the stack. An image that can't be scanned says so in
// the report, as does one that ctx's deadline left no time for; an error is a scan that looked at none.
func (e *ShellExecutor) ScanImages(ctx context.Context, containers []string) (ScanReport, error) {
	images, unread, err := e.imagesOf(ctx, containers)
	if err != nil || len(images) == 0 {
		return ScanReport{}, err
	}
	free, err := e.takeScanTurn(ctx)
	if err != nil {
		return ScanReport{}, err
	}
	defer free()
	e.dropScanContainers(ctx)
	defer e.dropScanContainers(ctx)
	if err := e.canScan(ctx); err != nil {
		return ScanReport{}, err
	}
	list, report, err := e.vulnerabilityList(ctx)
	if err != nil {
		return ScanReport{}, err
	}
	report.Images = unread
	for _, im := range images {
		seen := imagescan.Image{Image: imagescan.Name(im.ref), Ref: im.ref, Containers: im.containers}
		var found []imagescan.Finding
		var err error
		tried := ctx.Err() == nil
		if tried {
			found, seen.OS, err = e.scanImage(ctx, list, im)
		}
		if errors.Is(ctx.Err(), context.Canceled) {
			return ScanReport{}, fmt.Errorf("cancelled: %w", ctx.Err())
		}
		// The image being read as the time ran out counts as not reached too.
		if ctx.Err() != nil && (err != nil || !tried) {
			err, seen.NotReached = errScanLimit, true
		}
		if err != nil {
			e.log.Warn("image not scanned", "image", im.ref, "error", err)
			seen.Error = err.Error()
		}
		report.Images = append(report.Images, seen)
		report.Findings = append(report.Findings, found...)
	}
	return report, nil
}

// scanTarget is an image to scan, by its id: an image that was only ever built on this machine has no other sure name.
type scanTarget struct {
	id, ref    string
	containers []string
}

// imagesOf is each image the containers run, once however many run it, in the containers' order. unread is each container that
// could not be looked at: its image is not known here, and its absence would read as clean.
func (e *ShellExecutor) imagesOf(ctx context.Context, containers []string) (out []scanTarget, unread []imagescan.Image, err error) {
	var failed error
	for _, name := range containers {
		said, err := e.scanSaid(ctx, "inspect", "--type", "container", "--format", "{{.Image}} {{.Config.Image}}", "--", name)
		if ctx.Err() != nil {
			return nil, nil, fmt.Errorf("cancelled: %w", ctx.Err())
		}
		id, ref, ok := strings.Cut(said, " ")
		if err == nil && !ok {
			err = errors.New("docker did not say which image it runs")
		}
		if err != nil {
			failed = errors.Join(failed, err)
			unread = append(unread, imagescan.Image{Containers: []string{name}, Error: "The container could not be looked at: " + err.Error()})
			continue
		}
		if i := slices.IndexFunc(out, func(t scanTarget) bool { return t.id == id }); i >= 0 {
			out[i].containers = append(out[i].containers, name)
			continue
		}
		out = append(out, scanTarget{id: id, ref: ref, containers: []string{name}})
	}
	if len(out) == 0 {
		return nil, nil, fmt.Errorf("none of the stack's containers is on the machine: %w", errors.Join(failed, apperrs.ErrNotFound))
	}
	return out, unread, nil
}

// takeScanTurn holds the machine's one scan, which another runner on it may have.
func (e *ShellExecutor) takeScanTurn(ctx context.Context) (free func(), err error) {
	dir := e.stateDir
	if dir == "" {
		dir = e.tempDir
	}
	ctx, cancel := context.WithTimeout(ctx, scanImageLimit)
	defer cancel()
	held, err := osfile.Acquire(ctx, filepath.Join(dir, scanName+".lock"), "a scan of images")
	if err != nil {
		return nil, fmt.Errorf("wait for the machine's other scan: %w", err)
	}
	return func() { _ = held.Release() }, nil //nolint:errcheck // the lock goes with the process at the latest
}

// canScan refuses a machine the scan would hurt or cannot work on, and gets the scanner there.
func (e *ShellExecutor) canScan(ctx context.Context) error {
	major, said, err := e.dockerMajor(ctx)
	if err != nil {
		return err
	}
	if major < scanDocker {
		return fmt.Errorf("scanning needs Docker %d or newer, and this machine has %s", scanDocker, said)
	}
	if err := e.memoryToScan(); err != nil {
		return err
	}
	if _, err := e.scanSaid(ctx, "image", "inspect", "--format", "{{.Id}}", scannerImage); err == nil {
		return nil
	}
	if err := e.scanDocker(ctx, "pull", "--quiet", scannerImage); err != nil {
		return fmt.Errorf("the scanner could not be downloaded from Docker Hub: %w", err)
	}
	return nil
}

func (e *ShellExecutor) dockerMajor(ctx context.Context) (major int, said string, err error) {
	said, err = e.scanSaid(ctx, "version", "--format", "{{.Server.Version}}")
	if err != nil {
		return 0, "", err
	}
	first, _, _ := strings.Cut(said, ".")
	major, err = strconv.Atoi(first)
	if err != nil {
		return 0, said, fmt.Errorf("docker has the version %q, which says nothing", said)
	}
	return major, said, nil
}

func (e *ShellExecutor) memoryToScan() error {
	if free, known := e.scans.freeMemory(); known && free < scanMemory {
		return fmt.Errorf("a scan may take %s of memory, and the machine has %s free", gigabytes(scanMemory), gigabytes(free))
	}
	return nil
}

// holdDisk refuses work that needs more than the disk Docker keeps its volumes on has to spare, and else answers a context that
// ends once less than scanSpareDisk is left there. Call done when the work is over. A disk that can't be read is refused, since
// nothing would then stop an image that unpacks without end.
func (e *ShellExecutor) holdDisk(ctx context.Context, what string, need int64) (held context.Context, done func(), err error) {
	root, err := e.scanSaid(ctx, "info", "--format", "{{.DockerRootDir}}")
	if err != nil {
		return ctx, nil, err
	}
	free, err := e.scans.freeDisk(root)
	if err != nil {
		return ctx, nil, fmt.Errorf("the free disk where Docker keeps its data can't be read: %w", err)
	}
	if free < need+scanSpareDisk {
		return ctx, nil, fmt.Errorf("%s needs %s of free disk, and the machine has %s", what, gigabytes(need+scanSpareDisk), gigabytes(free))
	}
	held, end := context.WithCancelCause(ctx)
	watched := make(chan struct{})
	logging.Go(e.log, "disk of a scan", func() {
		defer close(watched)
		for pause(held, e.scans.diskEvery) == nil {
			free, err := e.scans.freeDisk(root)
			if err != nil || free < scanSpareDisk {
				e.log.Warn("a scan ended for the disk it left", "what", what, "free", free, "error", err)
				end(fmt.Errorf("%s left less than %s of disk free, so it was ended", what, gigabytes(scanSpareDisk)))
				return
			}
		}
	})
	return held, func() { end(nil); <-watched }, nil
}

func gigabytes(n int64) string { return fmt.Sprintf("%.1f GB", float64(n)/(1<<30)) }

// vulnerabilityList is the volume with the list of known vulnerabilities, fetched anew when it is a day old. One that can't be
// fetched leaves the older list in use, which the report then says; without any there is no scan.
func (e *ShellExecutor) vulnerabilityList(ctx context.Context) (volume string, r ScanReport, err error) {
	have, built, err := e.currentList(ctx)
	if err != nil {
		return "", r, err
	}
	r.ListBuiltAt = built
	if have != "" && e.scans.now().Sub(listFetched(have)) < scanListEvery {
		return have, r, nil
	}
	fresh, freshBuilt, err := e.fetchList(ctx)
	if ctx.Err() != nil {
		return "", r, fmt.Errorf("cancelled: %w", ctx.Err())
	}
	if err != nil && have == "" {
		return "", r, fmt.Errorf("the list of known vulnerabilities could not be downloaded: %w", err)
	}
	if err != nil {
		e.log.Warn("list of known vulnerabilities not refreshed", "error", err)
		r.ListNote = "A newer list could not be downloaded: " + err.Error()
		return have, r, nil
	}
	if have != "" {
		e.dropVolume(ctx, have)
	}
	r.ListBuiltAt = freshBuilt
	return fresh, r, nil
}

// currentList is the newest whole list on the machine; every other is removed, one a killed fetch left half made included.
func (e *ShellExecutor) currentList(ctx context.Context) (volume string, built time.Time, err error) {
	said, err := e.scanSaid(ctx, "volume", "ls", "--quiet", "--filter", "label="+scanLabel)
	if err != nil {
		return "", built, err
	}
	names := slices.DeleteFunc(strings.Fields(said), func(n string) bool { return !strings.HasPrefix(n, scanListPrefix) })
	slices.SortFunc(names, func(a, b string) int { return listFetched(b).Compare(listFetched(a)) })
	for _, name := range names {
		if volume != "" {
			e.dropVolume(ctx, name)
			continue
		}
		at, err := e.listBuilt(ctx, name)
		if ctx.Err() != nil {
			return "", built, fmt.Errorf("cancelled: %w", ctx.Err())
		}
		if err != nil {
			e.dropVolume(ctx, name)
			continue
		}
		volume, built = name, at
	}
	return volume, built, nil
}

func listFetched(volume string) time.Time {
	at, err := strconv.ParseInt(strings.TrimPrefix(volume, scanListPrefix), 10, 64)
	if err != nil {
		return time.Time{}
	}
	return time.Unix(at, 0)
}

// listBuilt is when the list in volume was made, and an error for one that is not whole.
func (e *ShellExecutor) listBuilt(ctx context.Context, volume string) (time.Time, error) {
	args := append([]string{"run", "--name", e.scanContainer(), "--rm"}, scannerArgs("none", volume, true)...)
	said, err := e.scanSaid(ctx, append(args, scannerImage, "db", "status", "-o", "json")...)
	if err != nil {
		return time.Time{}, err
	}
	var st struct {
		Built time.Time `json:"built"`
		Valid bool      `json:"valid"`
	}
	if err := json.Unmarshal([]byte(said), &st); err != nil {
		return time.Time{}, fmt.Errorf("read the list's state: %w", err)
	}
	if !st.Valid {
		return time.Time{}, errors.New("the list is not whole")
	}
	return st.Built, nil
}

// fetchList downloads the list into a volume of its own, the one container of a scan that has a network and no image. Its
// volume goes again when that fails.
func (e *ShellExecutor) fetchList(ctx context.Context) (volume string, built time.Time, err error) {
	ctx, done, err := e.holdDisk(ctx, "downloading the list", scanListDisk-scanSpareDisk)
	if err != nil {
		return "", built, err
	}
	defer done()
	fresh := scanListPrefix + strconv.FormatInt(e.scans.now().Unix(), 10)
	defer func() {
		if err != nil {
			err = whyEnded(ctx, err)
			e.dropScanContainers(ctx)
			e.dropVolume(ctx, fresh)
		}
	}()
	if err := e.scanDocker(ctx, "volume", "create", "--label", scanLabel+"=list", fresh); err != nil {
		return "", built, err
	}
	args := append([]string{"run", "--name", e.scanContainer(), "--rm"}, scannerArgs("bridge", fresh, false)...)
	if err := e.scanDocker(ctx, append(args, "-e", "TMPDIR=/list", scannerImage, "db", "update")...); err != nil {
		return "", built, err
	}
	built, err = e.listBuilt(ctx, fresh)
	return fresh, built, err
}

// scanContainer is a name of its own for each run, since the one before may still be on its way out.
func (e *ShellExecutor) scanContainer() string {
	return scanName + "-" + strconv.FormatInt(e.scans.now().UnixNano(), 36)
}

// scannerArgs is how the scanner is held on every run: no right it does not need, a bounded share of the machine, and first to
// go when the machine runs out of memory. Its answer is not kept in Docker's logs, which would be one more copy on the disk.
func scannerArgs(network, list string, listReadOnly bool) []string {
	mount := list + ":/list"
	if listReadOnly {
		mount += ":ro"
	}
	memory := strconv.Itoa(scanMemory)
	return []string{
		"--label", scanLabel + "=container", "--network", network, "--read-only", "--cap-drop", "ALL", "--security-opt", "no-new-privileges",
		"--pids-limit", "256", "--memory", memory, "--memory-swap", memory, "--cpus", "1", "--cpu-shares", "128", "--oom-score-adj", "1000",
		"--log-driver", "none", "-v", mount, "-e", "GRYPE_DB_CACHE_DIR=/list", "-e", "GRYPE_DB_AUTO_UPDATE=false",
		"-e", "GRYPE_DB_VALIDATE_AGE=false", "-e", "GRYPE_CHECK_FOR_APP_UPDATE=false",
	}
}

// scanImage scans one image, whose copy lives in a volume that goes with the scan's container.
func (e *ShellExecutor) scanImage(ctx context.Context, list string, im scanTarget) (found []imagescan.Finding, distro string, err error) {
	ctx, cancel := context.WithTimeoutCause(ctx, scanImageLimit, fmt.Errorf("it took longer than %s", scanImageLimit))
	defer cancel()
	defer func() { err = whyEnded(ctx, err) }()
	said, err := e.scanSaid(ctx, "image", "inspect", "--format", "{{.Size}} {{.Os}}/{{.Architecture}}{{if .Variant}}/{{.Variant}}{{end}}", im.id)
	if err != nil {
		return nil, "", err
	}
	bytesUsed, platform, _ := strings.Cut(said, " ")
	size, err := strconv.ParseInt(bytesUsed, 10, 64)
	if err != nil {
		return nil, "", fmt.Errorf("read the image's size: %w", err)
	}
	if size > scanMaxImage {
		return nil, "", fmt.Errorf("it is %s, and images over %s are not scanned", gigabytes(size), gigabytes(scanMaxImage))
	}
	// The scanner unpacks its copy beside it: twice the size is where to start from, and holdDisk what holds it.
	held, done, err := e.holdDisk(ctx, "scanning it", 2*size)
	if err != nil {
		return nil, "", err
	}
	defer done()
	// Before done, which ends held for no reason of its own.
	defer func() { err = whyEnded(held, err) }()
	defer e.dropScanContainers(ctx)
	name := e.scanContainer()
	args := append([]string{"create", "--name", name, "--rm"}, scannerArgs("none", list, true)...)
	args = append(args, "-v", "/work", "-e", "TMPDIR=/work", scannerImage, "oci-dir:/work", "--by-cve", "-o", "json")
	if err := e.scanDocker(held, args...); err != nil {
		return nil, "", err
	}
	if err := e.copyImage(held, im.id, platform, name); err != nil {
		return nil, "", fmt.Errorf("copy the image: %w", err)
	}
	out := &cappedBuffer{limit: scanOutput}
	if err := e.scanPipe(held, nil, out, "start", "--attach", name); err != nil {
		return nil, "", scanFailure(err)
	}
	return readGrype(out.Bytes(), imagescan.Name(im.ref))
}

// whyEnded is what ended ctx, when something did, in place of the error that made of err.
func whyEnded(ctx context.Context, err error) error {
	if cause := context.Cause(ctx); err != nil && cause != nil {
		return cause
	}
	return err
}

// scanFailure words what stopped the scanner: 137 is the kernel ending it at its memory limit.
func scanFailure(err error) error {
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 137 {
		return fmt.Errorf("the scanner needed more than the %s of memory it may take", gigabytes(scanMemory))
	}
	return fmt.Errorf("the scanner failed: %w", err)
}

// copyImage hands the scan's container a copy of the image: a saved image is a tar of the layout the scanner reads, so it is
// unpacked as it comes and the machine never holds a second one.
func (e *ShellExecutor) copyImage(ctx context.Context, id, platform, container string) error {
	save := []string{"save", "--", id}
	major, _, err := e.dockerMajor(ctx)
	if err != nil {
		return err
	}
	if major >= savesPlatform && platform != "" {
		save = []string{"save", "--platform", platform, "--", id}
	}
	r, w := io.Pipe()
	saved := make(chan error, 1)
	logging.Go(e.log, "image copy", func() {
		err := errors.New("saving the image stopped")
		defer func() {
			w.CloseWithError(err)
			saved <- err
		}()
		err = e.scanPipe(ctx, nil, w, save...)
	})
	err = e.scanPipe(ctx, r, nil, "cp", "-", container+":/work")
	r.CloseWithError(io.ErrClosedPipe)
	return errors.Join(<-saved, err)
}

type cappedBuffer struct {
	bytes.Buffer
	limit int
}

func (b *cappedBuffer) Write(p []byte) (int, error) {
	if b.Len()+len(p) > b.limit {
		return 0, errScanTooBig
	}
	return b.Buffer.Write(p)
}

// grypeAnswer is the part of Grype's JSON a finding is made of.
type grypeAnswer struct {
	Matches []struct {
		Vulnerability struct {
			ID         string `json:"id"`
			DataSource string `json:"dataSource"`
			Severity   string `json:"severity"`
			Fix        struct {
				Versions []string `json:"versions"`
				State    string   `json:"state"`
			} `json:"fix"`
		} `json:"vulnerability"`
		Artifact struct {
			Name    string `json:"name"`
			Version string `json:"version"`
			Type    string `json:"type"`
		} `json:"artifact"`
	} `json:"matches"`
	Distro struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	} `json:"distro"`
}

// readGrype is Grype's answer as findings of image, one per vulnerability and package: an image can hold a package many times.
func readGrype(raw []byte, image string) (found []imagescan.Finding, distro string, err error) {
	var a grypeAnswer
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, "", fmt.Errorf("read the scanner's answer: %w", err)
	}
	at := map[imagescan.Key]int{}
	for _, m := range a.Matches {
		f := imagescan.Finding{
			Image: image, ID: m.Vulnerability.ID, Package: m.Artifact.Name, Kind: m.Artifact.Type, Installed: m.Artifact.Version,
			Severity: imagescan.Severity(strings.ToLower(m.Vulnerability.Severity)), URL: m.Vulnerability.DataSource,
		}
		if m.Vulnerability.Fix.State == "fixed" {
			f.Fixed = strings.Join(m.Vulnerability.Fix.Versions, ", ")
		}
		i, ok := at[f.Key()]
		if !ok {
			at[f.Key()] = len(found)
			found = append(found, f)
			continue
		}
		found[i].Installed = joined(found[i].Installed, f.Installed)
		found[i].Fixed = joined(found[i].Fixed, f.Fixed)
	}
	return found, strings.TrimSpace(a.Distro.Name + " " + a.Distro.Version), nil
}

// joined adds the versions of more that list does not have.
func joined(list, more string) string {
	have := strings.Split(list, ", ")
	for v := range strings.SplitSeq(more, ", ") {
		if v != "" && !slices.Contains(have, v) {
			have = append(have, v)
		}
	}
	return strings.TrimPrefix(strings.Join(have, ", "), ", ")
}

// dropScanContainers removes every container of a scan with the image copy in it, also when the scan was cancelled.
func (e *ShellExecutor) dropScanContainers(ctx context.Context) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), scanCleanup)
	defer cancel()
	said, err := e.scanSaid(ctx, "ps", "--all", "--quiet", "--filter", "label="+scanLabel)
	if err == nil && said != "" {
		err = e.scanDocker(ctx, append([]string{"rm", "--force", "--volumes"}, strings.Fields(said)...)...)
	}
	// One started with --rm may be on its way out already.
	if err != nil && !strings.Contains(err.Error(), "already in progress") && !strings.Contains(err.Error(), "No such container") {
		e.log.Warn("what a scan left is not all removed", "error", err)
	}
}

func (e *ShellExecutor) dropVolume(ctx context.Context, name string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), scanCleanup)
	defer cancel()
	if err := e.scanDocker(ctx, "volume", "rm", "--force", name); err != nil {
		e.log.Warn("volume of a scan not removed", "volume", name, "error", err)
	}
}

// FinishScan removes the container and image copy of a scan whose runner was killed. Call it before the runner takes jobs.
func (e *ShellExecutor) FinishScan(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, scanCleanup)
	defer cancel()
	free, err := e.takeScanTurn(ctx)
	if err != nil {
		e.log.Debug("no look for what a killed scan left", "error", err)
		return
	}
	defer free()
	e.dropScanContainers(ctx)
}

// ClearScanner implements Executor.ClearScanner.
func (e *ShellExecutor) ClearScanner(ctx context.Context) {
	free, err := e.takeScanTurn(ctx)
	if err != nil {
		e.log.Warn("the scanner is not removed", "error", err)
		return
	}
	defer free()
	e.dropScanContainers(ctx)
	said, err := e.scanSaid(ctx, "volume", "ls", "--quiet", "--filter", "label="+scanLabel)
	if err != nil {
		e.log.Warn("the scanner's list is not removed", "error", err)
		return
	}
	for _, name := range strings.Fields(said) {
		e.dropVolume(ctx, name)
	}
	_ = e.scanDocker(ctx, "rmi", "--", scannerImage) //nolint:errcheck // a machine that never scanned has none
}

// ---- runner side: the connection ----

// runningScan is the runner's one scan; done closes once nothing of it is left on the machine.
type runningScan struct {
	cancel context.CancelCauseFunc
	done   chan struct{}
}

// startScan scans in the background while the runner has nothing else to do; a deploy that comes stops it. A stopping runner
// waits until the scan has cleaned up.
func (c *Client) startScan(ctx context.Context, f Frame, answer func(Frame)) {
	work, cancel := context.WithCancelCause(ctx)
	run := &runningScan{cancel: cancel, done: make(chan struct{})}
	c.mu.Lock()
	if c.scan != nil || c.jobRunning() {
		c.mu.Unlock()
		cancel(nil)
		answer(Frame{Interrupted: true, Error: errScanYields.Error()})
		return
	}
	c.scan = run
	c.mu.Unlock()
	c.streams.Go(func() {
		defer func() {
			cancel(nil)
			c.mu.Lock()
			c.scan = nil
			c.mu.Unlock()
			close(run.done)
			c.applyDeferredUpdate()
		}()
		defer c.contained(f, func(msg string) { answer(Frame{Error: msg}) })
		limited, stop := context.WithTimeoutCause(work, scanLimit, errScanLimit)
		defer stop()
		answer(scanAnswer(limited, c.cfg.Executor, f.ScanContainers))
	})
}

// answerScan is the answer startScan gives the server.
func (c *Client) answerScan(ctx context.Context, conn *websocket.Conn, id string) func(Frame) {
	return func(a Frame) {
		a.Type, a.ID = FrameImageScanResult, id
		c.sendFrame(ctx, conn, a)
	}
}

// clearScanner stops the scan that runs and removes the scanner.
func (c *Client) clearScanner(ctx context.Context) {
	c.mu.Lock()
	scan := c.yieldScan()
	c.mu.Unlock()
	awaitJob(scan)
	c.cfg.Executor.ClearScanner(ctx)
}

func scanAnswer(ctx context.Context, e Executor, containers []string) Frame {
	report, err := e.ScanImages(ctx, containers)
	if err != nil {
		if cause := context.Cause(ctx); cause != nil {
			err = cause
		}
		return Frame{Error: imagescan.Text(err.Error()), Interrupted: errors.Is(err, errScanYields)}
	}
	packed, err := imagescan.Encode(report)
	if err != nil {
		return Frame{Error: err.Error()}
	}
	return Frame{ScanReport: packed}
}

// yieldScan stops the scan for work that must not share the machine with it, and answers what closes once it is gone; nil with
// none. Callers hold c.mu.
func (c *Client) yieldScan() chan struct{} {
	if c.scan == nil {
		return nil
	}
	c.scan.cancel(errScanYields)
	return c.scan.done
}

// ---- server side ----

// CanScanOn reports whether a runner connected on machine scans images.
func (h *Handler) CanScanOn(machine string) bool { return h.connThatScans(machine) != nil }

func (h *Handler) connThatScans(machine string) *runnerConn {
	c := h.connOnMachine(machine)
	if c == nil || c.version == "" || !version.Newer(c.version, lastWithoutImageScan) {
		return nil
	}
	return c
}

// ScanImages has the machine's runner scan the containers' images. interrupted is a scan that gave way to a deploy or lost its
// runner; any other failure says why in err.
func (h *Handler) ScanImages(ctx context.Context, machine string, containers []string) (r ScanReport, interrupted bool, err error) {
	c := h.connThatScans(machine)
	if c == nil || c.jobSnapshot() != nil {
		return ScanReport{}, true, nil
	}
	answer, err := h.ask(ctx, c, Frame{Type: FrameImageScan, ScanContainers: containers}, scanLimit+2*scanCleanup)
	if errors.Is(err, errRunnerGone) || ctx.Err() != nil {
		return ScanReport{}, true, nil
	}
	if err != nil {
		return ScanReport{}, false, fmt.Errorf("the runner did not answer: %w", err)
	}
	if answer.Error != "" {
		return ScanReport{}, answer.Interrupted, errors.New(imagescan.Text(answer.Error))
	}
	r, err = imagescan.Decode(answer.ScanReport)
	return r, false, err
}

// ClearScanners has every connected runner remove the scanner and its list from its machine.
func (h *Handler) ClearScanners(ctx context.Context) {
	h.mu.Lock()
	var conns []*runnerConn
	for _, c := range h.conns {
		if !c.personal && c.version != "" && version.Newer(c.version, lastWithoutImageScan) {
			conns = append(conns, c)
		}
	}
	h.mu.Unlock()
	for _, c := range conns {
		if err := h.sendFrame(ctx, c, Frame{Type: FrameImageScanClear}); err != nil {
			h.log.Warn("image_scan_clear send failed", "runner_id", c.id, "error", err)
		}
	}
}
