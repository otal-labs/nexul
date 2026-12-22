package plays

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/paging"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// GetTrail returns one trail to its starter or to someone who can see its play, and docs:thread on the doc for a doc
// trail; anyone else, or someone outside its project, gets not found.
func (r *Runner) GetTrail(ctx context.Context, id string) (*Trail, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, fmt.Errorf("%w: trail id is required", apperrs.ErrInvalid)
	}
	t, err := r.trails.GetTrail(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get trail %s: %w", id, err)
	}
	if len(r.readable(ctx, []*Trail{t})) == 0 {
		return nil, fmt.Errorf("get trail %s: %w", id, apperrs.ErrNotFound)
	}
	if err := r.requireThread(ctx, t.WorkspaceID, t.TargetType, t.TargetID); err != nil {
		return nil, err
	}
	if err := r.withFoundMemories(ctx, t); err != nil {
		return nil, fmt.Errorf("list the memories trail %s read: %w", id, err)
	}
	if len(t.MCPServerIDs) > 0 && r.outside != nil {
		if t.OutsideCalls, err = r.outside.CallsOf(ctx, t.ID); err != nil {
			return nil, fmt.Errorf("list the outside calls of trail %s: %w", id, err)
		}
	}
	return t, nil
}

// runOwner is what reading a trail or a queued run turns on: its project, its play, and the person it belongs to.
type runOwner struct {
	workspaceID, projectID, playID, personID string
}

// readableRuns keeps the rows of list the caller reads: in a project they can open, and theirs or of a play they can
// see, from one read of the play rules per workspace (ADR 0148). A row on a project its reader can no longer open
// stays, so access given back brings it back.
func readableRuns[T any](ctx context.Context, r *Runner, list []T, owner func(T) runOwner) []T {
	actor := actorID(ctx)
	byWorkspace := map[string][]string{}
	for _, row := range list {
		o := owner(row)
		byWorkspace[o.workspaceID] = append(byWorkspace[o.workspaceID], o.playID)
	}
	sees := make(map[string]map[string]bool, len(byWorkspace))
	for workspaceID, playIDs := range byWorkspace {
		sees[workspaceID] = r.perm.PlaysWith(ctx, actor, workspaceID, permissions.PlaysRead, playIDs)
	}
	return slices.DeleteFunc(slices.Clone(list), func(row T) bool {
		o := owner(row)
		opens := o.projectID == "" || r.perm.HasPermission(ctx, actor, o.workspaceID, permissions.Member, resourceTypeProject, o.projectID)
		mine := actor != "" && actor == o.personID
		return !opens || (!mine && !sees[o.workspaceID][o.playID])
	})
}

// RunOwner is who a run belongs to, which decides who may read it.
type RunOwner struct {
	WorkspaceID, ProjectID, PlayID, StarterID string
}

// ReadableRuns is which of runs, by trail id, the caller may read, as a target's trail list decides it.
func (r *Runner) ReadableRuns(ctx context.Context, runs map[string]RunOwner) map[string]bool {
	type run struct {
		id string
		o  RunOwner
	}
	list := make([]run, 0, len(runs))
	for id, o := range runs {
		list = append(list, run{id, o})
	}
	out := make(map[string]bool, len(runs))
	for _, kept := range readableRuns(ctx, r, list, func(x run) runOwner {
		return runOwner{x.o.WorkspaceID, x.o.ProjectID, x.o.PlayID, x.o.StarterID}
	}) {
		out[kept.id] = true
	}
	return out
}

// readable is readableRuns for trails, with the computers a run passed over left to its starter alone, since they are theirs.
func (r *Runner) readable(ctx context.Context, list []*Trail) []*Trail {
	out := readableRuns(ctx, r, list, func(t *Trail) runOwner { return runOwner{t.WorkspaceID, t.ProjectID, t.PlayID, t.StarterID} })
	for _, t := range out {
		if !isPerson(ctx, t.StarterID) {
			t.PassedOver = nil
		}
	}
	return out
}

// ListTrails returns a target's trails newest first, under the same gate as GetTrail; a playID keeps that play's alone.
func (r *Runner) ListTrails(ctx context.Context, targetType TargetType, targetID, playID string) ([]*Trail, error) {
	targetID = strings.TrimSpace(targetID)
	if !targetType.valid() || targetID == "" {
		return nil, fmt.Errorf("%w: target type (ticket, doc, interview, or stack) and target id are required", apperrs.ErrInvalid)
	}
	list, err := r.trails.ListTrailsByTarget(ctx, targetType, targetID)
	if err != nil {
		return nil, fmt.Errorf("list trails for %s %s: %w", targetType, targetID, err)
	}
	list = r.readable(ctx, list)
	if len(list) == 0 {
		return nil, nil
	}
	if err := r.requireThread(ctx, list[0].WorkspaceID, targetType, targetID); err != nil {
		return nil, err
	}
	return slices.DeleteFunc(list, func(t *Trail) bool { return t.Archived || playID != "" && t.PlayID != playID }), nil
}

// PageTrails is one window of ListTrails, with the plays and projects that decide what the caller reads applied in SQL
// (ADR 0140); the target's own check still refuses the whole list.
func (r *Runner) PageTrails(ctx context.Context, targetType TargetType, targetID, playID string, w paging.Window) ([]*Trail, int, error) {
	targetID = strings.TrimSpace(targetID)
	if !targetType.valid() || targetID == "" {
		return nil, 0, fmt.Errorf("%w: target type (ticket, doc, interview, or stack) and target id are required", apperrs.ErrInvalid)
	}
	ran, err := r.trails.TrailPlaysOnTarget(ctx, targetType, targetID)
	if err != nil {
		return nil, 0, fmt.Errorf("list the plays run on %s %s: %w", targetType, targetID, err)
	}
	actor := actorID(ctx)
	f := TargetRuns{TargetType: targetType, TargetID: targetID, PlayID: strings.TrimSpace(playID), Mine: actor, Plays: []string{}}
	for workspaceID, playIDs := range ran {
		for id, sees := range r.perm.PlaysWith(ctx, actor, workspaceID, permissions.PlaysRead, playIDs) {
			if sees {
				f.Plays = append(f.Plays, id)
			}
		}
	}
	if f.Projects.ProjectIDs, f.Projects.All, err = r.perm.CallerProjects(ctx, permissions.Member); err != nil {
		return nil, 0, fmt.Errorf("list the projects the caller may open: %w", err)
	}
	list, total, err := r.trails.PageTrailsByTarget(ctx, f, w.Clamped())
	if err != nil {
		return nil, 0, fmt.Errorf("page trails for %s %s: %w", targetType, targetID, err)
	}
	if total == 0 {
		return []*Trail{}, 0, nil
	}
	for workspaceID := range ran {
		if err := r.requireThread(ctx, workspaceID, targetType, targetID); err != nil {
			return nil, 0, err
		}
	}
	for _, t := range list {
		if !isPerson(ctx, t.StarterID) {
			t.PassedOver = nil
		}
	}
	return list, total, nil
}

// backgroundTargets are the targets whose harness works on after its turn ended. The report carries no access of its own,
// so only those checked readable may be shown.
func (r *Runner) backgroundTargets(targetType TargetType) map[string]time.Time {
	if r.background == nil || targetType != TargetTicket {
		return map[string]time.Time{}
	}
	return r.background.BackgroundTickets()
}

// runTargets are the targets something runs or waits to run on, in every project.
func (r *Runner) runTargets(ctx context.Context, targetType TargetType, background map[string]time.Time) ([]string, error) {
	ids, err := r.trails.ListRunTargets(ctx, targetType)
	if err != nil {
		return nil, err
	}
	return slices.AppendSeq(ids, maps.Keys(background)), nil
}

// ActiveTrails maps each target with an active trail to that trail; targets the caller cannot read are left out, not refused.
func (r *Runner) ActiveTrails(ctx context.Context, targetType TargetType, targetIDs []string) (map[string]*Trail, error) {
	if !targetType.valid() {
		return nil, fmt.Errorf("%w: target type (ticket, doc, interview, or stack) is required", apperrs.ErrInvalid)
	}
	ids := make([]string, 0, len(targetIDs))
	for _, id := range targetIDs {
		if id = strings.TrimSpace(id); id != "" {
			ids = append(ids, id)
		}
	}
	out := map[string]*Trail{}
	if len(ids) == 0 {
		return out, nil
	}
	list, err := r.trails.ListActiveTrailsByTargets(ctx, targetType, ids)
	if err != nil {
		return nil, fmt.Errorf("list active trails: %w", err)
	}
	for _, t := range r.readable(ctx, list) {
		out[t.TargetID] = t
	}
	return out, nil
}

// RunningByWorkspace counts the starting or running trails the caller can read, per workspace.
func (r *Runner) RunningByWorkspace(ctx context.Context) (map[string]int, error) {
	list, err := r.trails.ListRunningTrails(ctx)
	if err != nil {
		return nil, fmt.Errorf("list running trails: %w", err)
	}
	out := map[string]int{}
	for _, t := range r.readable(ctx, list) {
		out[t.WorkspaceID]++
	}
	return out, nil
}

// QueuedTargets maps each target with a run waiting in the queue to its first; targets the caller cannot read are left
// out, not refused.
func (r *Runner) QueuedTargets(ctx context.Context, targetType TargetType, targetIDs []string) (map[string]*QueueItem, error) {
	out := map[string]*QueueItem{}
	if r.queue == nil || len(targetIDs) == 0 {
		return out, nil
	}
	list, err := r.queue.ListQueuedByTargets(ctx, targetType, targetIDs)
	if err != nil {
		return nil, fmt.Errorf("list queued runs: %w", err)
	}
	seen := readableRuns(ctx, r, list, func(it *QueueItem) runOwner { return runOwner{it.WorkspaceID, it.ProjectID, it.PlayID, it.PersonID} })
	for _, it := range seen {
		if _, ok := out[it.TargetID]; !ok {
			out[it.TargetID] = it
		}
	}
	return out, nil
}

// LatestChoices returns what starterID last picked for playID in projectID; empty choices when never run.
func (r *Runner) LatestChoices(ctx context.Context, starterID, playID, projectID string) (*Choices, error) {
	starterID, playID, projectID = strings.TrimSpace(starterID), strings.TrimSpace(playID), strings.TrimSpace(projectID)
	if starterID == "" || playID == "" || projectID == "" {
		return nil, fmt.Errorf("%w: starter, play id, and project id are required", apperrs.ErrInvalid)
	}
	play, err := r.plays.Get(ctx, playID)
	if err != nil {
		return nil, fmt.Errorf("get play %s: %w", playID, err)
	}
	if !r.perm.HasPermission(ctx, actorID(ctx), play.WorkspaceID, permissions.PlaysRead, resourceTypePlay, play.ID) {
		return nil, fmt.Errorf("get play %s: %w", playID, apperrs.ErrNotFound)
	}
	t, err := r.trails.LatestTrailForChoices(ctx, starterID, playID, projectID)
	if errors.Is(err, apperrs.ErrNotFound) {
		return &Choices{MemoryIDs: []string{}}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("latest trail for play %s: %w", playID, err)
	}
	return &Choices{MemoryIDs: t.SelectedMemoryIDs, ComputerID: t.ComputerID, Provider: t.Provider, Model: t.Model, ModelOptions: t.ModelOptions}, nil
}

// requireThread refuses a doc's runs to someone who may not see the doc's working thread.
func (r *Runner) requireThread(ctx context.Context, workspaceID string, targetType TargetType, targetID string) error {
	if targetType == TargetDoc && !r.perm.HasPermission(ctx, actorID(ctx), workspaceID, permissions.DocsThread, resourceTypeDoc, targetID) {
		return fmt.Errorf("%w: %s required on doc %s", apperrs.ErrForbidden, permissions.DocsThread, targetID)
	}
	return nil
}

// requireSteer lets a run's starter, or someone who can see its play and holds plays:write on it, act on the run; a run
// the caller can't read is not found.
func (r *Runner) requireSteer(ctx context.Context, t *Trail, act string) error {
	actor := actorID(ctx)
	if actor != "" && actor == t.StarterID {
		return nil
	}
	if len(r.readable(ctx, []*Trail{t})) == 0 {
		return fmt.Errorf("get trail %s: %w", t.ID, apperrs.ErrNotFound)
	}
	if !r.perm.HasPermission(ctx, actor, t.WorkspaceID, permissions.PlaysWrite, resourceTypePlay, t.PlayID) {
		return fmt.Errorf("%w: only the starter or a %s holder can %s", apperrs.ErrForbidden, permissions.PlaysWrite, act)
	}
	return nil
}
