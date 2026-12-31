// Package t3clientv2 is the harness.Client for T3 Code servers on orchestration protocol 2, over the t3rpc transport.
package t3clientv2

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"sync"

	"github.com/otal-labs/nexul/internal/harness"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/version"
	"github.com/otal-labs/nexul/internal/t3rpc"
)

// protocol is the orchestration protocol this client speaks.
const protocol = 2

// Harness is the harness.Client for T3 Code servers running T3's orchestrator V2.
type Harness struct {
	Options t3rpc.Options
	// turns maps a turnKey to the *runningTurn watching it, for Stop.
	turns sync.Map
}

// turnKey names one turn on a thread by the message id whose run it watches, since several turns can share a thread.
type turnKey struct{ threadID, messageID string }

// NewHarness wires a Harness dialing real T3 servers.
func NewHarness(opts t3rpc.Options) *Harness {
	return &Harness{Options: opts}
}

// Kind implements harness.Client.
func (h *Harness) Kind() harness.Kind { return harness.KindT3CodeV2 }

// Pair implements harness.Client; it reads the descriptor first, so a protocol-1 server never spends the one-time token.
func (h *Harness) Pair(ctx context.Context, serverURL, secret string) (harness.PairResult, error) {
	serverVersion, err := h.Version(ctx, serverURL)
	if err != nil {
		return harness.PairResult{}, err
	}
	token, expiresIn, err := t3rpc.Exchange(ctx, h.Options.HTTPClient, serverURL, secret)
	if err != nil {
		return harness.PairResult{}, fmt.Errorf("exchange pairing token: %w", err)
	}
	return harness.PairResult{BearerToken: token, ExpiresIn: expiresIn, Version: serverVersion, Kind: harness.KindT3CodeV2}, nil
}

// Version implements harness.Client via the unauthenticated well-known probe, refusing any protocol but 2.
func (h *Harness) Version(ctx context.Context, serverURL string) (string, error) {
	d, err := t3rpc.Describe(ctx, h.Options.HTTPClient, serverURL)
	if err != nil {
		return "", fmt.Errorf("read T3 version: %w", err)
	}
	if err := refusal(t3rpc.Host(serverURL), d.Protocol); err != nil {
		return "", err
	}
	return d.ServerVersion, nil
}

// ListProjects implements harness.Client: connect, read the registry, close.
func (h *Harness) ListProjects(ctx context.Context, s harness.Session) (projects []harness.Project, err error) {
	c, err := h.connect(ctx, s)
	if err != nil {
		return nil, err
	}
	defer func() {
		err = errors.Join(err, c.Close())
	}()
	return c.ListProjects(ctx)
}

// CloneProject implements harness.Client: connect, clone and wait for it, close.
func (h *Harness) CloneProject(ctx context.Context, s harness.Session, title, remoteURL, path string) (project harness.Project, err error) {
	c, err := h.connect(ctx, s)
	if err != nil {
		return harness.Project{}, err
	}
	defer func() {
		err = errors.Join(err, c.Close())
	}()
	return c.CloneProject(ctx, title, remoteURL, path)
}

// CreateProject implements harness.Client: connect, register the project, close.
func (h *Harness) CreateProject(ctx context.Context, s harness.Session, title, path string) (project harness.Project, err error) {
	c, err := h.connect(ctx, s)
	if err != nil {
		return harness.Project{}, err
	}
	defer func() {
		err = errors.Join(err, c.Close())
	}()
	return c.CreateProject(ctx, title, path)
}

// CanClone implements harness.Client from the scopes T3 granted the session.
func (h *Harness) CanClone(ctx context.Context, s harness.Session) (bool, error) {
	return t3rpc.CanClone(ctx, h.Options.HTTPClient, s.ServerURL, s.BearerToken)
}

// CanCheckFolders implements harness.Client from the scopes T3 granted the session.
func (h *Harness) CanCheckFolders(ctx context.Context, s harness.Session) (bool, error) {
	return t3rpc.CanCheckFolders(ctx, h.Options.HTTPClient, s.ServerURL, s.BearerToken)
}

// ListProviders implements harness.Client: connect, parse the handshake config, close.
func (h *Harness) ListProviders(ctx context.Context, s harness.Session) ([]harness.Provider, error) {
	providers, err := h.everyProvider(ctx, s)
	return withoutRuled(providers), err
}

// everyProvider is ListProviders with the instances Nexul keeps for runs held to rules.
func (h *Harness) everyProvider(ctx context.Context, s harness.Session) (providers []harness.Provider, err error) {
	c, err := h.connect(ctx, s)
	if err != nil {
		return nil, err
	}
	defer func() {
		err = errors.Join(err, c.Close())
	}()
	return c.Providers()
}

// ListAllProviders implements harness.Client from the same handshake config as ListProviders.
func (h *Harness) ListAllProviders(ctx context.Context, s harness.Session) (list harness.ProviderList, err error) {
	c, err := h.connect(ctx, s)
	if err != nil {
		return harness.ProviderList{}, err
	}
	defer func() {
		err = errors.Join(err, c.Close())
	}()
	list, err = c.ProviderList()
	list.Usable, list.Missing = withoutRuled(list.Usable), withoutRuled(list.Missing)
	return list, err
}

// Hold implements harness.Client: the WebSocket itself is the presence signal T3 shows for a paired client.
func (h *Harness) Hold(ctx context.Context, s harness.Session) (harness.Conn, error) {
	c, err := h.connect(ctx, s)
	if err != nil {
		return nil, err
	}
	return c, nil
}

// threadCommand is a command that names only its thread: thread.settle, whose settledAt is optional, and queue.resume.
type threadCommand struct {
	Type      string `json:"type"`
	CommandID string `json:"commandId"`
	ThreadID  string `json:"threadId"`
}

// SessionFolder implements harness.FolderTeller: the worktree T3 bound the thread to.
func (h *Harness) SessionFolder(ctx context.Context, target harness.Target) (folder string, err error) {
	c, err := h.connect(ctx, target.Session)
	if err != nil {
		return "", err
	}
	defer func() {
		err = errors.Join(err, c.Close())
	}()
	p, err := readProjection(ctx, c, target.SessionID)
	if err != nil || p.Thread.WorktreePath == nil {
		return "", err
	}
	return *p.Thread.WorktreePath, nil
}

// Settle implements harness.Client; handed-off child threads are hidden by T3 itself, so only target's thread settles.
func (h *Harness) Settle(ctx context.Context, target harness.Target) (err error) {
	if target.SessionID == "" {
		return fmt.Errorf("%w: no session to settle", apperrs.ErrInvalid)
	}
	c, err := h.connect(ctx, target.Session)
	if err != nil {
		return err
	}
	defer func() {
		err = errors.Join(err, c.Close())
	}()
	_, err = c.Call(ctx, "orchestration.dispatchCommand", threadCommand{Type: "thread.settle", CommandID: ids.New(), ThreadID: target.SessionID})
	if err != nil {
		return fmt.Errorf("settle t3 thread: %w", err)
	}
	return nil
}

// connect refuses on the handshake's protocol, because a protocol-1 T3 accepts a protocol-2 dial and speaks protocol 1.
func (h *Harness) connect(ctx context.Context, s harness.Session) (*t3rpc.Conn, error) {
	opts := h.Options
	opts.Query = url.Values{"orchestrationProtocol": {strconv.Itoa(protocol)}, "clientAppVersion": {"nexul/" + version.Version}}
	where := t3rpc.ComputerName(s)
	c, err := t3rpc.Connect(ctx, s, opts)
	var mismatch *t3rpc.ProtocolMismatchError
	if errors.As(err, &mismatch) {
		// Only a server past protocol 2 answers a protocol-2 dial with 426 Upgrade Required.
		return nil, t3rpc.NewerNeeded(where)
	}
	if err != nil {
		return nil, err
	}
	if err := refusal(where, c.Protocol()); err != nil {
		_ = c.Close() //nolint:errcheck // the refusal is the error worth reporting
		return nil, err
	}
	return c, nil
}

// refusal is the ErrProtocol for a T3 Code on where speaking protocol p, nil when p is the one this client speaks.
func refusal(where string, p int) error {
	if p > protocol {
		return t3rpc.NewerNeeded(where)
	}
	if p < protocol {
		return harness.ProtocolRefusal(fmt.Sprintf("T3 Code on %s went back to its old orchestrator; Nexul only moves forward. Update T3 Code there.", where))
	}
	return nil
}

var _ harness.Client = (*Harness)(nil)
