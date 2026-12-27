// Package harnesstest is the one in-memory harness.Client every domain test uses instead of its own fake.
package harnesstest

import (
	"context"
	"fmt"
	"slices"

	"github.com/otal-labs/nexul/internal/harness"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// Client implements harness.Client with per-method function fields; an unset field returns the zero value and nil.
type Client struct {
	KindValue          harness.Kind
	PairFn             func(ctx context.Context, serverURL, secret string) (harness.PairResult, error)
	VersionFn          func(ctx context.Context, serverURL string) (string, error)
	ListProjectsFn     func(ctx context.Context, s harness.Session) ([]harness.Project, error)
	CloneProjectFn     func(ctx context.Context, s harness.Session, title, remoteURL, path string) (harness.Project, error)
	CanCloneFn         func(ctx context.Context, s harness.Session) (bool, error)
	CanCheckFoldersFn  func(ctx context.Context, s harness.Session) (bool, error)
	CreateProjectFn    func(ctx context.Context, s harness.Session, title, path string) (harness.Project, error)
	ListProvidersFn    func(ctx context.Context, s harness.Session) ([]harness.Provider, error)
	ListAllProvidersFn func(ctx context.Context, s harness.Session) (harness.ProviderList, error)
	HoldFn             func(ctx context.Context, s harness.Session) (harness.Conn, error)
	StartTurnFn        func(ctx context.Context, t harness.Target, title string, prompts harness.TurnPrompts) (harness.StartResult, error)
	WatchFn            func(ctx context.Context, t harness.Target) (harness.StartResult, error)
	InterruptFn        func(ctx context.Context, t harness.Target) error
	TakeBackFn         func(ctx context.Context, t harness.Target) (string, error)
	AnswerFn           func(ctx context.Context, t harness.Target, requestID string, answer harness.QuestionAnswer) error
	AnswerSecretFn     func(ctx context.Context, t harness.Target, requestID, secret string) error
	SettleFn           func(ctx context.Context, t harness.Target) error
	SteerFn            func(ctx context.Context, t harness.Target) error
	SessionFolderFn    func(ctx context.Context, t harness.Target) (string, error)
	// OpenGuestFn makes a run's own provider instance; unset, the computer cannot, as an older orchestrator.
	OpenGuestFn  func(ctx context.Context, s harness.Session, base, mcpURL, token, label string) (string, error)
	CloseGuestFn func(ctx context.Context, s harness.Session, instanceID string) error
	// OpenRuledFn makes the instance for runs held to rules; unset, the computer cannot, as an older orchestrator.
	OpenRuledFn func(ctx context.Context, s harness.Session, base string, hook harness.Hook, mcp harness.RunMCP, idle bool) (string, error)
	// RetireRuledFn takes the hook out of it; unset, there is none.
	RetireRuledFn func(ctx context.Context, s harness.Session) error
	// ListSessionsFn reads how each session stands; unset, none is going.
	ListSessionsFn func(ctx context.Context, s harness.Session) ([]harness.SessionUpdate, error)
	// GuestHook is the hook the last OpenGuest was given.
	GuestHook harness.Hook
	// GoneFolders are the ids of projects whose folder was deleted: ListProjects leaves them out, as T3's list does.
	GoneFolders map[string]bool
}

// Registry wraps c as the sole client of its kind (KindT3Code when unset).
func Registry(c *Client) harness.Registry {
	if c.KindValue == "" {
		c.KindValue = harness.KindT3Code
	}
	return harness.Registry{c.KindValue: c}
}

func (c *Client) Kind() harness.Kind { return c.KindValue }

// OpenGuest makes a run's own instance through OpenGuestFn; unset, it refuses as a computer that cannot.
func (c *Client) OpenGuest(ctx context.Context, s harness.Session, base, mcpURL, token, label string, hook harness.Hook) (string, error) {
	c.GuestHook = hook
	if c.OpenGuestFn == nil {
		return "", fmt.Errorf("%w: this computer makes no instances of a run's own", apperrs.ErrConflict)
	}
	return c.OpenGuestFn(ctx, s, base, mcpURL, token, label)
}

// HandsRunTokens is whether OpenRuledFn is set and base is not NoTokens.
func (c *Client) HandsRunTokens(_ context.Context, _ harness.Session, base string) (bool, error) {
	return c.OpenRuledFn != nil && base != NoTokens, nil
}

// NoTokens is a provider whose agent can't be handed a run's own token.
const NoTokens = "no-tokens"

// OpenRuled makes the instance for runs held to rules through OpenRuledFn; unset, it refuses as a computer that cannot.
func (c *Client) OpenRuled(ctx context.Context, s harness.Session, base string, hook harness.Hook, mcp harness.RunMCP, idle bool) (string, error) {
	if c.OpenRuledFn == nil {
		return "", fmt.Errorf("%w: this computer holds no run to rules", apperrs.ErrConflict)
	}
	return c.OpenRuledFn(ctx, s, base, hook, mcp, idle)
}

// ListSessions is ListSessionsFn's answer, none going when unset.
func (c *Client) ListSessions(ctx context.Context, s harness.Session) ([]harness.SessionUpdate, error) {
	if c.ListSessionsFn == nil {
		return nil, nil
	}
	return c.ListSessionsFn(ctx, s)
}

// RetireRuled runs RetireRuledFn when set.
func (c *Client) RetireRuled(ctx context.Context, s harness.Session) error {
	if c.RetireRuledFn == nil {
		return nil
	}
	return c.RetireRuledFn(ctx, s)
}

// CloseGuest removes an instance OpenGuest made, through CloseGuestFn when set.
func (c *Client) CloseGuest(ctx context.Context, s harness.Session, instanceID string) error {
	if c.CloseGuestFn == nil {
		return nil
	}
	return c.CloseGuestFn(ctx, s, instanceID)
}

// SessionFolder is SessionFolderFn's answer, "" when unset.
func (c *Client) SessionFolder(ctx context.Context, t harness.Target) (string, error) {
	if c.SessionFolderFn == nil {
		return "", nil
	}
	return c.SessionFolderFn(ctx, t)
}

func (c *Client) Pair(ctx context.Context, serverURL, secret string) (harness.PairResult, error) {
	if c.PairFn == nil {
		return harness.PairResult{}, nil
	}
	return c.PairFn(ctx, serverURL, secret)
}

func (c *Client) Version(ctx context.Context, serverURL string) (string, error) {
	if c.VersionFn == nil {
		return "", nil
	}
	return c.VersionFn(ctx, serverURL)
}

func (c *Client) ListProjects(ctx context.Context, s harness.Session) ([]harness.Project, error) {
	if c.ListProjectsFn == nil {
		return nil, nil
	}
	projects, err := c.ListProjectsFn(ctx, s)
	return slices.DeleteFunc(slices.Clone(projects), func(p harness.Project) bool { return c.GoneFolders[p.ID] }), err
}

func (c *Client) CloneProject(ctx context.Context, s harness.Session, title, remoteURL, path string) (harness.Project, error) {
	if c.CloneProjectFn == nil {
		return harness.Project{}, nil
	}
	return c.CloneProjectFn(ctx, s, title, remoteURL, path)
}

func (c *Client) CreateProject(ctx context.Context, s harness.Session, title, path string) (harness.Project, error) {
	if c.CreateProjectFn == nil {
		return harness.Project{}, nil
	}
	return c.CreateProjectFn(ctx, s, title, path)
}

func (c *Client) CanClone(ctx context.Context, s harness.Session) (bool, error) {
	if c.CanCloneFn == nil {
		return true, nil
	}
	return c.CanCloneFn(ctx, s)
}

func (c *Client) CanCheckFolders(ctx context.Context, s harness.Session) (bool, error) {
	if c.CanCheckFoldersFn == nil {
		return true, nil
	}
	return c.CanCheckFoldersFn(ctx, s)
}

func (c *Client) ListProviders(ctx context.Context, s harness.Session) ([]harness.Provider, error) {
	if c.ListProvidersFn == nil {
		return nil, nil
	}
	return c.ListProvidersFn(ctx, s)
}

// ListAllProviders lists ListProvidersFn's providers as usable when ListAllProvidersFn is unset.
func (c *Client) ListAllProviders(ctx context.Context, s harness.Session) (harness.ProviderList, error) {
	if c.ListAllProvidersFn != nil {
		return c.ListAllProvidersFn(ctx, s)
	}
	usable, err := c.ListProviders(ctx, s)
	return harness.ProviderList{Usable: usable}, err
}

func (c *Client) Hold(ctx context.Context, s harness.Session) (harness.Conn, error) {
	if c.HoldFn == nil {
		return nil, nil
	}
	return c.HoldFn(ctx, s)
}

func (c *Client) StartTurn(ctx context.Context, t harness.Target, title string, prompts harness.TurnPrompts) (harness.StartResult, error) {
	if c.StartTurnFn == nil {
		return harness.StartResult{}, nil
	}
	return c.StartTurnFn(ctx, t, title, prompts)
}

func (c *Client) Watch(ctx context.Context, t harness.Target) (harness.StartResult, error) {
	if c.WatchFn == nil {
		return harness.StartResult{}, nil
	}
	return c.WatchFn(ctx, t)
}

func (c *Client) Interrupt(ctx context.Context, t harness.Target) error {
	if c.InterruptFn == nil {
		return nil
	}
	return c.InterruptFn(ctx, t)
}

func (c *Client) TakeBack(ctx context.Context, t harness.Target) (string, error) {
	if c.TakeBackFn == nil {
		return "", nil
	}
	return c.TakeBackFn(ctx, t)
}

var _ harness.Client = (*Client)(nil)

func (c *Client) Answer(ctx context.Context, t harness.Target, requestID string, answer harness.QuestionAnswer) error {
	if c.AnswerFn == nil {
		return nil
	}
	return c.AnswerFn(ctx, t, requestID, answer)
}

func (c *Client) AnswerSecret(ctx context.Context, t harness.Target, requestID, secret string) error {
	if c.AnswerSecretFn == nil {
		return nil
	}
	return c.AnswerSecretFn(ctx, t, requestID, secret)
}

func (c *Client) Settle(ctx context.Context, t harness.Target) error {
	if c.SettleFn == nil {
		return nil
	}
	return c.SettleFn(ctx, t)
}

func (c *Client) Steer(ctx context.Context, t harness.Target) error {
	if c.SteerFn == nil {
		return nil
	}
	return c.SteerFn(ctx, t)
}
