package runner

import (
	"archive/tar"
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/coder/websocket"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/version"
)

const (
	// railpackVersion and railpackImage move together, one pair for each release of Nexul. The image holds the program and
	// BuildKit's side of it, and Docker refuses one whose content is not what the checksum says (ADR 0540).
	railpackVersion = "0.46.1"
	railpackImage   = "ghcr.io/railwayapp/railpack-frontend@sha256:b496b103f716c43992c61bb525411f505942136811c336b30329421a038a59ef"
	// railpackPlanLimit bounds planning in a build, and railpackLookLimit a plan a person waits for on a page: a proxy cuts a
	// request that says nothing for a hundred seconds.
	railpackPlanLimit = 5 * time.Minute
	railpackLookLimit = 80 * time.Second
	// railpackEngine is the oldest Docker whose own BuildKit was tried with it.
	railpackEngine = 23
	// railpackOffline is the exit code Railpack keeps for a download that failed.
	railpackOffline = "75"
	// maxRailpackFile bounds what is read of a file Railpack wrote about a stranger's repository, and the other three what of it
	// goes into a log or a frame.
	maxRailpackFile    = 8 << 20
	maxRailpackLog     = 64 << 10
	maxRailpackProblem = 4000
	maxRailpackCommand = 2000
	// minMaskedValue keeps a value like "1" from blanking every 1 in the log.
	minMaskedValue = 4

	builtWithDockerfile = "dockerfile"
)

// railpackPlanFile plans in a build step of its own: Railpack downloads a second program without a checksum and runs it on the
// repository, so neither gets to run on the machine itself.
const railpackPlanFile = `FROM ` + railpackImage + `
COPY . /app
ARG LANGUAGE BUILD_CMD START_CMD NAMES STRICT
RUN mkdir -p /out && set -f && set -- && \
  for n in $NAMES; do set -- "$@" --env "$n=set"; done; \
  [ -z "$BUILD_CMD" ] || set -- "$@" --build-cmd="$BUILD_CMD"; \
  [ -z "$START_CMD" ] || set -- "$@" --start-cmd="$START_CMD"; \
  [ -z "$STRICT" ] || set -- "$@" --error-missing-start; \
  if [ -n "$LANGUAGE" ]; then printf '{"provider":"%s"}' "$LANGUAGE" > /app/.nexul-railpack.json; set -- "$@" --config-file=.nexul-railpack.json; fi; \
  /railpack prepare /app "$@" --plan-out /out/plan.json --info-out /out/info.json > /out/log 2>&1; echo $? > /out/exit
FROM scratch
COPY --from=0 /out /
`

var errRailpackTooOld = errors.New("its runner is too old to build without a Dockerfile; it updates itself, then deploy again")

func takesRailpack(v string) bool { return v != "" && version.Newer(v, lastWithout0125) }

// RailpackBuild is how a stack builds a repository without a Dockerfile; an empty command or language is Railpack's to find.
type RailpackBuild struct {
	Language     string `json:"language,omitempty"`
	BuildCommand string `json:"build_command,omitempty"`
	StartCommand string `json:"start_command,omitempty"`
	Port         int    `json:"port"`
	// Variables names the stack's variables the build may read.
	Variables []string `json:"variables,omitempty"`
}

// RailpackPlan is what Railpack makes of a repository. Problem says in words why it cannot be built as it is.
type RailpackPlan struct {
	Version      string `json:"version"`
	Language     string `json:"language,omitempty"`
	BuildCommand string `json:"build_command,omitempty"`
	StartCommand string `json:"start_command,omitempty"`
	Problem      string `json:"problem,omitempty"`
}

// ---- which way a checkout is built ----

func hasFile(dir string, names ...string) string {
	for _, name := range names {
		if info, err := os.Stat(filepath.Join(dir, name)); err == nil && !info.IsDir() {
			return name
		}
	}
	return ""
}

// builderOf is a deploy_result's BuiltWith; empty for a stack that never builds with Railpack.
func builderOf(req DeployRequestedEvent, checkout string) string {
	if req.Railpack == nil {
		return ""
	}
	if hasFile(checkout, "Dockerfile") != "" {
		return builtWithDockerfile
	}
	return "railpack " + railpackVersion
}

// refuseCompose ends a deploy whose commit has a compose file, before anything that runs is touched: a compose file goes
// before Railpack, but its containers have other names, so only a person turns one container into a compose stack.
func refuseCompose(st buildStep, checkout string) buildStep {
	run := st.run
	st.run = func(ctx context.Context, logf func(string)) error {
		if err := run(ctx, logf); err != nil {
			return err
		}
		name := hasFile(checkout, "compose.yaml", "compose.yml", "docker-compose.yaml", "docker-compose.yml")
		if name == "" {
			return nil
		}
		return fmt.Errorf("the repository has a compose file now, %s, and one is used before building without a Dockerfile. "+
			"What runs is untouched. Make a new stack from the compose file, or, if it is only for development, move it into a folder and deploy again", name)
	}
	return st
}

// withPort tells the app the port to listen on, unless the stack sets PORT itself.
func withPort(req DeployRequestedEvent) DeployRequestedEvent {
	if req.Railpack == nil {
		return req
	}
	if _, own := req.Env["PORT"]; own {
		return req
	}
	env := maps.Clone(req.Env)
	if env == nil {
		env = map[string]string{}
	}
	env["PORT"] = strconv.Itoa(req.Railpack.Port)
	req.Env = env
	return req
}

// ---- building ----

func (e *ShellExecutor) railpackStep(req DeployRequestedEvent, checkout, tag string) buildStep {
	return buildStep{
		phase: LogPhaseBuild,
		label: "build without a Dockerfile",
		run: func(ctx context.Context, logf func(string)) error {
			if hasFile(checkout, "Dockerfile") != "" {
				logf("The repository has a Dockerfile, so that builds it and Railpack is not used.\n")
				req.Dockerfile = "Dockerfile"
				return e.buildDockerfile(ctx, req, checkout, tag, logf)
			}
			return e.buildRailpack(ctx, req, checkout, tag, logf)
		},
	}
}

func (e *ShellExecutor) buildRailpack(ctx context.Context, req DeployRequestedEvent, checkout, tag string, logf func(string)) error {
	for _, name := range req.Railpack.Variables {
		if _, ok := req.Env[name]; !ok {
			return fmt.Errorf("the build is to read %s, and the stack has no variable of that name", name)
		}
	}
	if err := e.railpackReady(ctx, logf); err != nil {
		return err
	}
	// Beside the checkout, not in the temp folder, and made anew each time, so a killed runner leaves one copy at most.
	dir := filepath.Join(filepath.Dir(checkout), "railpack")
	if err := os.RemoveAll(dir); err != nil {
		return fmt.Errorf("clear the last build's folder: %w", err)
	}
	defer func() { _ = os.RemoveAll(dir) }() //nolint:errcheck // the next build clears it
	src := filepath.Join(dir, "src")
	if err := os.MkdirAll(src, 0o700); err != nil {
		return fmt.Errorf("create the build's folder: %w", err)
	}
	// Only the commit's own files: Railpack copies all it is given into the image, and a checkout may hold a .env of the stack.
	if err := e.cmd(ctx, checkout, logf, "git", "checkout-index", "--all", "--force", "--prefix="+src+string(filepath.Separator)); err != nil {
		return err
	}
	out, err := e.railpackPlan(ctx, *req.Railpack, dir, src, true, logf)
	if err != nil {
		return err
	}
	logf(out.log)
	if out.plan.Problem != "" {
		return errors.New(out.plan.Problem)
	}
	if err := out.keeps(*req.Railpack); err != nil {
		return err
	}
	if req.StackID == "" {
		return e.railpackImage(ctx, req, dir, src, tag, out, logf)
	}
	plain := buildPrefix + "plain-" + req.StackID + ":" + req.ID
	if !strings.HasPrefix(tag, buildPrefix) {
		// A build for another machine is noted already, until its image is sent.
		e.unfinished.begin(req.ID, buildNote{})
		defer e.unfinished.end(req.ID)
	}
	defer e.dropImages(ctx, []ImageTag{{Built: plain}})
	if err := e.railpackImage(ctx, req, dir, src, plain, out, logf); err != nil {
		return err
	}
	return e.labelImage(ctx, req.StackID, dir, plain, tag, logf)
}

// labelImage names plain tag, with the label that says whose it is: BuildKit's side of Railpack ignores labels, and without one
// another instance on this Docker with a stack of the same name could take the image for its own old one (ADR 0575).
func (e *ShellExecutor) labelImage(ctx context.Context, stackID, dir, plain, tag string, logf func(string)) error {
	file, empty := filepath.Join(dir, "label"), filepath.Join(dir, "empty")
	if err := errors.Join(os.WriteFile(file, []byte("FROM "+plain+"\n"), 0o600), os.Mkdir(empty, 0o700)); err != nil {
		return fmt.Errorf("label the image: %w", err)
	}
	return e.cmd(ctx, "", logf, "docker", "build", "-f", file, "--label", builtForLabel+"="+stackID, "-t", tag, empty)
}

// railpackImage has BuildKit carry out a plan. A variable's value reaches the commands as a secret mount: it is in no layer, no
// argument and no file of this machine, and whatever a command prints of it is masked.
func (e *ShellExecutor) railpackImage(ctx context.Context, req DeployRequestedEvent, dir, src, tag string, out railpackOut, logf func(string)) error {
	secrets, err := out.secrets(req.Env)
	if err != nil {
		return err
	}
	caches, err := e.mark("build caches\n" + cmp.Or(req.StackID, req.StackSlug))
	if err != nil {
		return err
	}
	file := filepath.Join(dir, "plan.json")
	raw, err := copiedPlan(out.raw)
	if err != nil {
		return err
	}
	if err := os.WriteFile(file, raw, 0o600); err != nil {
		return fmt.Errorf("write the build plan: %w", err)
	}
	args := []string{"buildx", "build", "--progress", "plain", "--provenance=false", "--load", "-f", file,
		"--build-arg", "BUILDKIT_SYNTAX=" + railpackImage,
		// The caches a build writes to go by a name no other build on this machine can say: one could hand this a changed package.
		"--build-arg", "cache-key=" + caches}
	var env, values []string
	for i, name := range secrets {
		// Under a name of its own, since docker itself reads its environment, DOCKER_HOST for one.
		held := "NEXUL_BUILD_" + strconv.Itoa(i)
		args = append(args, "--secret", "id="+name+",env="+held)
		env = append(env, held+"="+req.Env[name])
		values = append(values, req.Env[name])
	}
	if len(secrets) > 0 {
		changed, err := e.secretsMark(secrets, req.Env)
		if err != nil {
			return err
		}
		args = append(args, "--build-arg", "secrets-hash="+changed)
	}
	args = append(args, "-t", tag, src)
	ctx = withMask(ctx, maskOf(slices.DeleteFunc(values, func(v string) bool { return len(v) < minMaskedValue })))
	mask := maskIn(ctx)
	err = e.cmd(context.WithValue(ctx, extraEnvKey{}, env), "", func(s string) { logf(mask(s)) }, "docker", args...)
	if err != nil && ctx.Err() == nil {
		return errors.New(mask(err.Error()))
	}
	return err
}

// mark is a keyed hash of text. Its key never leaves the runner: a mark is an argument others on the machine can read, and from a
// bare hash a short value could be guessed back.
func (e *ShellExecutor) mark(text string) (string, error) {
	if e.fingerprints != nil {
		return e.fingerprints.print(text)
	}
	h := hmac.New(sha256.New, railpackKey)
	_, _ = h.Write([]byte(text))
	return hex.EncodeToString(h.Sum(nil)), nil
}

// railpackKey stands in on a runner that keeps no key of its own.
var railpackKey = func() []byte {
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	return key
}()

// secretsMark changes when a value does, so that BuildKit runs the commands again.
func (e *ShellExecutor) secretsMark(names []string, env map[string]string) (string, error) {
	var text strings.Builder
	for _, name := range names {
		fmt.Fprintf(&text, "%q=%q\n", name, env[name])
	}
	return e.mark("build secrets\n" + text.String())
}

// railpackReady refuses in words where Docker cannot do this, and fetches Railpack the first time.
func (e *ShellExecutor) railpackReady(ctx context.Context, logf func(string)) error {
	const other = ", or add a Dockerfile to the repository"
	out, err := e.output(ctx, "docker", "version", "--format", "{{.Server.Version}} {{.Server.Os}}")
	if err != nil {
		return err
	}
	engine, system, _ := strings.Cut(out, " ")
	major, _, _ := strings.Cut(engine, ".")
	if n, err := strconv.Atoi(major); err != nil || n < railpackEngine {
		return fmt.Errorf("this machine has Docker %s, and building without a Dockerfile needs %d or newer. Update Docker%s", engine, railpackEngine, other)
	}
	if system != "linux" {
		return fmt.Errorf("this machine's Docker runs %s containers, and building without a Dockerfile makes Linux ones. Build it on a Linux machine%s", system, other)
	}
	if _, err := e.output(ctx, "docker", "buildx", "version"); err != nil {
		if ctx.Err() != nil {
			return err
		}
		return fmt.Errorf("this machine's Docker has no buildx, which building without a Dockerfile needs. Install its package there, docker-buildx-plugin from Docker or docker-buildx from Ubuntu and Debian%s", other)
	}
	if _, err := e.output(ctx, "docker", "image", "inspect", "--format", "{{.Id}}", railpackImage); err == nil {
		return nil
	}
	logf("fetching Railpack " + railpackVersion + ", the first time this machine needs it\n")
	if err := e.cmd(ctx, "", logf, "docker", "pull", "--quiet", railpackImage); err != nil {
		if ctx.Err() != nil {
			return err
		}
		return fmt.Errorf("fetch Railpack %s, which needs the internet and ghcr.io: %w", railpackVersion, err)
	}
	return nil
}

// ---- planning ----

// PlanBuild implements Executor.PlanBuild.
func (e *ShellExecutor) PlanBuild(ctx context.Context, req DeployRequestedEvent) (*RailpackPlan, error) {
	if err := e.railpackReady(ctx, discardLog); err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "nexul-plan-*")
	if err != nil {
		return nil, fmt.Errorf("create a folder to read the repository in: %w", err)
	}
	defer func() { _ = os.RemoveAll(dir) }() //nolint:errcheck // the system clears its temp folder
	src := filepath.Join(dir, "src")
	if err := e.cloneStep(req, src).run(ctx, discardLog); err != nil {
		return nil, err
	}
	if err := os.RemoveAll(filepath.Join(src, ".git")); err != nil {
		return nil, fmt.Errorf("leave git's own files out: %w", err)
	}
	var how RailpackBuild
	if req.Railpack != nil {
		how = *req.Railpack
	}
	out, err := e.railpackPlan(ctx, how, dir, src, false, discardLog)
	if err != nil {
		return nil, err
	}
	if out.plan.Problem == "" && out.plan.StartCommand == "" {
		out.plan.Problem = "Railpack found no command that starts the app. Without one the deploy stops."
	}
	return &out.plan, nil
}

// railpackOut is what planning wrote: the plan as Railpack's own file, as a person reads it, and what it printed.
type railpackOut struct {
	raw  []byte
	plan RailpackPlan
	log  string
}

// planFile is the part of Railpack's plan Nexul reads.
type planFile struct {
	Steps []struct {
		Name     string `json:"name"`
		Commands []struct {
			Cmd        string `json:"cmd"`
			CustomName string `json:"customName"`
		} `json:"commands"`
	} `json:"steps"`
	Deploy struct {
		StartCommand string `json:"startCommand"`
	} `json:"deploy"`
	Secrets []string `json:"secrets"`
}

// railpackPlan plans src with its Dockerfile and answer in dir. strict takes a missing start command for a problem.
func (e *ShellExecutor) railpackPlan(ctx context.Context, how RailpackBuild, dir, src string, strict bool, logf func(string)) (railpackOut, error) {
	if how.Language != "" && hasFile(src, "railpack.json") != "" {
		return railpackOut{}, errors.New("the repository has a railpack.json, so the language is set there, as its provider: clear it on the stack")
	}
	file, to := filepath.Join(dir, "Dockerfile"), filepath.Join(dir, "plan.tar")
	// An ignore file of its own, and empty, since Railpack reads the repository's itself.
	if err := errors.Join(os.WriteFile(file, []byte(railpackPlanFile), 0o600), os.WriteFile(file+".dockerignore", nil, 0o600)); err != nil {
		return railpackOut{}, fmt.Errorf("write the planning step: %w", err)
	}
	args := []string{"buildx", "build", "--progress", "plain", "--provenance=false",
		// Kept, a plan made while the network was down would answer every later one.
		"--no-cache",
		"-f", file, "--output", "type=tar,dest=" + to,
		"--build-arg", "LANGUAGE=" + how.Language, "--build-arg", "BUILD_CMD=" + how.BuildCommand,
		"--build-arg", "START_CMD=" + how.StartCommand, "--build-arg", "NAMES=" + strings.Join(how.Variables, " ")}
	if strict {
		args = append(args, "--build-arg", "STRICT=1")
	}
	ctx, cancel := context.WithTimeout(ctx, railpackPlanLimit)
	defer cancel()
	logf("reading the repository with Railpack " + railpackVersion + "\n")
	if err := e.cmd(ctx, "", discardLog, "docker", append(args, src)...); err != nil {
		return railpackOut{}, fmt.Errorf("read the repository with Railpack: %w", err)
	}
	return readRailpack(to, how)
}

// railpackFiles reads what a planning step handed back. Only plain files count, and none is written out: a tar can hold a device
// or a pipe, which a root runner would make on its own machine and then open.
func railpackFiles(archive string) (map[string][]byte, error) {
	f, err := os.Open(archive)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }() //nolint:errcheck // only read
	files := map[string][]byte{}
	for in := tar.NewReader(f); ; {
		h, err := in.Next()
		if errors.Is(err, io.EOF) {
			return files, nil
		}
		if err != nil {
			return nil, err
		}
		name := path.Clean(h.Name)
		if h.Typeflag != tar.TypeReg || !slices.Contains([]string{"plan.json", "info.json", "log", "exit"}, name) {
			continue
		}
		if files[name], err = io.ReadAll(io.LimitReader(in, maxRailpackFile)); err != nil {
			return nil, err
		}
	}
}

func readRailpack(archive string, how RailpackBuild) (railpackOut, error) {
	files, err := railpackFiles(archive)
	if err != nil {
		return railpackOut{}, fmt.Errorf("read Railpack's answer: %w", err)
	}
	out := railpackOut{raw: files["plan.json"], log: headString(string(files["log"]), maxRailpackLog), plan: RailpackPlan{Version: railpackVersion, Language: how.Language}}
	exit := strings.TrimSpace(string(files["exit"]))
	if exit == railpackOffline {
		return out, fmt.Errorf("Railpack could not download what it plans with; this machine needs the internet for it: %s", tailString(strings.TrimSpace(out.log), 500)) //nolint:staticcheck // a name
	}
	var info struct {
		DetectedProviders []string `json:"detectedProviders"`
		Logs              []struct {
			Level string `json:"level"`
			Msg   string `json:"msg"`
		} `json:"logs"`
	}
	if err := json.Unmarshal(files["info.json"], &info); err != nil {
		return out, fmt.Errorf("Railpack gave no answer (exit %s): %s", exit, tailString(strings.TrimSpace(out.log), 500)) //nolint:staticcheck // a name
	}
	if len(info.DetectedProviders) > 0 {
		out.plan.Language = headString(strings.ToLower(cmp.Or(how.Language, info.DetectedProviders[0])), 50)
	}
	if exit != "0" {
		var said []string
		for _, l := range info.Logs {
			if l.Level == "error" {
				said = append(said, l.Msg)
			}
		}
		out.plan.Problem = headString(cmp.Or(strings.TrimSpace(strings.Join(said, "\n")), "Railpack failed without saying why"), maxRailpackProblem)
		return out, nil
	}
	var plan planFile
	if err := json.Unmarshal(out.raw, &plan); err != nil {
		return out, fmt.Errorf("read Railpack's plan: %w", err)
	}
	out.plan.StartCommand = headString(plan.Deploy.StartCommand, maxRailpackCommand)
	out.plan.BuildCommand = headString(plan.buildCommand(), maxRailpackCommand)
	return out, nil
}

func (p planFile) buildCommand() string {
	var cmds []string
	for _, st := range p.Steps {
		if st.Name != "build" {
			continue
		}
		for _, c := range st.Commands {
			if c.Cmd != "" {
				cmds = append(cmds, cmp.Or(c.CustomName, c.Cmd))
			}
		}
	}
	return strings.Join(cmds, " && ")
}

// keeps refuses a plan that left out what the stack sets: a railpack.json in the repository goes before it, without a word.
func (o railpackOut) keeps(how RailpackBuild) error {
	const why = "the repository's railpack.json sets another %s command than the stack, and goes before it: change it there, or clear it on the stack"
	if how.StartCommand != "" && o.plan.StartCommand != how.StartCommand {
		return fmt.Errorf(why, "start")
	}
	if how.BuildCommand != "" && o.plan.BuildCommand != how.BuildCommand {
		return fmt.Errorf(why, "build")
	}
	return nil
}

var variableName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// secrets are the names the plan asks for, the stack's own list and what a railpack.json adds to it.
func (o railpackOut) secrets(env map[string]string) ([]string, error) {
	var plan planFile
	if err := json.Unmarshal(o.raw, &plan); err != nil {
		return nil, fmt.Errorf("read Railpack's plan: %w", err)
	}
	for _, name := range plan.Secrets {
		// It becomes part of an argument, where a comma would name a file of this machine.
		if _, ok := env[name]; !ok || !variableName.MatchString(name) {
			return nil, fmt.Errorf("the repository's railpack.json wants the variable %q for the build, and the stack has none of that name", name)
		}
	}
	return slices.Compact(slices.Sorted(slices.Values(plan.Secrets))), nil
}

// copiedPlan adds an input that copies nothing wherever Railpack would merge layers. It then copies them, which gives the same
// files; a merge is refused by every Docker that keeps its images the way it did before version 29.
func copiedPlan(raw []byte) ([]byte, error) {
	var plan map[string]any
	if err := json.Unmarshal(raw, &plan); err != nil {
		return nil, fmt.Errorf("read Railpack's plan: %w", err)
	}
	extend := func(holder any, atLeast int) {
		m, _ := holder.(map[string]any)
		if inputs, _ := m["inputs"].([]any); len(inputs) >= atLeast {
			m["inputs"] = append(inputs, map[string]any{"image": "scratch"})
		}
	}
	extend(plan["deploy"], 1)
	steps, _ := plan["steps"].([]any)
	for _, st := range steps {
		extend(st, 2)
	}
	return json.Marshal(plan)
}

// ---- the runner's connection ----

// startBuildPlan answers a build_plan in the background, one at a time.
func (c *Client) startBuildPlan(ctx context.Context, conn *websocket.Conn, f Frame) {
	c.work("runner build plan", make(chan struct{}), func() {
		defer c.contained(f, func(msg string) { c.sendFrame(ctx, conn, Frame{Type: FrameBuildPlanned, ID: f.ID, Error: msg}) })
		ctx, cancel := context.WithTimeout(ctx, railpackLookLimit)
		defer cancel()
		select {
		case c.planTurn <- struct{}{}:
			defer func() { <-c.planTurn }()
		case <-ctx.Done():
			c.sendFrame(context.WithoutCancel(ctx), conn, Frame{Type: FrameBuildPlanned, ID: f.ID, Error: "the runner is busy reading other repositories; try again"})
			return
		}
		plan, err := c.cfg.Executor.PlanBuild(ctx, DeployRequestedEvent{ID: f.ID, Repo: f.Repo, Ref: f.Ref, GitToken: f.GitToken, GitURL: f.GitURL, GitCACert: f.GitCACert, Railpack: f.Railpack})
		answer := Frame{Type: FrameBuildPlanned, ID: f.ID, BuildPlan: plan}
		if err != nil {
			c.log.Warn("build plan failed", "repo", f.Repo, "error", err)
			answer.Error = err.Error()
		}
		c.sendFrame(context.WithoutCancel(ctx), conn, answer)
	})
}

// ---- the server ----

// PlanBuild has machine's runner say how repo ("owner/name") at ref would be built without a Dockerfile.
func (h *Handler) PlanBuild(ctx context.Context, machine, repo, ref string, from CloneCredentials) (*RailpackPlan, error) {
	c := h.connOnMachine(machine)
	if c == nil {
		return nil, fmt.Errorf("%w: no runner on %s is connected to read the repository with", apperrs.ErrConflict, machine)
	}
	if !takesRailpack(c.version) {
		return nil, fmt.Errorf("%w: the machine %s: its runner is too old to build without a Dockerfile; it updates itself, then try again", apperrs.ErrConflict, machine)
	}
	f, err := h.ask(ctx, c, Frame{Type: FrameBuildPlan, Repo: repo, Ref: ref, GitToken: from.Token, GitURL: from.URL, GitCACert: from.CACert}, railpackLookLimit+10*time.Second)
	if err != nil {
		return nil, fmt.Errorf("read %s on %s: %w", repo, machine, err)
	}
	if f.Error != "" || f.BuildPlan == nil {
		return nil, fmt.Errorf("%w: %s", apperrs.ErrConflict, cmp.Or(f.Error, "the runner gave no plan"))
	}
	return f.BuildPlan, nil
}
