package tickets

import (
	"time"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
)

// Topics published by the tickets domain.
const (
	TopicCreated          = "ticket.created"
	TopicUpdated          = "ticket.updated"
	TopicStatusChanged    = "ticket.status_changed"
	TopicAssigneeChanged  = "ticket.assignee_changed" // deprecated alias of TopicDeveloperChanged, still published (ADR 0044)
	TopicDeveloperChanged = "ticket.developer_changed"
	TopicTesterChanged    = "ticket.tester_changed"
	TopicDueDateChanged   = "ticket.due_date_changed"
	TopicFinished         = "ticket.finished"
	TopicDeleted          = "ticket.deleted"
	TopicLinkCreated      = "ticket.link_created"
	TopicLinkDeleted      = "ticket.link_deleted"
	TopicTestPassed       = "ticket.test_passed"
	TopicTestFailed       = "ticket.test_failed"
	TopicUnblocked        = "ticket.unblocked"
	TopicLabelsChanged    = "ticket.labels_changed"
	TopicPositionChanged  = "ticket.position_changed"
	// TopicViewChanged is a saved board view made, changed or deleted, so the other boards it shows on list it anew.
	TopicViewChanged     = "ticket_view.changed"
	TopicEvidenceChanged = "ticket.evidence_changed"
	// TopicLabelColorsChanged is a project's label made, given another color or deleted, and TopicCIReportsChanged its CI
	// test reports turned on or off; only open pages follow either.
	TopicLabelColorsChanged = "ticket.label_colors_changed"
	TopicCIReportsChanged   = "project.ci_reports_changed"
	TopicTestRegressed      = "ticket.test_regressed"
	TopicTestFlaky          = "ticket.test_flaky_marked"
	TopicTestClassified     = "ticket.test_classified"
	TopicReleaseCreated     = "release.created"
	TopicReleaseUpdated     = "release.updated"
	TopicReleaseShipped     = "release.shipped"
	TopicReleaseDeleted     = "release.deleted"
	TopicClaimed            = "ticket.claimed"
	TopicClaimReleased      = "ticket.claim_released"
	TopicClaimExpired       = "ticket.claim_expired"
	TopicMerged             = "ticket.merged"
	TopicUnmerged           = "ticket.unmerged"
	TopicMergeProposed      = "ticket.merge_proposed"
	TopicMergeDismissed     = "ticket.merge_dismissed"
	// TopicFeedbackChanged is a feedback board saved, or a request on it posted, voted, commented, promoted, archived or restored.
	TopicFeedbackChanged = "ticket.feedback_changed"
	// TopicIntakeFormChanged is a project's intake form saved or switched on or off (ADR 0300).
	TopicIntakeFormChanged = "ticket.intake_form_changed"
	// TopicFieldChanged is a ticket's value in one of its project's custom fields set, changed or cleared (ADR 0380).
	TopicFieldChanged = "ticket.field_changed"
	// TopicFieldsChanged is a project's custom field added, changed, removed or restored.
	TopicFieldsChanged = "ticket_field.changed"
	// TopicVisualChanged is a project's visual check moving: its pages, a ticket's picture or a baseline (ADR 0430).
	TopicVisualChanged = "visual_check.changed"
)

// Topics returns every topic the tickets domain publishes.
func Topics() []eventbus.Topic {
	return []eventbus.Topic{
		{Name: TopicCreated, Payload: CreatedEvent{}},
		{Name: TopicUpdated, Payload: UpdatedEvent{}},
		{Name: TopicStatusChanged, Payload: StatusChangedEvent{}},
		{Name: TopicAssigneeChanged, Payload: AssigneeChangedEvent{}, Description: "Deprecated in favour of ticket.developer_changed; still published with the same payload whenever the developer changes."},
		{Name: TopicDeveloperChanged, Payload: PersonChangedEvent{}},
		{Name: TopicTesterChanged, Payload: PersonChangedEvent{}},
		{Name: TopicDueDateChanged, Payload: DueDateChangedEvent{}, Description: "A ticket's due date was set, changed, or cleared; an empty previous_due_on means it had none, and an empty due_on on the ticket means it has none now."},
		{Name: TopicFinished, Payload: FinishedEvent{}},
		{Name: TopicDeleted, Payload: DeletedEvent{}},
		{Name: TopicLinkCreated, Payload: LinkEvent{}, Description: "A found-in, blocked-by or parent link was added; ticket_id is found in, blocked by, or a sub-ticket of target_id, and an empty target_id on found_in marks the origin unknown."},
		{Name: TopicLinkDeleted, Payload: LinkEvent{}, Description: "A found-in, blocked-by or parent link was removed, or replaced by a new found-in or parent; a ticket moved to another project leaves its parent and sub-tickets."},
		{Name: TopicTestPassed, Payload: TestedEvent{}, Description: "A ticket passed testing and moved to a done-stage column; tester is the login of whoever passed it, report the note posted to its thread, and actor's kind ends in :mcp when an agent passed it."},
		{Name: TopicTestFailed, Payload: TestedEvent{}, Description: "A ticket failed testing and moved back to a progress-stage column; report is the bug report posted to its thread, and actor's kind ends in :mcp when an agent failed it. A fail labelled anything but product_bug leaves the ticket in its column (ADR 0284)."},
		{Name: TopicLabelsChanged, Payload: LabelsChangedEvent{}, Description: "A label was added to a ticket or removed from it; a label already on it, or never on it, publishes nothing."},
		{Name: TopicLabelColorsChanged, Payload: LabelColorsChangedEvent{}, Description: "A label of a project was made, given another color, or deleted; no ticket's labels changed by it."},
		{Name: TopicCIReportsChanged, Payload: CIReportsChangedEvent{}, Description: "A project's CI test reports were turned on or off."},
		{Name: TopicPositionChanged, Payload: PositionChangedEvent{}, Description: "A ticket was put at a place by hand within its column and category. The tickets that made room for it publish nothing of their own; order says which moved and how far. A ticket that changes column or category goes to the end there and publishes that change instead."},
		{Name: TopicViewChanged, Payload: ViewChangedEvent{}, Description: "A saved view of a project's board was made, changed or deleted. It names the view and never its name or filter, since a private view is its owner's alone."},
		{Name: TopicReviewPosted, Payload: ReviewPostedEvent{}, Description: "An advisory review comment was posted on a ticket's open linked pull request, pinned to head_sha; each head is reviewed once."},
		{Name: TopicEvidenceChanged, Payload: EvidenceChangedEvent{}, Description: "A ticket's evidence changed: a test result was recorded, a note was posted or deleted, a linked pull request's checks or head commit moved, which can leave its recorded evidence stale, a pull request was linked, unlinked or closed, a branch was linked or unlinked, a linked pull request's review moved, which moves its lane, or a CI test report landed on its head or linked branch."},
		{Name: TopicTestRegressed, Payload: RegressedEvent{}, Description: "A ticket failed testing right after it passed, in the order the results were made: fail is the failed result and pass the one before it. A second fail in a row publishes nothing, so each regression is announced once (ADR 0251)."},
		{Name: TopicTestClassified, Payload: ClassifiedEvent{}, Description: "A failed test result was labelled product_bug, flaky, environment, test_data or infra, as it was recorded or later by a person or agent. Only product_bug moves the ticket back to progress (ADR 0284)."},
		{Name: TopicTestFlaky, Payload: FlakyEvent{}, Description: "A test in a project's CI reports became flaky: it passed and failed on the same commit, or flipped between pass and fail three times within its newest 30 results. Published once until it stops being flaky; it moves no ticket and starts nothing (ADR 0284)."},
		{Name: TopicReleaseCreated, Payload: ReleaseEvent{}, Description: "A release was added to a project."},
		{Name: TopicReleaseUpdated, Payload: ReleaseEvent{}, Description: "A release was renamed, re-dated, shipped or unshipped, archived or restored, was listed into a doc, or a ticket joined or left it; ticket_id names that ticket."},
		{Name: TopicReleaseShipped, Payload: ReleaseEvent{}, Description: "A person marked a release shipped; it follows the release.updated for the same change. Nothing is published or sent by it."},
		{Name: TopicReleaseDeleted, Payload: ReleaseEvent{}, Description: "A release was deleted; its tickets and its doc stay as they were."},
		{Name: TopicClaimed, Payload: ClaimEvent{}, Description: "Someone claimed a ticket or renewed their claim; the ticket's claim says who holds it and until when. Each renewal publishes it again."},
		{Name: TopicClaimReleased, Payload: ClaimEvent{}, Description: "A ticket's claim was released, by its holder or by anyone who may change the ticket; claim is the one that ended."},
		{Name: TopicClaimExpired, Payload: ClaimEvent{}, Description: "A ticket's claim lapsed unrenewed, once per claim; the ticket is free to claim again and nothing else about it changed, so no run starts."},
		{Name: TopicMerged, Payload: MergeEvent{}, Description: "A person merged a duplicate ticket into the one that survives: its thread, files, evidence, pull requests, branches, labels and the links others hold on it moved there, and it closed. No status change is published for the close."},
		{Name: TopicUnmerged, Payload: MergeEvent{}, Description: "A person undid a merge: what it moved went back to ticket_id, which reopened in the column it left."},
		{Name: TopicMergeProposed, Payload: MergeEvent{}, Description: "Someone who may not merge on their own, such as an agent, proposed merging ticket_id into into_id; a person confirms or dismisses it."},
		{Name: TopicMergeDismissed, Payload: MergeEvent{}, Description: "A proposed merge was dismissed without merging."},
		{Name: TopicFeedbackChanged, Payload: FeedbackChangedEvent{}},
		{Name: TopicIntakeFormChanged, Payload: IntakeFormChangedEvent{}, Description: "A project's intake form was saved, or switched on or off. A submission files a ticket, which publishes ticket.created with reporter kind form."},
		{Name: TopicFieldChanged, Payload: FieldChangedEvent{}, Description: "A ticket's value in one of its project's custom fields was set, changed or cleared; the same value again publishes nothing."},
		{Name: TopicFieldsChanged, Payload: FieldsChangedEvent{}, Description: "A custom field of a project's tickets was added, renamed, given other options, removed or restored. A removed field hides its values from every ticket without an event of their own."},
		{Name: TopicVisualChanged, Payload: VisualChangedEvent{}, Description: "A project's visual check changed: its list of pages was saved, a ticket got a picture of a page, or a person approved one as the baseline or undid that. It carries no picture; reading one takes tickets:read in the project."},
		{Name: TopicUnblocked, Payload: UnblockedEvent{}, Description: "A ticket not in a done stage lost its last open blocked-by ticket: the blocker finished (its pull request merged), entered a done-stage column, had its link removed, or was deleted. A finished blocker stays cleared; an unfinished one unblocks again on each entry into done. A column redefined as done publishes nothing."},
	}
}

// WireShape is the type a ticket encodes as, which its event schemas describe.
func (Ticket) WireShape() any { return ticketJSON{} }

// ReleaseEvent is the payload of every release topic: the release after the change, or as it was when deleted.
type ReleaseEvent struct {
	Release Release `json:"release"`
	// TicketID is the ticket that joined or left the release, on release.updated.
	TicketID string `json:"ticket_id,omitempty" jsonschema:"The ticket that joined or left the release; empty for any other change."`
	ActorID  string `json:"actor_id,omitempty" jsonschema:"The user who made the change; empty for an automation."`
}

// CreatedEvent field names are part of the published contract (ADR 0044) and are additive-only.
type CreatedEvent struct {
	Ticket Ticket `json:"ticket"`
	// MentionedUserIDs are the people the body @-mentions, each told once in their inbox.
	MentionedUserIDs []string `json:"mentioned_user_ids,omitempty" jsonschema:"People the body @-mentions, by user id."`
	// Quiet marks one of a bulk filing, which no ticket.created auto play starts on.
	Quiet bool `json:"quiet,omitempty" jsonschema:"True when it was filed in bulk, such as a GitHub issue sync's first backfill of a repository; no ticket.created auto play starts on it."`
}

// UpdatedEvent is the payload for ticket.updated: a title, body, source doc, type or priority edit; Ticket reflects the post-edit state.
type UpdatedEvent struct {
	Ticket Ticket `json:"ticket"`
	// ActorID is the user who made the edit; empty for an automation.
	ActorID string `json:"actor_id,omitempty"`
	// MentionedUserIDs are the people the new body @-mentions that the previous one did not.
	MentionedUserIDs []string `json:"mentioned_user_ids,omitempty" jsonschema:"People this edit newly @-mentions, by user id."`
}

// StatusChangedEvent's RunID links an automation-performed transition to its run history entry.
type StatusChangedEvent struct {
	Ticket Ticket `json:"ticket"`
	From   Status `json:"from"`
	To     Status `json:"to"`
	Actor  Actor  `json:"actor,omitempty"`
	RunID  string `json:"run_id,omitempty"`
}

// PersonChangedEvent is the payload for ticket.developer_changed and ticket.tester_changed; empty From/To mean nobody.
type PersonChangedEvent struct {
	Ticket Ticket `json:"ticket"`
	From   string `json:"from"`
	FromID string `json:"from_id" jsonschema:"The user id of who held the role before; empty for nobody or a login nobody has signed in with."`
	To     string `json:"to"`
	ToID   string `json:"to_id" jsonschema:"The user id of who holds the role now; empty for nobody or a login nobody has signed in with."`
	Actor  Actor  `json:"actor,omitzero" jsonschema:"Who changed the person: a member, or an automation."`
}

// DueDateChangedEvent is the payload for ticket.due_date_changed; Ticket reflects the new due date.
type DueDateChangedEvent struct {
	Ticket        Ticket `json:"ticket"`
	PreviousDueOn string `json:"previous_due_on" jsonschema:"The due date before the change as YYYY-MM-DD; empty when the ticket had none."`
	Actor         Actor  `json:"actor,omitzero" jsonschema:"Who changed the due date: a member, or an automation."`
}

// AssigneeChangedEvent is ticket.assignee_changed's payload, published beside ticket.developer_changed.
type AssigneeChangedEvent struct {
	Ticket Ticket `json:"ticket"`
	From   string `json:"from"`
	FromID string `json:"from_id" jsonschema:"The user id of the developer before; empty for nobody or a login nobody has signed in with."`
	To     string `json:"to"`
	ToID   string `json:"to_id" jsonschema:"The user id of the developer now; empty for nobody or a login nobody has signed in with."`
}

// personTopic maps a role to the topic its change publishes on.
func personTopic(role Role) string {
	if role == RoleTester {
		return TopicTesterChanged
	}
	return TopicDeveloperChanged
}

// FinishedEvent publishes exactly once per ticket, once a PR merges and none remain open.
type FinishedEvent struct {
	Ticket Ticket `json:"ticket"`
}

// Cell is the column and category a ticket is ordered within, and the project they belong to, as a move there found
// them; Revision is the ticket's after that move.
type Cell struct {
	ProjectID  string
	Status     Status
	CategoryID string
	Position   int
	Revision   int
	Order      OrderChange
}

// PositionChangedEvent is the payload for ticket.position_changed; it carries the place alone, read in the write.
type PositionChangedEvent struct {
	TicketID   string    `json:"ticket_id"`
	ProjectID  string    `json:"project_id"`
	Status     Status    `json:"status" jsonschema:"The column the ticket is ordered in, by id."`
	CategoryID string    `json:"category_id" jsonschema:"The category the ticket is ordered in, by id; empty for none."`
	Position   int       `json:"position" jsonschema:"Its place there, counted from 0; places may have gaps."`
	Revision   int       `json:"revision" jsonschema:"The ticket's revision after the move: a copy that takes the place takes this too, or its next save with expected_revision is refused."`
	UpdatedAt  time.Time `json:"updated_at"`
	Actor      Actor     `json:"actor,omitzero" jsonschema:"Who moved it: a member, or an automation."`
	// Order is left out by an older server, whose moves have to be read.
	Order *OrderChange `json:"order,omitempty" jsonschema:"What the move did to the other tickets there."`
}

// ViewChangedEvent is the payload for ticket_view.changed.
type ViewChangedEvent struct {
	ViewID    string `json:"view_id"`
	ProjectID string `json:"project_id"`
	OwnerID   string `json:"owner_id" jsonschema:"The user the view belongs to."`
	Shared    bool   `json:"shared" jsonschema:"Whether the project's readers saw it before or after the change; false for one only its owner ever saw."`
	Deleted   bool   `json:"deleted,omitempty"`
}

// LabelColorsChangedEvent is the payload for ticket.label_colors_changed.
type LabelColorsChangedEvent struct {
	ProjectID string `json:"project_id"`
	Label     string `json:"label"`
	Color     string `json:"color,omitempty" jsonschema:"The label's color now; left out when the label was deleted."`
}

// CIReportsChangedEvent is the payload for project.ci_reports_changed; it never holds the token.
type CIReportsChangedEvent struct {
	ProjectID string `json:"project_id"`
	Enabled   bool   `json:"enabled" jsonschema:"Whether the project takes CI reports now."`
}

// LabelsChangedEvent is the payload for ticket.labels_changed; Ticket carries its labels after the change.
type LabelsChangedEvent struct {
	Ticket  Ticket   `json:"ticket"`
	Added   []string `json:"added" jsonschema:"Labels this change added."`
	Removed []string `json:"removed" jsonschema:"Labels this change removed."`
	Actor   Actor    `json:"actor,omitzero" jsonschema:"Who changed the labels: a member, or an automation."`
}

// FieldChangedEvent is the payload for ticket.field_changed; an empty From or To is no value.
type FieldChangedEvent struct {
	Ticket  Ticket `json:"ticket"`
	FieldID string `json:"field_id"`
	Field   string `json:"field" jsonschema:"The field's name when the value changed."`
	From    string `json:"from"`
	To      string `json:"to"`
	Actor   Actor  `json:"actor,omitzero" jsonschema:"Who changed the value: a member, or an automation."`
}

// FieldsChangedEvent is the payload for ticket_field.changed; readers fetch the project's fields again.
type FieldsChangedEvent struct {
	ProjectID string `json:"project_id"`
	FieldID   string `json:"field_id"`
}

// VisualChangedEvent is the payload for visual_check.changed; readers fetch the check again.
type VisualChangedEvent struct {
	ProjectID string `json:"project_id"`
	TicketID  string `json:"ticket_id,omitempty" jsonschema:"The ticket the picture is on; empty when the pages changed."`
	Path      string `json:"path,omitempty" jsonschema:"The page, such as /settings; empty when the pages changed."`
	Width     int    `json:"width,omitempty" jsonschema:"The viewport width in pixels; left out when the pages changed."`
	Change    string `json:"change" enum:"pages,captured,approved,undone" jsonschema:"What happened: the page list was saved, a picture was handed over, or a baseline was approved or undone."`
	Actor     Actor  `json:"actor,omitzero" jsonschema:"Who did it: a member, or an automation."`
}

// DeletedEvent's ticket is already gone (hard delete), so consumers get identity only.
type DeletedEvent struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	ProjectID string `json:"project_id"`
}

// LinkEvent is the payload for ticket.link_created and ticket.link_deleted.
type LinkEvent struct {
	Link TicketLink `json:"link"`
}

// Causes of an unblock, the change that cleared a ticket's last open blocker.
const (
	UnblockedByBlockerDone     = "blocker_done"
	UnblockedByBlockerFinished = "blocker_finished"
	UnblockedByLinkDeleted     = "link_deleted"
	UnblockedByBlockerDeleted  = "blocker_deleted"
)

// UnblockedEvent is the payload for ticket.unblocked; it names the ticket, and consumers load it for anything more.
type UnblockedEvent struct {
	TicketID  string `json:"ticket_id"`
	ProjectID string `json:"project_id"`
	BlockerID string `json:"blocker_id" jsonschema:"The blocker whose change cleared the last open one; after blocker_deleted it no longer exists."`
	Cause     string `json:"cause" enum:"blocker_done,link_deleted,blocker_deleted,blocker_finished"`
	Actor     Actor  `json:"actor" jsonschema:"Who moved the blocker, removed the link, or deleted the blocker; nobody for a pull request merged on the git host."`
}

// unblockedEvents publishes ticket.unblocked for each ticket the change to blockerID unblocks.
func unblockedEvents(blockerID, cause string, actor Actor) UnblockedEvents {
	return func(us []Unblocked) []eventbus.OutboxEvent {
		out := make([]eventbus.OutboxEvent, 0, len(us))
		for _, u := range us {
			out = append(out, eventbus.OutboxEvent{ID: ids.New(), Topic: TopicUnblocked, Payload: UnblockedEvent{
				TicketID: u.TicketID, ProjectID: u.ProjectID, BlockerID: blockerID, Cause: cause, Actor: actor,
			}})
		}
		return out
	}
}

// TestedEvent is the payload for ticket.test_passed and ticket.test_failed; Report is the result's thread message, and
// Actor says whether a person or an agent recorded it.
type TestedEvent struct {
	Ticket             Ticket   `json:"ticket"`
	Tester             string   `json:"tester"`
	Report             string   `json:"report,omitempty"`
	Note               string   `json:"note,omitempty" jsonschema:"The report's written part without its heading, deploy and screenshots, as the ticket's test history shows it."`
	Actor              Actor    `json:"actor"`
	Screenshots        []string `json:"screenshots,omitempty" jsonschema:"The result's screenshots, as ids of the ticket's attachments."`
	Heads              []string `json:"heads" jsonschema:"The head commits of the ticket's linked pull requests when the result was recorded, sorted; empty with none."`
	DeployID           string   `json:"deploy_id,omitempty" jsonschema:"The deploy the ticket's test target ran when the result was recorded; absent when it had no healthy one."`
	Commit             string   `json:"commit,omitempty" jsonschema:"That deploy's commit, as its runner reported it."`
	Classification     string   `json:"classification,omitempty" enum:",product_bug,flaky,environment,test_data,infra" jsonschema:"A failed result's label; any but product_bug left the ticket in its column (ADR 0284)."`
	ClassifiedByPerson bool     `json:"classified_by_person,omitempty" jsonschema:"The label was set by a person signed in to the web or phone app, so only a person may change it."`
}

// ClassifiedEvent is the payload for ticket.test_classified: a failed result got a label, when recorded or changed later.
type ClassifiedEvent struct {
	Ticket         Ticket `json:"ticket"`
	ResultID       string `json:"result_id" jsonschema:"The failed result's id, as the ticket's test history lists it."`
	Classification string `json:"classification" enum:"product_bug,flaky,environment,test_data,infra"`
	Actor          Actor  `json:"actor"`
}

// RegressedEvent is the payload for ticket.test_regressed; both results are the rows the ticket's test history lists.
type RegressedEvent struct {
	Ticket Ticket       `json:"ticket"`
	Fail   EvidenceItem `json:"fail" jsonschema:"The failed result; its stale is always false."`
	Pass   EvidenceItem `json:"pass" jsonschema:"The passed result before it, with the deploy, commit and heads it was recorded on; stale when those heads are not the fail's."`
}

// ClaimEvent is the payload for ticket.claimed, ticket.claim_released and ticket.claim_expired.
type ClaimEvent struct {
	Ticket Ticket `json:"ticket"`
	Claim  Claim  `json:"claim" jsonschema:"The claim this event is about: the one taken or renewed, released, or lapsed."`
	Actor  Actor  `json:"actor,omitzero" jsonschema:"Who claimed or released it; absent when it lapsed."`
}

// MergeEvent is the payload for ticket.merged, ticket.unmerged, ticket.merge_proposed and ticket.merge_dismissed.
type MergeEvent struct {
	TicketID  string `json:"ticket_id" jsonschema:"The duplicate: the ticket merged away, or proposed to be."`
	IntoID    string `json:"into_id" jsonschema:"The ticket that survives."`
	ProjectID string `json:"project_id"`
	Actor     Actor  `json:"actor"`
}

// EvidenceChangedEvent is the payload for ticket.evidence_changed; it names ids only, and readers fetch the evidence.
type EvidenceChangedEvent struct {
	TicketID  string `json:"ticket_id"`
	ProjectID string `json:"project_id"`
	Cause     string `json:"cause" enum:"test,note,checks,link,review,checklist,report" jsonschema:"What changed: a test result was recorded, a note was posted or deleted, a linked pull request's checks or head moved, a pull request was linked, unlinked or closed, or a branch linked or unlinked, a linked pull request's review was approved or asked for changes, a definition-of-done line was ticked or unticked, or a CI test report landed."`
	HeadSHA   string `json:"head_sha,omitempty" jsonschema:"For checks, the pull request's head commit now; for report, the report's commit."`
}

// FeedbackChangedEvent names what changed on a project's feedback board; it carries none of a stranger's text.
type FeedbackChangedEvent struct {
	ProjectID string `json:"project_id" jsonschema:"The project whose board changed."`
	RequestID string `json:"request_id,omitempty" jsonschema:"The request that changed, empty for the board's own settings."`
	Change    string `json:"change" enum:"board,posted,voted,commented,promoted,archived,restored,expired"`
}
