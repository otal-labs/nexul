package plays

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/otal-labs/nexul/internal/harness"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
)

// defaultTrailSteps bounds a trail's transcript in a result; a trail keeps up to MaxTrailActivityLines steps.
const defaultTrailSteps = 50

// trailSummary is a trail without its transcript, what a list and a started or stopped run return.
type trailSummary struct {
	ID             string     `json:"id"`
	PlayID         string     `json:"play_id"`
	PlayLabel      string     `json:"play_label"`
	TargetType     TargetType `json:"target_type"`
	TargetID       string     `json:"target_id"`
	ProjectID      string     `json:"project_id"`
	ConversationID string     `json:"conversation_id"`
	State          TrailState `json:"state"`
	StarterID      string     `json:"starter_id"`
	Via            Via        `json:"via"`
	StartedAt      time.Time  `json:"started_at"`
	EndedAt        *time.Time `json:"ended_at,omitempty"`
	LastError      string     `json:"last_error,omitempty"`
	FailureReason  string     `json:"failure_reason,omitempty"`
	Notice         string     `json:"notice,omitempty"`
	// Usage is absent unless every token up to the run's last reply was counted.
	Usage *harness.TokenUsage `json:"usage,omitempty"`
}

// playRunSummary is a run on a play's list of runs, with the ticket's key and title or the doc's, stack's or
// project's name it ran on.
type playRunSummary struct {
	trailSummary
	TargetKey   string `json:"target_key,omitempty"`
	TargetTitle string `json:"target_title"`
	AutoPlayID  string `json:"auto_play_id,omitempty"`
}

// trailDetail is one trail with its run choices, its question, and the newest steps; a step's raw detail stays out.
type trailDetail struct {
	trailSummary
	SelectedMemoryIDs  []string                `json:"selected_memory_ids"`
	CustomInstructions string                  `json:"custom_instructions,omitempty"`
	Inputs             map[string]string       `json:"inputs,omitempty"`
	ComputerID         string                  `json:"computer_id"`
	PassedOver         []PassedOver            `json:"passed_over,omitempty" jsonschema:"To the run's starter alone: the computers it could not land on, and why."`
	Provider           string                  `json:"provider"`
	Model              string                  `json:"model"`
	ModelOptions       []harness.OptionSetting `json:"model_options,omitempty"`
	ReplyMessageID     string                  `json:"reply_message_id,omitempty"`
	FoundMemories      []FoundMemory           `json:"found_memories"`
	OutsideCalls       []OutsideCall           `json:"outside_calls,omitempty"`
	Question           *TrailQuestion          `json:"question,omitempty"`
	Steps              []trailStep             `json:"steps"`
	StepsTotal         int                     `json:"steps_total"`
	Masked             int                     `json:"masked,omitempty"`
}

type trailStep struct {
	Kind    harness.ActivityKind `json:"kind"`
	Tool    string               `json:"tool,omitempty"`
	Summary string               `json:"summary"`
	At      time.Time            `json:"at"`
}

func toTrailSummary(t *Trail) trailSummary {
	return trailSummary{
		ID: t.ID, PlayID: t.PlayID, PlayLabel: t.PlayLabel, TargetType: t.TargetType, TargetID: t.TargetID,
		ProjectID: t.ProjectID, ConversationID: t.ConversationID, State: t.State, StarterID: t.StarterID, Via: t.Via,
		StartedAt: t.StartedAt, EndedAt: t.EndedAt, LastError: t.LastError, FailureReason: t.FailureReason, Notice: t.Notice,
		Usage: t.Usage,
	}
}

func toTrailDetail(t *Trail, steps int) trailDetail {
	if steps < 1 {
		steps = defaultTrailSteps
	}
	tail := t.Activity[max(len(t.Activity)-steps, 0):]
	out := trailDetail{
		trailSummary: toTrailSummary(t), SelectedMemoryIDs: t.SelectedMemoryIDs, CustomInstructions: t.CustomInstructions, Inputs: t.Inputs,
		ComputerID: t.ComputerID, PassedOver: t.PassedOver, Provider: t.Provider, Model: t.Model, ModelOptions: t.ModelOptions,
		ReplyMessageID: t.ReplyMessageID, FoundMemories: t.FoundMemories, OutsideCalls: t.OutsideCalls, Question: t.Question, Steps: make([]trailStep, 0, len(tail)), StepsTotal: len(t.Activity),
		Masked: t.Masked,
	}
	for _, e := range tail {
		out.Steps = append(out.Steps, trailStep{Kind: e.Kind, Tool: e.Tool, Summary: e.Summary, At: e.At})
	}
	return out
}

type playRunIn struct {
	PlayID             string                  `json:"play_id,omitempty" jsonschema:"The play's id, from play_list. Required unless decisions_check is true."`
	DecisionsCheck     bool                    `json:"decisions_check,omitempty" jsonschema:"true runs the Decisions check play on a done ticket instead of a play_id, when the ticket shows the check didn't run; pass only target_type ticket and target_id."`
	TargetType         TargetType              `json:"target_type" jsonschema:"What to run it on, matching the play's type: ticket, doc, interview, or stack."`
	TargetID           string                  `json:"target_id" jsonschema:"The ticket's or doc's id (a UUID, not a ticket key such as REF-102), or for an interview the project's id."`
	MemoryIDs          []string                `json:"memory_ids,omitempty" jsonschema:"Ids of the target project's memories to read before the run, from memory_list; its always-included ones come anyway."`
	CustomInstructions string                  `json:"custom_instructions,omitempty" jsonschema:"Extra instructions for this run only; they win over the play's where the two conflict."`
	ComputerID         string                  `json:"computer_id,omitempty" jsonschema:"One of your paired computers, from computer_list. Omit to use the first that can take the run."`
	T3ProjectID        string                  `json:"t3_project_id,omitempty" jsonschema:"With computer_id: the T3 project to run in, from computer_list; remembered as the project's checkout there. Required when no computer of yours has one."`
	Provider           string                  `json:"provider,omitempty" jsonschema:"Harness provider, for example claude. Omit it and model for the play's."`
	Model              string                  `json:"model,omitempty" jsonschema:"Model, for example sonnet-5. Omit for the project's, else yours."`
	ModelOptions       []harness.OptionSetting `json:"model_options,omitempty" jsonschema:"With model: its options, such as [{\"id\": \"effort\", \"value\": \"high\"}, {\"id\": \"fastMode\", \"value\": true}]: a choice id for a select option, true or false for a switch."`
	DeployID           string                  `json:"deploy_id,omitempty" jsonschema:"Stack deploy to diagnose."`
	Attempts           int                     `json:"attempts,omitzero" jsonschema:"2 or 3 separate tries at a ticket, one after another, each its own run, tokens and pull request; a person keeps one in the app."`
	Queue              bool                    `json:"queue,omitempty" jsonschema:"true assigns the ticket play to target_id, queued as the caller until their computer is free; trail_update cancel unassigns."`
	Inputs             map[string]any          `json:"inputs,omitempty" jsonschema:"Values for the play's inputs, by name."`
}

type trailListIn struct {
	ID         string     `json:"id,omitempty" jsonschema:"A trail's id: that one trail instead of a list."`
	TargetType TargetType `json:"target_type,omitempty" jsonschema:"Without id: as play_run's."`
	TargetID   string     `json:"target_id,omitempty" jsonschema:"Without id: as play_run's."`
	PlayID     string     `json:"play_id,omitempty" jsonschema:"Without id: only the trails of this play."`
	Steps      int        `json:"steps,omitzero" jsonschema:"With id: newest transcript steps to return, 1 to 300. Defaults to 50."`
	Queue      bool       `json:"queue,omitempty" jsonschema:"Without id: true lists the target's auto runs instead of its trails, newest first, each with its state and why."`
	mcptool.PageArgs
}

type trailUpdateIn struct {
	ID             string `json:"id" jsonschema:"The trail's id, from play_run or trail_list."`
	Stop           bool   `json:"stop,omitempty" jsonschema:"true interrupts the run, keeping its steps."`
	Continue       string `json:"continue,omitempty" jsonschema:"A message for the run's agent: an ended run's next turn (no play instructions again), or between a running run's steps."`
	TeammatesSteer *bool  `json:"teammates_steer,omitempty" jsonschema:"false stops teammates steering it; only its starter's browser turns it on."`
	Cancel         bool   `json:"cancel,omitempty" jsonschema:"true drops the queued auto run id names, from trail_list with queue true."`
	ResetBreaker   bool   `json:"reset_breaker,omitempty" jsonschema:"true resets the loop breaker id names."`
}

// RunMCPTools returns the tools that run plays and read or steer their trails; every run started here carries Via mcp (ADR 0049).
func RunMCPTools(r *Runner) []mcptool.Tool {
	return []mcptool.Tool{
		mcptool.New("play_run", "Run play",
			"Starts a play on a ticket, a doc, or a project's interview as the calling user, on their own "+
				"paired computer, and posts the run into the target's thread; one run at a time per target. Check "+
				"play_list with type first for the plays the caller may run there. A doc play leaves its doc locked, so its "+
				"title and body refuse edits until someone unlocks it; "+
				"Clarify via AI instead opens the doc's next clarification round and unlocks the doc when it ends, "+
				"unless it was locked before. Returns the trail in state starting; poll "+
				"trail_list with its id, and stop it with trail_update.",
			mcptool.Hints{},
			func(ctx context.Context, in playRunIn) (any, error) {
				if in.Queue && in.Attempts != 0 {
					return nil, fmt.Errorf("%w: queue and attempts do not go together; attempts are queued by themselves", apperrs.ErrInvalid)
				}
				if in.Queue {
					return assignPlay(ctx, r, in)
				}
				if in.Attempts != 0 && in.Attempts != 1 {
					a, err := r.RunAttempts(ctx, in.press(), in.Attempts)
					return a, startHint(err)
				}
				t, err := runPlay(ctx, r, in)
				if err != nil {
					return nil, startHint(err)
				}
				return toTrailSummary(t), nil
			}).With(
			mcptool.Only("decisions_check"),
			mcptool.Only("attempts", "play_id", "memory_ids", "custom_instructions", "computer_id", "t3_project_id", "provider", "model", "model_options", "inputs"),
			mcptool.Needs("t3_project_id", "computer_id"),
			mcptool.Needs("model_options", "model"),
		),
		mcptool.New("trail_list", "List trails",
			"Lists the trails of play runs on one target, newest first, optionally of one play, or with play_id alone "+
				"the runs of that play on every target. With id it returns that one trail instead, with its run "+
				"choices, the memories it found itself, the question a waiting run stopped on, and its newest steps. "+
				"With queue true it lists the auto runs of the target instead, its tripped loop breakers, a split goal's runs per sub-ticket, and attempts at a ticket. A trail is visible to its starter and to "+
				"whoever can see its play (a doc trail also needs the doc thread permission).",
			mcptool.Hints{ReadOnly: true, Local: true},
			func(ctx context.Context, in trailListIn) (any, error) {
				return listTrails(ctx, r, in)
			}).With(
			mcptool.Only("id", "steps"),
			mcptool.Only("queue", "target_type", "target_id"),
			mcptool.Needs("steps", "id"),
		),
		mcptool.New("trail_update", "Stop or continue play run",
			"Steers a play run: stop true interrupts an active run, and continue messages its harness thread, or "+
				"starts an ended run's play again carrying it when that thread was deleted. "+
				"A waiting run's question is answered by a person in Nexul's app, never here. "+
				"Returns the trail. Its starter or a plays:write holder stops it; only its starter continues it. "+
				"Cancel drops a queued auto run before it starts, for the person it would run on or an autoplays:write holder. "+
				"A breaker's id is in trail_list with queue true; reset_breaker lets its play start by itself again, for the ticket's developer or an autoplays:write holder.",
			mcptool.Hints{},
			func(ctx context.Context, in trailUpdateIn) (any, error) {
				if in.Cancel || in.ResetBreaker {
					return cancelQueued(ctx, r, in)
				}
				t, err := steerTrail(ctx, r, in)
				if err != nil {
					return nil, trailNotFoundHint(err)
				}
				return toTrailSummary(t), nil
			}),
	}
}

func listQueue(ctx context.Context, r *Runner, in trailListIn) (any, error) {
	w := in.Window()
	q, err := r.PageQueue(ctx, in.TargetType, in.TargetID, w)
	if err != nil {
		return nil, err
	}
	out := queuePage{Page: mcptool.PageOf(q.Items, q.Total, w), Breakers: q.Breakers}
	if in.TargetType != TargetTicket {
		return out, nil
	}
	out.Attempts, err = r.attemptsOn(ctx, in.TargetID)
	// Somebody who doesn't read the ticket still gets their own queued runs; the attempts and the goal are its readers'.
	if errors.Is(err, apperrs.ErrNotFound) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	if r.goals == nil {
		return out, nil
	}
	goal, err := r.GoalRuns(ctx, in.TargetID)
	if err != nil {
		return nil, err
	}
	if goal.Approval != nil {
		out.Goal = goal
	}
	return out, nil
}

// cancelQueued is trail_update on the queue: a queued run's cancel or a breaker's reset, each taking only id.
func cancelQueued(ctx context.Context, r *Runner, in trailUpdateIn) (any, error) {
	if in.Stop || in.Continue != "" || in.TeammatesSteer != nil || (in.Cancel && in.ResetBreaker) {
		return nil, fmt.Errorf("%w: cancel and reset_breaker each take only id", apperrs.ErrInvalid)
	}
	if in.ResetBreaker {
		return r.ResetBreaker(ctx, in.ID)
	}
	return r.CancelQueued(ctx, in.ID)
}

// queuePage is a target's auto runs, a page at a time, beside every breaker tripped there.
type queuePage struct {
	mcptool.Page[*QueueItem]
	Breakers []*Breaker `json:"breakers"`
	// Goal is a split goal's approval and where each of its pieces' runs stands; absent while nobody approved it.
	Goal *GoalRuns `json:"goal,omitempty"`
	// Attempts are the ticket's newest presses that asked for several attempts, with each one's run.
	Attempts []*Attempts `json:"attempts,omitempty"`
}

// assignPlay is play_run's queue: the play assigned to a ticket, waiting for the caller's computer.
func assignPlay(ctx context.Context, r *Runner, in playRunIn) (any, error) {
	choices := in.DecisionsCheck || len(in.MemoryIDs) > 0 || in.CustomInstructions != "" || in.DeployID != "" || len(in.Inputs) > 0 ||
		in.ComputerID != "" || in.T3ProjectID != "" || in.Provider != "" || in.Model != "" || len(in.ModelOptions) > 0
	if choices || (in.TargetType != "" && in.TargetType != TargetTicket) {
		return nil, fmt.Errorf("%w: queue takes only play_id and a ticket's target_id", apperrs.ErrInvalid)
	}
	it, err := r.AssignPlay(ctx, in.PlayID, in.TargetID, ViaMCP)
	if err != nil {
		return nil, startHint(err)
	}
	return it, nil
}

func (in playRunIn) press() RunInput {
	return RunInput{
		PlayID: in.PlayID, TargetType: in.TargetType, TargetID: in.TargetID, MemoryIDs: in.MemoryIDs,
		CustomInstructions: in.CustomInstructions,
		ComputerID:         in.ComputerID, HarnessProjectID: in.T3ProjectID, Provider: in.Provider, Model: in.Model,
		ModelOptions: in.ModelOptions, Via: ViaMCP, DeployID: in.DeployID, Inputs: in.Inputs,
	}
}

// runPlay starts the named play, or with decisions_check the workspace's seeded decisions check.
func runPlay(ctx context.Context, r *Runner, in playRunIn) (*Trail, error) {
	if !in.DecisionsCheck {
		if in.PlayID == "" {
			return nil, fmt.Errorf("%w: pass play_id from play_list, or decisions_check true to rerun the decisions check", apperrs.ErrInvalid)
		}
		return r.Run(ctx, in.press())
	}
	choices := in.PlayID != "" || len(in.MemoryIDs) > 0 || in.CustomInstructions != "" || in.DeployID != "" || len(in.Inputs) > 0 ||
		in.ComputerID != "" || in.T3ProjectID != "" || in.Provider != "" || in.Model != "" || len(in.ModelOptions) > 0
	if choices || in.TargetType != TargetTicket {
		return nil, fmt.Errorf("%w: decisions_check takes only target_type ticket and target_id; it runs with its own "+
			"instructions on the caller's default computer", apperrs.ErrInvalid)
	}
	return r.RetryDecisionsCheck(ctx, in.TargetID, ViaMCP)
}

func steerTrail(ctx context.Context, r *Runner, in trailUpdateIn) (*Trail, error) {
	picked := 0
	for _, set := range []bool{in.Stop, in.Continue != "", in.TeammatesSteer != nil} {
		if set {
			picked++
		}
	}
	if picked != 1 {
		return nil, fmt.Errorf("%w: pass exactly one of stop: true, continue, or teammates_steer", apperrs.ErrInvalid)
	}
	if in.TeammatesSteer != nil {
		return r.SetTeammatesSteer(ctx, in.ID, *in.TeammatesSteer, ViaMCP)
	}
	if in.Continue != "" {
		if t, err := r.GetTrail(ctx, in.ID); err == nil && t.State == TrailRunning {
			return r.Steer(ctx, in.ID, in.Continue, ViaMCP)
		}
	}
	if in.Stop {
		return r.Stop(ctx, in.ID)
	}
	t, err := r.Continue(ctx, in.ID, in.Continue, ViaMCP)
	return t, locationHint(err)
}

// startHint points a refused start at the tools that recover from it.
func startHint(err error) error {
	if errors.Is(err, apperrs.ErrNotFound) {
		return fmt.Errorf("%w; play_list shows the plays, computer_list the caller's computers, and ticket_list, doc_list, "+
			"or project_list give a target's id (a UUID)", err)
	}
	if errors.Is(err, apperrs.ErrConflict) {
		return fmt.Errorf("%w; trail_list with target_type and target_id shows the active trail, and trail_update with stop ends it", err)
	}
	return locationHint(err)
}

// locationHint points a run that needs a location, pressed or started again by a continue, at play_run (ADR 0145).
func locationHint(err error) error {
	var refusal *HarnessRefusal
	if errors.As(err, &refusal) && refusal.Reason == RefusalNeedsLocation {
		return fmt.Errorf("%w Ask the user which computer and T3 project to run in, then call play_run again with computer_id "+
			"and t3_project_id; computer_list lists their computers, and with a computer's id that computer's T3 projects", err)
	}
	return err
}

func trailNotFoundHint(err error) error {
	if errors.Is(err, apperrs.ErrNotFound) {
		return fmt.Errorf("%w; trail_list with target_type and target_id shows a target's trails", err)
	}
	return err
}

// listPlayRuns is trail_list's page of one play's runs across every target.
func listPlayRuns(ctx context.Context, r *Runner, in trailListIn) (any, error) {
	w := in.Window()
	runs, total, err := r.ListPlayRuns(ctx, in.PlayID, false, w)
	if err != nil {
		return nil, err
	}
	out := make([]playRunSummary, 0, len(runs))
	for i := range runs {
		out = append(out, playRunSummary{trailSummary: toTrailSummary(&runs[i].Trail), TargetKey: runs[i].TargetKey, TargetTitle: runs[i].TargetTitle, AutoPlayID: runs[i].AutoPlayID})
	}
	return mcptool.PageOf(out, total, w), nil
}

// listTrails is trail_list: one trail by id, a target's auto runs or trails, or one play's runs on every target.
func listTrails(ctx context.Context, r *Runner, in trailListIn) (any, error) {
	if in.Queue && in.ID == "" {
		return listQueue(ctx, r, in)
	}
	if in.ID != "" {
		t, err := r.GetTrail(ctx, in.ID)
		if err != nil {
			return nil, trailNotFoundHint(err)
		}
		return toTrailDetail(t, in.Steps), nil
	}
	if in.TargetType == "" && in.TargetID == "" && in.PlayID != "" {
		return listPlayRuns(ctx, r, in)
	}
	if in.TargetType == "" || in.TargetID == "" {
		return nil, fmt.Errorf("%w: pass id for one trail, or target_type (ticket, doc, interview, or stack) and target_id "+
			"for a target's trails, which play_id only narrows, or play_id alone for that play's runs; ticket_list, doc_list, and project_list give target ids", apperrs.ErrInvalid)
	}
	w := in.Window()
	list, total, err := r.PageTrails(ctx, in.TargetType, in.TargetID, in.PlayID, w)
	if err != nil {
		return nil, err
	}
	out := make([]trailSummary, 0, len(list))
	for _, t := range list {
		out = append(out, toTrailSummary(t))
	}
	return mcptool.PageOf(out, total, w), nil
}
