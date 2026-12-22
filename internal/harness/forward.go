package harness

import (
	"context"
	"errors"
)

// Forward is from until it returns a *MovedError: session calls then run moved once and retry on to; Pair and Version retry on to.
func Forward(from, to Client, moved func(ctx context.Context, s Session, to Kind) error) Client {
	return forward{from: from, to: to, moved: moved}
}

type forward struct {
	from, to Client
	moved    func(ctx context.Context, s Session, to Kind) error
}

func follow[T any](ctx context.Context, f forward, s Session, call func(Client) (T, error)) (T, error) {
	out, err := call(f.from)
	var moved *MovedError
	if !errors.As(err, &moved) {
		return out, err
	}
	if err := f.moved(ctx, s, moved.To); err != nil {
		var zero T
		return zero, err
	}
	return call(f.to)
}

func retry[T any](f forward, call func(Client) (T, error)) (T, error) {
	out, err := call(f.from)
	var moved *MovedError
	if !errors.As(err, &moved) {
		return out, err
	}
	return call(f.to)
}

func (f forward) Kind() Kind { return f.from.Kind() }

func (f forward) Pair(ctx context.Context, serverURL, secret string) (PairResult, error) {
	return retry(f, func(c Client) (PairResult, error) { return c.Pair(ctx, serverURL, secret) })
}

func (f forward) Version(ctx context.Context, serverURL string) (string, error) {
	return retry(f, func(c Client) (string, error) { return c.Version(ctx, serverURL) })
}

func (f forward) ListProjects(ctx context.Context, s Session) ([]Project, error) {
	return follow(ctx, f, s, func(c Client) ([]Project, error) { return c.ListProjects(ctx, s) })
}

func (f forward) CloneProject(ctx context.Context, s Session, title, remoteURL, path string) (Project, error) {
	return follow(ctx, f, s, func(c Client) (Project, error) { return c.CloneProject(ctx, s, title, remoteURL, path) })
}

func (f forward) CreateProject(ctx context.Context, s Session, title, path string) (Project, error) {
	return follow(ctx, f, s, func(c Client) (Project, error) { return c.CreateProject(ctx, s, title, path) })
}

func (f forward) CanClone(ctx context.Context, s Session) (bool, error) {
	return follow(ctx, f, s, func(c Client) (bool, error) { return c.CanClone(ctx, s) })
}

func (f forward) CanCheckFolders(ctx context.Context, s Session) (bool, error) {
	return follow(ctx, f, s, func(c Client) (bool, error) { return c.CanCheckFolders(ctx, s) })
}

func (f forward) ListProviders(ctx context.Context, s Session) ([]Provider, error) {
	return follow(ctx, f, s, func(c Client) ([]Provider, error) { return c.ListProviders(ctx, s) })
}

func (f forward) ListAllProviders(ctx context.Context, s Session) (ProviderList, error) {
	return follow(ctx, f, s, func(c Client) (ProviderList, error) { return c.ListAllProviders(ctx, s) })
}

func (f forward) Hold(ctx context.Context, s Session) (Conn, error) {
	return follow(ctx, f, s, func(c Client) (Conn, error) { return c.Hold(ctx, s) })
}

func (f forward) StartTurn(ctx context.Context, t Target, title string, prompts TurnPrompts) (StartResult, error) {
	return follow(ctx, f, t.Session, func(c Client) (StartResult, error) { return c.StartTurn(ctx, t, title, prompts) })
}

func (f forward) Watch(ctx context.Context, t Target) (StartResult, error) {
	return follow(ctx, f, t.Session, func(c Client) (StartResult, error) { return c.Watch(ctx, t) })
}

func (f forward) Interrupt(ctx context.Context, t Target) error {
	_, err := follow(ctx, f, t.Session, func(c Client) (struct{}, error) { return struct{}{}, c.Interrupt(ctx, t) })
	return err
}

func (f forward) TakeBack(ctx context.Context, t Target) (string, error) {
	return follow(ctx, f, t.Session, func(c Client) (string, error) { return c.TakeBack(ctx, t) })
}

func (f forward) Answer(ctx context.Context, t Target, requestID string, answer QuestionAnswer) error {
	_, err := follow(ctx, f, t.Session, func(c Client) (struct{}, error) { return struct{}{}, c.Answer(ctx, t, requestID, answer) })
	return err
}

func (f forward) Settle(ctx context.Context, t Target) error {
	_, err := follow(ctx, f, t.Session, func(c Client) (struct{}, error) { return struct{}{}, c.Settle(ctx, t) })
	return err
}

func (f forward) Steer(ctx context.Context, t Target) error {
	_, err := follow(ctx, f, t.Session, func(c Client) (struct{}, error) { return struct{}{}, c.Steer(ctx, t) })
	return err
}
