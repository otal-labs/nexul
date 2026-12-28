package pairing

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/harness"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
)

// nothingHeld is a doc no one has: a turn held to it can read and write nothing over MCP (ADR 0343, ADR 0558).
const nothingHeld = eventbus.HeldDoc + "none"

// TextTurn is one prompt answered as text: whose computer runs it, whose rules hold it, and the model it asks for, empty
// for the person's.
type TextTurn struct {
	UserID, WorkspaceID, ProjectID string
	Title, Prompt                  string
	Provider, Model                string
	ModelOptions                   []harness.OptionSetting
}

// RunText has an agent answer t's prompt in one turn of its own on its person's own first ready computer, in its chat folder, and
// returns its last message. Its token reaches nothing in Nexul, since the prompt holds what it works from. No conversation
// and no trail records it; ctx ending takes it back. It still has a shell there, so the workspace's and project's rules for
// agents hold it like any run (ADR 0510).
func (s *Service) RunText(ctx context.Context, t TextTurn) (string, error) {
	resolved, err := s.ResolveTargetOverride(ctx, t.UserID, "", "", t.Provider, t.Model, t.ModelOptions)
	if err != nil {
		return "", err
	}
	if resolved.Computer.UserID != t.UserID {
		return "", fmt.Errorf("%w: this runs only on a computer of your own, and none is ready", apperrs.ErrConflict)
	}
	client, err := s.client(resolved.Computer.Kind)
	if err != nil {
		return "", err
	}
	target := harness.Target{
		Session: resolved.Computer.Session(), ProjectID: resolved.HarnessProjectID, Provider: resolved.Provider, Model: resolved.Model,
		ModelOptions: resolved.ModelOptions, TurnID: ids.New(),
	}
	turnID := target.TurnID
	target.Opening = func(sessionID string) { target.SessionID = sessionID }
	held, err := s.HoldRun(ctx, t.WorkspaceID, t.ProjectID, resolved.Computer, &target, false)
	if err != nil {
		return "", err
	}
	agentDone := true
	defer func() { held.End(ctx, agentDone) }()
	ctx = eventbus.WithHeldTo(ctx, []string{nothingHeld})
	closeRun, err := s.OpenGuestRun(ctx, t.UserID, resolved.Computer, client, &target, mcptool.ToolsetReadOnly)
	if err != nil {
		return "", err
	}
	defer closeRun(context.WithoutCancel(ctx))
	text, err := followText(ctx, client, &target, t.Title, t.Prompt, held)
	if err == nil {
		if settleErr := client.Settle(ctx, target); settleErr != nil {
			logging.FromCtx(ctx).Warn("settle a one-off turn's thread", "session", target.SessionID, "error", settleErr)
		}
		return text, nil
	}
	if target.SessionID != "" {
		// The turn asked for no worktree, so none is waited for.
		endErr := s.EndCase(ctx, t.UserID, resolved.Computer.ID, target.SessionID, turnID, time.Time{})
		agentDone = endErr == nil
		err = errors.Join(err, endErr)
	}
	return "", err
}

func followText(ctx context.Context, client harness.Client, target *harness.Target, title, prompt string, held *HeldRun) (string, error) {
	started, err := client.StartTurn(ctx, *target, title, harness.TurnPrompts{Full: prompt, Incremental: prompt})
	if err != nil {
		return "", errors.Join(context.Cause(ctx), err)
	}
	target.SessionID = started.SessionID
	text := ""
	for {
		select {
		case <-ctx.Done():
			return "", context.Cause(ctx)
		case u, ok := <-started.Updates:
			if !ok {
				return "", fmt.Errorf("%w: T3 Code closed the turn without a result", apperrs.ErrConflict)
			}
			if u.Question != nil || u.Secret != nil {
				return "", fmt.Errorf("%w: the agent stopped to ask a question, which nobody sees here", apperrs.ErrConflict)
			}
			if u.Activity != nil {
				if _, err := held.Check(ctx, *u.Activity); err != nil {
					return "", fmt.Errorf("%w: %w", apperrs.ErrConflict, err)
				}
			}
			if u.Snapshot != nil && u.Snapshot.Text != "" {
				text = u.Snapshot.Text
			}
			if u.Terminal == nil {
				continue
			}
			if u.Terminal.State != harness.TurnDone {
				// Its own reason stays in T3 Code: it can quote the prompt, which holds what people said.
				return "", fmt.Errorf("%w: the agent's turn ended %s; its thread in T3 Code says why", apperrs.ErrConflict, u.Terminal.State)
			}
			if strings.TrimSpace(text) == "" {
				return "", fmt.Errorf("%w: the agent wrote nothing", apperrs.ErrConflict)
			}
			return text, nil
		}
	}
}
