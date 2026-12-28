package plays

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// Bounds on what a workspace keeps and one pipeline holds.
const (
	maxPipelines      = 100
	maxPipelineSteps  = 20
	maxPipelineName   = 80
	maxPipelineNote   = 4000
	maxPipelineLogged = 100
)

// PipelineStepKind is a play an agent runs, or a gate a person decides.
type PipelineStepKind string

const (
	PipelinePlay PipelineStepKind = "play"
	PipelineGate PipelineStepKind = "gate"
)

// PipelineStep is one step of a pipeline: a ticket play, or a gate its RoleID's holders decide, or anyone who may change
// the ticket when it names none.
type PipelineStep struct {
	Kind PipelineStepKind `json:"kind" enum:"play,gate"`
	// Name is a gate's own; a play's is its label, filled in when read.
	Name   string `json:"name,omitempty"`
	PlayID string `json:"play_id,omitempty"`
	RoleID string `json:"role_id,omitempty"`
	// Role names RoleID when read, empty once the role was deleted.
	Role string `json:"role,omitempty"`
}

// Pipeline is a workspace's named, ordered list of steps (ADR 0391).
type Pipeline struct {
	ID          string         `json:"id"`
	WorkspaceID string         `json:"workspace_id"`
	Name        string         `json:"name"`
	Steps       []PipelineStep `json:"steps"`
	// Rev grows with each save; a start names the one its person read.
	Rev       int       `json:"rev"`
	UpdatedBy string    `json:"updated_by"`
	UpdatedAt time.Time `json:"updated_at"`
}

// PipelineRepo persists pipelines and their runs on tickets.
type PipelineRepo interface {
	ListPipelines(ctx context.Context, workspaceID string) ([]*Pipeline, error)
	GetPipeline(ctx context.Context, id string) (*Pipeline, error)
	// SavePipeline creates or replaces it; ErrConflict when another of the workspace has its name.
	SavePipeline(ctx context.Context, p *Pipeline, evts ...eventbus.OutboxEvent) error
	DeletePipeline(ctx context.Context, id string, evts ...eventbus.OutboxEvent) error
	PipelineRunRepo
}

// PipelineRunRepo persists the pipelines going on tickets.
type PipelineRunRepo interface {
	// StartPipelineRun is ErrConflict while another pipeline is open on the ticket, and ErrPipelineChanged once the
	// pipeline is no longer at pipelineRev.
	StartPipelineRun(ctx context.Context, run *PipelineRun, pipelineRev int, evts ...eventbus.OutboxEvent) error
	GetPipelineRun(ctx context.Context, id string) (*PipelineRun, error)
	// NewestPipelineRun is the ticket's last one started, ErrNotFound when none was.
	NewestPipelineRun(ctx context.Context, ticketID string) (*PipelineRun, error)
	// SavePipelineRun saves what moved unless the run changed since run.Rev was read; ErrConflict then.
	SavePipelineRun(ctx context.Context, run *PipelineRun, evts ...eventbus.OutboxEvent) error
	// RunningPipelines are the runs at a play step, or only runID when it is set, each with where that step's queued run
	// stands and what else decides whether it may start.
	RunningPipelines(ctx context.Context, runID string) ([]PipelineAtPlay, error)
	// EnqueuePipelineStep queues it as run's step and saves run with it, unless something else is on the ticket; false then.
	EnqueuePipelineStep(ctx context.Context, run *PipelineRun, it *QueueItem, evts ...eventbus.OutboxEvent) (bool, error)
}

// RoleReader reads who a gate's role is (the roles domain, ADR 0017).
type RoleReader interface {
	// RoleOf is the name of a role of workspaceID and the user ids of its holders; an empty name for any other role.
	RoleOf(ctx context.Context, workspaceID, roleID string) (name string, holders []string, err error)
	// RoleNames names the roles of workspaceID among roleIDs, by id, in one read.
	RoleNames(ctx context.Context, workspaceID string, roleIDs []string) (map[string]string, error)
}

// PipelineInput is a pipeline as a person or an agent saves it.
type PipelineInput struct {
	WorkspaceID string         `json:"workspace_id"`
	Name        string         `json:"name"`
	Steps       []PipelineStep `json:"steps"`
}

// PipelineChangedEvent is the pipeline.changed payload.
type PipelineChangedEvent struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"workspace_id"`
	Deleted     bool   `json:"deleted,omitempty"`
}

// ErrPipelineChanged refuses starting a list other than the one its person read and agreed to.
var ErrPipelineChanged = fmt.Errorf("%w: this pipeline changed since you opened it; look again before you start it", apperrs.ErrConflict)

var errNoPipelines = fmt.Errorf("%w: pipelines are not available on this server", apperrs.ErrNotFound)

// Pipelines lists a workspace's, needing plays:read. A play the caller can't see shows without its name.
func (r *Runner) Pipelines(ctx context.Context, workspaceID string) ([]*Pipeline, error) {
	workspaceID = strings.TrimSpace(workspaceID)
	if err := r.requirePipelines(ctx, workspaceID, permissions.PlaysRead); err != nil {
		return nil, err
	}
	list, err := r.pipelines.ListPipelines(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	plays, err := r.plays.List(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("list plays: %w", err)
	}
	labels := map[string]string{}
	for _, p := range plays {
		labels[p.ID] = p.Label
	}
	steps := make([][]PipelineStep, 0, len(list))
	for _, p := range list {
		for i := range p.Steps {
			if p.Steps[i].Kind == PipelinePlay {
				p.Steps[i].Name = labels[p.Steps[i].PlayID]
			}
		}
		steps = append(steps, p.Steps)
	}
	return list, r.showSteps(ctx, workspaceID, "", steps...)
}

// showSteps names each gate's role, and blanks the plays the caller can't see unless the run is their own. It reads the
// roles once and the plays' rules once, however many lists of steps it is given.
func (r *Runner) showSteps(ctx context.Context, workspaceID, personID string, lists ...[]PipelineStep) error {
	var playIDs, roleIDs []string
	for _, step := range slices.Concat(lists...) {
		if step.PlayID != "" {
			playIDs = append(playIDs, step.PlayID)
		}
		if step.RoleID != "" {
			roleIDs = append(roleIDs, step.RoleID)
		}
	}
	names, err := r.roles.RoleNames(ctx, workspaceID, roleIDs)
	if err != nil {
		return fmt.Errorf("read the roles of the gates: %w", err)
	}
	actor := identity.ActorID(ctx)
	own := personID != "" && personID == actor
	sees := map[string]bool{}
	if !own {
		if sees, err = playsWith(ctx, r.perm, actor, workspaceID, permissions.PlaysRead, playIDs); err != nil {
			return err
		}
	}
	for _, steps := range lists {
		for i := range steps {
			steps[i].Role = names[steps[i].RoleID]
			if steps[i].Kind == PipelinePlay && !own && !sees[steps[i].PlayID] {
				steps[i].Name = ""
			}
		}
	}
	return nil
}

// SavePipeline creates a pipeline, or with id replaces one, needing plays:write. The ones already going keep the steps they
// started with.
func (r *Runner) SavePipeline(ctx context.Context, id string, in PipelineInput) (*Pipeline, error) {
	p := &Pipeline{ID: strings.TrimSpace(id), WorkspaceID: strings.TrimSpace(in.WorkspaceID), Name: strings.TrimSpace(in.Name), Steps: in.Steps, UpdatedBy: identity.ActorID(ctx), UpdatedAt: r.now().UTC()}
	var before *Pipeline
	if p.ID != "" {
		var err error
		if before, err = r.pipeline(ctx, p.ID, permissions.PlaysWrite); err != nil {
			return nil, err
		}
		p.WorkspaceID = before.WorkspaceID
	}
	if err := r.requirePipelines(ctx, p.WorkspaceID, permissions.PlaysWrite); err != nil {
		return nil, err
	}
	if p.Name == "" || utf8.RuneCountInString(p.Name) > maxPipelineName {
		return nil, fmt.Errorf("%w: a pipeline's name is 1 to %d characters", apperrs.ErrInvalid, maxPipelineName)
	}
	if err := r.checkSteps(ctx, p, before); err != nil {
		return nil, err
	}
	if before == nil {
		defer r.adding.Take(p.WorkspaceID)()
		have, err := r.pipelines.ListPipelines(ctx, p.WorkspaceID)
		if err != nil {
			return nil, err
		}
		if len(have) >= maxPipelines {
			return nil, fmt.Errorf("%w: a workspace takes at most %d pipelines; delete one first", apperrs.ErrInvalid, maxPipelines)
		}
		p.ID = ids.New()
	}
	evt := eventbus.OutboxEvent{ID: ids.New(), Topic: TopicPipelineChanged, Payload: PipelineChangedEvent{ID: p.ID, WorkspaceID: p.WorkspaceID}}
	err := r.pipelines.SavePipeline(ctx, p, evt)
	if errors.Is(err, apperrs.ErrConflict) {
		return nil, fmt.Errorf("%w: the workspace already has a pipeline named %q", apperrs.ErrConflict, p.Name)
	}
	if err != nil {
		return nil, err
	}
	return p, r.showSteps(ctx, p.WorkspaceID, "", p.Steps)
}

// checkSteps holds p to a list a ticket can go through: known ticket plays the caller sees, named gates, and at least one
// play. A play or role the pipeline already names may stay after it was deleted or hidden, so renaming the pipeline or
// changing another step never waits on it; starting it does.
func (r *Runner) checkSteps(ctx context.Context, p, before *Pipeline) error {
	if len(p.Steps) == 0 || len(p.Steps) > maxPipelineSteps {
		return fmt.Errorf("%w: a pipeline has 1 to %d steps", apperrs.ErrInvalid, maxPipelineSteps)
	}
	if !slices.ContainsFunc(p.Steps, func(s PipelineStep) bool { return s.Kind == PipelinePlay }) {
		return fmt.Errorf("%w: a pipeline needs at least one play", apperrs.ErrInvalid)
	}
	kept := func(match func(PipelineStep) bool) bool {
		return before != nil && slices.ContainsFunc(before.Steps, match)
	}
	for i := range p.Steps {
		s := &p.Steps[i]
		s.Name, s.PlayID, s.RoleID, s.Role = strings.TrimSpace(s.Name), strings.TrimSpace(s.PlayID), strings.TrimSpace(s.RoleID), ""
		switch s.Kind {
		case PipelinePlay:
			label, err := r.stepPlay(ctx, p.WorkspaceID, *s)
			if err != nil && !kept(func(b PipelineStep) bool { return b.PlayID == s.PlayID && s.PlayID != "" }) {
				return fmt.Errorf("%w (step %d)", err, i+1)
			}
			s.Name, s.RoleID = label, ""
		case PipelineGate:
			if err := r.checkGate(ctx, p.WorkspaceID, *s); err != nil && !kept(func(b PipelineStep) bool { return b.RoleID == s.RoleID && s.RoleID != "" && s.Name != "" }) {
				return fmt.Errorf("%w (step %d)", err, i+1)
			}
			s.PlayID = ""
		default:
			return fmt.Errorf("%w: step %d is a play or a gate", apperrs.ErrInvalid, i+1)
		}
	}
	return nil
}

// stepPlay is the label of a play step's play, a ticket play of the workspace the caller can see.
func (r *Runner) stepPlay(ctx context.Context, workspaceID string, s PipelineStep) (string, error) {
	play, err := r.plays.Get(ctx, s.PlayID)
	if err != nil && !errors.Is(err, apperrs.ErrNotFound) {
		return "", fmt.Errorf("get play %s: %w", s.PlayID, err)
	}
	if err != nil || play.WorkspaceID != workspaceID || !r.perm.HasPermission(ctx, identity.ActorID(ctx), workspaceID, permissions.PlaysRead, resourceTypePlay, play.ID) {
		return "", fmt.Errorf("%w: the workspace has no play %q", apperrs.ErrInvalid, s.PlayID)
	}
	if play.Type != TypeTicket {
		return "", fmt.Errorf("%w: %q is a %s play; a pipeline runs ticket plays", apperrs.ErrInvalid, play.Label, play.Type)
	}
	return play.Label, nil
}

func (r *Runner) checkGate(ctx context.Context, workspaceID string, s PipelineStep) error {
	if s.Name == "" || utf8.RuneCountInString(s.Name) > maxPipelineName {
		return fmt.Errorf("%w: a gate's name is 1 to %d characters", apperrs.ErrInvalid, maxPipelineName)
	}
	if s.RoleID == "" {
		return nil
	}
	name, _, err := r.roles.RoleOf(ctx, workspaceID, s.RoleID)
	if err != nil {
		return fmt.Errorf("read role %s: %w", s.RoleID, err)
	}
	if name == "" {
		return fmt.Errorf("%w: the workspace has no role %s", apperrs.ErrInvalid, s.RoleID)
	}
	return nil
}

// DeletePipeline removes one, needing plays:delete; the ones already going on tickets go on.
func (r *Runner) DeletePipeline(ctx context.Context, id string) error {
	p, err := r.pipeline(ctx, id, permissions.PlaysDelete)
	if err != nil {
		return err
	}
	return r.pipelines.DeletePipeline(ctx, p.ID, eventbus.OutboxEvent{ID: ids.New(), Topic: TopicPipelineChanged, Payload: PipelineChangedEvent{ID: p.ID, WorkspaceID: p.WorkspaceID, Deleted: true}})
}

// pipeline reads one as the caller, who must hold action; one of a workspace whose plays they can't read is not found.
func (r *Runner) pipeline(ctx context.Context, id string, action permissions.Action) (*Pipeline, error) {
	if r.pipelines == nil {
		return nil, errNoPipelines
	}
	p, err := r.pipelines.GetPipeline(ctx, strings.TrimSpace(id))
	if err != nil {
		return nil, err
	}
	if err := allowed(ctx, r.perm, identity.ActorID(ctx), p.WorkspaceID, permissions.PlaysRead, "", "", fmt.Errorf("get pipeline %s: %w", id, apperrs.ErrNotFound)); err != nil {
		return nil, err
	}
	return p, r.requirePipelines(ctx, p.WorkspaceID, action)
}

func (r *Runner) requirePipelines(ctx context.Context, workspaceID string, action permissions.Action) error {
	if r.pipelines == nil || r.queue == nil || r.roles == nil {
		return errNoPipelines
	}
	if workspaceID == "" {
		return fmt.Errorf("%w: workspace id is required", apperrs.ErrInvalid)
	}
	return allowed(ctx, r.perm, identity.ActorID(ctx), workspaceID, action, "", "", fmt.Errorf("%w: %s required", apperrs.ErrForbidden, action))
}
