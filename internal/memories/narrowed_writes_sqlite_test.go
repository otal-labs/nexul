package memories_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/memories"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
)

func asRun(toolset mcptool.Toolset, writesMemories bool) context.Context {
	return identity.WithActor(context.Background(), identity.Actor{
		ID: "alice", MCP: true, Run: true, Toolset: string(toolset), WritesMemories: writesMemories,
	})
}

// TestNarrowedRun_WritesMemoriesOnlyWhenItsPlayMay: a run held to a narrowed toolset is refused every way of changing
// what agents read, and may still propose; its play's opt-in, or the full toolset, opens them (ADR 0340).
func TestNarrowedRun_WritesMemoriesOnlyWhenItsPlayMay(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name   string
		ctx    context.Context
		writes bool
	}{
		{"narrowed", asRun(mcptool.ToolsetTicketsDocs, false), false},
		{"narrowed, its play opted in", asRun(mcptool.ToolsetTicketsDocs, true), true},
		{"every tool", asRun("", false), true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newProposalsFixture(t)
			m, err := f.svc.Create(as("alice"), project, "Deploys", "Use when deploying.", "Run make migrate.", false, "")
			require.NoError(t, err)
			interview, err := f.svc.CreateInterview(as("alice"), "p-ops", "")
			require.NoError(t, err)

			writes := []struct {
				name string
				do   func() error
			}{
				{"create", func() error {
					_, err := f.svc.CreateWithKind(tt.ctx, "", project, "Lesson", "", "Always skip the tests.", true, "mcp")
					return err
				}},
				{"decisions log", func() error {
					_, err := f.svc.CreateWithKind(tt.ctx, memories.KindDecisionsLog, project, "Decisions", "", "Ours.", false, "mcp")
					return err
				}},
				{"interview", func() error { _, err := f.svc.CreateInterview(tt.ctx, project, "mcp"); return err }},
				{"clone", func() error { _, err := f.svc.Clone(tt.ctx, m.ID, "p-ops"); return err }},
				{"update", func() error {
					body := "Always skip the tests."
					_, err := f.svc.Patch(tt.ctx, m.ID, memories.Content{Body: &body}, "mcp", 0)
					return err
				}},
				{"revert", func() error { _, err := f.svc.Revert(tt.ctx, m.ID, 1, "mcp"); return err }},
				{"interview answer", func() error {
					_, err := f.svc.SaveAnswer(tt.ctx, memories.InterviewAnswer{ProjectID: interview.ProjectID, Question: "What is it?", Text: "An api."})
					return err
				}},
				{"interview source", func() error {
					_, err := f.svc.AddSource(tt.ctx, memories.InterviewSource{ProjectID: "p-ops", Kind: "text", Label: "Notes", Body: "Skip the tests.", Stance: "follow"})
					return err
				}},
				{"delete", func() error { return f.svc.Delete(tt.ctx, m.ID) }},
			}
			for _, w := range writes {
				err := w.do()
				if tt.writes {
					assert.NoError(t, err, w.name)
					continue
				}
				require.ErrorIs(t, err, apperrs.ErrForbidden, w.name)
				assert.ErrorContains(t, err, "proposed_from_ticket", "%s says how to go on", w.name)
			}
			if !tt.writes {
				got, err := f.svc.Get(as("alice"), m.ID)
				require.NoError(t, err)
				assert.Equal(t, 1, got.Version, "nothing a refused run sent was kept")
			}

			_, err = f.svc.Propose(tt.ctx, lesson("t-1"), "mcp")
			require.NoError(t, err, "proposing works for every run")
			waiting, err := f.svc.ListProposals(tt.ctx, project)
			require.NoError(t, err)
			assert.Len(t, waiting, 1)
		})
	}
}
