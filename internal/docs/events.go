package docs

import (
	"time"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

// Topics published by the docs domain. Consumers: mcp (re-index).
const (
	TopicCreated       = "doc.created"
	TopicUpdated       = "doc.updated"
	TopicDeleted       = "doc.deleted"
	TopicTrashed       = "doc.trashed"
	TopicRestored      = "doc.restored"
	TopicMoved         = "doc.moved"
	TopicSettled       = "doc.settled"
	TopicFolderCreated = "doc.folder.created"
	TopicFolderUpdated = "doc.folder.updated"
	TopicFolderDeleted = "doc.folder.deleted"
	// TopicWatchersChanged is someone starting or stopping watching a doc; an edit adding its editor rides doc.updated.
	TopicWatchersChanged = "doc.watchers.changed"
	// Share link topics never carry a link's secret.
	TopicShareLinkCreated = "doc.share_link.created"
	TopicShareLinkRevoked = "doc.share_link.revoked"

	// Clarification topics carry the question and the author, never an answer or the "Anything else?" text.
	TopicClarificationRoundStarted      = "doc.clarification.round_started"
	TopicClarificationRoundPosted       = "doc.clarification.round_posted"
	TopicClarificationRoundEnded        = "doc.clarification.round_ended"
	TopicClarificationRoundAnswered     = "doc.clarification.round_answered"
	TopicClarificationAnswerSaved       = "doc.clarification.answer_saved"
	TopicClarificationAnswerCleared     = "doc.clarification.answer_cleared"
	TopicClarificationAnythingElseSaved = "doc.clarification.anything_else_saved"
	TopicClarificationClosed            = "doc.clarification.closed"

	// Change request topics carry ids and the doc's title, never the proposed edits (ADR 0279).
	TopicChangeProposed = "doc.change_proposed"
	TopicChangeAccepted = "doc.change_accepted"
	TopicChangeDeclined = "doc.change_declined"

	// TopicMirrorPushFailed is the first failed push of a streak, so its notice goes out once until a push lands.
	TopicMirrorPushFailed = "doc.mirror.push_failed"
	// TopicMirrorChanged is every other change to a project's docs mirror: set up, removed, asked to push, or a push landing.
	TopicMirrorChanged = "doc.mirror.changed"
)

// Topics returns every topic the docs domain publishes.
func Topics() []eventbus.Topic {
	return []eventbus.Topic{
		{Name: TopicCreated, Payload: CreatedEvent{}},
		{Name: TopicUpdated, Payload: UpdatedEvent{}},
		{Name: TopicDeleted, Payload: DeletedEvent{}, Description: "A doc was deleted for good: from the trash, by someone or by the retention sweep once its time there ran out."},
		{Name: TopicTrashed, Payload: TrashedEvent{}, Description: "A doc was deleted and waits in the trash, hidden everywhere, until restored or deleted for good at purge_at."},
		{Name: TopicRestored, Payload: RestoredEvent{}, Description: "A doc came back out of the trash, whole; folder_gone is true when its folder was deleted meanwhile and it went to the project's default folder."},
		{Name: TopicMoved, Payload: MovedEvent{}, Description: "A doc moved to another folder of its project; doc carries its new folder_id."},
		{Name: TopicSettled, Payload: SettledEvent{}, Description: "A signed-in person's edits to a doc stopped for ten minutes; an agent's edits over MCP and an automation's never open the window. first is true when the doc was created inside it, so a doc created and then edited settles once, as created. An archived doc never settles."},
		{Name: TopicFolderCreated, Payload: FolderEvent{}},
		{Name: TopicFolderUpdated, Payload: FolderUpdatedEvent{}, Description: "A doc folder was renamed, or moved into another folder or to the top level."},
		{Name: TopicFolderDeleted, Payload: FolderDeletedEvent{}, Description: "A doc folder was deleted, one event for it and one for each folder inside it, which went with it; their docs moved to moved_to_folder_id (the deleted folder's parent, or the project's default folder for a top-level one), never deleted."},
		{Name: TopicWatchersChanged, Payload: WatchersChangedEvent{}, Description: "Someone started or stopped watching a doc, choosing to; a watcher gets the doc's change notifications. Being added for creating or editing the doc rides doc.created and doc.updated instead."},
		{Name: TopicShareLinkCreated, Payload: ShareLinkEvent{}, Description: "Someone gave a doc a read-only link anyone holding it can open until expires_at; the link itself never travels."},
		{Name: TopicShareLinkRevoked, Payload: ShareLinkRevokedEvent{}, Description: "Someone revoked a doc's share link; it answers as a missing page from now on."},
		{Name: TopicClarificationRoundStarted, Payload: ClarificationRoundEvent{}, Description: "A Clarify via AI run opened a doc's next round of questions; it is being written until the round ends."},
		{Name: TopicClarificationRoundPosted, Payload: ClarificationPostedEvent{}, Description: "A running round posted its questions, or found no gaps left and wrote the doc instead."},
		{Name: TopicClarificationRoundEnded, Payload: ClarificationRoundEvent{}, Description: "A round's run ended, whatever its outcome; a round that asked nothing and found no gaps is removed."},
		{Name: TopicClarificationRoundAnswered, Payload: ClarificationRoundEvent{}, Description: "The last pending question of a round was answered or skipped; started_by is whom it is for."},
		{Name: TopicClarificationAnswerSaved, Payload: ClarificationAnswerEvent{}, Description: "Someone answered or skipped a question of a doc's clarification; the answer itself never travels."},
		{Name: TopicClarificationAnswerCleared, Payload: ClarificationAnswerEvent{}, Description: "Someone made a question of a doc's clarification unanswered again."},
		{Name: TopicClarificationAnythingElseSaved, Payload: ClarificationRoundEvent{}, Description: "Someone saved or cleared a round's Anything else? text; the text itself never travels."},
		{Name: TopicClarificationClosed, Payload: ClarificationRoundEvent{}, Description: "Someone closed a doc's clarification on its newest round; another round reopens it."},
		{Name: TopicChangeProposed, Payload: ChangeRequestEvent{}, Description: "Someone proposed an edit to a doc as a change request, which leaves the doc as it is until a person accepts it; the edits never travel."},
		{Name: TopicChangeAccepted, Payload: ChangeRequestEvent{}, Description: "A person accepted a doc's change request, saving its edits as a new version; doc.updated carries the new text."},
		{Name: TopicChangeDeclined, Payload: ChangeRequestEvent{}, Description: "A person declined a doc's change request; the doc is unchanged."},
		{Name: TopicMirrorPushFailed, Payload: MirrorPushFailedEvent{}, Description: "A project's docs mirror failed to push after its last push landed, or after it was set up; later failures of the same streak send nothing until a push lands."},
		{Name: TopicMirrorChanged, Payload: MirrorChangedEvent{}, Description: "A project's docs mirror was set up, changed or removed, was asked to push, or a push landed or failed for another reason than before; read the mirror for what it is now."},
	}
}

// CreatedEvent is the payload for doc.created; field names are part of the event contract (ADR 0044) and additive-only.
type CreatedEvent struct {
	Doc Doc `json:"doc"`
	// ActorID is the user who created the doc, so notifications skip them.
	ActorID string `json:"actor_id,omitempty"`
	// MentionedUserIDs are the people the body @-mentions, each told once in their inbox.
	MentionedUserIDs []string `json:"mentioned_user_ids,omitempty" jsonschema:"People this save newly @-mentions, by user id."`
}

// ShareLinkEvent is the payload for doc.share_link.created.
type ShareLinkEvent struct {
	Link      ShareLink `json:"link"`
	ProjectID string    `json:"project_id"`
	ActorID   string    `json:"actor_id,omitempty"`
}

// ShareLinkRevokedEvent is the payload for doc.share_link.revoked: the link that stopped working and who stopped it.
type ShareLinkRevokedEvent struct {
	Link      ShareLinkRef `json:"link"`
	ProjectID string       `json:"project_id"`
	ActorID   string       `json:"actor_id" jsonschema:"Who revoked the link."`
}

// ShareLinkRef names a share link and its doc.
type ShareLinkRef struct {
	ID    string `json:"id"`
	DocID string `json:"doc_id"`
}

// UpdatedEvent is the payload for doc.updated.
type UpdatedEvent struct {
	Doc Doc `json:"doc"`
	// ActorID is the user whose edit, archive, or collaborative commit this is; empty when none is known.
	ActorID string `json:"actor_id,omitempty"`
	// MentionedUserIDs are the people this save @-mentions that the previous version did not.
	MentionedUserIDs []string `json:"mentioned_user_ids,omitempty" jsonschema:"People this save newly @-mentions, by user id."`
	// LockChanged marks a lock or unlock, so it tells no watcher.
	LockChanged bool `json:"lock_changed,omitempty" jsonschema:"True when the doc was only locked or unlocked; its title and body are unchanged."`
}

// DeletedEvent is the doc.deleted payload; the doc is already gone by publish time, so consumers get identity only.
type DeletedEvent struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	ProjectID string `json:"project_id"`
}

// TrashedEvent is the doc.trashed payload; it carries no title, since a trashed doc shows nowhere.
type TrashedEvent struct {
	ID        string    `json:"id"`
	ProjectID string    `json:"project_id"`
	ActorID   string    `json:"actor_id,omitempty"`
	PurgeAt   time.Time `json:"purge_at" jsonschema:"When the retention sweep deletes it for good unless someone restores it first."`
}

// RestoredEvent is the doc.restored payload: the doc as it now stands, live again.
type RestoredEvent struct {
	Doc        Doc    `json:"doc"`
	FolderGone bool   `json:"folder_gone" jsonschema:"true when the folder it was deleted from is gone, so it went to the project's default folder."`
	ActorID    string `json:"actor_id,omitempty"`
}

// MovedEvent is the doc.moved payload: the doc as it now stands, in its new folder.
type MovedEvent struct {
	Doc          Doc    `json:"doc"`
	FromFolderID string `json:"from_folder_id"`
	ActorID      string `json:"actor_id,omitempty"`
}

// FolderEvent is the doc.folder.created payload.
type FolderEvent struct {
	Folder  Folder `json:"folder"`
	ActorID string `json:"actor_id,omitempty"`
}

// FolderUpdatedEvent is the doc.folder.updated payload, sent when a folder is renamed or moved into another folder.
type FolderUpdatedEvent struct {
	Folder           Folder `json:"folder"`
	PreviousName     string `json:"previous_name"`
	PreviousParentID string `json:"previous_parent_id" jsonschema:"The folder it sat inside before; empty when it was top-level."`
	ActorID          string `json:"actor_id,omitempty"`
}

// FolderDeletedEvent is the doc.folder.deleted payload, one per folder of the deleted subtree; their docs moved to
// MovedToFolderID, never deleted.
type FolderDeletedEvent struct {
	Folder          Folder `json:"folder"`
	MovedToFolderID string `json:"moved_to_folder_id"`
	ActorID         string `json:"actor_id,omitempty"`
}

// SettledEvent is the doc.settled payload, built when the doc settles, so it names the doc as it then stands.
type SettledEvent struct {
	Doc     WatchedDoc `json:"doc"`
	First   bool       `json:"first" jsonschema:"true when the doc was created inside the window: a create, not a change."`
	ActorID string     `json:"actor_id" jsonschema:"The person whose save last moved the window."`
}

// WatchersChangedEvent is the doc.watchers.changed payload: who started (watching true) or stopped watching which doc.
type WatchersChangedEvent struct {
	Doc      WatchedDoc `json:"doc"`
	UserID   string     `json:"user_id"`
	Watching bool       `json:"watching" jsonschema:"true when they started watching, false when they stopped."`
}

// WatchedDoc is the slice of a doc a watcher or clarification event names; the body never travels with it.
type WatchedDoc struct {
	ID        string `json:"id"`
	ProjectID string `json:"project_id"`
	Title     string `json:"title"`
}

// ClarificationRoundEvent is the payload of a round starting, ending, being fully answered, its "Anything else?" being
// saved, and the clarification closing; StartedBy is the round's starter, ActorID whoever caused the event.
type ClarificationRoundEvent struct {
	Doc       WatchedDoc `json:"doc"`
	Round     int        `json:"round" minimum:"1"`
	StartedBy string     `json:"started_by" jsonschema:"Who started the round's Clarify via AI run."`
	ActorID   string     `json:"actor_id,omitempty"`
	Removed   bool       `json:"removed,omitempty" jsonschema:"true when the round asked nothing and found no gaps, so it is gone."`
}

// ClarificationPostedEvent is the doc.clarification.round_posted payload: a run posted its questions or found no gaps.
type ClarificationPostedEvent struct {
	ClarificationRoundEvent
	QuestionCount int  `json:"question_count" minimum:"0"`
	NoGaps        bool `json:"no_gaps" jsonschema:"true when the round found no gaps left and wrote the doc instead of asking."`
}

// ClarificationAnswerEvent is the answer_saved and answer_cleared payload: which question, never the answer.
type ClarificationAnswerEvent struct {
	Doc        WatchedDoc `json:"doc"`
	Round      int        `json:"round" minimum:"1"`
	QuestionID string     `json:"question_id"`
	Question   string     `json:"question"`
	AuthorID   string     `json:"author_id"`
	At         time.Time  `json:"at"`
}

// ChangeRequestEvent is the payload of a change request being proposed, accepted or declined: which one, never its edits.
type ChangeRequestEvent struct {
	Doc             WatchedDoc `json:"doc"`
	ChangeRequestID string     `json:"change_request_id"`
	State           string     `json:"state" jsonschema:"open, accepted or declined."`
	ProposedBy      string     `json:"proposed_by" jsonschema:"Who proposed it, by user id."`
	ActorID         string     `json:"actor_id,omitempty" jsonschema:"Who proposed, accepted or declined it."`
}

// MirrorPushFailedEvent is the payload for doc.mirror.push_failed.
type MirrorPushFailedEvent struct {
	ProjectID  string `json:"project_id"`
	Repository string `json:"repository" jsonschema:"The repository the mirror writes to, as owner/name."`
	Path       string `json:"path" jsonschema:"The folder in the repository the mirror writes."`
	Error      string `json:"error" jsonschema:"Why the push failed."`
	UpdatedBy  string `json:"updated_by" jsonschema:"Who last set the mirror up, whom the failure is told to."`
}

// MirrorChangedEvent is the payload for doc.mirror.changed.
type MirrorChangedEvent struct {
	ProjectID string `json:"project_id"`
}
