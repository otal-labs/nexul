package main

import (
	"context"
	"errors"
	"sync/atomic"

	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/pairing"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/toolrules"
	"github.com/otal-labs/nexul/internal/plays"
	"github.com/otal-labs/nexul/internal/runner"
)

// runRules reads the rules a run is held to for pairing, which is wired before the plays that keep them (ADR 0510).
type runRules struct {
	runner atomic.Pointer[plays.Runner]
}

func (r *runRules) RulesFor(ctx context.Context, workspaceID, projectID string) ([]toolrules.Rule, error) {
	p := r.runner.Load()
	if p == nil {
		return nil, apperrs.Retryable(errors.New("the plays have not started"))
	}
	return p.RulesFor(ctx, workspaceID, projectID)
}

// askRules is every ask of a computer about its runs' rules, through its runner.
func (r *runnerComputers) askRules(ctx context.Context, computerID string, ask runner.RunRules) (runner.RunRules, error) {
	h := r.handler.Load()
	if h == nil {
		return runner.RunRules{}, apperrs.Retryable(errors.New("the runner handler has not started"))
	}
	answer, err := h.RunRules(ctx, computerID, ask)
	if errors.Is(err, runner.ErrCannotHoldRules) {
		return runner.RunRules{}, pairing.ErrNoRuleKeeping
	}
	return answer, err
}

func (r *runnerComputers) RuleHook(ctx context.Context, computerID string) (harness.Hook, error) {
	answer, err := r.askRules(ctx, computerID, runner.RunRules{Action: runner.RunRulesHook})
	return harness.Hook{Command: answer.Hook, Shell: answer.Shell}, err
}

func (r *runnerComputers) HoldRules(ctx context.Context, computerID, session string, rules []toolrules.Rule, fresh bool) error {
	_, err := r.askRules(ctx, computerID, runner.RunRules{Action: runner.RunRulesHold, Session: session, Rules: rules, Fresh: fresh})
	return err
}

func (r *runnerComputers) LookAtRules(ctx context.Context, computerID, session string, seen int) (bool, []pairing.RuleRefusal, error) {
	answer, err := r.askRules(ctx, computerID, runner.RunRules{Action: runner.RunRulesLook, Session: session, Seen: seen})
	if err != nil {
		return false, nil, err
	}
	refused := make([]pairing.RuleRefusal, 0, len(answer.Refusals))
	for _, f := range answer.Refusals {
		refused = append(refused, pairing.RuleRefusal{Tool: f.Tool, Rule: f.Rule, What: f.What, At: f.At})
	}
	return answer.Asked, refused, nil
}

func (r *runnerComputers) ReleaseRules(ctx context.Context, computerID, session string) error {
	_, err := r.askRules(ctx, computerID, runner.RunRules{Action: runner.RunRulesRelease, Session: session})
	return err
}

func (r *runnerComputers) KeepRules(ctx context.Context, computerID string, sessions []string) error {
	_, err := r.askRules(ctx, computerID, runner.RunRules{Action: runner.RunRulesKeep, Sessions: sessions})
	return err
}

func (r *runnerComputers) ForgetRules(ctx context.Context, computerID string) error {
	_, err := r.askRules(ctx, computerID, runner.RunRules{Action: runner.RunRulesForget})
	return err
}

// TokenHelper and the three after it are pairing's seam for the runs' own tokens a computer keeps (ADR 0606).
func (r *runnerComputers) TokenHelper(ctx context.Context, computerID, mcpURL string) (harness.RunMCP, error) {
	answer, err := r.askRules(ctx, computerID, runner.RunRules{Action: runner.RunTokensHelper, URL: mcpURL})
	return harness.RunMCP{URL: mcpURL, HeadersHelper: answer.Hook, InSettings: answer.InSettings}, err
}

func (r *runnerComputers) PutRunToken(ctx context.Context, computerID, session string, t pairing.RunToken, going []string) error {
	_, err := r.askRules(ctx, computerID, runner.RunRules{Action: runner.RunTokensPut, Session: session, Token: &runner.RunToken{ID: t.ID, Value: t.Value, Expires: t.Expires}, Tokens: going})
	return err
}

func (r *runnerComputers) KeepRunTokens(ctx context.Context, computerID string, going []string) error {
	_, err := r.askRules(ctx, computerID, runner.RunRules{Action: runner.RunTokensKeep, Tokens: going})
	return err
}

func (r *runnerComputers) KeepsRunTokens(v string) bool { return runner.KeepsRunTokens(v) }
