package main

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/harness/harnesstest"
	"github.com/otal-labs/nexul/internal/pairing"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/toolrules"
	"github.com/otal-labs/nexul/internal/plays"
)

// keptRules is a computer that keeps the rules a run is held to; lost is one that has them no more.
type keptRules struct {
	pairing.RuleKeeper
	held []string
	lost bool
}

func (k *keptRules) RuleHook(context.Context, string) (harness.Hook, error) {
	return harness.Hook{Command: "ask-first"}, nil
}

func (k *keptRules) HoldRules(_ context.Context, _, _ string, rules []toolrules.Rule, _ bool) error {
	k.held = nil
	for _, r := range rules {
		k.held = append(k.held, r.Pattern)
	}
	return nil
}

func (k *keptRules) LookAtRules(context.Context, string, string, int) (bool, []pairing.RuleRefusal, error) {
	if k.lost {
		return false, nil, apperrs.ErrNotFound
	}
	return true, nil, nil
}

func (k *keptRules) ReleaseRules(context.Context, string, string) error { return nil }

// TestIntegration_ACallsSummaryIsHeldToTheRulesForAgents: what it reads is what anyone in the call said, and it has a shell, so
// the workspace's rules and those of the thread's project are on its computer before the prompt is.
func TestIntegration_ACallsSummaryIsHeldToTheRulesForAgents(t *testing.T) {
	t.Parallel()
	keeper := &keptRules{}
	client := &harnesstest.Client{
		ListProvidersFn: func(context.Context, harness.Session) ([]harness.Provider, error) {
			return []harness.Provider{{ID: "provider", Driver: "provider", Name: "Provider"}}, nil
		},
		OpenGuestFn: func(context.Context, harness.Session, string, string, string, string) (string, error) {
			return "own", nil
		},
		StartTurnFn: func(ctx context.Context, target harness.Target, _ string, _ harness.TurnPrompts) (harness.StartResult, error) {
			target.Opening("session-1")
			if target.Hold != nil {
				if err := target.Hold(ctx, "session-1"); err != nil {
					return harness.StartResult{}, err
				}
			}
			updates := make(chan harness.Update, 3)
			updates <- harness.Update{Activity: &harness.Activity{Kind: harness.ActivityToolCall, Tool: "Shell", Summary: "ls"}}
			updates <- harness.Update{Snapshot: &harness.Snapshot{MessageID: "m-1", Text: "Ship Friday"}}
			updates <- harness.Update{Terminal: &harness.TurnResult{State: harness.TurnDone}}
			return harness.StartResult{SessionID: "session-1", Updates: updates}, nil
		},
		TakeBackFn: func(context.Context, harness.Target) (string, error) { return "", nil },
	}
	f, _, runner, _ := newPlayLocationFixture(t, client, harness.Session{ServerURL: "https://example.com", BearerToken: "test-token"})
	client.ListProjectsFn = func(context.Context, harness.Session) ([]harness.Project, error) {
		return []harness.Project{{ID: "checkout-a", Title: "A", Path: "/work/app"}}, nil
	}
	ctx := as(uOwner)
	_, err := f.store.Settings.Set(ctx, "https://nexul.example.com")
	require.NoError(t, err)
	_, err = f.db.ExecContext(ctx, `UPDATE pairing_computers SET chat_project_id = 'checkout-a'`)
	require.NoError(t, err)
	runner.SetRules(f.store.RunRules)
	rules := &runRules{}
	rules.runner.Store(runner)
	svc := pairing.NewService(pairing.Config{Repo: f.store.Pairing, Harnesses: harnesstest.Registry(client), EncryptionKey: switchTestKey, Projects: f.svc.accessSvc,
		Instance: dnsSettingsAdapter{f.store.Settings}, RunTokens: pairingMCPTokens{auth: f.svc.authSvc}, Rules: rules, RuleKeeper: keeper})
	sums := transcriptSummaries{chat: f.svc.chatSvc, plays: f.svc.playsSvc, pairing: svc, tickets: f.store.Tickets, docs: f.store.Docs}
	_, err = f.db.ExecContext(ctx, `UPDATE plays SET enabled = 1 WHERE builtin_key = ?`, plays.SummariseCallKey)
	require.NoError(t, err)
	_, err = runner.AddRunRule(ctx, wsDefault, "", toolrules.Rule{Kind: toolrules.KindCommand, Pattern: "git push"})
	require.NoError(t, err)
	_, err = runner.AddRunRule(ctx, wsDefault, f.ticket.ProjectID, toolrules.Rule{Kind: toolrules.KindPath, Pattern: ".env"})
	require.NoError(t, err)
	thread, err := f.svc.chatSvc.GetOrCreateTicketThread(ctx, wsDefault, f.ticket.ID, uOwner)
	require.NoError(t, err)

	text, err := sums.Write(ctx, uOwner, f.channel.ID, "Call summary", "Summarise.")
	require.NoError(t, err)
	assert.Equal(t, "Ship Friday", text)
	assert.Equal(t, []string{"git push"}, keeper.held, "a channel is in no project")
	assert.Equal(t, "ask-first", client.GuestHook.Command)

	_, err = sums.Write(ctx, uOwner, thread.ID, "Call summary", "Summarise.")
	require.NoError(t, err)
	assert.Equal(t, []string{"git push", ".env"}, keeper.held)

	keeper.lost = true
	_, err = sums.Write(ctx, uOwner, f.channel.ID, "Call summary", "Summarise.")
	require.ErrorContains(t, err, "rules this run is held to are no longer on its computer")
}
