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
	if err := r.requireReadable(ctx, t); err != nil {
		return nil, err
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

// runOwner is what reading a trail or a queued run turns on: its project, its play, the person it belongs to, and the ticket
// it is on, if it is on one.
type runOwner struct {
	workspaceID, projectID, playID, personID, ticketID string
}

// ticketOf is targetID when the target is a ticket, else empty.
func ticketOf(targetType TargetType, targetID string) string {
	if targetType == TargetTicket {
		return targetID
	}
	return ""
}

// readableRuns keeps the rows of list the caller reads: in a project they can open, and theirs or of a play they can
// see on a ticket they read, from one read of the play rules per workspace (ADR 0148). A row on a project its reader can
// no longer open stays, so access given back brings it back.
func readableRuns[T any](ctx context.Context, r *Runner, list []T, owner func(T) runOwner) ([]T, error) {
	return permissions.ToldOf(ctx, func(ctx context.Context) ([]T, error) { return keptRuns(ctx, r, list, owner), nil })
}

func keptRuns[T any](ctx context.Context, r *Runner, list []T, owner func(T) runOwner) []T {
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
	readsTicket := r.ticketReader(ctx, ownersOf(list, owner))
	return slices.DeleteFunc(slices.Clone(list), func(row T) bool {
		o := owner(row)
		opens := o.projectID == "" || r.perm.HasPermission(ctx, actor, o.workspaceID, permissions.Member, resourceTypeProject, o.projectID)
		mine := actor != "" && actor == o.personID
		return !opens || (!mine && (!sees[o.workspaceID][o.playID] || !readsTicket(o)))
	})
}

func ownersOf[T any](list []T, owner func(T) runOwner) []runOwner {
	out := make([]runOwner, 0, len(list))
	for _, row := range list {
		out = append(out, owner(row))
	}
	return out
}

// ticketReader is whether the caller may see a run as far as its ticket goes: theirs, on no ticket, or on one they read. The
// project is the one the ticket is in now, from one read for all of runs; a ticket that is gone keeps its run's.
func (r *Runner) ticketReader(ctx context.Context, runs []runOwner) func(runOwner) bool {
	actor := actorID(ctx)
	asks := func(o runOwner) bool { return o.ticketID != "" && (actor == "" || actor != o.personID) }
	ids := map[string]bool{}
	for _, o := range runs {
		if asks(o) {
			ids[o.ticketID] = true
		}
	}
	if len(ids) == 0 {
		return func(runOwner) bool { return true }
	}
	places, err := r.trails.TicketPlaces(ctx, slices.Sorted(maps.Keys(ids)))
	if err != nil {
		permissions.NoteUnread(ctx, err)
		return func(o runOwner) bool { return !asks(o) }
	}
	return func(o runOwner) bool {
		if !asks(o) {
			return true
		}
		at, ok := places[o.ticketID]
		if !ok {
			at = TicketPlace{WorkspaceID: o.workspaceID, ProjectID: o.projectID}
		}
		return r.perm.HasPermission(ctx, actor, at.WorkspaceID, permissions.TicketsRead, resourceTypeProject, at.ProjectID)
	}
}

// RunOwner is who a run on a stack belongs to, which decides who may read it.
type RunOwner struct {
	WorkspaceID, ProjectID, PlayID, StarterID string
}

// ReadableRuns is which of runs, all on stacks and by trail id, the caller may read, as a target's trail list decides it.
func (r *Runner) ReadableRuns(ctx context.Context, runs map[string]RunOwner) (map[string]bool, error) {
	type run struct {
		id string
		o  RunOwner
	}
	list := make([]run, 0, len(runs))
	for id, o := range runs {
		list = append(list, run{id, o})
	}
	out := make(map[string]bool, len(runs))
	readable, err := readableRuns(ctx, r, list, func(x run) runOwner {
		return runOwner{x.o.WorkspaceID, x.o.ProjectID, x.o.PlayID, x.o.StarterID, ""}
	})
	for _, kept := range readable {
		out[kept.id] = true
	}
	return out, err
}

func trailOwner(t *Trail) runOwner {
	return runOwner{t.WorkspaceID, t.ProjectID, t.PlayID, t.StarterID, ticketOf(t.TargetType, t.TargetID)}
}

func queueOwner(it *QueueItem) runOwner {
	return runOwner{it.WorkspaceID, it.ProjectID, it.PlayID, it.PersonID, ticketOf(it.TargetType, it.TargetID)}
}

// readable is readableRuns for trails, with the computers a run passed over left to its starter alone, since they are theirs.
func (r *Runner) readable(ctx context.Context, list []*Trail) ([]*Trail, error) {
	out, err := readableRuns(ctx, r, list, trailOwner)
	for _, t := range out {
		if !isPerson(ctx, t.StarterID) {
			t.PassedOver = nil
		}
	}
	return out, err
}

// requireReadable answers t as not found to a caller who may not read it.
func (r *Runner) requireReadable(ctx context.Context, t *Trail) error {
	readable, err := r.readable(ctx, []*Trail{t})
	if err == nil && len(readable) == 0 {
		err = apperrs.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("get trail %s: %w", t.ID, err)
	}
	return nil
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
	list, err = r.readable(ctx, list)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	if err := r.requireThread(ctx, list[0].WorkspaceID, targetType, targetID); err != nil {
		return nil, err
	}
	return slices.DeleteFunc(list, func(t *Trail) bool { return t.Archived || playID != "" && t.PlayID != playID }), nil
}

// seenPlays is those of playIDs the caller can see.
func (r *Runner) seenPlays(ctx context.Context, workspaceID string, playIDs []string) ([]string, error) {
	sees, err := playsWith(ctx, r.perm, actorID(ctx), workspaceID, permissions.PlaysRead, playIDs)
	maps.DeleteFunc(sees, func(_ string, seen bool) bool { return !seen })
	return slices.AppendSeq(make([]string, 0, len(sees)), maps.Keys(sees)), err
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
		seen, err := r.seenPlays(ctx, workspaceID, playIDs)
		if err != nil {
			return nil, 0, err
		}
		f.Plays = append(f.Plays, seen...)
	}
	if f.Projects.ProjectIDs, f.Projects.All, err = r.perm.CallerProjects(ctx, permissions.Member); err != nil {
		return nil, 0, fmt.Errorf("list the projects the caller may open: %w", err)
	}
	if f.Tickets, err = ticketRuns(ctx, r.perm); err != nil {
		return nil, 0, err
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
	list, err = r.readable(ctx, list)
	if err != nil {
		return nil, err
	}
	for _, t := range list {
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
	list, err = r.readable(ctx, list)
	if err != nil {
		return nil, err
	}
	out := map[string]int{}
	for _, t := range list {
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
	list, err = readableRuns(ctx, r, list, queueOwner)
	if err != nil {
		return nil, err
	}
	for _, it := range list {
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
	if err := allowed(ctx, r.perm, actorID(ctx), play.WorkspaceID, permissions.PlaysRead, resourceTypePlay, play.ID, fmt.Errorf("get play %s: %w", playID, apperrs.ErrNotFound)); err != nil {
		return nil, err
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
	if targetType != TargetDoc {
		return nil
	}
	return allowed(ctx, r.perm, actorID(ctx), workspaceID, permissions.DocsThread, resourceTypeDoc, targetID, fmt.Errorf("%w: %s required on doc %s", apperrs.ErrForbidden, permissions.DocsThread, targetID))
}

// requireSteer lets a run's starter, or someone who can see its play and holds plays:write on it, act on the run; a run
// the caller can't read is not found.
func (r *Runner) requireSteer(ctx context.Context, t *Trail, act string) error {
	actor := actorID(ctx)
	if actor != "" && actor == t.StarterID {
		return nil
	}
	if err := r.requireReadable(ctx, t); err != nil {
		return err
	}
	if err := allowed(ctx, r.perm, actor, t.WorkspaceID, permissions.PlaysWrite, resourceTypePlay, t.PlayID, fmt.Errorf("%w: only the starter or a %s holder can %s", apperrs.ErrForbidden, permissions.PlaysWrite, act)); err != nil {
		return err
	}
	return nil
}
