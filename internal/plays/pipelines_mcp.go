package plays

import (
	"context"
	"errors"
	"fmt"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
)

type pipelineListIn struct {
	WorkspaceID string `json:"workspace_id,omitempty" jsonschema:"The workspace's id."`
	TicketID    string `json:"ticket_id,omitempty" jsonschema:"Instead: a ticket's id."`
	mcptool.PageArgs
}

type pipelineUpdateIn struct {
	ID          string           `json:"id,omitempty" jsonschema:"The pipeline to replace; omit to create one."`
	WorkspaceID string           `json:"workspace_id,omitempty" jsonschema:"For a new one: its workspace."`
	Name        string           `json:"name" jsonschema:"Its name, unique in the workspace."`
	Steps       []pipelineStepIn `json:"steps" jsonschema:"Every step in order, 1 to 20."`
}

type pipelineStepIn struct {
	PlayID string `json:"play_id,omitempty" jsonschema:"A ticket play's id."`
	Gate   string `json:"gate,omitempty" jsonschema:"Or a gate's name."`
	RoleID string `json:"role_id,omitempty" jsonschema:"The one role that decides the gate; omitted, whoever may change the ticket."`
}

func (s pipelineStepIn) step() PipelineStep {
	if s.PlayID != "" {
		return PipelineStep{Kind: PipelinePlay, PlayID: s.PlayID}
	}
	return PipelineStep{Kind: PipelineGate, Name: s.Gate, RoleID: s.RoleID}
}

type pipelineDeleteIn struct {
	ID string `json:"id" jsonschema:"The pipeline's id."`
}

// PipelineMCPTools list and change pipelines. No tool starts one or decides a gate: both are a person's (ADR 0391).
func PipelineMCPTools(r *Runner) []mcptool.Tool {
	return []mcptool.Tool{
		mcptool.New("pipeline_list", "List pipelines",
			"Lists a workspace's pipelines: ordered ticket plays and gates. "+
				"With ticket_id: the newest one on that ticket, its step, state, why it stopped and its log. "+
				"Only a person, in the web app, starts one or decides a gate.",
			mcptool.Hints{ReadOnly: true, Local: true},
			func(ctx context.Context, in pipelineListIn) (any, error) {
				if (in.WorkspaceID == "") == (in.TicketID == "") {
					return nil, fmt.Errorf("%w: pass workspace_id for its pipelines, or ticket_id for the one on a ticket", apperrs.ErrInvalid)
				}
				if in.TicketID != "" {
					run, err := r.PipelineOn(ctx, in.TicketID)
					return pipelineRunResponse{Run: run}, err
				}
				list, err := r.Pipelines(ctx, in.WorkspaceID)
				if err != nil {
					return nil, err
				}
				return mcptool.Paginate(list, in.PageArgs), nil
			}),
		mcptool.New("pipeline_update", "Save pipeline",
			"Creates a pipeline, or with id replaces its name and every step. Pipelines already on tickets keep their steps. Returns it.",
			mcptool.Hints{Idempotent: true, Local: true},
			func(ctx context.Context, in pipelineUpdateIn) (any, error) {
				steps := make([]PipelineStep, 0, len(in.Steps))
				for i, s := range in.Steps {
					if s.PlayID != "" && (s.Gate != "" || s.RoleID != "") {
						return nil, fmt.Errorf("%w: step %d is a play or a gate; make them two steps", apperrs.ErrInvalid, i+1)
					}
					steps = append(steps, s.step())
				}
				p, err := r.SavePipeline(ctx, in.ID, PipelineInput{WorkspaceID: in.WorkspaceID, Name: in.Name, Steps: steps})
				return p, pipelineNotFoundHint(err)
			}),
		mcptool.New("pipeline_delete", "Delete pipeline",
			"Deletes a pipeline. Those already on tickets go on. To change one, use pipeline_update.",
			mcptool.Hints{Idempotent: true, Local: true},
			func(ctx context.Context, in pipelineDeleteIn) (any, error) {
				if err := r.DeletePipeline(ctx, in.ID); err != nil {
					return nil, pipelineNotFoundHint(err)
				}
				return mcptool.Gone(in.ID), nil
			}),
	}
}

func pipelineNotFoundHint(err error) error {
	if errors.Is(err, apperrs.ErrNotFound) {
		return fmt.Errorf("%w; pipeline_list shows a workspace's pipelines", err)
	}
	return err
}
