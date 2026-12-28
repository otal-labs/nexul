package eventcatalog

import (
	"slices"

	"github.com/otal-labs/nexul/internal/platform/permissions"
)

// permissionTopics is which permission an integration must hold to hear each event (ADR 0585): the one a token
// reads the same thing with over the API (permissions/routes.go). Every published topic is in it once.
var permissionTopics = map[permissions.Action][]string{
	permissions.TicketsRead: {
		"due_date.reminder_due", "release.created", "release.deleted", "release.shipped", "release.updated",
		"ticket.assignee_changed", "ticket.category_changed", "ticket.claim_expired", "ticket.claim_released", "ticket.claimed", "ticket.created",
		"ticket.deleted", "ticket.developer_changed", "ticket.due_date_changed", "ticket.evidence_changed", "ticket.feedback_changed",
		"ticket.field_changed", "ticket.finished", "ticket.intake_form_changed", "ticket.labels_changed", "ticket.label_colors_changed", "ticket.link_created", "ticket.link_deleted",
		"ticket.merge_dismissed", "ticket.merge_proposed", "ticket.merged", "ticket.position_changed", "ticket.project_changed", "ticket.review_posted",
		"ticket.status_changed", "ticket.test_classified", "ticket.test_failed", "ticket.test_flaky_marked", "ticket.test_passed", "ticket.test_regressed",
		"ticket.tester_changed", "ticket.unblocked", "ticket.unmerged", "ticket.updated", "ticket_field.changed", "ticket_view.changed", "visual_check.changed",
	},
	permissions.DocsRead: {
		"doc.change_accepted", "doc.change_declined", "doc.change_proposed", "doc.clarification.answer_cleared", "doc.clarification.answer_saved",
		"doc.clarification.anything_else_saved", "doc.clarification.closed", "doc.clarification.round_answered", "doc.clarification.round_ended",
		"doc.clarification.round_posted", "doc.clarification.round_started", "doc.created", "doc.deleted", "doc.folder.created", "doc.folder.deleted",
		"doc.folder.updated", "doc.mirror.push_failed", "doc.mirror.changed", "doc.moved", "doc.restored", "doc.settled", "doc.share_link.created", "doc.share_link.revoked",
		"doc.trashed", "doc.updated", "doc.watchers.changed",
	},
	permissions.ProjectsRead: {
		"category.created", "category.deleted", "category.reordered", "category.updated", "import.progress",
		"project.created", "project.deleted", "project.reordered", "project.setup_changed", "project.updated", "project.issue_sync_changed", "project.ci_reports_changed",
		"status.created", "status.deleted", "status.reordered", "status.updated",
		"ticket_type.created", "ticket_type.deleted", "ticket_type.reordered", "ticket_type.updated",
	},
	permissions.DeploysRead: {
		"deploy.build_completed", "deploy.build_progress", "deploy.build_started", "deploy.cancel_requested", "deploy.deploy_progress", "deploy.log",
		"deploy.requested", "deploy.retried", "deploy.status_changed", "deploy.updated", "stack.waiting_push_changed",
	},
	permissions.StacksRead: {
		"instance.checks_paused", "instance.checks_resumed",
		"new_service.changed", "service.container_recovered", "service.container_stopped", "service.created", "service.degraded_ended", "service.degraded_started", "service.deleted", "service.secrets_changed",
		"service.status_changed", "service.updated", "stack.campaign_changed", "stack.check_certificate_expiring", "stack.check_failed",
		"stack.check_recovered", "stack.check_switched_off", "stack.checks_changed", "stack.crash_notices_lost", "stack.database_backup_failed", "stack.database_changed", "stack.database_restored",
		"stack.episode_acknowledged", "stack.episode_retrospective_written",
		"stack.episode_unacknowledged", "stack.error_rate_crossed", "stack.error_rate_recovered", "stack.findings_changed", "stack.job_failed", "stack.job_succeeded",
		"stack.jobs_changed", "stack.on_call_assigned", "stack.on_call_changed", "stack.on_call_empty", "stack.on_call_handover", "stack.on_call_over", "stack.on_call_paged", "stack.ownership_changed",
		"stack.rule_failing", "stack.runbooks_changed", "stack.scan_completed", "stack.slept", "stack.stats_sampled", "stack.status_page_changed", "stack.wake_failed",
		"stack.woke", "stack.watching_changed", "stack_sync.changed",
	},
	"attachments:read":     {"attachment.added", "attachment.deleted"},
	permissions.StacksLogs: {"error.group_created", "error.group_updated", "error.regressed", "error.tracking_changed"},
	permissions.MemoriesRead: {
		"interview_answer.cleared", "interview_answer.saved", "interview_draft.dismissed", "interview_draft.saved", "interview_source.added",
		"interview_source.changed", "interview_source.removed", "interview_template.updated", "memory.created", "memory.deleted", "memory.published",
		"memory.review_changed", "memory.updated",
	},
	permissions.MemoriesWrite: {"memory.proposed", "memory_proposal.accepted", "memory_proposal.dismissed"},
	permissions.PlaysRead: {
		"auto_play.breaker_reset", "auto_play.breaker_tripped", "auto_play.sweep_finished", "auto_play.sweep_started",
		"pipeline.changed", "pipeline.gate_waiting", "pipeline.run_updated", "pipeline.sent_back", "play.attempts_changed", "play.case_changed",
		"play.created", "play.deleted", "play.goal_updated", "play.mcp_servers_changed", "play.queue_resumed", "play.queue_updated", "play.queued", "play.rules_changed",
		"play.run_finished", "play.run_resumed", "play.run_started", "play.run_steered", "play.run_waiting", "play.updated",
	},
	permissions.AutoplaysRead: {
		"auto_play.cap_crossed", "auto_play.caps_updated", "auto_play.created",
		"auto_play.deleted", "auto_play.limits_updated", "auto_play.updated",
	},
	permissions.AutomationsRead:  {"automation.changed", "automation.event_skipped", "automation.host_changed"},
	permissions.IntegrationsRead: {"integration.deliveries_retried", "integration.changed", "integration.permissions_changed"},
	permissions.ConnectorsRead:   {"connector.changed", "mail.settings_changed"},
	permissions.BotwebhookRead:   {"botwebhook.created", "botwebhook.deleted", "botwebhook.restored", "botwebhook.updated"},
	"chat:read": {
		"chat.bot_message.posted", "chat.conversation.created", "chat.conversation.deleted", "chat.conversation.members_changed",
		"chat.conversation.read", "chat.conversation.updated", "chat.message.created", "chat.message.deleted", "chat.message.reactions_changed",
		"chat.message.updated", "chat.scheduled_message.changed",
	},
	"voice:read": {"voice.huddle.ended", "voice.huddle.started", "voice.occupancy.changed"},
	// The calendar has no read. A meeting's events go to no integration whatever it holds (ADR 0168), and neither do a call's
	// notes (ADR 0555), which an integration's token cannot read.
	permissions.CalendarWrite: {
		"calendar.feed_changed", "calendar.booking_page_changed", "call_notes.changed", "call_notes.ready", "meeting.call_notes_saved", "meeting.cancelled", "meeting.created", "meeting.reminder_due", "meeting.replied",
		"meeting.restored", "meeting.updated",
	},
	permissions.ReposRead: {
		"git.branch_deleted", "git.check_run", "git.issue", "git.issue_comment", "git.pr_closed", "git.pr_comment", "git.pr_merged", "git.pr_opened",
		"git.pr_review_submitted", "git.pr_synchronized", "git.provider_event", "git.push",
	},
	permissions.ReviewsRead:          {"review.checks_changed", "review.status_changed"},
	permissions.RepositoriesRead:     {"git_host.changed", "repository.installation.assigned", "repository.installation.unassigned", "secret_scan.changed"},
	permissions.RepositoriesFindings: {"secret_scan.found"},
	permissions.TopologyRead:         {"topology.updated"},
	permissions.DNSRead:              {"dns.exposure_changed", "dns.gateway_changed", "dns.record_changed", "dns.trial_changed", "dns.trial_settings_changed", "dns.tunnel_changed"},
	"workspaces:read":                {"workspace.archived", "workspace.restored", "workspace.updated"},
	permissions.WorkspacesExport:     {"export.completed", "export.failed"},
	permissions.MembersRead: {
		"invitation.created", "invitation.deleted", "invitation.redeemed", "invitation.revoked", "workspace.member.added",
		"workspace.member.removed", "workspace.member.updated",
	},
	permissions.RolesRead: {"role.updated"},
	"permissions:read":    {"access.grant.changed"},
	"notifications:read": {
		"mail.preference_changed", "notification.created", "notification.push_requested", "notification.read_changed", "notification.shipped_digest_changed",
	},
	permissions.TemplatesRead:    {"instance_template.updated"},
	permissions.DestinationsRead: {"notification.destination_changed"},
	permissions.AccountsRead: {
		"mail.failed", "welcome.progress_changed",
		"access_review.due", "access_review.reminder_changed", "access_review.signed_off", "account.admitted", "account.disabled",
		"account.profile_updated", "account.reactivated", "account.removed", "account.restored", "approval.decided", "approval.requested",
		"github_link.changed", "identity.linked", "identity.unlinked", "passkey.added", "passkey.removed", "passkey.renamed", "personal_access_token.minted",
		"personal_access_token.revoked", "personal_access_token.updated", "session.created", "session.revoked",
	},
	permissions.ComputerActivityRead: {
		"computer.facts_changed", "computer.grant_changed", "computer.harness_switched", "computer.move_requested", "computer.pair_failed",
		"computer.paired", "computer.placement_changed", "computer.presence_changed", "computer.removed", "computer.sessions_changed",
		"computer.setup_confirmed", "computer.setup_finished", "computer.setup_turn_activity", "computer.setup_turn_changed",
		"computer.setup_unconfirmed", "computer.shell_job_changed", "computer.team_sessions_changed", "computer.tunnel_created",
		"computer.tunnel_removed", "computer.tunnel_status_changed", "runner.facts_reported", "runner.personal_changed",
	},
	// Machines and runners have no read of their own: a token lists them with Deploy to (permissions/routes.go).
	permissions.MachinesDeploy: {
		"machine.deleted", "machine.updated", "machine.metrics_sampled", "machine.threshold_crossed", "machine.threshold_recovered", "runner.connected", "runner.disconnected",
		"runner.heartbeat", "runner.enrollments_changed",
	},
	// A project's mail address is shown only to who may change the project.
	permissions.ProjectsWrite: {"mail.dropped", "project.mail_address_changed"},
	permissions.SignInsMove:   {"instance.sso_expected_changed"},
	permissions.MachinesShell: {"runner.shell_job_changed"},
	permissions.InstanceRead: {
		"mail.sent",
		"instance.audit_settings_changed", "instance.backup_completed", "instance.backup_failed", "instance.backup_proposal_changed",
		"instance.backup_settings_changed",
		"instance.backup_started", "instance.branding_changed", "instance.failed_events_changed", "instance.image_scans_changed",
		"instance.license_auto_refresh_changed", "instance.license_changed", "instance.play_traces_changed", "instance.restore_changed",
		"instance.saml_changed", "instance.search_index_changed", "instance.speech_service_changed",
		"instance.sso_changed", "instance.private_targets_changed", "instance.settings_changed", "instance.upgrade_changed", "instance.upgrade_requested",
		"secret_manager.token_rejected",
	},
}

// onWritten are the events of a run, a queue or a file, which sits on something people wrote. What hears one holds the read
// of that too, so at least one of writtenReads beside the event's own permission (ADR 0599).
var onWritten = []string{
	"attachment.added", "attachment.deleted", "auto_play.breaker_reset", "auto_play.breaker_tripped", "pipeline.gate_waiting", "pipeline.run_updated",
	"pipeline.sent_back", "play.attempts_changed", "play.case_changed", "play.queue_resumed", "play.queue_updated", "play.queued", "play.run_finished",
	"play.run_resumed", "play.run_started", "play.run_steered", "play.run_waiting",
}

var writtenReads = []permissions.Action{permissions.TicketsRead, permissions.DocsRead, permissions.MemoriesRead, permissions.StacksRead, permissions.ChatRead}

// Lacks is the permission scopes are missing to hear topic, "" when they cover it or the topic is not published.
func Lacks(topic string, scopes []string) permissions.Action {
	needs, published := takes[topic]
	if !published {
		return ""
	}
	if !slices.Contains(scopes, string(needs)) {
		return needs
	}
	holds := func(a permissions.Action) bool { return slices.Contains(scopes, string(a)) }
	if slices.Contains(onWritten, topic) && !slices.ContainsFunc(writtenReads, holds) {
		return writtenReads[0]
	}
	return ""
}

var takes = Permissions()

// HeldForEvents is what someone holding scopes is asked by as an event's subject is read: the event's own permission has
// been checked, so only the reads of what people wrote are held to scopes.
func HeldForEvents(scopes []string) []string {
	out := []string{}
	for _, a := range permissions.AllActions() {
		if slices.Contains(scopes, string(a)) || !slices.Contains(written, a) {
			out = append(out, string(a))
		}
	}
	return out
}

var written = []permissions.Action{
	permissions.TicketsRead, permissions.DocsRead, permissions.DocsThread, permissions.MemoriesRead, permissions.ChatRead, permissions.StacksLogs, permissions.ReposCode,
}

// Permissions is the permission an integration must hold to hear each topic.
func Permissions() map[string]permissions.Action {
	out := make(map[string]permissions.Action, len(published))
	for action, topics := range permissionTopics {
		for _, topic := range topics {
			out[topic] = action
		}
	}
	return out
}
