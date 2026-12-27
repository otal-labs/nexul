package backups

import (
	"time"

	"github.com/otal-labs/nexul/internal/platform/eventbus"
)

// The topics a backup and a restore publish.
const (
	TopicStarted         = "instance.backup_started"
	TopicCompleted       = "instance.backup_completed"
	TopicFailed          = "instance.backup_failed"
	TopicSettingsChanged = "instance.backup_settings_changed"
	TopicRestoreChanged  = "instance.restore_changed"
	TopicProposalChanged = "instance.backup_proposal_changed"
)

// Topics lists every topic this package publishes.
func Topics() []eventbus.Topic {
	return []eventbus.Topic{
		{Name: TopicStarted, Payload: BackupEvent{}},
		{Name: TopicCompleted, Payload: BackupEvent{}},
		{Name: TopicFailed, Payload: BackupEvent{}},
		{Name: TopicSettingsChanged, Payload: SettingsChangedEvent{}},
		{Name: TopicRestoreChanged, Payload: RestoreChangedEvent{}, Description: "A restore of the instance database was asked for, refused, or applied at the restart that followed."},
		{Name: TopicProposalChanged, Payload: ProposalChangedEvent{}, Description: "A change to the backup settings was proposed, or a person approved or dismissed it."},
	}
}

// BackupEvent is the payload of instance.backup_started, instance.backup_completed and instance.backup_failed.
type BackupEvent struct {
	ID        string    `json:"id" jsonschema:"The backup's id."`
	Name      string    `json:"name" jsonschema:"The object's name in the bucket."`
	Status    Status    `json:"status" enum:"running,completed,failed"`
	Origin    Origin    `json:"origin" enum:"schedule,manual" jsonschema:"What started it: the nightly schedule or a person."`
	SizeBytes int64     `json:"size_bytes" jsonschema:"The copy's size; 0 until it is taken."`
	Error     string    `json:"error" jsonschema:"Why it failed; empty otherwise."`
	StartedBy string    `json:"started_by" jsonschema:"The account that started it; empty for the schedule."`
	StartedAt time.Time `json:"started_at"`
}

// SettingsChangedEvent is the instance.backup_settings_changed payload; the keys stay out.
type SettingsChangedEvent struct {
	Enabled   bool      `json:"enabled" jsonschema:"True while the nightly backup is switched on."`
	Bucket    string    `json:"bucket" jsonschema:"The bucket backups go to; empty when there is none."`
	Keep      int       `json:"keep" jsonschema:"How many backups stay in the bucket."`
	Removed   bool      `json:"removed" jsonschema:"True when the settings were removed and the instance holds none."`
	ChangedBy string    `json:"changed_by" jsonschema:"The account that saved or removed the settings."`
	ChangedAt time.Time `json:"changed_at"`
}

// RestoreChangedEvent is the instance.restore_changed payload.
type RestoreChangedEvent struct {
	Name        string    `json:"name" jsonschema:"The backup the database is restored from."`
	State       string    `json:"state" enum:"preparing,applied,failed" jsonschema:"preparing while the copy is fetched and checked, applied after the restart that swapped it in, failed when it was refused and the live database kept."`
	Error       string    `json:"error" jsonschema:"Why it was refused; empty otherwise."`
	KeptAs      string    `json:"kept_as" jsonschema:"The file in the backups directory holding the database from before an applied restore."`
	RequestedBy string    `json:"requested_by" jsonschema:"The account that asked for it; empty when it was staged by the command."`
	ChangedAt   time.Time `json:"changed_at"`
}

// ProposalChangedEvent is the instance.backup_proposal_changed payload; the values proposed stay out.
type ProposalChangedEvent struct {
	ProposalID string        `json:"proposal_id"`
	State      ProposalState `json:"state" enum:"waiting,approved,dismissed"`
	ProposedBy string        `json:"proposed_by" jsonschema:"The account whose credential proposed it."`
	TokenID    string        `json:"token_id" jsonschema:"The token it was proposed with; empty for a session."`
	TokenName  string        `json:"token_name" jsonschema:"That token's name."`
	ProposedAt time.Time     `json:"proposed_at"`
	ChangedBy  string        `json:"changed_by" jsonschema:"The account that proposed, approved or dismissed it."`
	ChangedAt  time.Time     `json:"changed_at"`
}

func eventOf(b Backup) BackupEvent {
	return BackupEvent{
		ID: b.ID, Name: b.Name, Status: b.Status, Origin: b.Origin, SizeBytes: b.SizeBytes, Error: b.Error,
		StartedBy: b.StartedBy, StartedAt: b.StartedAt,
	}
}
