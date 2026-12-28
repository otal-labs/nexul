package plays

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/harness"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/limits"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/platform/permissions"
	"github.com/otal-labs/nexul/internal/platform/redact"
)

const (
	// MaxAttempts is the most attempts one press asks for; each spends the presser's own tokens.
	MaxAttempts = 3
	minAttempts = 2
	// attemptsListed is how many of a ticket's newest presses are read.
	attemptsListed = 5
)

// Attempts is one press that asked for several attempts at a ticket, one run after another, one of which a person keeps
// (ADR 0402).
type Attempts struct {
	ID          string    `json:"id"`
	WorkspaceID string    `json:"workspace_id"`
	ProjectID   string    `json:"project_id"`
	TicketID    string    `json:"ticket_id"`
	PlayID      string    `json:"play_id"`
	PlayLabel   string    `json:"play_label"`
	PersonID    string    `json:"person_id" jsonschema:"Who pressed: every attempt runs as them, and they alone keep one."`
	Wanted      int       `json:"wanted"`
	CreatedAt   time.Time `json:"created_at"`
	KeptTrailID string    `json:"kept_trail_id" jsonschema:"The attempt kept; empty until its person keeps one."`
	Attempts    []Attempt `json:"attempts"`
	// Notice is what keeping one, or taking that back, could not do; never stored.
	Notice string `json:"notice,omitempty"`

	Via Via `json:"-"`
	// OwnDevice is whether its person, on their own device, pressed on a ticket a stranger had written by then, so its
	// attempts start there; text a stranger adds later takes a new press.
	OwnDevice bool          `json:"-"`
	HeldTo    []string      `json:"-"`
	Branch    string        `json:"-"`
	Press     AttemptsPress `json:"-"`
	// Queued is how many attempts were queued so far.
	Queued int `json:"-"`
	// Open is whether another attempt may still start.
	Open bool `json:"open" jsonschema:"Whether another attempt may still start."`
}

// AttemptsPress is what the press picked, which every attempt starts with.
type AttemptsPress struct {
	MemoryIDs          []string                `json:"memory_ids,omitempty"`
	CustomInstructions string                  `json:"custom_instructions,omitempty"`
	ComputerID         string                  `json:"computer_id,omitempty"`
	HarnessProjectID   string                  `json:"harness_project_id,omitempty"`
	Provider           string                  `json:"provider,omitempty"`
	Model              string                  `json:"model,omitempty"`
	ModelOptions       []harness.OptionSetting `json:"model_options,omitempty"`
	Inputs             map[string]any          `json:"inputs,omitempty"`
}

// Attempt is one run of the press; State is its run's, or its queued run's while it has none, or empty before its turn.
type Attempt struct {
	Number      int        `json:"number"`
	Branch      string     `json:"branch"`
	State       string     `json:"state"`
	Reason      string     `json:"reason,omitempty" jsonschema:"Why it waits, did not start, or failed."`
	QueueItemID string     `json:"queue_item_id,omitempty"`
	TrailID     string     `json:"trail_id,omitempty"`
	StartedAt   *time.Time `json:"started_at,omitempty"`
	EndedAt     *time.Time `json:"ended_at,omitempty"`
	Archived    bool       `json:"archived,omitempty"`
	PullRequest *AttemptPR `json:"pull_request,omitempty" jsonschema:"The open pull request from its branch, linked to the ticket."`
}

// AttemptPR names a pull request.
type AttemptPR struct {
	Owner  string `json:"owner"`
	Repo   string `json:"repo"`
	Number int    `json:"number"`
}

// AttemptRepo keeps presses that asked for several attempts.
type AttemptRepo interface {
	// Create saves a and queues it as its first attempt, unless a run waits or goes on the ticket or a claim is held; false then.
	Create(ctx context.Context, a *Attempts, it *QueueItem, evts ...eventbus.OutboxEvent) (bool, error)
	Get(ctx context.Context, id string) (*Attempts, error)
	// ListByTicket returns the ticket's newest limit presses, newest first.
	ListByTicket(ctx context.Context, ticketID string, limit int) ([]*Attempts, error)
	// Due are the presses whose next attempt may be queued.
	Due(ctx context.Context) ([]*Attempts, error)
	// Enqueue queues it as its press's next attempt, unless the press stopped being due meanwhile; false then.
	Enqueue(ctx context.Context, it *QueueItem, evts ...eventbus.OutboxEvent) (bool, error)
	// Spent are the open presses that start no more: one was stopped, cancelled or refused, or the ticket is done.
	Spent(ctx context.Context) ([]*Attempts, error)
	// LeftOn is whether a press on the ticket may still start another attempt.
	LeftOn(ctx context.Context, ticketID string) (bool, error)
	// End queues no further attempt of the press.
	End(ctx context.Context, id string, evts ...eventbus.OutboxEvent) error
	// Keep records trailID as the attempt kept and archives the runs of the others; ErrConflict when one is kept already. It
	// returns the revision its RecordClosedPRs go by.
	Keep(ctx context.Context, id, trailID string, evts ...eventbus.OutboxEvent) (rev int, err error)
	// RecordClosedPRs replaces the pull requests Unkeep opens again; false, writing nothing, once the press moved past rev.
	RecordClosedPRs(ctx context.Context, id string, rev int, prs []AttemptPR) (bool, error)
	// Unkeep takes a Keep back, brings every run of the press back, and returns what the Keep closed; ErrConflict when none is kept.
	Unkeep(ctx context.Context, id string, evts ...eventbus.OutboxEvent) (rev int, closed []AttemptPR, err error)
}

// attemptKeptSkip and attemptDoneSkip are why an attempt that was queued does not start.
const (
	attemptKeptSkip = "another attempt was kept"
	attemptDoneSkip = "the ticket is done"
)

var (
	// ErrAttemptKept and ErrAttemptDone are an attempt's insert finding that it is no longer wanted.
	ErrAttemptKept = fmt.Errorf("%w: %s", apperrs.ErrConflict, attemptKeptSkip)
	ErrAttemptDone = fmt.Errorf("%w: %s", apperrs.ErrConflict, attemptDoneSkip)
	// ErrAttemptsOnDone, ErrAttemptsInPipeline and ErrAttemptsGoing keep a press, a pipeline and any other queued run apart.
	ErrAttemptsOnDone     = fmt.Errorf("%w: the ticket is done; move it back to a column of open work first", apperrs.ErrConflict)
	ErrAttemptsInPipeline = fmt.Errorf("%w: a pipeline is open on this ticket; let it finish or cancel it first", apperrs.ErrConflict)
	ErrAttemptsGoing      = fmt.Errorf("%w: attempts are going on this ticket; let them finish, or keep or stop one first", apperrs.ErrConflict)
)

// AttemptsChangedEvent is the play.attempts_changed payload.
type AttemptsChangedEvent struct {
	AttemptsID  string `json:"attempts_id"`
	TicketID    string `json:"ticket_id"`
	ProjectID   string `json:"project_id"`
	WorkspaceID string `json:"workspace_id"`
	KeptTrailID string `json:"kept_trail_id" jsonschema:"The attempt kept; empty while none is."`
}

var errKeepOnDevice = fmt.Errorf("%w: a person keeps an attempt, in Nexul's web app, signed in as themselves", apperrs.ErrForbidden)

func attemptsEvent(a *Attempts, kept string) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicAttemptsChanged, Payload: AttemptsChangedEvent{
		AttemptsID: a.ID, TicketID: a.TicketID, ProjectID: a.ProjectID, WorkspaceID: a.WorkspaceID, KeptTrailID: kept,
	}}
}

func AttemptBranch(base string, n int) string { return fmt.Sprintf("%s-%d", base, n) }

// RunAttempts asks for wanted attempts at a ticket: the first is queued now and each next one once the one before it
// ended, all as the caller, on their own computers. A ticket has one agent at a time, so they never run side by side.
func (r *Runner) RunAttempts(ctx context.Context, in RunInput, wanted int) (*Attempts, error) {
	actor, _ := identity.ActorFromCtx(ctx)
	if err := r.mayAttempt(actor, in, wanted); err != nil {
		return nil, err
	}
	ticketID := strings.TrimSpace(in.TargetID)
	play, tgt, err := r.assignable(ctx, actor.ID, in.PlayID, ticketID)
	if err != nil {
		return nil, err
	}
	if play.Toolset != "" && play.Toolset != mcptool.ToolsetFull {
		return nil, fmt.Errorf("%w: %s cannot open a pull request, so there is nothing to choose between", apperrs.ErrInvalid, play.Label)
	}
	press, err := attemptsPress(play, in)
	if err != nil {
		return nil, err
	}
	own, err := r.ticketFree(ctx, actor.ID, ticketID)
	if err != nil {
		return nil, err
	}
	if own != nil {
		return nil, fmt.Errorf("%w: you have a run queued on this ticket; cancel it first", apperrs.ErrConflict)
	}
	f, err := r.facts.Facts(ctx, TargetTicket, ticketID)
	if err != nil {
		return nil, fmt.Errorf("get ticket %s: %w", ticketID, err)
	}
	id := ids.New()
	a := &Attempts{
		ID: id, WorkspaceID: play.WorkspaceID, ProjectID: tgt.projectID, TicketID: ticketID, PlayID: play.ID, PlayLabel: play.Label, PersonID: actor.ID,
		Wanted: wanted, CreatedAt: r.now().UTC(), Via: in.Via, OwnDevice: actor.OnOwnDevice() && f.Stranger, HeldTo: eventbus.HeldTo(ctx), Press: press,
		Branch: strings.ToLower(tgt.title) + "-attempt-" + id[len(id)-6:],
	}
	it := r.attemptItem(a, 1)
	queued, err := r.attempts.Create(ctx, a, it, r.queueEvent(TopicQueued, it), attemptsEvent(a, ""))
	if err != nil {
		return nil, err
	}
	if !queued {
		return nil, r.raced(ctx, actor.ID, ticketID)
	}
	r.Kick()
	return r.readAttempts(ctx, a)
}

// mayAttempt checks what a press of several attempts asks for before anything is read.
func (r *Runner) mayAttempt(actor identity.Actor, in RunInput, wanted int) error {
	if actor.Automation != nil {
		return fmt.Errorf("%w: an automation queues a play with runPlay; asking for attempts is a person's", apperrs.ErrForbidden)
	}
	if actor.ID == "" {
		return fmt.Errorf("%w: only a signed-in person asks for attempts", apperrs.ErrUnauthorized)
	}
	if r.attempts == nil || r.queue == nil {
		return fmt.Errorf("%w: attempts are not running on this server", apperrs.ErrNotFound)
	}
	if wanted < minAttempts || wanted > MaxAttempts {
		return fmt.Errorf("%w: ask for %d to %d attempts", apperrs.ErrInvalid, minAttempts, MaxAttempts)
	}
	if in.TargetType != TargetTicket {
		return fmt.Errorf("%w: only a ticket play makes several attempts", apperrs.ErrInvalid)
	}
	return nil
}

// attemptsPress checks what the press picked, so a mistake is refused now rather than by a run hours later. A token pasted
// into it is masked, since it is kept until the last attempt starts.
func attemptsPress(play *Play, in RunInput) (AttemptsPress, error) {
	if err := limits.Text("a run's instructions", in.CustomInstructions, ""); err != nil {
		return AttemptsPress{}, err
	}
	if _, err := resolveInputs(play.Inputs, in.Inputs); err != nil {
		return AttemptsPress{}, err
	}
	options, err := harness.CleanOptions(in.ModelOptions)
	if err != nil {
		return AttemptsPress{}, err
	}
	press := AttemptsPress{
		MemoryIDs: normalizeIDs(in.MemoryIDs), CustomInstructions: strings.TrimSpace(in.CustomInstructions), ComputerID: in.ComputerID,
		HarnessProjectID: in.HarnessProjectID, Provider: in.Provider, Model: in.Model, ModelOptions: options, Inputs: in.Inputs,
	}
	raw, found, err := redact.JSON(press)
	if err != nil || !found {
		return press, err
	}
	var masked AttemptsPress
	if err := json.Unmarshal(raw, &masked); err != nil {
		return AttemptsPress{}, fmt.Errorf("mask what the attempts start with: %w", err)
	}
	return masked, nil
}

func (r *Runner) attemptItem(a *Attempts, n int) *QueueItem {
	now := r.now().UTC()
	return &QueueItem{
		ID: ids.New(), WorkspaceID: a.WorkspaceID, ProjectID: a.ProjectID, TargetType: TargetTicket, TargetID: a.TicketID, AttemptsID: a.ID, Attempt: n,
		PlayID: a.PlayID, PlayLabel: a.PlayLabel, PersonID: a.PersonID, RunOn: RunOnCauser, Moment: MomentTicketAssigned,
		Priority: LevelNormal, Status: QueueQueued, Via: a.Via, QueuedAt: now, NotBefore: now, HeldTo: a.HeldTo, OwnDevice: a.OwnDevice,
	}
}

// queueAttempts queues the next attempt of every press whose last one ended. The dispatcher calls it before each pass, so
// whatever ended it, a restart included, it is found.
func (r *Runner) queueAttempts(ctx context.Context, pass *queuePass) error {
	if r.attempts == nil {
		return nil
	}
	spent, err := r.attempts.Spent(ctx)
	if err != nil {
		return err
	}
	for _, a := range spent {
		if err := r.attempts.End(ctx, a.ID, attemptsEvent(a, a.KeptTrailID)); err != nil {
			return err
		}
	}
	due, err := r.attempts.Due(ctx)
	if err != nil {
		return err
	}
	for _, a := range due {
		it := r.attemptItem(a, a.Queued+1)
		if _, err := r.attempts.Enqueue(ctx, it, r.queueEvent(TopicQueued, it)); err != nil {
			r.log.Error("plays: queue the next attempt", "ticket", a.TicketID, "attempts", a.ID, "error", err)
			pass.wakeAt(pass.now.Add(heldRetry))
		}
	}
	return nil
}

// endAttempts queues no more of a press one of whose attempts was stopped, cancelled or refused.
func (r *Runner) endAttempts(ctx context.Context, id string) {
	if id == "" || r.attempts == nil {
		return
	}
	if err := r.attempts.End(ctx, id); err != nil {
		r.log.Error("plays: end the attempts of a press", "attempts", id, "error", err)
	}
}

// asAttempt gives a queued attempt's run what its press picked, or ErrAttemptKept before any computer is asked.
func (r *Runner) asAttempt(ctx context.Context, it *QueueItem, trail *Trail, tgt *target, pick *HarnessChoice) error {
	if it.AttemptsID == "" {
		return nil
	}
	a, err := r.attempts.Get(ctx, it.AttemptsID)
	if err != nil {
		return err
	}
	if a.KeptTrailID != "" {
		return ErrAttemptKept
	}
	p := a.Press
	trail.AttemptsID, trail.Attempt = it.AttemptsID, it.Attempt
	trail.SelectedMemoryIDs, trail.CustomInstructions = p.MemoryIDs, p.CustomInstructions
	tgt.inputs, tgt.attemptBranch = p.Inputs, AttemptBranch(a.Branch, it.Attempt)
	pick.ComputerID, pick.HarnessProjectID, pick.Provider, pick.Model, pick.ModelOptions = p.ComputerID, p.HarnessProjectID, p.Provider, p.Model, p.ModelOptions
	return nil
}

// attemptBlocks sends an attempt to a branch of its own and leaves the finish to the person who compares them. It does not
// say that there are others, so the run judges the ticket alone.
func attemptBlocks(tgt target) []string {
	if tgt.attemptBranch == "" {
		return nil
	}
	return []string{fmt.Sprintf("Do this work on a new branch named `%s`, started from the repository's default branch, and open one pull request from it, linked to this ticket. "+
		"This holds wherever the instructions above or a memory say otherwise: do not continue, read or mention any other branch, pull request or run of this ticket, "+
		"do not merge, leave the ticket in its column, and release any claim you take on it. A person reads the pull request, merges it and moves the ticket.", tgt.attemptBranch)}
}

// ListAttempts returns the ticket's newest presses that asked for several attempts, for whoever reads the ticket's runs,
// each attempt with its open pull request while none of its press is kept.
func (r *Runner) ListAttempts(ctx context.Context, ticketID string) ([]*Attempts, error) {
	all, err := r.attemptsOn(ctx, ticketID)
	if err != nil {
		return nil, err
	}
	// Only a run opens a pull request, so its git host is asked once there is one to compare.
	compared := func(a *Attempts) bool {
		return a.KeptTrailID == "" && slices.ContainsFunc(a.Attempts, func(at Attempt) bool { return at.TrailID != "" })
	}
	if r.links == nil || !slices.ContainsFunc(all, compared) {
		return all, nil
	}
	heads, err := r.links.OpenPullRequests(ctx, strings.TrimSpace(ticketID))
	if err != nil {
		r.log.Warn("plays: read the pull requests of attempts", "ticket", ticketID, "error", err)
		return all, nil
	}
	for _, a := range all {
		if !compared(a) {
			continue
		}
		for i := range a.Attempts {
			a.Attempts[i].PullRequest = pullRequestOf(a.Attempts[i], heads)
		}
	}
	return all, nil
}

// attemptsOn is ListAttempts without the pull requests, asking no git host.
func (r *Runner) attemptsOn(ctx context.Context, ticketID string) ([]*Attempts, error) {
	f, workspaceID, err := r.ticketTarget(ctx, ticketID)
	if err != nil {
		return nil, err
	}
	if r.attempts == nil {
		return []*Attempts{}, nil
	}
	all, err := r.attempts.ListByTicket(ctx, strings.TrimSpace(ticketID), attemptsListed)
	if err != nil {
		return nil, err
	}
	playIDs := make([]string, 0, len(all))
	for _, a := range all {
		a.ProjectID = f.ProjectID
		playIDs = append(playIDs, a.PlayID)
	}
	actor := identity.ActorID(ctx)
	sees, err := playsWith(ctx, r.perm, actor, workspaceID, permissions.PlaysRead, playIDs)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(all, func(a *Attempts) bool { return a.PersonID != actor && !sees[a.PlayID] }), nil
}

// pullRequestOf is the open pull request on an attempt's branch, nil without one.
func pullRequestOf(at Attempt, heads []PullRequestHead) *AttemptPR {
	i := slices.IndexFunc(heads, func(h PullRequestHead) bool { return h.Branch == at.Branch && !h.Fork })
	if i < 0 {
		return nil
	}
	return &AttemptPR{Owner: heads[i].Owner, Repo: heads[i].Repo, Number: heads[i].Number}
}

// readAttempts is one press as it stands now, as its person reads it.
func (r *Runner) readAttempts(ctx context.Context, was *Attempts) (*Attempts, error) {
	a, err := r.attempts.Get(ctx, was.ID)
	if err != nil {
		return nil, err
	}
	a.ProjectID = was.ProjectID
	return a, nil
}

// ownAttempts reads a press as the person who made it; to anyone else who reads the ticket's runs it is not theirs to
// decide, and to the rest it is not there.
func (r *Runner) ownAttempts(ctx context.Context, id string) (*Attempts, error) {
	if r.attempts == nil {
		return nil, fmt.Errorf("get attempts %s: %w", id, apperrs.ErrNotFound)
	}
	a, err := r.attempts.Get(ctx, strings.TrimSpace(id))
	if err != nil {
		return nil, err
	}
	f, _, err := r.ticketTarget(ctx, a.TicketID)
	if permissions.Unread(err) {
		return nil, fmt.Errorf("get attempts %s: %w", id, err)
	}
	if err != nil {
		return nil, fmt.Errorf("get attempts %s: %w", id, apperrs.ErrNotFound)
	}
	a.ProjectID = f.ProjectID
	if a.PersonID != identity.ActorID(ctx) {
		return nil, fmt.Errorf("%w: only the person who asked for these attempts keeps one", apperrs.ErrForbidden)
	}
	return a, nil
}

// KeepAttempt keeps one ended attempt: the others stop, their runs are archived and their pull requests closed. Nothing is
// merged and no branch deleted, so UnkeepAttempt takes it all back.
func (r *Runner) KeepAttempt(own identity.OwnDevice, id, trailID string) (*Attempts, error) {
	ctx := own.Context()
	a, err := r.ownAttempts(ctx, id)
	if err != nil {
		return nil, err
	}
	trailID = strings.TrimSpace(trailID)
	i := slices.IndexFunc(a.Attempts, func(at Attempt) bool { return at.TrailID != "" && at.TrailID == trailID })
	if i < 0 {
		return nil, fmt.Errorf("%w: run %s is not one of these attempts", apperrs.ErrInvalid, trailID)
	}
	if TrailState(a.Attempts[i].State).Active() {
		return nil, fmt.Errorf("%w: that attempt is still running; wait for it or stop it first", apperrs.ErrConflict)
	}
	rev, err := r.attempts.Keep(ctx, a.ID, trailID, attemptsEvent(a, trailID))
	if err != nil {
		return nil, err
	}
	ctx = context.WithoutCancel(ctx) // it is kept, whatever becomes of the request
	// Read again: an attempt that was starting has its run on record by now, or finds another kept and never gets one.
	if a, err = r.readAttempts(ctx, a); err != nil {
		return nil, err
	}
	var left []string
	for n, at := range a.Attempts {
		if n == i {
			continue
		}
		if err := r.dropAttempt(ctx, at); err != nil {
			r.log.Warn("plays: stop an attempt that was not kept", "attempts", a.ID, "attempt", at.Number, "error", err)
			left = append(left, fmt.Sprintf("attempt %d is still going; stop it from its run", at.Number))
		}
	}
	unclosed, err := r.closeAttemptPRs(ctx, a, i, rev)
	if err != nil {
		return nil, err
	}
	out, err := r.readAttempts(ctx, a)
	if err != nil {
		return nil, err
	}
	out.Notice = strings.Join(append(left, unclosed...), "; ")
	return out, nil
}

// dropAttempt cancels an attempt's queued run or stops its going one.
func (r *Runner) dropAttempt(ctx context.Context, at Attempt) error {
	var err error
	if at.State == string(QueueQueued) {
		_, err = r.CancelQueued(ctx, at.QueueItemID)
	}
	if TrailState(at.State).Active() {
		_, err = r.Stop(ctx, at.TrailID)
	}
	if errors.Is(err, apperrs.ErrConflict) {
		return nil // it ended meanwhile, or it is starting, and its insert finds another one kept
	}
	return err
}

// prSettled is what became of closing or opening a pull request.
type prSettled int

const (
	prDone prSettled = iota
	prRefused
	// prUnknown is a request whose answer never came, on a pull request nobody could look at after.
	prUnknown
)

// settlePR closes or opens a pull request. A failure says nothing by itself, since the answer may be what got lost, so the
// pull request is looked at before anything is said about it.
func (r *Runner) settlePR(ctx context.Context, a *Attempts, pr AttemptPR, open bool) prSettled {
	err := r.links.SetPullRequestOpen(ctx, a.TicketID, pr, open)
	if err == nil {
		return prDone
	}
	r.log.Warn("plays: close or open an attempt's pull request", "attempts", a.ID, "pull_request", pr.String(), "open", open, "error", err)
	is, err := r.links.PullRequestOpen(ctx, a.TicketID, pr)
	if err != nil {
		r.log.Warn("plays: look at an attempt's pull request", "attempts", a.ID, "pull_request", pr.String(), "error", err)
		return prUnknown
	}
	if is != open {
		return prRefused
	}
	return prDone
}

func (pr AttemptPR) String() string { return fmt.Sprintf("%s/%s#%d", pr.Owner, pr.Repo, pr.Number) }

// otherPRs are the open pull requests of every attempt but kept, found by its exact branch among those linked to the ticket,
// in the project's own repositories; left says when they could not be read.
func (r *Runner) otherPRs(ctx context.Context, a *Attempts, kept int) (prs []AttemptPR, left []string) {
	if r.links == nil {
		return nil, nil
	}
	heads, err := r.links.HealHeads(ctx, a.TicketID)
	if err != nil {
		r.log.Warn("plays: read the pull requests of attempts to close", "attempts", a.ID, "error", err)
		return nil, []string{"the other attempts' pull requests could not be read; close them on the git host"}
	}
	for _, h := range heads {
		n := slices.IndexFunc(a.Attempts, func(at Attempt) bool { return at.Branch == h.Branch })
		if n >= 0 && n != kept && !h.Fork && !h.OutsideProject {
			prs = append(prs, AttemptPR{Owner: h.Owner, Repo: h.Repo, Number: h.Number})
		}
	}
	return prs, nil
}

// closeAttemptPRs closes the open pull requests of every attempt but kept and returns a line for each it could not. The
// whole list is saved before the first one closes, so a take back opens them again wherever this was cut off; once the
// press moved past rev, from another tab, it stops and opens the one it had just closed.
func (r *Runner) closeAttemptPRs(ctx context.Context, a *Attempts, kept, rev int) ([]string, error) {
	prs, left := r.otherPRs(ctx, a, kept)
	still, err := r.attempts.RecordClosedPRs(ctx, a.ID, rev, prs)
	if err != nil || !still {
		return left, err
	}
	closed := slices.Clone(prs)
	for _, pr := range prs {
		switch r.settlePR(ctx, a, pr, false) {
		case prRefused:
			left = append(left, pr.String()+" is still open; close it on the git host")
			closed = slices.DeleteFunc(closed, func(c AttemptPR) bool { return c == pr })
		case prUnknown:
			left = append(left, "nobody knows whether "+pr.String()+" closed; look at it on the git host")
		case prDone:
		}
		still, err := r.attempts.RecordClosedPRs(ctx, a.ID, rev, closed)
		if err != nil {
			return nil, err
		}
		if !still {
			return r.openPRs(ctx, a, []AttemptPR{pr}, nil), nil
		}
	}
	return left, nil
}

// openPRs opens pull requests again while going says to go on, and returns a line for each it could not.
func (r *Runner) openPRs(ctx context.Context, a *Attempts, prs []AttemptPR, going func(rest []AttemptPR) bool) []string {
	var left []string
	for i, pr := range prs {
		if going != nil && !going(prs[i:]) {
			return left
		}
		switch r.settlePR(ctx, a, pr, true) {
		case prRefused:
			left = append(left, pr.String()+" could not be opened again; open it on the git host")
		case prUnknown:
			left = append(left, "nobody knows whether "+pr.String()+" is open again; look at it on the git host")
		case prDone:
		}
	}
	return left
}

// UnkeepAttempt takes a KeepAttempt back: every run of the press is back in the ticket's list and the pull requests it
// closed are open again. It starts nothing, so an attempt that was stopped or never queued stays so.
func (r *Runner) UnkeepAttempt(own identity.OwnDevice, id string) (*Attempts, error) {
	ctx := own.Context()
	a, err := r.ownAttempts(ctx, id)
	if err != nil {
		return nil, err
	}
	rev, closed, err := r.attempts.Unkeep(ctx, a.ID, attemptsEvent(a, ""))
	if err != nil {
		return nil, err
	}
	ctx = context.WithoutCancel(ctx)
	// One kept again from another tab meanwhile closes what it means to close, so this stops.
	record := func(rest []AttemptPR) bool {
		still, err := r.attempts.RecordClosedPRs(ctx, a.ID, rev, rest)
		if err != nil {
			r.log.Warn("plays: record what a take back has left to open", "attempts", a.ID, "error", err)
		}
		return still || err != nil
	}
	left := r.openPRs(ctx, a, closed, record)
	record(nil)
	out, err := r.readAttempts(ctx, a)
	if err != nil {
		return nil, err
	}
	out.Notice = strings.Join(left, "; ")
	return out, nil
}
