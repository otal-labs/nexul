package plays

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/platform/cron"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/labels"
)

// Moment is what happens to a ticket, doc, or stack that an auto play waits for; the values are stored, so they never change.
type Moment string

const (
	MomentTicketUnblocked    Moment = "ticket.unblocked"
	MomentTicketEnteredStage Moment = "ticket.entered_stage"
	MomentTicketCreated      Moment = "ticket.created"
	MomentTicketDeveloperSet Moment = "ticket.developer_set"
	MomentTicketTesterSet    Moment = "ticket.tester_set"
	MomentTicketTestFailed   Moment = "ticket.test_failed"
	// MomentTicketCIFailed is a check failing on the head of a pull request linked to the ticket.
	MomentTicketCIFailed Moment = "ticket.ci_failed"
	// MomentTicketChangesRequested is a person's review asking for changes on a pull request linked to the ticket.
	MomentTicketChangesRequested Moment = "ticket.changes_requested"
	MomentDocCreated             Moment = "doc.created"
	MomentDocChanged             Moment = "doc.changed"
	MomentStackServiceCrashed    Moment = "stack.service_crashed"
	MomentStackServiceRecovered  Moment = "stack.service_recovered"
	// MomentStackErrorRateCrossed is a stack's share of 5xx answers going over its rule; it names no service.
	MomentStackErrorRateCrossed Moment = "stack.error_rate_crossed"
	// MomentStackDeployFailed is a stack's deploy landing failed; it names the deploy, never a service.
	MomentStackDeployFailed Moment = "stack.deploy_failed"
	// MomentSchedule fires on a cron schedule and sweeps every ticket its conditions hold for (ADR 0179).
	MomentSchedule Moment = "schedule"
	// MomentAutomation marks a queued run an automation's runPlay asked for; no auto play waits for it.
	MomentAutomation Moment = "automation"
	// MomentTicketAssigned marks a run a person queued as themselves by assigning the play to a ticket (ADR 0281).
	MomentTicketAssigned Moment = "ticket.assigned"
)

var momentPlayType = map[Moment]Type{
	MomentTicketUnblocked: TypeTicket, MomentTicketEnteredStage: TypeTicket, MomentTicketCreated: TypeTicket,
	MomentTicketDeveloperSet: TypeTicket, MomentTicketTesterSet: TypeTicket, MomentTicketTestFailed: TypeTicket,
	MomentTicketCIFailed: TypeTicket, MomentTicketChangesRequested: TypeTicket,
	MomentSchedule: TypeTicket, MomentDocCreated: TypeDoc, MomentDocChanged: TypeDoc,
	MomentStackServiceCrashed: TypeStack, MomentStackServiceRecovered: TypeStack, MomentStackErrorRateCrossed: TypeStack,
	MomentStackDeployFailed: TypeStack,
}

// RunOn names whose computer an auto play's run lands on.
type RunOn string

const (
	RunOnDeveloper RunOn = "developer"
	RunOnTester    RunOn = "tester"
	RunOnCauser    RunOn = "causer"
	// RunOnPerson runs as the person picked on it, on the computers in their order (ADR 0197).
	RunOnPerson RunOn = "person"
	// RunOnComputer is the older spelling of RunOnPerson, from when an auto play named computers; it reads as person.
	RunOnComputer RunOn = "computer"
)

// Level is an auto play run's place in its person's queue.
type Level string

const (
	LevelHigh   Level = "high"
	LevelNormal Level = "normal"
	LevelLow    Level = "low"
)

// Match says whether all or any of a group's members must hold.
type Match string

const (
	MatchAll Match = "all"
	MatchAny Match = "any"
)

// Field is a ticket's or doc's existing field a condition reads.
type Field string

const (
	FieldType      Field = "type"
	FieldProject   Field = "project"
	FieldStage     Field = "stage"
	FieldStatus    Field = "status"
	FieldCategory  Field = "category"
	FieldLabel     Field = "label"
	FieldDeveloper Field = "developer"
	FieldTester    Field = "tester"
	FieldSourceDoc Field = "source_doc"
	FieldLinkedPR  Field = "linked_pr"
	FieldBlocked   Field = "blocked"
	FieldFolder    Field = "folder"
	FieldStack     Field = "stack"
	FieldService   Field = "service"
)

// Op compares a field: is and is_not against any of the values, set and unset on the field alone.
type Op string

const (
	OpIs    Op = "is"
	OpIsNot Op = "is_not"
	OpSet   Op = "set"
	OpUnset Op = "unset"
)

var (
	valueOps    = []Op{OpIs, OpIsNot}
	presenceOps = []Op{OpSet, OpUnset}
	anyOp       = []Op{OpIs, OpIsNot, OpSet, OpUnset}
)

// fieldOps lists, per play type, the fields a condition may read and the ops each takes.
var fieldOps = map[Type]map[Field][]Op{
	TypeTicket: {
		FieldType: valueOps, FieldProject: valueOps, FieldStage: valueOps, FieldStatus: valueOps,
		FieldCategory: anyOp, FieldLabel: anyOp, FieldDeveloper: anyOp, FieldTester: anyOp,
		FieldSourceDoc: presenceOps, FieldLinkedPR: presenceOps, FieldBlocked: presenceOps,
	},
	TypeDoc:   {FieldProject: valueOps, FieldFolder: valueOps},
	TypeStack: {FieldProject: valueOps, FieldStack: valueOps, FieldService: valueOps},
}

// Bounds on what one auto play may hold, so a pasted tree cannot grow without limit.
const (
	MaxAutoPlayRules      = 20
	MaxAutoPlayRuleValues = 50
	MaxOnceWithinMinutes  = 30 * 24 * 60
	MaxAutoPlayMemories   = 50
	MaxSweepRuns          = 100
	DefaultSweepRuns      = 10
	MaxResourceLength     = 40
)

// Conditions is a stack nested one level: the top matches all or any of its groups, each group all or any of its rules.
type Conditions struct {
	Match  Match   `json:"match" jsonschema:"all or any: whether every group must hold or one is enough." enum:"all,any"`
	Groups []Group `json:"groups" jsonschema:"The groups; none means the auto play fires on every match of its moment."`
}

// Group is one level of conditions.
type Group struct {
	Match Match  `json:"match" jsonschema:"all or any: whether every rule must hold or one is enough." enum:"all,any"`
	Rules []Rule `json:"rules" jsonschema:"The rules, at least one."`
}

// Rule compares one field; project, status, folder and stack values are ids, service values names, type and category names, developer and tester user ids.
type Rule struct {
	Field  Field    `json:"field" jsonschema:"Ticket plays: type, project, stage, status, category, label, developer, tester, source_doc, linked_pr, or blocked. Doc plays: project or folder. Stack plays: project, stack, or service." enum:"type,project,stage,status,category,label,developer,tester,source_doc,linked_pr,blocked,folder,stack,service"`
	Op     Op       `json:"op" jsonschema:"is or is_not compare with values; set or unset take no values (source_doc, linked_pr and blocked take only these)." enum:"is,is_not,set,unset"`
	Values []string `json:"values,omitempty" jsonschema:"For is and is_not, matched if the field is any of them: ids for project, status, folder and stack, names for type, category, label and service, user ids for developer and tester, and backlog, progress, review, testing or done for stage."`
}

// Priority sets a run's level: the first rule whose group holds, else Otherwise.
type Priority struct {
	Rules     []PriorityRule `json:"rules" jsonschema:"Checked in order; the first that holds sets the level."`
	Otherwise Level          `json:"otherwise" jsonschema:"The level when no rule holds: high, normal, or low." enum:"high,normal,low"`
}

// PriorityRule is one "this level if this group holds".
type PriorityRule struct {
	Level Level `json:"level" jsonschema:"high, normal, or low." enum:"high,normal,low"`
	When  Group `json:"when" jsonschema:"The group that must hold, with the same rules as a condition group."`
}

// Schedule is when a schedule auto play sweeps and how much one sweep may start (ADR 0179).
type Schedule struct {
	Cron     string `json:"cron" jsonschema:"Five fields (minute hour day month weekday), such as 0 23 * * *; at most hourly."`
	Timezone string `json:"timezone,omitempty" jsonschema:"IANA zone, such as Europe/London; default UTC."`
	StopAt   string `json:"stop_at,omitempty" jsonschema:"HH:MM: a sweep starts no run after it; empty for none."`
	MaxRuns  int    `json:"max_runs,omitempty" jsonschema:"Tickets per sweep, 1 to 100; default 10."`
}

// AutoPlay starts its play when a moment matches (ADR 0132); a play may have several.
type AutoPlay struct {
	ID          string `json:"id"`
	PlayID      string `json:"play_id"`
	WorkspaceID string `json:"workspace_id"`
	Enabled     bool   `json:"enabled"`
	Moment      Moment `json:"moment" enum:"ticket.unblocked,ticket.entered_stage,ticket.created,ticket.developer_set,ticket.tester_set,ticket.test_failed,ticket.ci_failed,ticket.changes_requested,doc.created,doc.changed,stack.service_crashed,stack.service_recovered,stack.error_rate_crossed,stack.deploy_failed,schedule"`
	// MomentStage is set only for ticket.entered_stage.
	MomentStage *Stage `json:"moment_stage" enum:"backlog,progress,review,testing,done"`
	// Schedule is set only for the schedule moment.
	Schedule *Schedule `json:"schedule"`
	// OneAtATime lets one of its runs go at a time; with a Resource, one at a time across every auto play naming it.
	OneAtATime bool       `json:"one_at_a_time"`
	Resource   string     `json:"resource" jsonschema:"With one_at_a_time: a name shared with other auto plays, such as windows-vm."`
	Conditions Conditions `json:"conditions"`
	Priority   Priority   `json:"priority"`
	// OnceWithinMinutes allows one run per target per window after the moment; 0 is no limit.
	OnceWithinMinutes int   `json:"once_within_minutes"`
	RunOn             RunOn `json:"run_on" enum:"developer,tester,causer,person,computer"`
	// RunAs is who a RunOnPerson auto play runs as, on their order; empty otherwise and while a seeded one awaits its pick.
	RunAs string `json:"run_as"`
	// ComputerRule narrows the computers the run-as person's order offers (ADR 0214).
	ComputerRule labels.ComputerRule `json:"computer_rule"`
	ComputerIDs  []string            `json:"computer_ids" deprecated:"true" jsonschema:"Always []: an auto play runs as a person on their order now (ADR 0197)."`
	ComputerID   string              `json:"computer_id" deprecated:"true" jsonschema:"Always empty: an auto play runs as a person on their order now (ADR 0197)."`
	// MemoryIDs are read by each run beside the always-included ones; a run reads only those in its target's project.
	MemoryIDs []string  `json:"memory_ids"`
	CreatedBy string    `json:"created_by"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// normalize fills the defaults an omitted part means and tidies values, so equal auto plays store equal.
func (a *AutoPlay) normalize(playType Type) {
	if a.Conditions.Match == "" {
		a.Conditions.Match = MatchAll
	}
	if a.Conditions.Groups == nil {
		a.Conditions.Groups = []Group{}
	}
	for i := range a.Conditions.Groups {
		normalizeGroup(&a.Conditions.Groups[i])
	}
	if a.Priority.Otherwise == "" {
		a.Priority.Otherwise = LevelNormal
	}
	if a.Priority.Rules == nil {
		a.Priority.Rules = []PriorityRule{}
	}
	for i := range a.Priority.Rules {
		normalizeGroup(&a.Priority.Rules[i].When)
	}
	if a.RunOn == "" {
		a.RunOn = RunOnDeveloper
		if playType == TypeDoc {
			a.RunOn = RunOnCauser
		}
		if playType == TypeStack {
			a.RunOn = RunOnPerson
		}
	}
	if a.RunOn == RunOnComputer {
		a.RunOn = RunOnPerson
	}
	if a.RunOn != RunOnPerson {
		a.RunAs = ""
	}
	a.ComputerIDs, a.ComputerID = []string{}, ""
	if rule, err := a.ComputerRule.Normalize(); err == nil {
		a.ComputerRule = rule
	}
	if a.Moment != MomentTicketEnteredStage {
		a.MomentStage = nil
	}
	a.normalizeSchedule()
	a.MemoryIDs = normalizeIDs(a.MemoryIDs)
}

func (a *AutoPlay) normalizeSchedule() {
	a.Resource = strings.TrimSpace(a.Resource)
	if !a.OneAtATime {
		a.Resource = ""
	}
	if a.Moment != MomentSchedule {
		a.Schedule = nil
		return
	}
	if a.Schedule == nil {
		a.Schedule = &Schedule{}
	}
	a.Schedule.Cron = strings.Join(strings.Fields(a.Schedule.Cron), " ")
	a.Schedule.Timezone, a.Schedule.StopAt = strings.TrimSpace(a.Schedule.Timezone), strings.TrimSpace(a.Schedule.StopAt)
	if a.Schedule.Timezone == "" {
		a.Schedule.Timezone = "UTC"
	}
	if a.Schedule.MaxRuns == 0 {
		a.Schedule.MaxRuns = DefaultSweepRuns
	}
}

// LockKey names what a's runs hold while they go, "" when they may overlap: its shared resource, else itself.
func (a *AutoPlay) LockKey() string {
	if !a.OneAtATime {
		return ""
	}
	if a.Resource != "" {
		return "resource:" + a.WorkspaceID + ":" + strings.ToLower(a.Resource)
	}
	return "auto_play:" + a.ID
}

func normalizeGroup(g *Group) {
	if g.Match == "" {
		g.Match = MatchAll
	}
	for i := range g.Rules {
		values := make([]string, 0, len(g.Rules[i].Values))
		for _, v := range g.Rules[i].Values {
			if v = strings.TrimSpace(v); v != "" && !slices.Contains(values, v) {
				values = append(values, v)
			}
		}
		g.Rules[i].Values = values
	}
}

// Validate checks an auto play against its play's type; ids it names are not checked, since they can go stale anyway.
func (a *AutoPlay) Validate(playType Type) error {
	if playType == TypeInterview {
		return fmt.Errorf("%w: an interview play takes no auto plays; only ticket, doc and stack plays do", apperrs.ErrInvalid)
	}
	if err := a.validateMoment(playType); err != nil {
		return err
	}
	if err := a.validateRunOn(playType); err != nil {
		return err
	}
	if err := a.validateSchedule(); err != nil {
		return err
	}
	if err := a.validateLimits(); err != nil {
		return err
	}
	if err := a.validateComputerRule(); err != nil {
		return err
	}
	if !a.Conditions.Match.valid() {
		return fmt.Errorf("%w: conditions match must be all or any", apperrs.ErrInvalid)
	}
	rules := 0
	for i, g := range a.Conditions.Groups {
		if err := validateGroup(g, playType, fmt.Sprintf("conditions group %d", i+1)); err != nil {
			return err
		}
		rules += len(g.Rules)
	}
	if !a.Priority.Otherwise.valid() {
		return fmt.Errorf("%w: priority otherwise must be high, normal, or low", apperrs.ErrInvalid)
	}
	for i, r := range a.Priority.Rules {
		if !r.Level.valid() {
			return fmt.Errorf("%w: priority rule %d: level must be high, normal, or low", apperrs.ErrInvalid, i+1)
		}
		if err := validateGroup(r.When, playType, fmt.Sprintf("priority rule %d", i+1)); err != nil {
			return err
		}
		rules += len(r.When.Rules)
	}
	if rules > MaxAutoPlayRules {
		return fmt.Errorf("%w: an auto play holds at most %d rules across its conditions and priority; this one has %d", apperrs.ErrInvalid, MaxAutoPlayRules, rules)
	}
	return nil
}

func (a *AutoPlay) validateMoment(playType Type) error {
	want, ok := momentPlayType[a.Moment]
	if !ok {
		return fmt.Errorf("%w: moment must be one of ticket.unblocked, ticket.entered_stage, ticket.created, ticket.developer_set, ticket.tester_set, ticket.test_failed, ticket.ci_failed, ticket.changes_requested, schedule, doc.created, doc.changed, stack.service_crashed, stack.service_recovered, stack.error_rate_crossed, stack.deploy_failed", apperrs.ErrInvalid)
	}
	if want != playType {
		return fmt.Errorf("%w: moment %s belongs to %s plays; this is a %s play", apperrs.ErrInvalid, a.Moment, want, playType)
	}
	if (a.Moment == MomentTicketCIFailed || a.Moment == MomentTicketChangesRequested) && a.RunOn == RunOnCauser {
		return fmt.Errorf("%w: nobody in Nexul causes %s; run it on the developer, the tester, or a person", apperrs.ErrInvalid, a.Moment)
	}
	if a.Moment != MomentTicketEnteredStage {
		return nil
	}
	if a.MomentStage == nil || !a.MomentStage.valid() {
		return fmt.Errorf("%w: ticket.entered_stage needs moment_stage: backlog, progress, review, testing, or done", apperrs.ErrInvalid)
	}
	return nil
}

func (a *AutoPlay) validateLimits() error {
	if len([]rune(a.Resource)) > MaxResourceLength {
		return fmt.Errorf("%w: a resource name is at most %d characters", apperrs.ErrInvalid, MaxResourceLength)
	}
	if len(a.MemoryIDs) > MaxAutoPlayMemories {
		return fmt.Errorf("%w: an auto play reads at most %d memories", apperrs.ErrInvalid, MaxAutoPlayMemories)
	}
	if a.OnceWithinMinutes < 0 || a.OnceWithinMinutes > MaxOnceWithinMinutes {
		return fmt.Errorf("%w: once_within_minutes must be 0 (no limit) to %d (30 days)", apperrs.ErrInvalid, MaxOnceWithinMinutes)
	}
	return nil
}

func (a *AutoPlay) validateComputerRule() error {
	if _, err := a.ComputerRule.Normalize(); err != nil {
		return fmt.Errorf("computer_rule: %w", err)
	}
	if len(a.ComputerRule.IDs) > 0 && a.RunOn != RunOnPerson {
		return fmt.Errorf("%w: computer_rule ids name computers in a person's order; set run_on to person", apperrs.ErrInvalid)
	}
	return nil
}

func (a *AutoPlay) validateSchedule() error {
	if a.Schedule == nil {
		return nil
	}
	spec, err := cron.Parse(a.Schedule.Cron)
	if err != nil {
		return err
	}
	if !spec.AtMostHourly() {
		return fmt.Errorf("%w: schedule %q fires more than once an hour", apperrs.ErrInvalid, a.Schedule.Cron)
	}
	if _, err := time.LoadLocation(a.Schedule.Timezone); err != nil {
		return fmt.Errorf("%w: timezone %q is not an IANA zone such as Europe/London", apperrs.ErrInvalid, a.Schedule.Timezone)
	}
	if _, ok := parseClock(a.Schedule.StopAt); a.Schedule.StopAt != "" && !ok {
		return fmt.Errorf("%w: stop_at %q must be HH:MM, such as 07:00", apperrs.ErrInvalid, a.Schedule.StopAt)
	}
	if a.Schedule.MaxRuns < 1 || a.Schedule.MaxRuns > MaxSweepRuns {
		return fmt.Errorf("%w: max_runs must be 1 to %d", apperrs.ErrInvalid, MaxSweepRuns)
	}
	if a.RunOn == RunOnCauser {
		return fmt.Errorf("%w: a schedule has no causer; run it on the developer, the tester, or chosen computers", apperrs.ErrInvalid)
	}
	return nil
}

// checkCron refuses a spelling that runs other than it looks, unless stored, the schedule as it is saved now, has it.
func (a *AutoPlay) checkCron(stored *Schedule) error {
	if a.Schedule == nil {
		return nil
	}
	if stored == nil {
		stored = &Schedule{}
	}
	return cron.CheckSaved(a.Schedule.Cron, stored.Cron)
}

// parseClock reads "HH:MM" as minutes after midnight.
func parseClock(s string) (int, bool) {
	t, err := time.Parse("15:04", s)
	if err != nil {
		return 0, false
	}
	return t.Hour()*60 + t.Minute(), true
}

func (a *AutoPlay) validateRunOn(playType Type) error {
	if a.RunOn != RunOnDeveloper && a.RunOn != RunOnTester && a.RunOn != RunOnCauser && a.RunOn != RunOnPerson {
		return fmt.Errorf("%w: run_on must be developer, tester, causer, or person", apperrs.ErrInvalid)
	}
	if playType == TypeDoc && a.RunOn != RunOnCauser && a.RunOn != RunOnPerson {
		return fmt.Errorf("%w: a doc play's auto play runs on causer, whoever created or changed the doc, or as a person; a doc has no developer or tester", apperrs.ErrInvalid)
	}
	if playType == TypeStack && a.RunOn != RunOnPerson {
		return fmt.Errorf("%w: a stack play's auto play runs as a person; a stack has no developer, tester or causer", apperrs.ErrInvalid)
	}
	if a.RunOn == RunOnPerson && a.Enabled && a.RunAs == "" {
		return fmt.Errorf("%w: pick the person it runs as before switching it on", apperrs.ErrInvalid)
	}
	return nil
}

func validateGroup(g Group, playType Type, where string) error {
	if !g.Match.valid() {
		return fmt.Errorf("%w: %s: match must be all or any", apperrs.ErrInvalid, where)
	}
	if len(g.Rules) == 0 {
		return fmt.Errorf("%w: %s has no rules; remove the group or give it one", apperrs.ErrInvalid, where)
	}
	for i, r := range g.Rules {
		if err := validateRule(r, playType); err != nil {
			return fmt.Errorf("%s, rule %d: %w", where, i+1, err)
		}
	}
	return nil
}

func validateRule(r Rule, playType Type) error {
	ops, ok := fieldOps[playType][r.Field]
	if !ok {
		names := make([]string, 0, len(fieldOps[playType]))
		for f := range fieldOps[playType] {
			names = append(names, string(f))
		}
		slices.Sort(names)
		return fmt.Errorf("%w: field %q is not one a %s play reads; use %s", apperrs.ErrInvalid, r.Field, playType, strings.Join(names, ", "))
	}
	if !slices.Contains(ops, r.Op) {
		return fmt.Errorf("%w: field %s takes the ops %s, not %q", apperrs.ErrInvalid, r.Field, joinOps(ops), r.Op)
	}
	if r.Op == OpSet || r.Op == OpUnset {
		if len(r.Values) > 0 {
			return fmt.Errorf("%w: %s takes no values", apperrs.ErrInvalid, r.Op)
		}
		return nil
	}
	if len(r.Values) == 0 {
		return fmt.Errorf("%w: %s needs at least one value", apperrs.ErrInvalid, r.Op)
	}
	if len(r.Values) > MaxAutoPlayRuleValues {
		return fmt.Errorf("%w: a rule takes at most %d values", apperrs.ErrInvalid, MaxAutoPlayRuleValues)
	}
	if r.Field != FieldStage {
		return nil
	}
	for _, v := range r.Values {
		if !Stage(v).valid() {
			return fmt.Errorf("%w: stage %q is not one of backlog, progress, review, testing, done", apperrs.ErrInvalid, v)
		}
	}
	return nil
}

func joinOps(ops []Op) string {
	names := make([]string, len(ops))
	for i, o := range ops {
		names[i] = string(o)
	}
	return strings.Join(names, ", ")
}

func (m Match) valid() bool { return m == MatchAll || m == MatchAny }

func (l Level) valid() bool { return l == LevelHigh || l == LevelNormal || l == LevelLow }
