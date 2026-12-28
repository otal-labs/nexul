package plays

import (
	"context"
	"errors"
	"fmt"
	"strings"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/platform/textedit"
)

// playResult is a play as the model reads it; audit timestamps are left out.
type playResult struct {
	ID                 string          `json:"id"`
	WorkspaceID        string          `json:"workspace_id"`
	Label              string          `json:"label"`
	Type               Type            `json:"type"`
	Description        string          `json:"description"`
	Instructions       string          `json:"instructions"`
	Enabled            bool            `json:"enabled"`
	ShowWhenStage      *Stage          `json:"show_when_stage,omitempty"`
	ExcludedProjectIDs []string        `json:"excluded_project_ids"`
	Repository         Repository      `json:"repository"`
	Needs              []string        `json:"needs"`
	Toolset            mcptool.Toolset `json:"toolset"`
	WritesMemories     bool            `json:"writes_memories"`
	Inputs             []Input         `json:"inputs,omitzero"`
	Model              *ModelPick      `json:"model,omitempty"`
	// MCPServers are the outside MCP servers its runs may use, set for one play read by id; a person picks them.
	MCPServers []OutsideServer `json:"mcp_servers,omitempty"`
	// CanRun is set on a listed play only: whether the caller may run it, from its own rules and their roles.
	CanRun *bool `json:"can_run,omitempty"`
	// Runs is set on a list without type only: what the runs the caller can see say about the play.
	Runs *RunHealth `json:"runs,omitempty"`
	// RunStats is set for one play read by id: how the runs the caller can see went over 7 and 30 days.
	RunStats *RunStats `json:"run_stats,omitempty"`
	// Cases are the play's newest saved cases with their last results, set with RunStats (ADR 0410).
	Cases []Case `json:"cases,omitzero"`
	// AutoPlays is left out for a caller without autoplays:read, and on a list filtered by type.
	AutoPlays []autoPlayResult `json:"auto_plays,omitzero"`
	// Warnings carries what an update applied but may have broken, such as automations calling an old label.
	Warnings []string `json:"warnings,omitzero"`
	// Version and CurrentVersion are set when play_list read an older version: Instructions then holds its text.
	Version        int `json:"version,omitempty"`
	CurrentVersion int `json:"current_version,omitempty"`
	// Versions and Changes are the history play_list returns for one play, newest first, without version text.
	Versions []VersionInfo `json:"versions,omitzero"`
	Changes  []Change      `json:"changes,omitzero"`
}

// playListChanges bounds the changes play_list returns for one play; the history keeps more.
const playListChanges = 20

func toPlayResult(p *Play) playResult {
	return playResult{
		ID: p.ID, WorkspaceID: p.WorkspaceID, Label: p.Label, Type: p.Type, Description: p.Description,
		Instructions: p.Instructions, Enabled: p.Enabled, ShowWhenStage: p.ShowWhenStage, ExcludedProjectIDs: p.ExcludedProjectIDs,
		Repository: p.Repository, Needs: p.Needs, Toolset: p.Toolset, WritesMemories: p.WritesMemories, Inputs: p.Inputs, Model: p.Model,
	}
}

type playListIn struct {
	WorkspaceID string `json:"workspace_id" jsonschema:"The workspace's id, from workspace_list."`
	ID          string `json:"id,omitempty" jsonschema:"A play's id. Returns that play with its auto plays and history instead of a list."`
	Version     int    `json:"version,omitzero" jsonschema:"Read this version, not the current one."`
	Type        Type   `json:"type,omitempty" jsonschema:"ticket, doc, interview, or stack. Lists only plays the caller may run on such a target: enabled, not excluded from project_id, and for ticket plays showing in stage."`
	ProjectID   string `json:"project_id,omitempty" jsonschema:"With type: the target's project id."`
	Stage       Stage  `json:"stage,omitempty" jsonschema:"With type ticket: the ticket's board stage (backlog, progress, review, testing, or done)."`
	mcptool.PageArgs
	CaseID string `json:"case_id,omitempty" jsonschema:"With id: this case alone, with your runs' test output."`
}

type playCreateIn struct {
	WorkspaceID        string          `json:"workspace_id" jsonschema:"The workspace's id, from workspace_list."`
	Label              string          `json:"label" jsonschema:"The button text; unique in the workspace, ignoring case."`
	Type               Type            `json:"type" jsonschema:"What the play runs on: ticket, doc, interview, or stack. Fixed once created."`
	Description        string          `json:"description,omitempty" jsonschema:"One line shown under the button."`
	Instructions       string          `json:"instructions,omitempty" jsonschema:"Base instructions for every run, as markdown."`
	Enabled            bool            `json:"enabled,omitempty" jsonschema:"Shows the play and lets it run. Defaults to false."`
	ShowWhenStage      Stage           `json:"show_when_stage,omitempty" jsonschema:"Required for a ticket play, refused for any other: the board stage (backlog, progress, review, testing, or done) whose tickets show the button."`
	ExcludedProjectIDs []string        `json:"excluded_project_ids,omitempty" jsonschema:"Ids of projects where the play never shows."`
	Repository         Repository      `json:"repository,omitempty" enum:"app,tests" jsonschema:"Which project repository runs work on; app by default."`
	Needs              []string        `json:"needs,omitempty" jsonschema:"Labels a computer needs to run it."`
	Toolset            mcptool.Toolset `json:"toolset,omitempty" enum:"full,read_only,tickets_docs" jsonschema:"The MCP tools its runs get; full by default."`
	WritesMemories     bool            `json:"writes_memories,omitempty" jsonschema:"Lets tickets_docs runs write memories, not just propose."`
	Inputs             []Input         `json:"inputs,omitempty" jsonschema:"What a run takes."`
	Model              *ModelPick      `json:"model,omitempty" jsonschema:"The model its runs use, over the project's; play_run's wins."`
}

type playUpdateIn struct {
	WorkspaceID        string             `json:"workspace_id" jsonschema:"The workspace's id, from workspace_list."`
	ID                 string             `json:"id" jsonschema:"The play's id, from play_list."`
	Label              *string            `json:"label,omitempty" jsonschema:"New button text, unique in the workspace ignoring case."`
	Description        *string            `json:"description,omitempty" jsonschema:"New one-line description; empty clears it."`
	Instructions       *string            `json:"instructions,omitempty" jsonschema:"New base instructions as markdown, replacing the old."`
	Enabled            *bool              `json:"enabled,omitempty" jsonschema:"true shows the play and lets it run, false hides it."`
	ShowWhenStage      *Stage             `json:"show_when_stage,omitempty" jsonschema:"Ticket plays only: the board stage (backlog, progress, review, testing, or done) whose tickets show the button."`
	ExcludedProjectIDs *[]string          `json:"excluded_project_ids,omitempty" jsonschema:"Projects where the play never shows, replacing the list; [] clears it."`
	Repository         Repository         `json:"repository,omitempty" enum:"app,tests" jsonschema:"Which project repository runs work on."`
	Needs              *[]string          `json:"needs,omitempty" jsonschema:"Replaces the labels a computer needs to run it."`
	Toolset            mcptool.Toolset    `json:"toolset,omitempty" enum:"full,read_only,tickets_docs" jsonschema:"The MCP tools its runs get."`
	WritesMemories     *bool              `json:"writes_memories,omitempty" jsonschema:"As in play_create."`
	Inputs             *[]Input           `json:"inputs,omitempty" jsonschema:"Replaces its inputs; [] clears them."`
	Model              *ModelPick         `json:"model,omitempty" jsonschema:"Replaces its whole model; {} clears it."`
	AddAutoPlays       []autoPlayIn       `json:"add_auto_plays,omitempty" jsonschema:"Auto plays to add, each starting the play by itself when its moment matches. A new one starts switched off; turn it on with update_auto_plays."`
	UpdateAutoPlays    []autoPlayChangeIn `json:"update_auto_plays,omitempty" jsonschema:"Changes by auto play id, from play_list; only the fields passed change."`
	RemoveAutoPlays    []string           `json:"remove_auto_plays,omitempty" jsonschema:"Ids of auto plays to delete, from play_list."`
	RevertToVersion    *int               `json:"revert_to_version,omitempty" jsonschema:"Restore this version as a new one. Send it alone."`
	Edits              []textedit.Edit    `json:"edits,omitempty" jsonschema:"Replace text in the instructions instead of resending them."`
	DryRun             bool               `json:"dry_run,omitempty" jsonschema:"Save nothing; return dry_runs: what the added or updated auto plays, else all, would do if on now."`
}

func (in playUpdateIn) changesPlay() bool {
	return in.Label != nil || in.Description != nil || in.Instructions != nil || in.Enabled != nil || in.ShowWhenStage != nil || in.ExcludedProjectIDs != nil || in.Repository != "" || in.Needs != nil || in.Toolset != "" || in.WritesMemories != nil || in.Inputs != nil || in.Model != nil || len(in.Edits) > 0
}

type playDeleteIn struct {
	WorkspaceID string `json:"workspace_id" jsonschema:"The workspace's id, from workspace_list."`
	ID          string `json:"id" jsonschema:"The play's id, from play_list."`
}

// MCPTools returns the play definition tools; running a play and its trails live in RunMCPTools.
func MCPTools(s *Service) []mcptool.Tool {
	return []mcptool.Tool{
		mcptool.New("play_list", "List plays",
			"Lists the plays of a workspace the caller can see, each with its type, "+
				"inputs, model, instructions, enabled switch, stage, excluded projects, and whether the caller may run it. Without type it "+
				"lists every play with its run health, and a caller with autoplays:read also gets each play's auto_plays: moment, "+
				"conditions, priority, once_within_minutes, run_on, and enabled switch. With type (and "+
				"project_id, plus stage for ticket plays) it lists only the plays the caller may run on that target, "+
				"which is what to check before play_run. With id: that one play with run_stats and saved test cases; version reads an older one.",
			mcptool.Hints{ReadOnly: true, Local: true},
			func(ctx context.Context, in playListIn) (any, error) {
				if in.ID != "" {
					return getPlay(ctx, s, in)
				}
				list, err := listPlays(ctx, s, in)
				if err != nil {
					return nil, err
				}
				out := make([]playResult, 0, len(list))
				for _, p := range list {
					res := toPlayResult(&p.Play)
					res.CanRun = &p.CanRun
					if in.Type == "" {
						res.Runs = &p.RunHealth
					}
					out = append(out, res)
				}
				page := mcptool.Paginate(out, in.PageArgs)
				if in.Type != "" {
					return page, nil
				}
				if err := attachAutoPlays(ctx, s, in.WorkspaceID, page.Items); err != nil {
					return nil, err
				}
				return page, nil
			}).With(mcptool.Needs("case_id", "id"), mcptool.Needs("version", "id")),
		mcptool.New("play_create", "Create play",
			"Creates a play: a button that starts a pre-configured Agent turn on a ticket, a doc, a project's "+
				"interview, or a stack. Returns the created play; change it later with play_update, and start it "+
				"with play_run. Needs plays:write.",
			mcptool.Hints{Additive: true, Local: true},
			func(ctx context.Context, in playCreateIn) (any, error) {
				p, err := s.Create(WithViaMCP(ctx), in.WorkspaceID, CreateInput{
					Label: in.Label, Type: in.Type, Description: in.Description, Instructions: in.Instructions,
					Enabled: in.Enabled, ShowWhenStage: optionalStage(in.ShowWhenStage), ExcludedProjectIDs: in.ExcludedProjectIDs,
					Repository: in.Repository, Needs: in.Needs, Toolset: in.Toolset, WritesMemories: in.WritesMemories, Inputs: in.Inputs, Model: in.Model,
				})
				if err != nil {
					return nil, err
				}
				return toPlayResult(p), nil
			}),
		mcptool.New("play_update", "Update play",
			"Changes a play's fields and adds, changes, or removes its auto plays, which start the play by itself on a "+
				"moment (interview plays have none). Play fields apply first, then add_auto_plays, "+
				"update_auto_plays, and remove_auto_plays, stopping at the first failure with what already took effect. "+
				"Returns the play, with its auto plays when they changed. A new label still applies when automations "+
				"call the play by its old one with runPlay; warnings then names them, since they fail until their code "+
				"changes. Needs plays:write for its fields, autoplays:write to add or change auto plays, and "+
				"autoplays:delete to remove them. revert_to_version restores a version, listed by "+
				"play_list.",
			mcptool.Hints{Idempotent: true, Local: true},
			func(ctx context.Context, in playUpdateIn) (any, error) {
				return updatePlay(ctx, s, in)
			}),
		mcptool.New("play_delete", "Delete play",
			"Deletes a play from its workspace. Trails of its past runs stay readable through trail_list. "+
				"To hide a play without losing it, use play_update with enabled false instead. Needs plays:delete on the play.",
			mcptool.Hints{Idempotent: true, Local: true},
			func(ctx context.Context, in playDeleteIn) (any, error) {
				if err := s.Delete(ctx, in.WorkspaceID, in.ID); err != nil {
					return nil, playNotFoundHint(err)
				}
				return mcptool.Gone(in.ID), nil
			}),
	}
}

func listPlays(ctx context.Context, s *Service, in playListIn) ([]Listed, error) {
	if in.Type == "" && (in.ProjectID != "" || in.Stage != "") {
		return nil, fmt.Errorf("%w: project_id and stage narrow the list only together with type (ticket, doc, interview, or stack)", apperrs.ErrInvalid)
	}
	if in.Type == "" {
		return s.List(ctx, in.WorkspaceID)
	}
	return s.ListApplicable(ctx, in.WorkspaceID, identity.ActorID(ctx), in.ProjectID, in.Type, optionalStage(in.Stage))
}

// getPlay is play_list with an id: the play, its auto plays, and its recent history; version swaps in older instructions.
func getPlay(ctx context.Context, s *Service, in playListIn) (any, error) {
	if in.Type != "" || in.ProjectID != "" || in.Stage != "" {
		return nil, fmt.Errorf("%w: id returns that one play; type, project_id, and stage narrow a list, so send them without it", apperrs.ErrInvalid)
	}
	p, err := s.Get(ctx, in.WorkspaceID, in.ID)
	if err != nil {
		return nil, playNotFoundHint(err)
	}
	h, err := s.History(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	stats, err := s.RunStats(ctx, in.WorkspaceID, p.ID)
	if err != nil {
		return nil, err
	}
	res := toPlayResult(p)
	res.Versions, res.Changes, res.RunStats = h.Versions, h.Changes[:min(len(h.Changes), playListChanges)], &stats
	if s.runner != nil && s.runner.cases != nil {
		if res.Cases, err = s.runner.casesForAgent(ctx, p.ID, in.CaseID); err != nil {
			return nil, err
		}
	}
	if res.MCPServers, err = s.outsideServers(ctx, p.ID); err != nil {
		return nil, err
	}
	if in.Version != 0 {
		v, err := s.Version(ctx, p.ID, in.Version)
		if err != nil {
			return nil, err
		}
		res.Instructions, res.Version = v.Body, v.Version
		if len(h.Versions) > 0 {
			res.CurrentVersion = h.Versions[0].Version
		}
	}
	out := []playResult{res}
	if err := attachAutoPlays(ctx, s, in.WorkspaceID, out); err != nil {
		return nil, err
	}
	return out[0], nil
}

func updatePlay(ctx context.Context, s *Service, in playUpdateIn) (any, error) {
	ctx = WithViaMCP(ctx)
	p, err := s.Get(ctx, in.WorkspaceID, in.ID)
	if err != nil {
		return nil, playNotFoundHint(err)
	}
	if in.DryRun {
		return dryRunAutoPlays(ctx, s, p, in)
	}
	if in.RevertToVersion != nil {
		return revertPlay(ctx, s, p, in)
	}
	var applied, warnings []string
	if in.changesPlay() {
		if p, warnings, err = changePlay(ctx, s, in); err != nil {
			return nil, err
		}
		applied = append(applied, "play fields")
	}
	res := toPlayResult(p)
	res.Warnings = warnings
	if !in.changesAutoPlays() {
		return res, nil
	}
	if err := changeAutoPlays(ctx, s, in.WorkspaceID, p.ID, in, applied); err != nil {
		return nil, err
	}
	out := []playResult{res}
	if err := attachAutoPlays(ctx, s, in.WorkspaceID, out); err != nil {
		return nil, err
	}
	return out[0], nil
}

// changePlay saves what the call leaves out as it reads it, so nobody else may change the play in between.
func changePlay(ctx context.Context, s *Service, in playUpdateIn) (p *Play, warnings []string, err error) {
	defer s.changing.Take(in.ID)()
	if p, err = s.Get(ctx, in.WorkspaceID, in.ID); err != nil {
		return nil, nil, playNotFoundHint(err)
	}
	if in, err = overlayEdits(ctx, s, in); err != nil {
		return nil, nil, err
	}
	if warnings, err = renameWarnings(ctx, s, p, in.Label); err != nil {
		return nil, nil, err
	}
	p, err = s.update(ctx, in.WorkspaceID, in.ID, overlayPlay(p, in), 0)
	return p, warnings, err
}

// overlayEdits turns edits into the instructions they produce, so the rest of the update sees an ordinary field.
func overlayEdits(ctx context.Context, s *Service, in playUpdateIn) (playUpdateIn, error) {
	if len(in.Edits) == 0 {
		return in, nil
	}
	if in.Instructions != nil {
		return in, fmt.Errorf("%w: edits change the current instructions; send edits or instructions, not both", apperrs.ErrInvalid)
	}
	text, err := s.ApplyEdits(ctx, in.WorkspaceID, in.ID, in.Edits)
	in.Instructions = &text
	return in, err
}

// revertPlay restores one version's instructions; it takes no other field, since the restore is its own save.
func revertPlay(ctx context.Context, s *Service, p *Play, in playUpdateIn) (any, error) {
	if in.changesPlay() || in.changesAutoPlays() {
		return nil, fmt.Errorf("%w: revert_to_version restores that version's instructions; send it alone, then update again", apperrs.ErrInvalid)
	}
	restored, err := s.Restore(ctx, p.ID, *in.RevertToVersion)
	if err != nil {
		return nil, err
	}
	return toPlayResult(restored), nil
}

// renameWarnings warns, without refusing, when a new label leaves automations calling the play by its old one.
func renameWarnings(ctx context.Context, s *Service, p *Play, label *string) ([]string, error) {
	if label == nil {
		return nil, nil
	}
	impact, err := s.RenameImpact(ctx, p.WorkspaceID, p.ID, *label)
	if err != nil || impact.Count == 0 {
		return nil, err
	}
	names := ""
	if len(impact.Automations) > 0 {
		names = " (" + strings.Join(impact.Automations, ", ") + ")"
	}
	format := "%d automations%s still call this play by its old label %q with runPlay and fail until their code uses the new label."
	if impact.Count == 1 {
		format = "%d automation%s still calls this play by its old label %q with runPlay and fails until its code uses the new label."
	}
	return []string{fmt.Sprintf(format, impact.Count, names, p.Label)}, nil
}

// attachAutoPlays reads the page's auto plays in one batch; without autoplays:read the plays go out without them.
func attachAutoPlays(ctx context.Context, s *Service, workspaceID string, page []playResult) error {
	playIDs := make([]string, 0, len(page))
	for _, p := range page {
		playIDs = append(playIDs, p.ID)
	}
	byPlay, err := s.AutoPlaysByPlay(ctx, workspaceID, playIDs)
	if errors.Is(err, apperrs.ErrForbidden) {
		return nil
	}
	if err != nil {
		return err
	}
	schedules := []string{}
	for _, list := range byPlay {
		for _, a := range list {
			if a.Moment == MomentSchedule {
				schedules = append(schedules, a.ID)
			}
		}
	}
	last, err := s.repo.LastSweeps(ctx, schedules)
	if err != nil {
		return fmt.Errorf("read the last sweeps: %w", err)
	}
	for i := range page {
		if list, ok := byPlay[page[i].ID]; ok {
			page[i].AutoPlays = toAutoPlayResults(list)
		}
		for j := range page[i].AutoPlays {
			page[i].AutoPlays[j].LastSweep = last[page[i].AutoPlays[j].ID]
		}
	}
	return nil
}

// overlayPlay keeps every field the call left out, so a rename never disables the play or wipes its instructions.
func overlayPlay(p *Play, in playUpdateIn) UpdateInput {
	out := UpdateInput{
		Label: p.Label, Description: p.Description, Instructions: p.Instructions, Enabled: p.Enabled,
		ShowWhenStage: p.ShowWhenStage, ExcludedProjectIDs: p.ExcludedProjectIDs, Repository: in.Repository, Needs: in.Needs, Toolset: in.Toolset, WritesMemories: in.WritesMemories, Inputs: in.Inputs, Model: in.Model,
	}
	if in.Label != nil {
		out.Label = *in.Label
	}
	if in.Description != nil {
		out.Description = *in.Description
	}
	if in.Instructions != nil {
		out.Instructions = *in.Instructions
	}
	if in.Enabled != nil {
		out.Enabled = *in.Enabled
	}
	if in.ShowWhenStage != nil {
		out.ShowWhenStage = in.ShowWhenStage
	}
	if in.ExcludedProjectIDs != nil {
		out.ExcludedProjectIDs = *in.ExcludedProjectIDs
	}
	return out
}

func optionalStage(s Stage) *Stage {
	if s == "" {
		return nil
	}
	return &s
}

func playNotFoundHint(err error) error {
	if errors.Is(err, apperrs.ErrNotFound) {
		return fmt.Errorf("%w; play_list shows the workspace's plays", err)
	}
	return err
}
