package plays

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/agent"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/ids"
	"github.com/otal-labs/nexul/internal/platform/mcptool"
	"github.com/otal-labs/nexul/internal/platform/permissions"
)

const (
	// dryRunWalked is how many matches a dry run walks through the queue and the launch; the rest are only matched.
	dryRunWalked = 20
	// maxDryRunLines bounds a dry run's answer; the counts still cover every ticket.
	maxDryRunLines = 200
	// dryTurnWait bounds the wait for the turn a dry launch hands over from its own goroutine.
	dryTurnWait = 5 * time.Second
)

// DryOutcome is what the queue would do with a matched ticket's run.
type DryOutcome string

const (
	DryStart    DryOutcome = "start"
	DryWait     DryOutcome = "wait"
	DrySkip     DryOutcome = "skip"
	DryNotRun   DryOutcome = "not_run"
	DryNotTried DryOutcome = "not_tried"
)

// DryRun is what an auto play would do if it were switched on now: the tickets it would take, and for the first of them
// what the queue would decide, from the checks a real run passes (ADR 0252). It saves, starts and sends nothing.
type DryRun struct {
	AutoPlayID string `json:"auto_play_id"`
	Checked    int    `json:"checked" jsonschema:"Tickets read in projects the caller can open."`
	Matched    int    `json:"matched" jsonschema:"Of those, the tickets it would take now."`
	// Unchecked says some tickets sit in projects the caller cannot open, which a test neither checks nor counts.
	Unchecked bool `json:"unchecked"`
	// Lines are the matched tickets first, in the order they would queue, then the rest, up to 200.
	Lines []DryRunLine `json:"lines"`
}

// DryRunLine is one ticket and what the auto play would do with it.
type DryRunLine struct {
	TicketID string `json:"ticket_id"`
	Key      string `json:"key"`
	Title    string `json:"title"`
	In       bool   `json:"in" jsonschema:"Whether the auto play would take it."`
	// Why says why it is out, or why a matched run would wait, be skipped or not run; a wait names the queue's reason.
	Why string `json:"why"`
	// WaitingOn names each computer a waiting run could not land on and why, to the run's person alone, as the queue does.
	WaitingOn []PassedOver `json:"waiting_on"`
	Outcome   DryOutcome   `json:"outcome" enum:",start,wait,skip,not_run,not_tried" jsonschema:"For a matched ticket: start, wait, skip, not_run, or not_tried past the first 20."`
	// PersonID and Person are whom the run would go out as.
	PersonID string `json:"person_id"`
	Person   string `json:"person"`
	Priority Level  `json:"priority" enum:",high,normal,low"`
	// Computer is the computer that would take a run that starts, to the run's person alone.
	ComputerID string          `json:"computer_id"`
	Computer   string          `json:"computer"`
	Toolset    mcptool.Toolset `json:"toolset" enum:",full,read_only,tickets_docs"`
	// AsksBefore are the tools the run's token would wait on its owner's approval for.
	AsksBefore []string `json:"asks_before"`
	// Prompt is the play's part of the run's prompt: what it is asked, and the links and memories it is handed.
	Prompt string `json:"prompt"`
}

// AskReader names the ask-first tools a run of userID on computerID at toolset would wait on, minting nothing (ADR 0236).
type AskReader interface {
	RunAsks(ctx context.Context, userID, computerID string, toolset mcptool.Toolset) ([]string, error)
}

// SetAskReader wires what a dry run reads a run's approval gate from; without it a dry run names no ask-first tools.
func (r *Runner) SetAskReader(a AskReader) { r.asks = a }

// DryRunAutoPlay says what a ticket play's auto play would do if it were switched on now (autoplays:write, as editing
// it). id names a saved auto play; in, when given, is an edit to test unsaved, over the saved one or new.
func (r *Runner) DryRunAutoPlay(ctx context.Context, workspaceID, playID, id string, in *AutoPlayInput) (*DryRun, error) {
	workspaceID = strings.TrimSpace(workspaceID)
	if err := r.requireWorkspace(ctx, workspaceID, permissions.AutoplaysWrite); err != nil {
		return nil, err
	}
	play, err := r.seenPlay(ctx, playID)
	if err != nil {
		return nil, err
	}
	if play.WorkspaceID != workspaceID {
		return nil, fmt.Errorf("get play %s: %w", playID, apperrs.ErrNotFound)
	}
	if play.Type != TypeTicket || r.facts == nil {
		return nil, fmt.Errorf("%w: a dry run lists tickets, so only a ticket play's auto plays can be tested", apperrs.ErrInvalid)
	}
	a, err := r.autoPlayToTest(ctx, play, id, in)
	if err != nil {
		return nil, err
	}
	all, err := r.facts.WorkspaceTickets(ctx, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("read the tickets of workspace %s: %w", workspaceID, err)
	}
	out := &DryRun{AutoPlayID: a.ID, Lines: []DryRunLine{}}
	matched, outs := r.dryMatch(ctx, play, a, all, out)
	out.Matched = len(matched)
	rec := newDryRecord()
	d := r.dry(rec, a)
	byTicket, err := d.dryQueue(ctx, play, a, all, matched, rec)
	if err != nil {
		return nil, err
	}
	for i, t := range matched {
		line := DryRunLine{TicketID: t.ID, Key: t.Key, Title: t.Title, In: true, Priority: a.Priority.level(t.Facts)}
		if i >= dryRunWalked {
			line.Outcome, line.Why = DryNotTried, fmt.Sprintf("only the first %d matches are walked through the queue", dryRunWalked)
			out.Lines = append(out.Lines, line)
			continue
		}
		out.Lines = append(out.Lines, d.dryLaunch(ctx, line, byTicket[t.ID], rec))
	}
	out.Lines = append(out.Lines, outs...)
	if len(out.Lines) > maxDryRunLines {
		out.Lines = out.Lines[:maxDryRunLines]
	}
	return out, nil
}

// autoPlayToTest is the saved auto play with in laid over it, or a new one from in, checked as a save would and
// switched on, since a dry run asks what it would do once on.
func (r *Runner) autoPlayToTest(ctx context.Context, play *Play, id string, in *AutoPlayInput) (*AutoPlay, error) {
	now := r.now().UTC()
	a := &AutoPlay{ID: ids.New(), PlayID: play.ID, WorkspaceID: play.WorkspaceID, CreatedBy: identity.ActorID(ctx), CreatedAt: now, UpdatedAt: now}
	picked := true
	if id = strings.TrimSpace(id); id != "" {
		saved, err := r.plays.GetAutoPlay(ctx, id)
		if err != nil {
			return nil, fmt.Errorf("get auto play %s: %w", id, err)
		}
		if saved.PlayID != play.ID {
			return nil, fmt.Errorf("get auto play %s: %w", id, apperrs.ErrNotFound)
		}
		a, picked = saved, false
	}
	if in == nil && id == "" {
		return nil, fmt.Errorf("%w: name a saved auto play or send one to test", apperrs.ErrInvalid)
	}
	schedule := a.Schedule
	if in != nil {
		a.apply(*in)
		picked = picked || in.RunAsMe
	}
	a.normalize(play.Type)
	pinPerson(ctx, a, picked)
	if err := a.Validate(play.Type); err != nil {
		return nil, err
	}
	if err := a.checkCron(schedule); err != nil {
		return nil, err
	}
	a.Enabled = true
	return a, nil
}

// dryMatch splits the tickets the caller can open into those a would take, in queue order, and lines for the rest;
// a ticket in a project they cannot open is never checked, so how many match there cannot be learnt from a test.
func (r *Runner) dryMatch(ctx context.Context, play *Play, a *AutoPlay, all []TicketFacts, out *DryRun) ([]TicketFacts, []DryRunLine) {
	actor := identity.ActorID(ctx)
	opens := map[string]bool{}
	matched, outs := []TicketFacts{}, []DryRunLine{}
	for _, t := range all {
		open, ok := opens[t.ProjectID]
		if !ok {
			open = r.perm.HasPermission(ctx, actor, a.WorkspaceID, permissions.Member, resourceTypeProject, t.ProjectID)
			opens[t.ProjectID] = open
		}
		if !open {
			out.Unchecked = true
			continue
		}
		out.Checked++
		why := dryWhyOut(play, a, t.Facts)
		if why != "" {
			outs = append(outs, DryRunLine{TicketID: t.ID, Key: t.Key, Title: t.Title, Why: why})
			continue
		}
		matched = append(matched, t)
	}
	sortByPriority(a, matched)
	return matched, outs
}

// dryWhyOut is why a dry run leaves a ticket out: what a sweep or the matcher asks, then the moment read off the ticket.
func dryWhyOut(play *Play, a *AutoPlay, f Facts) string {
	if a.Moment == MomentSchedule {
		return sweepWhyOut(play, a, f)
	}
	if a.Moment == MomentTicketCreated && quietlyFiled(f.Reporter) {
		return "a ticket filed by an import, from a mail or from a public form starts no ticket.created play"
	}
	if why := whyOut(play, a, f); why != "" {
		return why
	}
	return momentGone(a, f)
}

// dryQueue offers the first matches to the queue as the moment, or for a schedule the sweep over all, would, and
// returns the item each got; a match with none was turned away before an item was written.
func (r *Runner) dryQueue(ctx context.Context, play *Play, a *AutoPlay, all, matched []TicketFacts, rec *dryRecord) (map[string]*QueueItem, error) {
	byTicket := map[string]*QueueItem{}
	if a.Moment == MomentSchedule {
		now := r.now().UTC()
		if err := r.fireSweep(ctx, a, play, sweepID(a, now), now, sweepTakes(play, a, slices.Clone(all))); err != nil {
			return nil, err
		}
		for _, it := range rec.queued() {
			byTicket[it.TargetID] = it
		}
		return byTicket, nil
	}
	actor := identity.ActorID(ctx)
	for _, t := range matched[:min(len(matched), dryRunWalked)] {
		m := moment{
			name: a.Moment, stage: t.Stage, targetType: TargetTicket, targetID: t.ID, projectID: t.ProjectID, causerID: actor,
			via: ViaWeb, eventID: "dry-run:" + t.ID,
		}
		before := len(rec.queued())
		if _, err := r.matchOne(ctx, a.WorkspaceID, a, m, t.Facts); err != nil {
			return nil, err
		}
		if q := rec.queued(); len(q) > before {
			byTicket[t.ID] = q[len(q)-1]
		}
	}
	return byTicket, nil
}

// dryLaunch is dryWalk's line as the caller may read it: which computer takes a run, or why each can't, is told to the
// run's person alone, as in the queue (ADR 0165).
func (r *Runner) dryLaunch(ctx context.Context, line DryRunLine, it *QueueItem, rec *dryRecord) DryRunLine {
	line = r.dryWalk(ctx, line, it, rec)
	if it != nil && !isPerson(ctx, it.PersonID) {
		line.WaitingOn, line.ComputerID, line.Computer = nil, "", ""
	}
	return line
}

// dryWalk takes a matched ticket's item to the front of its queue as the dispatcher would, and reads off the line.
func (r *Runner) dryWalk(ctx context.Context, line DryRunLine, it *QueueItem, rec *dryRecord) DryRunLine {
	if it == nil {
		line.Outcome, line.Why = DrySkip, "a run of this auto play already waits on it, or a sweep's max_runs left it out"
		return line
	}
	line.PersonID = it.PersonID
	if it.PersonID != "" {
		line.Person = r.login(ctx, it.PersonID)
	}
	if it.Status == QueueQueued {
		rec.reset()
		r.dispatchItem(ctx, &queuePass{now: r.now().UTC()}, it)
	}
	line.Why = it.Reason
	r.dryFull(it, rec)
	switch it.Status {
	case QueueStarted:
		line.Outcome, line.Why = DryStart, ""
		return r.dryStarted(ctx, line, rec)
	case QueueQueued:
		line.Outcome, line.WaitingOn = DryWait, it.WaitingOn
	case QueueSkipped, QueueCancelled:
		line.Outcome = DrySkip
	default:
		line.Outcome = DryNotRun
	}
	return line
}

// dryFull says on a waiting run's line when the computer it waits for is full with this test's own earlier start.
func (r *Runner) dryFull(it *QueueItem, rec *dryRecord) {
	rec.mu.Lock()
	full := rec.full
	rec.mu.Unlock()
	if it.Status != QueueQueued || full == "" {
		return
	}
	for i, p := range it.WaitingOn {
		if p.ComputerID == full && p.Why == "full" {
			it.WaitingOn[i].Text = p.Name + " would be busy with an earlier match of this test; it takes its runs at once in turn"
		}
	}
}

// dryStarted fills a started line from the trail and the turn its launch recorded. The prompt and the ask-first tools
// are read as the run's person, so only that person sees them; anyone else learns who.
func (r *Runner) dryStarted(ctx context.Context, line DryRunLine, rec *dryRecord) DryRunLine {
	trail, choice := rec.launched()
	if trail == nil {
		return line
	}
	line.ComputerID, line.Computer, line.Toolset = trail.ComputerID, choice.ComputerName, trail.Toolset
	line.AsksBefore = []string{}
	var req agent.TurnRequest
	select {
	case req = <-rec.turns:
	case <-time.After(dryTurnWait):
	case <-ctx.Done():
	}
	if identity.ActorID(ctx) != trail.StarterID {
		line.Why = "its prompt and ask-first tools are shown only to " + line.Person
		return line
	}
	if req.Play != nil {
		line.Prompt = agent.ComposeIncrementalPrompt(agent.PromptInput{Play: req.Play, Memories: req.Play.Memories, RequestAuthor: line.Person})
	}
	if r.asks != nil {
		asks, err := r.asks.RunAsks(identity.WithOutsideTools(eventbus.WithHeldTo(ctx, trail.HeldTo), len(trail.MCPServerIDs) > 0), trail.StarterID, trail.ComputerID, trail.Toolset)
		if err != nil {
			r.log.Warn("plays: read a dry run's ask-first tools", "error", err)
		}
		line.AsksBefore = append(line.AsksBefore, asks...)
	}
	return line
}

// queued is every item the dry queue took, in order.
func (d *dryRecord) queued() []*QueueItem {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.items
}

func (d *dryRecord) launched() (*Trail, HarnessChoice) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.trail, d.choice
}

// reset forgets the last launch's trail, pick and turn before the next one; counts and breakers carry over.
func (d *dryRecord) reset() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.trail, d.choice, d.full = nil, HarnessChoice{}, ""
	select {
	case <-d.turns:
	default:
	}
}
