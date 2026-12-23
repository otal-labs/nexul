package runner

import (
	"bufio"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/osfile"
	"github.com/otal-labs/nexul/internal/platform/version"
)

const (
	// lastWithoutBuildOn is the newest release whose runner neither builds for another machine nor takes an image from one.
	lastWithoutBuildOn = lastWithout0124
	// imageBuildLimit bounds a build on another machine, its wait for the ones before it included: a healthy one can be slow, and
	// a person cancels sooner.
	imageBuildLimit = commandLimit
	// buildPrefix starts the compose project and the images of a build for another machine, so it never retags an image of a
	// stack that runs here.
	buildPrefix = "nexul-build-"
	buildDir    = "builds"
	// imageBuffer is how much of an image goes out in one message: gzip writes a few hundred bytes at a time.
	imageBuffer = 256 << 10
	// imageBeat is how often a stream with nothing to send says that it is still there, since a proxy cuts a silent one, and
	// imageStall how long docker save may give nothing. imageSilence is when a stream without even a beat is over.
	imageBeat    = 30 * time.Second
	imageStall   = 10 * time.Minute
	imageSilence = 3 * time.Minute
	// imagePickup is how long a built image waits for the server to ask for it.
	imagePickup = 2 * time.Minute
)

// ImageTag is an image that was built for another machine: Built names it for this build alone, on both machines, and As is
// what the stack starts it by.
type ImageTag struct {
	Built string `json:"built"`
	As    string `json:"as"`
}

// remoteBuild gets req's images built on another machine, at commit and for platform, and hands their bytes to load.
type remoteBuild func(ctx context.Context, commit, platform string, load func(images []ImageTag, r io.Reader) error) error

// pipeRunner runs a command on bytes: in is its input and out its output, either nil for none.
type pipeRunner func(ctx context.Context, in io.Reader, out io.Writer, name string, args ...string) error

func shellPipe(ctx context.Context, in io.Reader, out io.Writer, name string, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	var said strings.Builder
	cmd.Stdin, cmd.Stdout, cmd.Stderr = in, out, &said
	killTree(cmd)
	cmd.WaitDelay = commandStopWait
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("cancelled: %w", ctx.Err())
		}
		return fmt.Errorf("%s: %w: %s", cmdString(name, args), err, tailString(said.String(), maxLogLen))
	}
	return nil
}

// ---- the machine that builds ----

// BuildImages implements Executor.BuildImages: it checks req out in a folder of its own, builds its images and starts nothing.
func (e *ShellExecutor) BuildImages(ctx context.Context, req DeployRequestedEvent, platform string, send func(Frame)) (images []ImageTag, err error) {
	if !slugPattern.MatchString(req.StackID) || !slugPattern.MatchString(req.StackSlug) {
		return nil, errors.New("the build names no stack")
	}
	if own := e.platform(ctx); platform != "" && own != "" && own != platform {
		return nil, fmt.Errorf("it builds images for %s, and the machine the stack runs on needs %s", own, platform)
	}
	logs := newLogStream(req.ID, send)
	defer logs.close()
	e, req, _, err = e.withSecrets(ctx, req, send, logs)
	if err != nil {
		return nil, err
	}
	root := req.StackRoot
	if root == "" {
		root = e.stackRoot
	}
	if root == "" {
		return nil, errors.New("the runner has no stack root to build in")
	}
	dir, slug := filepath.Join(root, buildDir, req.StackID), req.StackSlug
	req.StackSlug = buildPrefix + req.StackID
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create the build's folder: %w", err)
	}
	held, err := osfile.Acquire(ctx, filepath.Join(dir, folderLock), "a build")
	if err != nil {
		return nil, fmt.Errorf("take the build's folder: %w", err)
	}
	defer func() { _ = held.Release() }() //nolint:errcheck // the lock goes with the process at the latest
	defer func() {
		if len(images) == 0 {
			e.unfinished.end(req.ID)
		}
	}()
	if req.Strategy == "compose" {
		return e.buildCompose(ctx, req, dir, slug, logs)
	}
	e.unfinished.begin(req.ID, buildNote{})
	images = []ImageTag{{Built: buildPrefix + req.StackID + ":" + req.ID, As: e.imageTag(DeployRequestedEvent{ID: req.ID, StackSlug: slug})}}
	if err := e.buildAll(ctx, req, filepath.Join(dir, "repo"), images, logs); err != nil {
		return nil, err
	}
	return images, nil
}

// buildCompose builds the services of slug's compose file that have a build.
func (e *ShellExecutor) buildCompose(ctx context.Context, req DeployRequestedEvent, dir, slug string, logs *logStream) ([]ImageTag, error) {
	checkout, note := filepath.Join(dir, "repo"), buildNote{}
	if len(req.Env) > 0 {
		// The values are the stack's, which does not live here.
		note = buildNote{Folder: dir, Env: filepath.Join(checkout, filepath.Dir(req.ComposePath), ".env")}
		defer func() { _ = os.Remove(note.Env) }() //nolint:errcheck // a build that failed before writing it left none
	}
	e.unfinished.begin(req.ID, note)
	if err := e.checkoutStep(req, checkout).run(ctx, logs.step(LogPhaseBuild, "clone "+req.Repo+"@"+req.Ref)); err != nil {
		return nil, err
	}
	if err := writeComposeEnv(checkout, req); err != nil {
		return nil, err
	}
	images, names, err := e.composeImages(ctx, req, checkout, slug)
	if err != nil || len(images) == 0 {
		return nil, err
	}
	override := filepath.Join(dir, "images.yaml")
	if err := os.WriteFile(override, []byte(names), 0o600); err != nil {
		return nil, fmt.Errorf("name the images: %w", err)
	}
	args := composeArgs(req, "-f", override, "build")
	if err := e.cmd(ctx, checkout, logs.step(LogPhaseBuild, cmdString("docker", args)), "docker", args...); err != nil {
		e.dropImages(ctx, images)
		return nil, err
	}
	return images, nil
}

// buildAll runs a Dockerfile build, and drops what it named when a step fails.
func (e *ShellExecutor) buildAll(ctx context.Context, req DeployRequestedEvent, checkout string, images []ImageTag, logs *logStream) error {
	steps, err := e.buildSteps(req, checkout, images[0].Built)
	if err != nil {
		return err
	}
	for _, st := range steps {
		if err := st.run(ctx, logs.step(LogPhaseBuild, st.label)); err != nil {
			e.dropImages(ctx, images)
			return err
		}
	}
	return nil
}

// composeImages names an image for each service of the compose file that has a build, by a name for this build alone, and
// writes the compose file that gives it: the names in the repository's own file may be those of a stack that runs here.
func (e *ShellExecutor) composeImages(ctx context.Context, req DeployRequestedEvent, checkout, slug string) (images []ImageTag, names string, err error) {
	out, err := e.outputIn(ctx, checkout, "docker", composeArgs(req, "config", "--format", "json")...)
	if err != nil {
		return nil, "", err
	}
	var cfg struct {
		Services map[string]struct {
			Image string `json:"image"`
			Build *struct {
				Tags []string `json:"tags"`
			} `json:"build"`
		} `json:"services"`
	}
	if err := json.Unmarshal([]byte(out), &cfg); err != nil {
		return nil, "", fmt.Errorf("read the compose file's services: %w", err)
	}
	var file strings.Builder
	file.WriteString("services:\n")
	for i, name := range slices.Sorted(maps.Keys(cfg.Services)) {
		svc := cfg.Services[name]
		if svc.Build == nil {
			continue
		}
		im := ImageTag{Built: fmt.Sprintf("%s-%d:%s", req.StackSlug, i, req.ID), As: svc.Image}
		if svc.Image == "" {
			im.As = slug + "-" + name
		}
		images = append(images, im)
		fmt.Fprintf(&file, "  %q:\n    image: %q\n", name, im.Built)
		if len(svc.Build.Tags) > 0 {
			file.WriteString("    build:\n      tags: !reset []\n")
		}
	}
	return images, file.String(), nil
}

// SaveImages implements Executor.SaveImages. The gzip is closed, and its end sent, only after all of it went out, so whoever
// reads it can tell a cut one.
func (e *ShellExecutor) SaveImages(ctx context.Context, images []ImageTag, w io.Writer) error {
	out, err := newImageWriter(w)
	if err != nil {
		return err
	}
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	defer out.beat(e.log, stop)()
	args := []string{"save", "--"}
	for _, im := range images {
		args = append(args, im.Built)
	}
	if err := e.pipe(ctx, nil, out, "docker", args...); err != nil {
		if errors.Is(context.Cause(ctx), errImageStalled) {
			return errImageStalled
		}
		return err
	}
	return out.finish()
}

var errImageStalled = errors.New("docker save gave nothing for too long")

// imageWriter packs an image into messages worth sending.
type imageWriter struct {
	mu   sync.Mutex
	gz   *gzip.Writer
	buf  *bufio.Writer
	last time.Time
}

func newImageWriter(w io.Writer) (*imageWriter, error) {
	buf := bufio.NewWriterSize(w, imageBuffer)
	gz, err := gzip.NewWriterLevel(buf, gzip.BestSpeed)
	return &imageWriter{gz: gz, buf: buf, last: time.Now()}, err
}

func (w *imageWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.last = time.Now()
	return w.gz.Write(p)
}

// beat sends what waits, or an empty block, every imageBeat until the func it answers is called, and stops a save that
// gives nothing for imageStall.
func (w *imageWriter) beat(log *slog.Logger, stop context.CancelCauseFunc) (end func()) {
	done := make(chan struct{})
	logging.Go(log, "image beat", func() {
		tick := time.NewTicker(imageBeat)
		defer tick.Stop()
		for {
			select {
			case <-done:
				return
			case now := <-tick.C:
				if err := w.flush(now); err != nil {
					stop(err)
					return
				}
			}
		}
	})
	return func() { close(done) }
}

func (w *imageWriter) flush(now time.Time) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if now.Sub(w.last) > imageStall {
		return errImageStalled
	}
	if err := w.gz.Flush(); err != nil {
		return err
	}
	return w.buf.Flush()
}

func (w *imageWriter) finish() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := w.gz.Close(); err != nil {
		return err
	}
	return w.buf.Flush()
}

// DropImages implements Executor.DropImages: it takes a build's own names off, however the build or the send ended. The layers
// stay in the build cache.
func (e *ShellExecutor) DropImages(ctx context.Context, images []ImageTag) {
	e.dropImages(ctx, images)
	for _, im := range images {
		_, deployID, _ := strings.Cut(im.Built, ":")
		e.unfinished.end(deployID)
	}
}

func (e *ShellExecutor) dropImages(ctx context.Context, images []ImageTag) {
	ctx, cancel := cleanupCtx(ctx)
	defer cancel()
	for _, im := range images {
		_ = e.cmd(ctx, "", discardLog, "docker", "rmi", "--", im.Built) //nolint:errcheck // a name that was never given is the normal answer after a failed build
	}
}

// platform is what this machine's Docker builds and runs, such as linux/amd64; "" when Docker does not say.
func (e *ShellExecutor) platform(ctx context.Context) string {
	out, err := e.output(ctx, "docker", "version", "--format", "{{.Server.Os}}/{{.Server.Arch}}")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

// ---- the machine that runs ----

// remoteStep has the images built on req.BuildOn and loads them here, in place of a build.
func (e *ShellExecutor) remoteStep(req DeployRequestedEvent, checkout string) buildStep {
	return buildStep{
		phase: LogPhaseBuild,
		label: "build on " + req.BuildOn,
		run: func(ctx context.Context, logf func(string)) error {
			if req.Strategy == "compose" {
				if err := writeComposeEnv(checkout, req); err != nil {
					return err
				}
			}
			commit := e.headCommit(ctx, checkout)
			if commit == "" {
				commit = req.Ref
			}
			return req.remote(ctx, commit, e.platform(ctx), func(images []ImageTag, r io.Reader) error {
				e.unfinished.begin(req.ID, buildNote{})
				defer e.unfinished.end(req.ID)
				return e.loadImages(ctx, req.BuildOn, images, r, logf)
			})
		},
	}
}

// loadImages reads images another machine built. Docker names none of them unless all of it arrived.
func (e *ShellExecutor) loadImages(ctx context.Context, from string, images []ImageTag, r io.Reader, logf func(string)) error {
	counted := &countingReader{r: r}
	gz, err := gzip.NewReader(counted)
	if err != nil {
		return cutShort(ctx, from, err)
	}
	if err := e.pipe(ctx, gz, nil, "docker", "load", "--quiet"); err != nil {
		return cutShort(ctx, from, err)
	}
	if _, err := io.Copy(io.Discard, gz); err != nil {
		return cutShort(ctx, from, err)
	}
	logf(fmt.Sprintf("%d MB of image arrived from %s\n", (counted.n+1<<20-1)>>20, from))
	defer e.dropImages(ctx, images)
	for _, im := range images {
		if err := e.cmd(ctx, "", discardLog, "docker", "tag", im.Built, im.As); err != nil {
			return err
		}
	}
	return nil
}

func cutShort(ctx context.Context, from string, err error) error {
	if ctx.Err() != nil {
		return fmt.Errorf("cancelled: %w", ctx.Err())
	}
	return fmt.Errorf("the image from %s did not arrive whole: %w", from, err)
}

type countingReader struct {
	r io.Reader
	n int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

// ---- the runner's connection ----

// handleImage takes the frames of a build on one machine for another, and of a scan; any other is one this runner does not expect.
func (c *Client) handleImage(ctx context.Context, conn *websocket.Conn, f Frame) {
	switch f.Type {
	case FrameImageBuild:
		c.startImageBuild(ctx, conn, f)
	case FrameBuildPlan:
		c.startBuildPlan(ctx, conn, f)
	case FrameImageCancel:
		c.mu.Lock()
		cancel := c.imageBuilds[f.DeployID]
		c.mu.Unlock()
		if cancel != nil {
			cancel()
		}
	case FrameImageSend:
		c.mu.Lock()
		w := c.imageSends[f.DeployID]
		delete(c.imageSends, f.DeployID)
		c.mu.Unlock()
		if w != nil {
			w <- f
		}
	case FrameImageLoad:
		c.mu.Lock()
		w := c.imageWaits[f.DeployID]
		delete(c.imageWaits, f.DeployID)
		c.mu.Unlock()
		if w != nil {
			w <- f
		}
	case FrameImageScan:
		c.startScan(ctx, f, c.answerScan(ctx, conn, f.ID))
	case FrameImageScanClear:
		c.streams.Go(func() {
			defer c.contained(f, nil)
			c.clearScanner(ctx)
		})
	default:
		c.log.Warn("unexpected server frame", "runner", c.cfg.Name, "type", f.Type)
	}
}

// startImageBuild builds for another machine in the background, beside whatever the runner deploys itself, and sends the images
// once the server asks for them. An update waits for it, and the images' names go with it, however it ends.
func (c *Client) startImageBuild(ctx context.Context, conn *websocket.Conn, f Frame) {
	answer := func(images []ImageTag, err error) {
		a := Frame{Type: FrameImageBuilt, ID: f.ID, Images: images}
		if err != nil {
			c.log.Warn("build for another machine failed", "deploy_id", f.DeployID, "error", err)
			a.Error = err.Error()
		}
		c.sendFrame(ctx, conn, a)
	}
	ctx, cancel := context.WithCancel(ctx)
	send := make(chan Frame, 1)
	c.mu.Lock()
	c.imageBuilds[f.DeployID], c.imageSends[f.DeployID] = cancel, send
	scan := c.yieldScan()
	c.mu.Unlock()
	c.work("runner image build", make(chan struct{}), func() {
		defer func() {
			cancel()
			c.mu.Lock()
			delete(c.imageBuilds, f.DeployID)
			delete(c.imageSends, f.DeployID)
			c.mu.Unlock()
		}()
		defer c.contained(f, func(msg string) { answer(nil, errors.New(msg)) })
		awaitJob(scan)
		images, err := c.buildImages(ctx, conn, f)
		if len(images) > 0 {
			defer c.cfg.Executor.DropImages(ctx, images)
		}
		if ctx.Err() != nil {
			return // nobody waits for it, or the connection is going, which says more than its error would
		}
		answer(images, err)
		if err != nil || len(images) == 0 {
			return
		}
		pickup := time.NewTimer(imagePickup)
		defer pickup.Stop()
		select {
		case ask := <-send:
			c.sendImages(ctx, ask.ID, images)
		case <-pickup.C:
			c.log.Warn("nobody asked for the images", "deploy_id", f.DeployID)
		case <-ctx.Done():
		}
	})
}

// buildImages builds one request at a time: a second one waits, as a second deploy would.
func (c *Client) buildImages(ctx context.Context, conn *websocket.Conn, f Frame) ([]ImageTag, error) {
	send := func(fr Frame) { c.sendFrame(ctx, conn, fr) }
	select {
	case c.imageTurn <- struct{}{}:
	default:
		send(Frame{Type: FrameDeployLog, ID: f.DeployID, Phase: LogPhaseBuild, Log: "waiting for the build before it\n", TS: time.Now().UnixMilli()})
		select {
		case c.imageTurn <- struct{}{}:
		case <-ctx.Done():
			return nil, fmt.Errorf("cancelled: %w", ctx.Err())
		}
	}
	defer func() { <-c.imageTurn }()
	return c.cfg.Executor.BuildImages(ctx, DeployRequestedEvent{
		ID: f.DeployID, Kind: RequestBuild, Repo: f.Repo, Ref: f.Ref, Service: f.Service, Env: f.Env, Strategy: f.Strategy, GitToken: f.GitToken,
		GitURL: f.GitURL, GitCACert: f.GitCACert,
		Dockerfile: f.Dockerfile, Railpack: f.Railpack, ComposePath: f.ComposePath, StackSlug: f.StackSlug, StackRoot: f.StackRoot, StackID: f.StackID,
	}, f.Platform, send)
}

func (c *Client) sendImages(ctx context.Context, streamID string, images []ImageTag) {
	ws, err := c.dialStream(ctx, streamID)
	if err != nil {
		c.log.Warn("image stream dial failed", "stream", streamID, "error", err)
		return
	}
	defer func() { _ = ws.CloseNow() }() //nolint:errcheck // closed below when all of it went out
	stream := websocket.NetConn(ctx, ws, websocket.MessageBinary)
	if err := c.cfg.Executor.SaveImages(ctx, images, stream); err != nil {
		c.log.Warn("image not sent", "stream", streamID, "error", err)
		return
	}
	_ = stream.Close() //nolint:errcheck // the reader tells a whole image by its own end
}

// dialStream opens stream id to the server.
func (c *Client) dialStream(ctx context.Context, id string) (*websocket.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, c.cfg.ConnectTimeout)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, c.cfg.StreamURL+"/"+url.PathEscape(id), &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": {"Bearer " + c.cfg.Credential}},
	})
	return ws, err
}

// buildElsewhere asks the server to have deployID's images built on its build machine, and reads them from the stream it names.
func (c *Client) buildElsewhere(conn *websocket.Conn, deployID string) remoteBuild {
	return func(ctx context.Context, commit, platform string, load func([]ImageTag, io.Reader) error) error {
		w := make(chan Frame, 1)
		c.mu.Lock()
		c.imageWaits[deployID] = w
		c.mu.Unlock()
		defer func() {
			c.mu.Lock()
			delete(c.imageWaits, deployID)
			c.mu.Unlock()
		}()
		c.sendFrame(ctx, conn, Frame{Type: FrameImageRequest, ID: deployID, Ref: commit, Platform: platform})
		var f Frame
		select {
		case <-ctx.Done():
			return fmt.Errorf("cancelled: %w", ctx.Err())
		case f = <-w:
		}
		if f.Error != "" {
			return errors.New(f.Error)
		}
		if len(f.Images) == 0 {
			return nil
		}
		ws, err := c.dialStream(ctx, f.ID)
		if err != nil {
			return fmt.Errorf("open the image's stream: %w", err)
		}
		defer func() { _ = ws.CloseNow() }() //nolint:errcheck // the image is in or it failed
		return load(f.Images, websocket.NetConn(ctx, ws, websocket.MessageBinary))
	}
}

// ---- the server ----

// takesBuildOn reports whether a runner of version v builds for other machines and takes what they built.
func takesBuildOn(v string) bool { return v != "" && version.Newer(v, lastWithoutBuildOn) }

// startRelay answers the runner that has a deploy to build elsewhere. It ends with the deploy, however that ends, and the
// build on the other machine with it.
func (h *Handler) startRelay(c *runnerConn, f Frame) {
	job := c.jobSnapshot()
	if job == nil || job.ID != f.ID || job.BuildOn == "" {
		h.log.Warn("image_request for a deploy that is not the runner's", "runner_id", c.id, "deploy_id", f.ID)
		return
	}
	ctx, cancel := context.WithCancel(c.ctx)
	if !c.setRelay(job.ID, cancel) {
		cancel()
		return
	}
	logging.Go(h.log, "image relay", func() {
		defer cancel()
		err := h.relayImages(ctx, c, *job, f)
		if err == nil || ctx.Err() != nil {
			return
		}
		h.log.Warn("build on another machine failed", "deploy_id", job.ID, "machine", job.BuildOn, "error", err)
		msg := fmt.Sprintf("build on %s: %s", job.BuildOn, strings.TrimPrefix(err.Error(), apperrs.ErrFatal.Error()+": "))
		if err := h.sendFrame(ctx, c, Frame{Type: FrameImageLoad, DeployID: job.ID, Error: msg}); err != nil {
			h.log.Warn("image_load send failed", "deploy_id", job.ID, "error", err)
		}
	})
}

// relayImages has job's images built on its build machine and copies them to the runner that asked, as they come.
func (h *Handler) relayImages(ctx context.Context, to *runnerConn, job DeployRequestedEvent, asked Frame) error {
	// The build machine is asked for this deploy's source and nothing else a runner may name.
	if asked.Ref != job.Ref && !commitID.MatchString(asked.Ref) {
		return errors.New("the runner asked for something that is no commit")
	}
	b, err := h.builderOn(job)
	if err != nil {
		return err
	}
	env, err := h.resolveEnv(ctx, job)
	if err != nil {
		return err
	}
	build := Frame{
		Type: FrameImageBuild, DeployID: job.ID, Repo: job.Repo, Ref: asked.Ref, Platform: asked.Platform, Service: job.Service, Env: env,
		Strategy: job.Strategy, Dockerfile: job.Dockerfile, Railpack: job.Railpack, ComposePath: job.ComposePath, StackSlug: job.StackSlug, StackID: job.StackID,
		StackRoot: h.stackRootFor(ctx, job.BuildOn),
	}
	if h.cfg.GitTokens != nil {
		if err := h.addClone(ctx, &build, b.version); err != nil {
			return err
		}
	}
	bctx, gone := context.WithCancelCause(ctx)
	defer gone(nil)
	defer context.AfterFunc(b.ctx, func() {
		defer logging.Recover(h.log, "image relay")
		gone(errRunnerGone)
	})()
	// Until the images are on their way, the build machine is told when nobody wants them any more.
	sending := false
	defer func() {
		if !sending {
			h.stopBuild(b, job.ID)
		}
	}()
	built, err := h.ask(bctx, b, build, imageBuildLimit)
	if err != nil {
		if errors.Is(err, errRunnerGone) || errors.Is(context.Cause(bctx), errRunnerGone) {
			return errRunnerGone
		}
		return err
	}
	if built.Error != "" {
		return errors.New(built.Error)
	}
	if len(built.Images) == 0 {
		return h.sendFrame(ctx, to, Frame{Type: FrameImageLoad, DeployID: job.ID})
	}
	from, err := h.openStream(bctx, b, Frame{Type: FrameImageSend, DeployID: job.ID})
	if err != nil {
		return fmt.Errorf("send the image: %w", err)
	}
	defer func() { _ = from.Close() }() //nolint:errcheck // the image is over or it failed
	into, err := h.openStream(bctx, to, Frame{Type: FrameImageLoad, DeployID: job.ID, Images: built.Images})
	if err != nil {
		return fmt.Errorf("hand the image over: %w", err)
	}
	defer func() { _ = into.Close() }() //nolint:errcheck // its reader tells a cut image from a whole one
	// Either end going away has to end a copy that waits on the other.
	defer context.AfterFunc(bctx, func() {
		defer logging.Recover(h.log, "image relay")
		_, _ = from.Close(), into.Close() //nolint:errcheck // the copy reports it
	})()
	sending = true
	quiet := time.AfterFunc(imageSilence, func() {
		defer logging.Recover(h.log, "image relay")
		gone(errors.New("the build machine went silent"))
	})
	defer quiet.Stop()
	_, _ = io.Copy(into, &heardReader{r: from, quiet: quiet}) //nolint:errcheck // the runner that loads it finds it cut and says so
	return nil
}

// heardReader ends a stream whose reads wait for longer than imageSilence; how long what was read takes to write is no silence.
type heardReader struct {
	r     io.Reader
	quiet *time.Timer
}

func (h *heardReader) Read(p []byte) (int, error) {
	h.quiet.Reset(imageSilence)
	defer h.quiet.Stop()
	return h.r.Read(p)
}

// builderOn is a runner on job's build machine that can build for another machine and read what the stack's variables name, or
// why none can.
func (h *Handler) builderOn(job DeployRequestedEvent) (*runnerConn, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	why := errors.New("no runner on it is connected")
	for _, c := range h.conns {
		if c.personal || c.machine != job.BuildOn {
			continue
		}
		if !takesBuildOn(c.version) {
			why = errors.New("its runner is too old to build for another machine; it updates itself, then deploy again")
			continue
		}
		if job.Railpack != nil && !takesRailpack(c.version) {
			why = errRailpackTooOld
			continue
		}
		if c.reads(job.SecretManagers) {
			return c, nil
		}
		why = errors.New("its runner cannot read the secrets manager the stack's variables are in")
	}
	return nil, why
}

// stopBuild tells a build machine nobody waits for the deploy's images any more.
func (h *Handler) stopBuild(b *runnerConn, deployID string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(b.ctx), 10*time.Second)
	defer cancel()
	if err := h.sendFrame(ctx, b, Frame{Type: FrameImageCancel, DeployID: deployID}); err != nil {
		h.log.Warn("image_cancel send failed", "deploy_id", deployID, "error", err)
	}
}
