package runner

import (
	"archive/tar"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// railpackHost is a machine whose git writes a commit's files and whose Docker answers a planning step with Railpack's files.
type railpackHost struct {
	t *testing.T
	// repo is the commit's files; untracked is what else lies in the checkout.
	repo                 map[string]string
	engine               string
	noBuildx, noFrontend bool
	pullErr              error
	exit, info, plan     string
	planType             byte
	planSays             string
	// onBuild runs in place of the build.
	onBuild        func(ctx context.Context, logf func(string)) error
	buildSays      string
	buildErr       error
	calls          []string
	planned, built []string
	builtEnv       []string
	source         []string
	planJSON       map[string]any
	exec           *ShellExecutor
	log            strings.Builder
	frames         []Frame
}

const nodePlan = `{"deploy":{"base":{"step":"runtime"},"inputs":[{"step":"build","include":["."]}],"startCommand":"npm run start"},
"secrets":[],"steps":[{"name":"build","inputs":[{"step":"install"},{"local":true,"include":["."]}],"commands":[{"src":".","dest":"."},{"cmd":"npm run build"}]},
{"name":"runtime","inputs":[{"image":"debian"}]}]}`

func newRailpackHost(t *testing.T) *railpackHost {
	h := &railpackHost{t: t, engine: "29.1.3 linux", exit: "0", info: `{"detectedProviders":["Node"],"success":true}`, plan: nodePlan, repo: map[string]string{"package.json": "{}"}}
	h.exec = NewShellExecutor(h.run, ExecutorConfig{StackRoot: t.TempDir()}, testLogger())
	return h
}

func (h *railpackHost) write(dir string, files map[string]string) {
	for name, content := range files {
		require.NoError(h.t, os.MkdirAll(dir, 0o700))
		require.NoError(h.t, os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600))
	}
}

func argAfter(args []string, flag string) string {
	if i := slices.Index(args, flag); i >= 0 && i+1 < len(args) {
		return args[i+1]
	}
	return ""
}

// answer writes the tar a planning step hands back.
func (h *railpackHost) answer(archive string) {
	f, err := os.Create(archive)
	require.NoError(h.t, err)
	out := tar.NewWriter(f)
	for name, content := range map[string]string{"exit": h.exit + "\n", "info.json": h.info, "log": cmp.Or(h.planSays, "Railpack plan\n"), "plan.json": h.plan} {
		head := &tar.Header{Name: name, Mode: 0o600, Size: int64(len(content))}
		if name == "plan.json" && h.planType != 0 {
			head, content = &tar.Header{Name: name, Typeflag: h.planType, Linkname: "/etc/passwd", Devmajor: 8}, ""
		}
		require.NoError(h.t, out.WriteHeader(head))
		_, err := out.Write([]byte(content))
		require.NoError(h.t, err)
	}
	require.NoError(h.t, errors.Join(out.Close(), f.Close()))
}

func (h *railpackHost) run(ctx context.Context, _ string, logf func(string), name string, args ...string) error {
	line := name + " " + strings.Join(args, " ")
	h.calls = append(h.calls, line)
	switch {
	case strings.HasPrefix(line, "docker version"):
		logf(h.engine)
	case line == "docker buildx version" && h.noBuildx:
		return errors.New("docker: 'buildx' is not a docker command")
	case strings.HasPrefix(line, "docker image inspect") && h.noFrontend:
		return errors.New("no such image")
	case strings.HasPrefix(line, "docker pull"):
		return h.pullErr
	case strings.HasPrefix(line, "git clone"):
		h.write(args[len(args)-1], h.repo)
	case strings.HasPrefix(line, "git checkout-index"):
		h.write(strings.TrimPrefix(args[len(args)-1], "--prefix="), h.repo)
	case strings.HasPrefix(line, "docker inspect"):
		logf(`{"Config":{"Image":"x"},"State":{"Status":"running"}}`)
	case strings.HasPrefix(line, "docker buildx build") && slices.Contains(args, "--output"):
		h.planned = args
		h.answer(strings.TrimPrefix(argAfter(args, "--output"), "type=tar,dest="))
	case strings.HasPrefix(line, "docker buildx build"):
		h.built = args
		h.builtEnv, _ = ctx.Value(extraEnvKey{}).([]string)
		raw, err := os.ReadFile(argAfter(args, "-f"))
		require.NoError(h.t, err)
		require.NoError(h.t, json.Unmarshal(raw, &h.planJSON))
		entries, err := os.ReadDir(args[len(args)-1])
		require.NoError(h.t, err)
		for _, e := range entries {
			h.source = append(h.source, e.Name())
		}
		if h.onBuild != nil {
			return h.onBuild(ctx, logf)
		}
		logf(h.buildSays)
		return h.buildErr
	}
	return nil
}

func (h *railpackHost) deploy(how RailpackBuild, env map[string]string) Frame {
	h.t.Helper()
	how.Port = 3000
	h.exec.Build(h.t.Context(), DeployRequestedEvent{ID: "d1", StackID: "stack-1", Kind: RequestBuild, Repo: "acme/api", Ref: "main", StackSlug: "api", Strategy: "run", Railpack: &how, Env: env}, func(f Frame) {
		h.frames = append(h.frames, f)
		if f.Type == FrameDeployLog {
			h.log.WriteString(f.Log)
		}
	})
	i := slices.IndexFunc(h.frames, func(f Frame) bool { return f.Type == FrameDeployResult })
	require.GreaterOrEqual(h.t, i, 0, "a deploy always ends")
	return h.frames[i]
}

func (h *railpackHost) ran(part string) bool {
	return slices.ContainsFunc(h.calls, func(c string) bool { return strings.Contains(c, part) })
}

// TestRailpack_WhereItCannotBuild_SaysWhyAndTouchesNothingThatRuns: each refusal comes before the old container is stopped.
func TestRailpack_WhereItCannotBuild_SaysWhyAndTouchesNothingThatRuns(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		set  func(h *railpackHost)
		how  RailpackBuild
		want string
	}{
		"an old Docker":              {func(h *railpackHost) { h.engine = "20.10.24 linux" }, RailpackBuild{}, "Docker 20.10.24, and building without a Dockerfile needs 23 or newer"},
		"Windows containers":         {func(h *railpackHost) { h.engine = "29.1.3 windows" }, RailpackBuild{}, "makes Linux ones"},
		"no buildx":                  {func(h *railpackHost) { h.noBuildx = true }, RailpackBuild{}, "docker-buildx-plugin"},
		"no internet the first time": {func(h *railpackHost) { h.noFrontend, h.pullErr = true, errors.New("dial tcp: no route to host") }, RailpackBuild{}, "needs the internet and ghcr.io"},
		"no internet for the plan":   {func(h *railpackHost) { h.exit = "75" }, RailpackBuild{}, "this machine needs the internet"},
		"an unknown language": {func(h *railpackHost) {
			h.exit, h.info, h.plan = "1", `{"success":false,"logs":[{"level":"error","msg":"Railpack could not determine how to build the app. The following languages are supported: Node, Python"}]}`, ""
		}, RailpackBuild{}, "The following languages are supported"},
		"a plan that is a link out":                  {func(h *railpackHost) { h.planType = tar.TypeSymlink }, RailpackBuild{}, "read Railpack's plan"},
		"a plan that is a pipe":                      {func(h *railpackHost) { h.planType = tar.TypeFifo }, RailpackBuild{}, "read Railpack's plan"},
		"a plan that is a disk":                      {func(h *railpackHost) { h.planType = tar.TypeBlock }, RailpackBuild{}, "read Railpack's plan"},
		"a railpack.json with another start command": {func(*railpackHost) {}, RailpackBuild{StartCommand: "node other.js"}, "sets another start command"},
		"a language beside a railpack.json":          {func(h *railpackHost) { h.repo["railpack.json"] = "{}" }, RailpackBuild{Language: "python"}, "the language is set there"},
		"a variable the stack lacks":                 {func(*railpackHost) {}, RailpackBuild{Variables: []string{"NPM_TOKEN"}}, "the stack has no variable of that name"},
		"a secret naming a file of the machine": {func(h *railpackHost) {
			h.plan = strings.Replace(nodePlan, `"secrets":[]`, `"secrets":["X,src=/etc/shadow"]`, 1)
		}, RailpackBuild{}, "the stack has none of that name"},
		"a compose file since": {func(h *railpackHost) { h.repo["compose.yaml"] = "services: {}" }, RailpackBuild{}, "has a compose file now, compose.yaml"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newRailpackHost(t)
			tt.set(h)
			end := h.deploy(tt.how, nil)
			assert.Equal(t, DeployStatusFailed, end.Status)
			assert.Contains(t, end.Error, tt.want)
			assert.False(t, h.ran("docker run") || h.ran("docker rm "), "what runs stays up")
			assert.Empty(t, h.built)
			assert.NoDirExists(t, filepath.Join(h.exec.stackRoot, "stacks", "api", "railpack"), "the copy of the source goes")
		})
	}
}

// TestRailpack_AVariableReachesTheBuildAsASecretAlone: its value is in no argument and in no line of the log, nor in an error.
func TestRailpack_AVariableReachesTheBuildAsASecretAlone(t *testing.T) {
	t.Parallel()
	h := newRailpackHost(t)
	h.plan = strings.Replace(nodePlan, `"secrets":[]`, `"secrets":["NPM_TOKEN"]`, 1)
	h.buildSays, h.buildErr = "token is tok-sekret\n", errors.New("npm: 401 for tok-sekret")
	end := h.deploy(RailpackBuild{Variables: []string{"NPM_TOKEN"}}, map[string]string{"NPM_TOKEN": "tok-sekret", "DATABASE_URL": "postgres://sekret"})

	assert.Equal(t, "npm: 401 for ***", end.Error)
	assert.Contains(t, h.log.String(), "token is ***")
	assert.Equal(t, "id=NPM_TOKEN,env=NEXUL_BUILD_0", argAfter(h.built, "--secret"), "under a name docker itself does not read")
	assert.Equal(t, []string{"NEXUL_BUILD_0=tok-sekret"}, h.builtEnv, "a variable not named for the build stays out of it")
	assert.NotContains(t, strings.Join(h.calls, "\n"), "sekret")
	assert.NotContains(t, h.log.String(), "sekret")
}

func TestRailpack_BuildsTheCommitsOwnFilesAndTellsTheAppItsPort(t *testing.T) {
	t.Parallel()
	h := newRailpackHost(t)
	checkout := filepath.Join(h.exec.stackRoot, "stacks", "api", "repo")
	h.write(checkout, map[string]string{".env": "PASSWORD=left behind by a compose deploy"})
	end := h.deploy(RailpackBuild{}, map[string]string{"A": "1"})

	require.Equal(t, DeployStatusHealthy, end.Status, end.Error)
	assert.Equal(t, "railpack "+railpackVersion, end.BuiltWith)
	assert.Equal(t, []string{"package.json"}, h.source)
	key := h.built[slices.IndexFunc(h.built, func(a string) bool { return strings.HasPrefix(a, "cache-key=") })]
	assert.Regexp(t, `^cache-key=[0-9a-f]{64}$`, key, "a name no other build can say")
	assert.Contains(t, h.log.String(), "Railpack plan", "the plan is in the log")
	assert.True(t, h.ran("-e PORT=3000") && h.ran("--expose 3000"), "%v", h.calls)
	const plain = "nexul-build-plain-stack-1:d1"
	assert.Equal(t, plain, argAfter(h.built, "-t"))
	assert.True(t, h.ran("--label io.nexul.built-for=stack-1 -t api:d1"), "without the label another instance could remove it: %v", h.calls)
	assert.True(t, h.ran("docker rmi -- "+plain), "its unlabelled name goes")
	deploy, _ := h.planJSON["deploy"].(map[string]any)
	assert.Len(t, deploy["inputs"], 2, "an input that copies nothing keeps Railpack from merging, which most Dockers refuse")
}

// TestRailpack_ADockerfileInTheCommitGoesFirst: a rollback to a commit from before it builds with Railpack again.
func TestRailpack_ADockerfileInTheCommitGoesFirst(t *testing.T) {
	t.Parallel()
	h := newRailpackHost(t)
	h.repo["Dockerfile"] = "FROM scratch"
	end := h.deploy(RailpackBuild{StartCommand: "node other.js"}, map[string]string{"PORT": "8080"})
	require.Equal(t, DeployStatusHealthy, end.Status, end.Error)
	assert.Equal(t, "dockerfile", end.BuiltWith)
	assert.Empty(t, h.planned)
	assert.True(t, h.ran("docker build -f Dockerfile"))
	assert.Contains(t, h.log.String(), "The repository has a Dockerfile")
	assert.True(t, h.ran("-e PORT=8080"), "the stack's own PORT stays")
}

// TestPlanBuild_AnswersTheServerAndRefusesAnOldRunner drives the frames over a real connection.
func TestPlanBuild_AnswersTheServerAndRefusesAnOldRunner(t *testing.T) {
	t.Parallel()
	h := newRailpackHost(t)
	h.plan = strings.Replace(nodePlan, "npm run start", "", 1)
	bus, repo := newFakeBus(), newFakeRunnerRepo()
	server := NewHandler(HandlerConfig{Bus: bus, Repo: repo, Machines: repo.machines, Logger: testLogger(), HeartbeatInterval: time.Second, MissedHeartbeats: 3, WriteTimeout: time.Second})
	srv := serveRunners(t, streamMux(server))
	startHandler(t, server, t.Context())

	_, err := server.PlanBuild(t.Context(), "big", "acme/api", "main", CloneCredentials{})
	require.ErrorContains(t, err, "no runner on big is connected")
	runClient(t, NewClient(ClientConfig{
		URL: wsURL(srv) + "/ws/runner", Credential: repo.enrolled("r-big", "big", "big"), Name: "big", Logger: testLogger(), Executor: h.exec,
		HeartbeatInterval: time.Second, ConnectTimeout: 2 * time.Second, BackoffBase: 5 * time.Millisecond, BackoffMax: 50 * time.Millisecond,
	}))
	eventually(t, 3*time.Second, func() bool { return server.connOnMachine("big") != nil })
	server.connOnMachine("big").version = "v9.0.0"
	plan, err := server.PlanBuild(t.Context(), "big", "acme@git.example.com/api", "main", CloneCredentials{Token: "tok", URL: "https://git.example.com/acme/api.git"})
	require.NoError(t, err)
	assert.True(t, h.ran("https://git.example.com/acme/api.git"), "a repository on a connected host is cloned from there: %v", h.calls)
	assert.Equal(t, "node", plan.Language)
	assert.Equal(t, "npm run build", plan.BuildCommand)
	assert.Contains(t, plan.Problem, "no command that starts the app")

	server.connOnMachine("big").version = lastWithout0125
	_, err = server.PlanBuild(t.Context(), "big", "acme@git.example.com/api", "main", CloneCredentials{Token: "tok", URL: "https://git.example.com/acme/api.git"})
	require.ErrorContains(t, err, "too old to build without a Dockerfile")
	_, err = server.builderOn(DeployRequestedEvent{BuildOn: "big", Railpack: &RailpackBuild{}})
	assert.ErrorIs(t, err, errRailpackTooOld)
}

// TestRailpackMark_StaysAcrossRestartsAndFollowsTheValue: a cache that lost its name at each restart would be no cache, and a mark
// that missed a changed secret would keep the layers the old one made.
func TestRailpackMark_StaysAcrossRestartsAndFollowsTheValue(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	mark := func(v string) string {
		m, err := NewShellExecutor(nil, ExecutorConfig{Fingerprints: NewFingerprints(dir)}, testLogger()).secretsMark([]string{"A"}, map[string]string{"A": v})
		require.NoError(t, err)
		return m
	}
	assert.Equal(t, mark("one"), mark("one"))
	assert.NotEqual(t, mark("one"), mark("two"))
}

// TestRailpack_ALongAnswerNeverCostsTheRunnerItsConnection: the server hangs up over a frame that is too long, and with the
// connection goes whatever else the runner deploys. Each < takes six characters in a frame.
func TestRailpack_ALongAnswerNeverCostsTheRunnerItsConnection(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("<", 300_000)
	errorLog := `{"level":"error","msg":"` + strings.Repeat("<", 9000) + `"}`
	for name, set := range map[string]func(h *railpackHost){
		"a long build command": func(h *railpackHost) { h.plan = strings.Replace(nodePlan, "npm run build", long, 1) },
		"a long start command": func(h *railpackHost) { h.plan = strings.Replace(nodePlan, "npm run start", long, 1) },
		"many problems": func(h *railpackHost) {
			h.exit, h.info = "1", `{"logs":[`+strings.Repeat(errorLog+",", 40)+errorLog+`]}`
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newRailpackHost(t)
			set(h)
			h.planSays = long
			h.deploy(RailpackBuild{}, nil)
			plan, err := h.exec.PlanBuild(t.Context(), DeployRequestedEvent{ID: "p", Repo: "acme/api", Ref: "main"})
			require.NoError(t, err)
			for _, f := range append(h.frames, Frame{Type: FrameBuildPlanned, ID: "p", BuildPlan: plan}) {
				raw, err := json.Marshal(f)
				require.NoError(t, err)
				assert.LessOrEqual(t, len(raw), maxFrameBytes, "%s", f.Type)
			}
		})
	}
	f := Frame{Type: FrameBuildPlanned, ID: "p", BuildPlan: &RailpackPlan{Problem: long}, Error: long, Log: long}.shortened()
	raw, err := json.Marshal(f)
	require.NoError(t, err)
	assert.LessOrEqual(t, len(raw), maxFrameBytes)
	assert.Contains(t, f.Error, "too long")
}

// TestLogStream_ALongLineArrivesWholeInFramesTheServerTakes: cutting it must lose nothing.
func TestLogStream_ALongLineArrivesWholeInFramesTheServerTakes(t *testing.T) {
	t.Parallel()
	var got strings.Builder
	logs := newLogStream("d1", func(f Frame) {
		raw, err := json.Marshal(f)
		assert.NoError(t, err)
		assert.LessOrEqual(t, len(raw), maxFrameBytes)
		got.WriteString(f.Log)
	})
	want := strings.Repeat("é<\x1b\"\\ plain ", 20_000)
	logs.step(LogPhaseBuild, "build")(want)
	logs.close()
	assert.Equal(t, "build\n"+want, got.String())
}

// TestRailpack_AReadyImageIsToldItsPortToo: an app that is given no PORT listens where no hostname looks.
func TestRailpack_AReadyImageIsToldItsPortToo(t *testing.T) {
	t.Parallel()
	req := DeployRequestedEvent{ID: "d1", Kind: RequestDeploy, Image: "ghcr.io/acme/api:1", Strategy: "run", StackSlug: "api", Railpack: &RailpackBuild{Port: 4000}}
	f, err := req.toFrame(nil)
	require.NoError(t, err)
	require.Equal(t, req.Railpack, f.Railpack)
	h := newRailpackHost(t)
	h.exec.Deploy(t.Context(), req, func(Frame) {})
	assert.True(t, h.ran("-e PORT=4000"), "%v", h.calls)
}

// cutInside prints secret so that the cut to a failed command's last bytes falls in the middle of it.
func cutInside(ctx context.Context, logf func(string), secret string) error {
	filler := maxLogLen - len(secret)/2
	return ShellCommandRunner(ctx, "", logf, "sh", "-c", fmt.Sprintf("printf %%s %s; printf '%%0*d' %d 0; exit 1", secret, filler))
}

func TestRailpack_AFailedBuildsLastLinesAreMaskedBeforeTheyAreCut(t *testing.T) {
	t.Parallel()
	const secret = "tok-0123456789abcdef-sekret"
	h := newRailpackHost(t)
	h.plan = strings.Replace(nodePlan, `"secrets":[]`, `"secrets":["NPM_TOKEN"]`, 1)
	h.onBuild = func(ctx context.Context, logf func(string)) error { return cutInside(ctx, logf, secret) }
	end := h.deploy(RailpackBuild{Variables: []string{"NPM_TOKEN"}}, map[string]string{"NPM_TOKEN": secret})
	assert.Equal(t, DeployStatusFailed, end.Status)
	assert.NotContains(t, end.Error+h.log.String(), "sekret", "half a secret is no match for the mask")
}
