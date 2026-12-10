package plays

import (
	"cmp"
	"context"
	"fmt"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/labels"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
)

// autoPlayResult is an auto play as the model reads it; audit fields are left out.
type autoPlayResult struct {
	ID                string              `json:"id"`
	Enabled           bool                `json:"enabled"`
	Moment            Moment              `json:"moment"`
	MomentStage       *Stage              `json:"moment_stage,omitempty"`
	Schedule          *Schedule           `json:"schedule,omitempty"`
	Conditions        Conditions          `json:"conditions"`
	Priority          Priority            `json:"priority"`
	OnceWithinMinutes int                 `json:"once_within_minutes"`
	RunOn             RunOn               `json:"run_on"`
	RunAs             string              `json:"run_as,omitempty"`
	ComputerRule      labels.ComputerRule `json:"computer_rule"`
	MemoryIDs         []string            `json:"memory_ids"`
	OneAtATime        bool                `json:"one_at_a_time,omitempty"`
	Resource          string              `json:"resource,omitempty"`
	// LastSweep is a schedule auto play's latest sweep and how its runs ended.
	LastSweep *Sweep `json:"last_sweep,omitempty"`
}

func toAutoPlayResults(list []*AutoPlay) []autoPlayResult {
	out := make([]autoPlayResult, 0, len(list))
	for _, a := range list {
		out = append(out, autoPlayResult{
			ID: a.ID, Enabled: a.Enabled, Moment: a.Moment, MomentStage: a.MomentStage, Schedule: a.Schedule, Conditions: a.Conditions,
			Priority: a.Priority, OnceWithinMinutes: a.OnceWithinMinutes, RunOn: a.RunOn,
			RunAs: a.RunAs, ComputerRule: a.ComputerRule, MemoryIDs: a.MemoryIDs, OneAtATime: a.OneAtATime, Resource: a.Resource,
		})
	}
	return out
}

type autoPlayIn struct {
	Moment            Moment               `json:"moment" jsonschema:"When it fires. Ticket plays: ticket.unblocked, ticket.entered_stage, ticket.created, ticket.developer_set, ticket.tester_set, ticket.test_failed, ticket.ci_failed (a linked pull request's check fails), ticket.changes_requested (a review asks for changes), or schedule (a cron sweep of matching tickets). Doc plays: doc.created, or doc.changed once edits settle. Stack plays: stack.service_crashed, stack.service_recovered when steady, stack.error_rate_crossed (5xx answers pass its rule), or stack.deploy_failed."`
	Schedule          *Schedule            `json:"schedule,omitempty" jsonschema:"With schedule only."`
	MomentStage       Stage                `json:"moment_stage,omitempty" jsonschema:"Required with ticket.entered_stage, refused otherwise: backlog, progress, review, testing, or done."`
	Conditions        *Conditions          `json:"conditions,omitempty" jsonschema:"What must also hold; omit to fire on every match of the moment."`
	Priority          *Priority            `json:"priority,omitempty" jsonschema:"The run's place in its person's queue; omit for normal."`
	OnceWithinMinutes int                  `json:"once_within_minutes,omitempty" jsonschema:"At most one run per ticket or doc within this many minutes of the moment, up to 43200; 0 is no limit."`
	RunOn             RunOn                `json:"run_on,omitempty" jsonschema:"Who it runs as, on their computers: developer (default for ticket plays), tester, causer (whoever caused the moment, default for doc plays), or person (you, on your order; the only choice for stack plays)."`
	ComputerRule      *labels.ComputerRule `json:"computer_rule,omitempty" jsonschema:"Narrows the computers its runs land on; ids only with run_on person."`
	MemoryIDs         []string             `json:"memory_ids,omitempty" jsonschema:"Ids of memories each run reads beside the always-included ones, from memory_list, up to 50, in its target's own project."`
	OneAtATime        bool                 `json:"one_at_a_time,omitempty" jsonschema:"One run at a time; with resource, across auto plays naming it."`
	Resource          string               `json:"resource,omitempty" jsonschema:"A shared name, such as windows-vm."`
}

func (in autoPlayIn) input() AutoPlayInput {
	return AutoPlayInput{
		Moment: in.Moment, MomentStage: optionalStage(in.MomentStage), Schedule: in.Schedule, OnceWithinMinutes: in.OnceWithinMinutes, RunOn: in.RunOn,
		MemoryIDs: in.MemoryIDs, OneAtATime: in.OneAtATime, Resource: in.Resource, ComputerRule: in.ComputerRule,
		Conditions: deref(in.Conditions, Conditions{}), Priority: deref(in.Priority, Priority{}),
	}
}

type autoPlayChangeIn struct {
	ID                string               `json:"id" jsonschema:"The auto play's id, from play_list."`
	Enabled           *bool                `json:"enabled,omitempty" jsonschema:"true switches it on, false off."`
	Moment            *Moment              `json:"moment,omitempty" jsonschema:"A new moment, from the same list as add_auto_plays."`
	MomentStage       *Stage               `json:"moment_stage,omitempty" jsonschema:"A new stage for ticket.entered_stage."`
	Schedule          *Schedule            `json:"schedule,omitempty" jsonschema:"Replaces the schedule whole."`
	Conditions        *Conditions          `json:"conditions,omitempty" jsonschema:"New conditions, replacing the old ones whole."`
	Priority          *Priority            `json:"priority,omitempty" jsonschema:"A new priority, replacing the old one whole."`
	OnceWithinMinutes *int                 `json:"once_within_minutes,omitempty" jsonschema:"A new limit in minutes, 0 for none."`
	RunOn             *RunOn               `json:"run_on,omitempty" jsonschema:"developer, tester, causer, or person."`
	RunAsMe           bool                 `json:"run_as_me,omitempty" jsonschema:"With run_on person: true makes you the person it runs as, on your order."`
	ComputerRule      *labels.ComputerRule `json:"computer_rule,omitempty" jsonschema:"Replaces the computer rule whole."`
	MemoryIDs         *[]string            `json:"memory_ids,omitempty" jsonschema:"New memory ids, replacing the old list whole; [] reads none beyond the always-included ones."`
	OneAtATime        *bool                `json:"one_at_a_time,omitempty" jsonschema:"On or off."`
	Resource          *string              `json:"resource,omitempty" jsonschema:"A new shared name, \"\" for none."`
}

// overlay keeps every field the change left out.
func (in autoPlayChangeIn) overlay(a *AutoPlay) (bool, AutoPlayInput) {
	return deref(in.Enabled, a.Enabled), AutoPlayInput{
		Moment: deref(in.Moment, a.Moment), MomentStage: cmp.Or(in.MomentStage, a.MomentStage), Schedule: cmp.Or(in.Schedule, a.Schedule),
		Conditions: deref(in.Conditions, a.Conditions), Priority: deref(in.Priority, a.Priority),
		OnceWithinMinutes: deref(in.OnceWithinMinutes, a.OnceWithinMinutes), RunOn: deref(in.RunOn, a.RunOn), RunAsMe: in.RunAsMe,
		MemoryIDs: deref(in.MemoryIDs, a.MemoryIDs), OneAtATime: deref(in.OneAtATime, a.OneAtATime), Resource: deref(in.Resource, a.Resource),
		ComputerRule: cmp.Or(in.ComputerRule, &a.ComputerRule),
	}
}

func deref[T any](p *T, fallback T) T {
	if p == nil {
		return fallback
	}
	return *p
}

// changeAutoPlays applies adds, then updates, then removes, stopping at the first failure with what already took effect.
func changeAutoPlays(ctx context.Context, s *Service, workspaceID, playID string, in playUpdateIn, applied []string) error {
	for _, add := range in.AddAutoPlays {
		a, err := s.CreateAutoPlay(ctx, workspaceID, playID, add.input())
		if err != nil {
			return stepErr(applied, "add_auto_plays", err)
		}
		applied = append(applied, "added auto play "+a.ID)
	}
	if len(in.UpdateAutoPlays) > 0 {
		current, err := s.ListAutoPlays(ctx, workspaceID, playID)
		if err != nil {
			return stepErr(applied, "update_auto_plays", err)
		}
		for _, change := range in.UpdateAutoPlays {
			a := findAutoPlay(current, change.ID)
			if a == nil {
				return stepErr(applied, "update_auto_plays", fmt.Errorf("%w: auto play %s is not one of this play's; play_list shows them", apperrs.ErrNotFound, change.ID))
			}
			enabled, next := change.overlay(a)
			if _, err := s.UpdateAutoPlay(ctx, workspaceID, playID, change.ID, enabled, next); err != nil {
				return stepErr(applied, "update_auto_plays", err)
			}
			applied = append(applied, "updated auto play "+change.ID)
		}
	}
	for _, id := range in.RemoveAutoPlays {
		if err := s.DeleteAutoPlay(ctx, workspaceID, playID, id); err != nil {
			return stepErr(applied, "remove_auto_plays", err)
		}
		applied = append(applied, "removed auto play "+id)
	}
	return nil
}

func findAutoPlay(list []*AutoPlay, id string) *AutoPlay {
	for _, a := range list {
		if a.ID == id {
			return a
		}
	}
	return nil
}

func (in playUpdateIn) changesAutoPlays() bool {
	return len(in.AddAutoPlays) > 0 || len(in.UpdateAutoPlays) > 0 || len(in.RemoveAutoPlays) > 0
}

// stepErr says which changes already took effect when a later step failed, even when err is hidden.
func stepErr(applied []string, step string, err error) error {
	if len(applied) == 0 {
		return err
	}
	return &mcptool.PartialError{Applied: applied, Err: fmt.Errorf("%s: %w", step, err)}
}

// dryRunsResult is play_update's answer to dry_run: one dry run per auto play tested.
type dryRunsResult struct {
	DryRuns []*DryRun `json:"dry_runs"`
}

// dryRunAutoPlays tests the auto plays add_auto_plays and update_auto_plays describe, or every one of the play, saving
// nothing (ADR 0252).
func dryRunAutoPlays(ctx context.Context, s *Service, p *Play, in playUpdateIn) (any, error) {
	if in.changesPlay() || len(in.RemoveAutoPlays) > 0 || in.RevertToVersion != nil {
		return nil, fmt.Errorf("%w: dry_run tests auto plays; send it with add_auto_plays or update_auto_plays alone", apperrs.ErrInvalid)
	}
	if s.runner == nil {
		return nil, fmt.Errorf("%w: auto plays are not running on this server", apperrs.ErrNotFound)
	}
	current, err := s.ListAutoPlays(ctx, in.WorkspaceID, p.ID)
	if err != nil {
		return nil, err
	}
	out := dryRunsResult{DryRuns: []*DryRun{}}
	test := func(id string, edit *AutoPlayInput) error {
		run, err := s.runner.DryRunAutoPlay(ctx, in.WorkspaceID, p.ID, id, edit)
		if err != nil {
			return err
		}
		out.DryRuns = append(out.DryRuns, run)
		return nil
	}
	for _, add := range in.AddAutoPlays {
		edit := add.input()
		if err := test("", &edit); err != nil {
			return nil, fmt.Errorf("add_auto_plays: %w", err)
		}
	}
	for _, change := range in.UpdateAutoPlays {
		a := findAutoPlay(current, change.ID)
		if a == nil {
			return nil, fmt.Errorf("%w: auto play %s is not one of this play's; play_list shows them", apperrs.ErrNotFound, change.ID)
		}
		_, edit := change.overlay(a)
		if err := test(a.ID, &edit); err != nil {
			return nil, fmt.Errorf("update_auto_plays: %w", err)
		}
	}
	if in.changesAutoPlays() {
		return out, nil
	}
	for _, a := range current {
		if err := test(a.ID, nil); err != nil {
			return nil, err
		}
	}
	return out, nil
}
