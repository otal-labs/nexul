package runner

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

const builtCommit = "9f2c1ab4d5e6f7089f2c1ab4d5e6f7089f2c1ab4"

// buildHost is a machine whose Docker and git only write down what they were asked, with a real runner and executor on it.
type buildHost struct {
	mu       sync.Mutex
	calls    []string
	platform string
	// config is the compose file as compose reads it.
	config string
	// onBuild runs in place of an image build.
	onBuild func(ctx context.Context) error
	// image is what docker save writes, and loaded what docker load read.
	image, loaded []byte
	saveErr       error
	exec          *ShellExecutor
}

func newBuildHost(t *testing.T) *buildHost {
	h := &buildHost{platform: "linux/amd64", image: bytes.Repeat([]byte("layer"), 1<<20)}
	h.exec = NewShellExecutor(h.run, ExecutorConfig{StackRoot: t.TempDir()}, testLogger())
	h.exec.pipe = h.pipe
	return h
}

func (h *buildHost) run(ctx context.Context, dir string, logf func(string), name string, args ...string) error {
	line := name + " " + strings.Join(args, " ")
	h.mu.Lock()
	h.calls = append(h.calls, line)
	h.mu.Unlock()
	switch {
	case strings.HasPrefix(line, "docker version"):
		logf(h.platform)
	case line == "git rev-parse HEAD":
		logf(builtCommit)
	case slices.Contains(args, "config"):
		logf(h.config)
	case strings.HasPrefix(line, "docker inspect"):
		logf(`{"Config":{"Image":"x"},"State":{"Status":"running"},"NetworkSettings":{"Networks":{"net":{"IPAddress":"172.18.0.4"}}}}`)
	case strings.HasPrefix(line, "docker build") || slices.Contains(args, "build"):
		logf("compiling\n")
		if h.onBuild != nil {
			return h.onBuild(ctx)
		}
	}
	return ctx.Err()
}

func (h *buildHost) pipe(ctx context.Context, in io.Reader, out io.Writer, name string, args ...string) error {
	h.mu.Lock()
	h.calls = append(h.calls, name+" "+strings.Join(args, " "))
	h.mu.Unlock()
	if args[0] == "save" {
		if _, err := out.Write(h.image); err != nil {
			return err
		}
		return h.saveErr
	}
	got, err := io.ReadAll(in)
	h.mu.Lock()
	h.loaded = got
	h.mu.Unlock()
	return err
}

func (h *buildHost) did(part string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.ContainsFunc(h.calls, func(c string) bool { return strings.Contains(c, part) })
}

func decoded[T any](t *testing.T, ev eventbus.Event) T {
	t.Helper()
	var v T
	require.NoError(t, json.Unmarshal(ev.Payload, &v))
	return v
}

// buildPair is a server with a runner on small, where the stack runs, and one on big, where it is built.
type buildPair struct {
	h          *Handler
	bus        *fakeBus
	small, big *buildHost
	stopBig    context.CancelFunc
	mu         sync.Mutex
	ends       []DeployStatusChangedEvent
	log        strings.Builder
}

func newBuildPair(t *testing.T) *buildPair {
	t.Helper()
	bus, repo := newFakeBus(), newFakeRunnerRepo()
	p := &buildPair{bus: bus, small: newBuildHost(t), big: newBuildHost(t)}
	p.h = NewHandler(HandlerConfig{Bus: bus, Repo: repo, Machines: repo.machines, Logger: testLogger(), HeartbeatInterval: time.Second, MissedHeartbeats: 3, WriteTimeout: time.Second})
	srv := serveRunners(t, streamMux(p.h))
	startHandler(t, p.h, t.Context())
	require.NoError(t, bus.Subscribe(t.Context(), TopicDeployStatusChanged, func(_ context.Context, ev eventbus.Event) error {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.ends = append(p.ends, decoded[DeployStatusChangedEvent](t, ev))
		return nil
	}))
	require.NoError(t, bus.Subscribe(t.Context(), TopicDeployLog, func(_ context.Context, ev eventbus.Event) error {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.log.WriteString(decoded[DeployLogEvent](t, ev).Log)
		return nil
	}))
	connect := func(machine string, exec *ShellExecutor) context.CancelFunc {
		credential := repo.enrolled("r-"+machine, machine, machine)
		require.NoError(t, repo.machines.Update(t.Context(), "m-"+machine, MachinePatch{StackRoot: exec.stackRoot}))
		cancel, _ := runClient(t, NewClient(ClientConfig{
			URL: wsURL(srv) + "/ws/runner", StreamURL: wsURL(srv) + "/api/runners/streams", Credential: credential, Name: machine,
			Logger: testLogger(), Executor: exec, HeartbeatInterval: time.Second, ConnectTimeout: 2 * time.Second, BackoffBase: 5 * time.Millisecond, BackoffMax: 50 * time.Millisecond,
		}))
		eventually(t, 3*time.Second, func() bool { return p.h.connOnMachine(machine) != nil })
		c := p.h.connOnMachine(machine)
		c.version = "v9.0.0"
		return cancel
	}
	connect("small", p.small.exec)
	p.stopBig = connect("big", p.big.exec)
	return p
}

func (p *buildPair) deploy(t *testing.T, change func(*DeployRequestedEvent)) {
	t.Helper()
	req := DeployRequestedEvent{
		ID: "d1", Kind: RequestBuild, Repo: "acme/api", Ref: "main", Service: "api", Target: "small", BuildOn: "big", StackID: "stack-1", StackSlug: "api",
		Strategy: "run", Dockerfile: "Dockerfile", Network: "net",
	}
	if change != nil {
		change(&req)
	}
	require.NoError(t, p.bus.Publish(t.Context(), TopicDeployRequested, req))
}

func (p *buildPair) end(t *testing.T) DeployStatusChangedEvent {
	t.Helper()
	eventually(t, 5*time.Second, func() bool { p.mu.Lock(); defer p.mu.Unlock(); return len(p.ends) > 0 })
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.ends[0]
}

func TestBuildOn_TheOtherMachineBuildsAndThisOneOnlyRunsTheImage(t *testing.T) {
	p := newBuildPair(t)
	p.deploy(t, nil)
	end := p.end(t)
	require.Equal(t, DeployStatusHealthy, end.Status, end.Error)
	assert.Equal(t, builtCommit, end.Commit)

	assert.True(t, p.big.did("docker build -f Dockerfile --label "+builtForLabel+"=stack-1 -t nexul-build-stack-1:d1 ."))
	assert.True(t, p.small.did("docker tag nexul-build-stack-1:d1 api:d1"))
	assert.True(t, p.big.did(builtCommit), "it builds the commit the other machine checked out, not the branch's newer tip")
	assert.False(t, p.big.did("docker run"))
	assert.False(t, p.small.did("docker build"))
	assert.True(t, bytes.Equal(p.big.image, p.small.loaded), "every byte arrived")
	assert.True(t, p.small.did("docker run"))
	eventually(t, time.Second, func() bool { return p.big.did("docker rmi -- nexul-build-stack-1:d1") })
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, line := range []string{"build on big", "compiling", "of image arrived from big"} {
		assert.Contains(t, p.log.String(), line)
	}
}

// TestBuildOn_AComposeStacksBuiltServicesAllComeOver: under names for this build alone, since the file's own may be those of a
// stack the build machine runs, and each gets the name compose looks for only where it runs.
func TestBuildOn_AComposeStacksBuiltServicesAllComeOver(t *testing.T) {
	p := newBuildPair(t)
	p.big.config = `{"services":{"web":{"build":{"context":"."}},"jobs":{"build":{"context":"jobs","tags":["acme/jobs:latest"]},"image":"acme/jobs:1"},"db":{"image":"postgres:17"}}}`
	p.deploy(t, func(r *DeployRequestedEvent) {
		r.Strategy, r.Dockerfile, r.ComposePath, r.Env = "compose", "", "docker-compose.yml", map[string]string{"A": "1"}
	})
	require.Equal(t, DeployStatusHealthy, p.end(t).Status, p.end(t).Error)
	override := filepath.Join(p.big.exec.stackRoot, "builds", "stack-1", "images.yaml")
	assert.True(t, p.big.did("docker compose -p nexul-build-stack-1 -f docker-compose.yml -f "+override+" build"))
	names, err := os.ReadFile(override)
	require.NoError(t, err)
	assert.Equal(t, "services:\n  \"jobs\":\n    image: \"nexul-build-stack-1-1:d1\"\n    build:\n      tags: !reset []\n  \"web\":\n    image: \"nexul-build-stack-1-2:d1\"\n", string(names))
	assert.False(t, p.big.did("acme/jobs"), "the file's own names stay off the build machine")
	assert.True(t, p.big.did("docker save -- nexul-build-stack-1-1:d1 nexul-build-stack-1-2:d1"))
	assert.True(t, p.small.did("docker tag nexul-build-stack-1-1:d1 acme/jobs:1"))
	assert.True(t, p.small.did("docker tag nexul-build-stack-1-2:d1 api-web"))
	assert.True(t, p.small.did("up -d --no-build"), "a pull_policy of build must not build it again here")
	assert.False(t, p.small.did("docker-compose.yml build"))
	_, err = os.Stat(filepath.Join(p.small.exec.stackRoot, "stacks", "api", "repo", ".env"))
	assert.NoError(t, err, "compose reads the stack's values where it runs")
}

func TestBuildOn_WhatStopsItEndsTheDeployBeforeAnythingChanged(t *testing.T) {
	for name, tc := range map[string]struct {
		before func(*testing.T, *buildPair)
		want   string
	}{
		"the build fails": {func(_ *testing.T, p *buildPair) {
			p.big.onBuild = func(context.Context) error { return errors.New("make: no rule to make target") }
		}, "build on big: make: no rule"},
		"the build machine is away": {func(t *testing.T, p *buildPair) {
			p.stopBig()
			eventually(t, 2*time.Second, func() bool { return p.h.connOnMachine("big") == nil })
		}, "build on big: no runner on it is connected"},
		"the build machine is too old": {func(_ *testing.T, p *buildPair) { p.h.connOnMachine("big").version = lastWithoutBuildOn }, "too old to build for another machine"},
		"it builds for another processor": {func(_ *testing.T, p *buildPair) { p.big.platform = "linux/arm64" },
			"it builds images for linux/arm64, and the machine the stack runs on needs linux/amd64"},
		"the image is cut on its way": {func(_ *testing.T, p *buildPair) { p.big.saveErr = errors.New("no space left on device") }, "did not arrive whole"},
		"the build machine goes away midway": {func(_ *testing.T, p *buildPair) {
			p.big.onBuild = func(ctx context.Context) error { go p.stopBig(); <-ctx.Done(); return ctx.Err() }
		}, "its runner disconnected"},
	} {
		t.Run(name, func(t *testing.T) {
			p := newBuildPair(t)
			tc.before(t, p)
			p.deploy(t, nil)
			end := p.end(t)
			assert.Equal(t, DeployStatusFailed, end.Status)
			assert.Contains(t, end.Error, tc.want)
			assert.False(t, p.small.did("docker run"), "what was running stays up")
			assert.False(t, p.small.did("docker rm "))
			if p.big.did("docker build") && name != "the build machine goes away midway" {
				eventually(t, 2*time.Second, func() bool { return p.big.did("docker rmi -- nexul-build-stack-1:d1") })
			}
		})
	}
}

func TestBuildOn_ACancelStopsTheOtherMachinesBuild(t *testing.T) {
	p := newBuildPair(t)
	building, stopped := make(chan struct{}), make(chan struct{})
	p.big.onBuild = func(ctx context.Context) error {
		close(building)
		<-ctx.Done()
		close(stopped)
		return ctx.Err()
	}
	p.deploy(t, nil)
	<-building
	require.NoError(t, p.h.Cancel(t.Context(), "d1"))
	select {
	case <-stopped:
	case <-time.After(3 * time.Second):
		t.Fatal("the build machine went on building")
	}
	assert.Equal(t, DeployErrorCancelled, p.end(t).Error)
}

// TestBuildOn_ARunnerTooOldForItBuildsWhereItDidBefore: it never reads build_on, so the server only says so.
func TestBuildOn_ARunnerTooOldForItBuildsWhereItDidBefore(t *testing.T) {
	p := newBuildPair(t)
	p.h.connOnMachine("small").version = lastWithoutBuildOn
	p.deploy(t, nil)
	p.end(t)
	p.mu.Lock()
	defer p.mu.Unlock()
	assert.Contains(t, p.log.String(), "The runner on small is too old to take an image big built, so this build runs here.")
}

// TestHandler_ImageRequestIsOnlyForTheRunnersOwnDeploy: a runner that asks for another's deploy gets nothing built.
func TestHandler_ImageRequestIsOnlyForTheRunnersOwnDeploy(t *testing.T) {
	p := newBuildPair(t)
	small := p.h.connOnMachine("small")
	p.h.startRelay(small, Frame{Type: FrameImageRequest, ID: "d-other", Ref: "main"})
	small.setJob(&DeployRequestedEvent{ID: "d2", Repo: "acme/api", Ref: "main"}, time.Now())
	p.h.startRelay(small, Frame{Type: FrameImageRequest, ID: "d2", Ref: "main"})
	assert.Nil(t, small.relay, "refused before anything is asked of the build machine")
}

// TestRelay_OnlyACommitOrTheDeploysOwnRefIsBuilt: a runner that was taken over must not have another machine build what it names.
func TestRelay_OnlyACommitOrTheDeploysOwnRefIsBuilt(t *testing.T) {
	p := newBuildPair(t)
	small := p.h.connOnMachine("small")
	job := DeployRequestedEvent{ID: "d2", Repo: "acme/api", Ref: "main", BuildOn: "big", StackID: "stack-1", StackSlug: "api"}
	for _, ref := range []string{"", "other-branch", "--upload-pack=touch /tmp/x", builtCommit[:12]} {
		require.ErrorContains(t, p.h.relayImages(t.Context(), small, job, Frame{Ref: ref}), "no commit", ref)
	}
	assert.False(t, p.big.did("git"))
}

// TestBuilderOn_PicksTheRunnerThatCanBuild among several on the build machine.
func TestBuilderOn_PicksTheRunnerThatCanBuild(t *testing.T) {
	h := &Handler{conns: map[string]*runnerConn{
		"old":      {id: "old", machine: "big", version: lastWithoutBuildOn},
		"personal": {id: "personal", machine: "big", version: "v9.0.0", personal: true},
		"able":     {id: "able", machine: "big", version: "v9.0.0"},
	}}
	for range 20 {
		c, err := h.builderOn(DeployRequestedEvent{BuildOn: "big"})
		require.NoError(t, err)
		assert.Equal(t, "able", c.id)
	}
	_, err := h.builderOn(DeployRequestedEvent{BuildOn: "big", SecretManagers: []string{"op"}})
	require.Error(t, err)
}

// dockerThatWarns puts a docker on the PATH that prints out on stdout and a warning, as compose does for a file with a version or
// an unset variable, on stderr.
func dockerThatWarns(t *testing.T, out string) *ShellExecutor {
	t.Helper()
	dir := t.TempDir()
	script := "#!/bin/sh\necho 'level=warning msg=\"the attribute version is obsolete\"' >&2\ncat <<'END'\n" + out + "\nEND\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0o755)) //nolint:gosec // a script has to be executable
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return NewShellExecutor(nil, ExecutorConfig{}, testLogger())
}

func TestComposeConfig_AWarningIsNoPartOfIt(t *testing.T) {
	e := dockerThatWarns(t, `{"services":{"web":{"build":{"context":"."},"image":"acme/web:1"}}}`)
	req := DeployRequestedEvent{ID: "d1", StackSlug: "api", SwapServices: []string{"web"}}
	images, _, err := e.composeImages(t.Context(), req, t.TempDir(), "api")
	require.NoError(t, err)
	assert.Equal(t, []ImageTag{{Built: "api-0:d1", As: "acme/web:1"}}, images)
	logs := newLogStream("d1", func(Frame) {})
	defer logs.close()
	_, rest := e.composeSwaps(t.Context(), req, t.TempDir(), logs)
	assert.Equal(t, []string{"web"}, rest, "a config it could not read would leave every service out")
}

// messages counts the writes that reach it, each of which would be one message.
type messages struct {
	bytes.Buffer
	n int
}

func (m *messages) Write(p []byte) (int, error) {
	m.n++
	return m.Buffer.Write(p)
}

func TestSaveImages_GoesOutInLargePiecesAndACutOneReadsAsCut(t *testing.T) {
	h := newBuildHost(t)
	h.image = make([]byte, 8<<20)
	_, err := rand.Read(h.image)
	require.NoError(t, err)
	var whole messages
	require.NoError(t, h.exec.SaveImages(t.Context(), nil, &whole))
	assert.Less(t, whole.n, 64)
	require.NoError(t, h.exec.loadImages(t.Context(), "big", nil, bytes.NewReader(whole.Bytes()), discardLog))
	assert.True(t, bytes.Equal(h.image, h.loaded))

	h.saveErr = errors.New("no space left on device")
	var cut messages
	require.ErrorIs(t, h.exec.SaveImages(t.Context(), nil, &cut), h.saveErr)
	assert.ErrorContains(t, h.exec.loadImages(t.Context(), "big", nil, bytes.NewReader(cut.Bytes()), discardLog), "did not arrive whole")
}

func TestImageWriter_ABeatKeepsAQuietStreamAliveAndAStalledSaveEnds(t *testing.T) {
	var out messages
	w, err := newImageWriter(&out)
	require.NoError(t, err)
	_, err = w.Write([]byte("first"))
	require.NoError(t, err)
	require.NoError(t, w.flush(time.Now().Add(imageBeat)))
	sent := out.Len()
	require.NoError(t, w.flush(time.Now().Add(2*imageBeat)))
	assert.Greater(t, out.Len(), sent, "an empty block is still something to send")
	require.ErrorIs(t, w.flush(time.Now().Add(imageStall+time.Second)), errImageStalled)
	require.NoError(t, w.finish())
	gz, err := gzip.NewReader(&out)
	require.NoError(t, err)
	got, err := io.ReadAll(gz)
	require.NoError(t, err)
	assert.Equal(t, "first", string(got))
}
