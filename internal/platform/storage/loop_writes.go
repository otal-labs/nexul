package storage

import "slices"

// The writes that can give each background loop work, for CommitsTo: every table its pass reads, except where noted.
var (
	// OutboxRelayWrites leaves out outbox updates, the relay's own marks: it reads on by itself while more is waiting. A
	// replay updates a row too, and wakes it by the dead letter it deletes in the same write.
	OutboxRelayWrites = []TableWrite{Inserts("outbox"), Changes("dead_letters")}
	// WebhookRelayWrites includes the relay's own delivery marks, which wake it for the next batch of a backlog.
	WebhookRelayWrites = []TableWrite{Writes("integration_deliveries")}
	// DialinWrites wakes every connected automation, so it leaves out the event log, which EventLogWrites is for, and
	// automation_cursors, which only ever advance. A replay's delete is the loop's own.
	DialinWrites = []TableWrite{Inserts("automation_replays"), Writes("automations"), Writes("workspaces"), Writes("users")}
	// EventLogWrites leaves out updates and deletes, which never add an event.
	EventLogWrites = []TableWrite{Inserts("outbox")}
	// SearchIndexWrites wakes the search index for a text queued by a trigger, a setting saved, and room made by an item
	// deleted from a full index; its own marks wake it once more to find nothing new.
	SearchIndexWrites = []TableWrite{Writes("search_index_queue"), Writes("search_index_settings"), Changes("search_vectors")}
	SettleWrites      = []TableWrite{Writes("doc_settles")}
	// DocsMirrorWrites wakes the docs mirror for a doc, folder or rule changed, a member gone, a role given or changed,
	// a workspace restored, and its own rows, whose outcome writes wake it once more to find nothing new.
	DocsMirrorWrites = []TableWrite{
		Writes("docs"), Writes("doc_folders"), Writes("permission_overwrites"), Writes("workspace_members"), Writes("member_roles"), Writes("roles"),
		Writes("docs_git_mirrors"), Writes("workspaces"),
	}
	// StackSyncWrites wakes the stacks comparison for a push or a save that asked for one, a workspace restored with one
	// waiting, and for its own outcome, which finds nothing new.
	StackSyncWrites = []TableWrite{Writes("stack_syncs"), Writes("workspaces")}
	// GitHostDeliveryWrites wakes the connected git hosts' queues for a new delivery and for their own outcomes.
	GitHostDeliveryWrites = []TableWrite{Writes("git_host_deliveries")}
	// IssueSweepWrites wakes the issue sweep to backfill a sync just turned on, or left waiting by an archive; the sweep
	// itself runs on a timer.
	IssueSweepWrites = []TableWrite{Writes("github_issue_sync"), Writes("workspaces")}
	// ImportWrites includes the loop's own progress writes, which wake it again after a run for nothing new.
	ImportWrites = []TableWrite{Writes("imports")}
	// ExportWrites includes the loop's own moves, which wake it once more to find nothing left to write.
	ExportWrites = []TableWrite{Writes("project_exports")}
	// IssuePushWrites wakes the write-back for a push queued, deferred or done; the next due wakes it by timer.
	IssuePushWrites = []TableWrite{Writes("github_issue_pushes"), Writes("github_comment_pushes"), Writes("github_issue_merges")}
	// AuditStreamWrites wakes the audit stream relay for a queued row, its own marks, a setting saved and a key changed;
	// an audit row alone, written while the stream is off, gives it nothing to send.
	AuditStreamWrites = []TableWrite{Writes("audit_stream_deliveries"), Writes("audit_settings"), Writes("license_key")}
	// AuditStreamingReads is what the audit stream's on-or-off answer, asked before every audited write, is read from.
	AuditStreamingReads = []TableWrite{Writes("audit_settings"), Writes("license_key"), Writes("instance_settings")}
	// DestinationRelayWrites wakes the notification destination relay for a queued send, its own marks, a destination
	// switched on, and an account's status, since a closed owner's destinations send nothing.
	DestinationRelayWrites = []TableWrite{Writes("notification_deliveries"), Writes("notification_destinations"), Writes("users")}
	ScheduleWrites         = []TableWrite{Writes("scheduled_messages"), Writes("users"), Writes("workspaces")}

	// MissedMailWrites wakes missed-item mail for a new or read inbox item, a preference, the switch, the SMTP server,
	// an account's status, or an episode acknowledged, withdrawn or over, which holds or frees its notice; the next due
	// item and a hold's end wake it by timer. What a subject belongs to only narrows a mail, so it wakes nothing.
	MissedMailWrites = []TableWrite{
		Writes("notifications"), Writes("email_preferences"), Writes("email_settings"), Writes("connector_credentials"), Writes("users"),
		Writes("workspaces"), Writes("email_unsubscribed"), Writes("service_outages"), Writes("error_rate_episodes"),
	}
	// ShippedDigestWrites wakes the weekly digest for someone turning it on or changing the timezone their week ends in;
	// the next week's end wakes it by timer. What shipped only fills a digest, so it wakes nothing.
	ShippedDigestWrites = []TableWrite{Writes("shipped_digests"), Writes("users")}
	// AccessReviewReminderWrites wakes the monthly review reminder for it turned on or off; the next month wakes it by timer.
	AccessReviewReminderWrites = []TableWrite{Writes("access_review_reminder")}
	// RequestCountWrites wakes request counting, which sleeps while no stack has an error-rate rule, for one switched on;
	// only such a stack is counted.
	RequestCountWrites = []TableWrite{Writes("stacks")}
	// ClaimExpiryWrites wakes the claim expiry loop for a claim taken, renewed or released; the next lapse wakes it by
	// timer.
	ClaimExpiryWrites = []TableWrite{Writes("tickets")}
	// BoardMailWrites wakes feedback board mail for a request that shipped; a mail put off and a visitor's year wake it by
	// timer, and the send itself reads whether mail is on.
	BoardMailWrites = []TableWrite{Inserts("feedback_ship_mails")}
	// AccessPeopleWrites is every table the access memo reads what a person holds from: their memberships, their roles
	// and those roles' permissions, the rules naming them or a role, and whether the workspace is archived.
	AccessPeopleWrites = []TableWrite{
		Writes("workspace_members"), Writes("member_roles"), Writes("roles"), Writes("permission_overwrites"), Writes("workspaces"),
	}
	// ShellAccessWrites is AccessPeopleWrites and a stack moved, renamed or deleted, which can take away what runs in its
	// containers. A deploy touches its stack too; the pass then reads nothing unless something runs.
	ShellAccessWrites = append(slices.Clone(AccessPeopleWrites), Changes("stacks"))
	// SocketHolderWrites is every change that can end the sign-in a live socket was opened with: an account disabled
	// or removed, a session signed out, a token revoked or since held to MCP. A row inserted ends nobody's.
	SocketHolderWrites = []TableWrite{Changes("users"), Changes("sessions"), Changes("personal_access_tokens")}
	// TrialWrites wakes the dns trial revert loop: a new trial moves its next deadline, a confirm removes one.
	TrialWrites = []TableWrite{Writes("dns_trials")}
	// PageWrites wakes the on-call page loop for an outage opened, acknowledged or over, its own marks, a rotation
	// changed, and a week offered or taken; who holds the role is read when a page goes, so it wakes nothing.
	PageWrites     = []TableWrite{Writes("service_outages"), Writes("on_call_rotations"), Writes("on_call_handovers")}
	ReminderWrites = []TableWrite{
		Writes("meetings"), Writes("meeting_invitees"), Writes("tickets"), Writes("projects"), Writes("users"),
		Writes("statuses"), Writes("ticket_due_reminders"),
	}
)
