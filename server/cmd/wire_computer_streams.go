package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"github.com/otal-labs/nexul/internal/agent"
	"github.com/otal-labs/nexul/internal/auth"
	"github.com/otal-labs/nexul/internal/pairing"
	"github.com/otal-labs/nexul/internal/platform/containerlog"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/repohost"
	"github.com/otal-labs/nexul/internal/platform/shelljob"
	"github.com/otal-labs/nexul/internal/plays"
	"github.com/otal-labs/nexul/internal/runner"
	"github.com/otal-labs/nexul/internal/transcripts"
)

// computerDialer opens a connection to a computer's T3 Code through its runner.
type computerDialer interface {
	DialComputer(ctx context.Context, computerID string) (net.Conn, error)
}

// runnerComputers reaches the runner handler and service, which exist only once the workers start after the harness
// client and the pairing domain.
type runnerComputers struct {
	handler atomic.Pointer[runner.Handler]
	svc     atomic.Pointer[runner.Service]
	turns   atomic.Pointer[agent.Service]
	cases   atomic.Pointer[plays.Runner]
	notes   atomic.Pointer[transcripts.Service]
	tokens  cloneTokens
}

func (r *runnerComputers) service() (*runner.Service, error) {
	s := r.svc.Load()
	if s == nil {
		return nil, apperrs.Retryable(errors.New("the runner service has not started"))
	}
	return s, nil
}

// EnrollComputer is pairing's seam for minting a computer's personal runner code.
func (r *runnerComputers) EnrollComputer(ctx context.Context, userID, computerID string) (pairing.Enrollment, error) {
	s, err := r.service()
	if err != nil {
		return pairing.Enrollment{}, err
	}
	e, err := s.CreatePersonalEnrollment(ctx, userID, computerID)
	if err != nil {
		return pairing.Enrollment{}, err
	}
	return pairing.Enrollment{Token: e.Token, ExpiresAt: e.ExpiresAt, Commands: pairing.InstallCommands{Unix: e.Commands.Unix, Windows: e.Commands.Windows, Foreground: e.Commands.Foreground}, StepsURL: e.StepsURL}, nil
}

// ComputerRunner is pairing's seam for reading the runner that reaches a computer.
func (r *runnerComputers) ComputerRunner(ctx context.Context, computerID string) (pairing.ComputerRunner, error) {
	s, err := r.service()
	if err != nil {
		return pairing.ComputerRunner{}, err
	}
	rn, err := s.ComputerRunner(ctx, computerID)
	if err != nil {
		return pairing.ComputerRunner{}, err
	}
	h := r.handler.Load()
	reconnecting := !rn.Connected && h != nil && h.Reconnecting(rn.ID)
	return pairing.ComputerRunner{Connected: rn.Connected, LastSeen: rn.LastSeen, Reconnecting: reconnecting}, nil
}

// PairingToken is pairing's seam for a one-time T3 Code pairing token minted on the computer by its runner.
func (r *runnerComputers) PairingToken(ctx context.Context, computerID string) (string, error) {
	h := r.handler.Load()
	if h == nil {
		return "", apperrs.Retryable(errors.New("the runner handler has not started"))
	}
	return h.PairingToken(ctx, computerID)
}

// CloneRepository is pairing's seam for cloning onto a computer through its runner; without a token for the repository,
// or with a runner too old to clone, the clone is left to T3 Code.
func (r *runnerComputers) CloneRepository(ctx context.Context, computerID, repository, path string) (string, error) {
	h := r.handler.Load()
	if h == nil {
		return "", apperrs.Retryable(errors.New("the runner handler has not started"))
	}
	token, err := r.tokens.token(ctx, repository)
	if err != nil {
		logging.FromCtx(ctx).Info("clone left to T3 Code", "computer_id", computerID, "repo", repository, "reason", err)
		return "", pairing.ErrCloneThroughT3
	}
	dir, err := h.CloneRepository(ctx, computerID, repository, path, token)
	if errors.Is(err, runner.ErrCannotClone) {
		return "", pairing.ErrCloneThroughT3
	}
	var missing *runner.MissingToolError
	if errors.As(err, &missing) {
		return "", &pairing.MissingToolError{Tool: missing.Tool}
	}
	return dir, err
}

// cloneTokens mints the token a person's computer clones with: one for that repository alone, only when it belongs to
// a project the person may open, and never the instance's own connector token.
type cloneTokens struct {
	repos  gitRepoResolver
	access pairing.ProjectGate
	git    runner.GitTokenLookup
}

func (c cloneTokens) token(ctx context.Context, repository string) (string, error) {
	if repohost.ConnectorOf(repository) == repohost.Connector {
		return "", errors.New("a connected git host's token may open more than this repository")
	}
	credentials, err := c.credentials(ctx, repository)
	if err != nil {
		return "", err
	}
	if credentials.AllowFallback || credentials.Token == "" {
		return "", errors.New("no token for this repository alone")
	}
	return credentials.Token, nil
}

// credentials are what repository clones with, for a person who may open the project it belongs to.
func (c cloneTokens) credentials(ctx context.Context, repository string) (runner.CloneCredentials, error) {
	if c.git == nil {
		return runner.CloneCredentials{}, errors.New("no git tokens")
	}
	owner, name, _ := strings.Cut(repository, "/")
	ref, err := c.repos.GetRepoByFullName(ctx, owner, name)
	if err != nil {
		return runner.CloneCredentials{}, err
	}
	if err := c.access.RequireProject(ctx, ref.ProjectID, permissions.Member); err != nil {
		return runner.CloneCredentials{}, err
	}
	return c.git.RepoToken(ctx, repository)
}

// CloneURL is pairing's seam for where a repository on a connected git host clones from; its token stays here, since the
// computer clones with its person's own git sign-in.
func (r *runnerComputers) CloneURL(ctx context.Context, repository string) (string, error) {
	credentials, err := r.tokens.credentials(ctx, repository)
	return credentials.URL, err
}

// RetireComputerRunner is pairing's seam for revoking a removed computer's runner.
func (r *runnerComputers) RetireComputerRunner(ctx context.Context, computerID string) error {
	s, err := r.service()
	if err != nil {
		return err
	}
	return s.RetireComputerRunner(ctx, computerID)
}

// stopTurnsWithin bounds stopping a closed account's turns, so a computer that never answers can't keep its runner.
const stopTurnsWithin = 10 * time.Second

// HandleAccountClosed revokes a closed account's personal runners, once the runner service has started. Its turns stop
// first: Nexul reaches them only through those runners.
func (r *runnerComputers) HandleAccountClosed(ctx context.Context, ev eventbus.Event) error {
	s, err := r.service()
	if err != nil {
		return err
	}
	if turns := r.turns.Load(); turns != nil {
		stopCtx, cancel := context.WithTimeout(ctx, stopTurnsWithin)
		defer cancel()
		if err := turns.HandleAccountClosed(stopCtx, ev); err != nil {
			return err
		}
	}
	if err := r.endOwnTurns(ctx, ev); err != nil {
		return err
	}
	return s.HandleAccountClosed(ctx, ev)
}

// endOwnTurns ends the closed account's runs of play cases (ADR 0410) and the call summaries its agent is writing (ADR
// 0558), which are no turns of a conversation.
func (r *runnerComputers) endOwnTurns(ctx context.Context, ev eventbus.Event) error {
	var p struct {
		AccountID string `json:"account_id"`
	}
	if err := json.Unmarshal(ev.Payload, &p); err != nil {
		return apperrs.Fatal(fmt.Errorf("parse %s: %w", ev.Topic, err))
	}
	if p.AccountID == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, stopTurnsWithin)
	defer cancel()
	if notes := r.notes.Load(); notes != nil {
		notes.EndSummariesOf(ctx, p.AccountID)
	}
	if cases := r.cases.Load(); cases != nil {
		cases.EndCaseRunsOf(ctx, p.AccountID)
	}
	return nil
}

func (r *runnerComputers) DialComputer(ctx context.Context, computerID string) (net.Conn, error) {
	h := r.handler.Load()
	if h == nil {
		return nil, apperrs.Retryable(errors.New("the runner handler has not started"))
	}
	return h.DialComputer(ctx, computerID)
}

// ComputerContainers is pairing's seam for the containers on a computer, listed by its runner.
func (r *runnerComputers) ComputerContainers(ctx context.Context, computerID string) ([]pairing.Container, error) {
	h := r.handler.Load()
	if h == nil {
		return nil, apperrs.Retryable(errors.New("the runner handler has not started"))
	}
	found, err := h.ComputerContainers(ctx, computerID)
	if err != nil {
		return nil, err
	}
	out := make([]pairing.Container, 0, len(found))
	for _, c := range found {
		out = append(out, pairing.Container{Name: c.Name, Image: c.Image, Status: c.Status})
	}
	return out, nil
}

// OpenComputerLogs is pairing's seam for one container's logs on a computer, streamed by its runner.
func (r *runnerComputers) OpenComputerLogs(ctx context.Context, computerID, container string, tail int, follow, mask bool) (containerlog.Feed, error) {
	h := r.handler.Load()
	if h == nil {
		return nil, apperrs.Retryable(errors.New("the runner handler has not started"))
	}
	feed, err := h.OpenComputerLogs(ctx, computerID, container, tail, follow, mask)
	if err != nil {
		return nil, err
	}
	return runnerLogFeed{feed: feed}, nil
}

// OpenRunnerLogs is pairing's seam for a computer's runner's own log, streamed by that runner.
func (r *runnerComputers) OpenRunnerLogs(ctx context.Context, computerID string, tail int, follow bool) (containerlog.Feed, error) {
	h := r.handler.Load()
	if h == nil {
		return nil, apperrs.Retryable(errors.New("the runner handler has not started"))
	}
	feed, err := h.OpenComputerRunnerLogs(ctx, computerID, tail, follow)
	if err != nil {
		return nil, err
	}
	return runnerLogFeed{feed: feed}, nil
}

// errNotThroughRunner refuses an address that is not a computer's runner, which is every computer paired before the
// Nexul app until it moves (ADR 0146).
var errNotThroughRunner = fmt.Errorf("%w: Nexul reaches T3 Code only through the Nexul app on the computer; add this computer with the Nexul app", apperrs.ErrInvalid)

// harnessHTTPClient is both T3 clients' client: it dials a computer's T3 Code through its runner and nothing else.
func harnessHTTPClient(computers computerDialer) *http.Client {
	base := http.DefaultTransport.(*http.Transport).Clone()
	base.DialContext = func(ctx context.Context, _, addr string) (net.Conn, error) {
		host, _, err := net.SplitHostPort(addr)
		if id, ok := strings.CutSuffix(host, pairing.ComputerHostSuffix); ok && err == nil {
			return computers.DialComputer(ctx, id)
		}
		return nil, errNotThroughRunner
	}
	base.Proxy = nil
	return &http.Client{Transport: asLoopback{base}}
}

// asLoopback sends a computer's request with the Host a local client sends T3 Code.
type asLoopback struct{ next http.RoundTripper }

func (t asLoopback) RoundTrip(req *http.Request) (*http.Response, error) {
	if !isComputerHost(req) {
		return t.next.RoundTrip(req)
	}
	out := req.Clone(req.Context())
	out.Host = "127.0.0.1"
	return t.next.RoundTrip(out)
}

func isComputerHost(req *http.Request) bool {
	return strings.HasSuffix(req.URL.Hostname(), pairing.ComputerHostSuffix)
}

// RestartApp is pairing's seam for restarting the Nexul app on a computer through its runner.
func (r *runnerComputers) RestartApp(ctx context.Context, computerID string) error {
	h := r.handler.Load()
	if h == nil {
		return apperrs.Retryable(errors.New("the runner handler has not started"))
	}
	err := h.RestartComputerRunner(ctx, computerID)
	if errors.Is(err, runner.ErrCannotRestart) {
		return fmt.Errorf("%w: the Nexul app on it is too old to restart from here; restart it on the computer", apperrs.ErrConflict)
	}
	return err
}

// errRunnerTooOldForTools refuses an install or a git identity on a computer whose Nexul app can't take one yet.
var errRunnerTooOldForTools = fmt.Errorf("%w: the Nexul app on it is too old for this; it updates itself, then try again", apperrs.ErrConflict)

// InstallTool is pairing's seam for installing a tool on a computer through its runner.
func (r *runnerComputers) InstallTool(ctx context.Context, computerID, tool, sudoPassword string) error {
	h := r.handler.Load()
	if h == nil {
		return apperrs.Retryable(errors.New("the runner handler has not started"))
	}
	err := h.InstallTool(ctx, computerID, tool, sudoPassword)
	if errors.Is(err, runner.ErrCannotInstall) {
		return errRunnerTooOldForTools
	}
	if errors.Is(err, runner.ErrCannotTakeSudoPassword) {
		return fmt.Errorf("%w: the Nexul app on it is too old to take a sudo password; run the command on the computer, or try again once it updates itself", apperrs.ErrConflict)
	}
	var sudo *runner.SudoPasswordError
	if errors.As(err, &sudo) {
		return &pairing.SudoPasswordError{Detail: sudo.Detail}
	}
	return err
}

// SetGitIdentity is pairing's seam for setting git's identity on a computer through its runner.
func (r *runnerComputers) SetGitIdentity(ctx context.Context, computerID, name, email string) error {
	h := r.handler.Load()
	if h == nil {
		return apperrs.Retryable(errors.New("the runner handler has not started"))
	}
	err := h.SetGitIdentity(ctx, computerID, name, email)
	if errors.Is(err, runner.ErrCannotInstall) {
		return errRunnerTooOldForTools
	}
	var missing *runner.MissingToolError
	if errors.As(err, &missing) {
		return &pairing.MissingToolError{Tool: missing.Tool}
	}
	return err
}

// pairingGitIdentities gives pairing the git identity of a person's GitHub sign-in: their GitHub name, else login, and
// GitHub's no-reply address, so no email of theirs is read or written anywhere.
type pairingGitIdentities struct{ auth *auth.Service }

func (g pairingGitIdentities) GitHubIdentity(ctx context.Context, userID string) (pairing.GitIdentity, error) {
	identities, err := g.auth.ListIdentities(ctx, userID)
	if err != nil {
		return pairing.GitIdentity{}, err
	}
	for _, id := range identities {
		if id.Provider != auth.ProviderGitHub || id.ProviderUserID == "" || id.Login == "" {
			continue
		}
		return pairing.GitIdentity{Name: cmp.Or(id.Name, id.Login), Email: id.ProviderUserID + "+" + id.Login + "@users.noreply.github.com"}, nil
	}
	return pairing.GitIdentity{}, fmt.Errorf("%w: no GitHub sign-in", apperrs.ErrNotFound)
}

// RunShell is pairing's seam for running a command on a computer through its runner.
func (r *runnerComputers) RunShell(ctx context.Context, computerID string, run shelljob.Run, sink shelljob.Sink) error {
	h := r.handler.Load()
	if h == nil {
		return apperrs.Retryable(errors.New("the runner handler has not started"))
	}
	err := h.RunShell(ctx, computerID, runner.ShellRun{ID: run.ID, Shell: run.Shell, Script: run.Command, Cwd: run.Cwd, Timeout: run.Timeout}, runner.JobSink(sink))
	if errors.Is(err, runner.ErrCannotRunShell) {
		return fmt.Errorf("%w: the Nexul app on it is too old to run commands; it updates itself, then try again", apperrs.ErrConflict)
	}
	return err
}

// CancelShell is pairing's seam for stopping a running command.
func (r *runnerComputers) CancelShell(ctx context.Context, jobID string) error {
	h := r.handler.Load()
	if h == nil {
		return apperrs.Retryable(errors.New("the runner handler has not started"))
	}
	return h.CancelShell(ctx, jobID)
}

// OpenTerminal is pairing's seam for opening a terminal on a computer through its runner.
func (r *runnerComputers) OpenTerminal(ctx context.Context, computerID, id string, size shelljob.TerminalSize) (shelljob.TerminalStream, error) {
	h := r.handler.Load()
	if h == nil {
		return nil, apperrs.Retryable(errors.New("the runner handler has not started"))
	}
	stream, err := h.OpenTerminal(ctx, computerID, id, size)
	if errors.Is(err, runner.ErrCannotOpenTerminal) {
		return nil, fmt.Errorf("%w: the Nexul app on it is too old to open a terminal; it updates itself, then try again", apperrs.ErrConflict)
	}
	return stream, err
}
