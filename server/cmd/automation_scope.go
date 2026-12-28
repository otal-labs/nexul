package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/otal-labs/nexul/internal/automations"
	"github.com/otal-labs/nexul/internal/platform/storage"
)

// automationScope holds each event to its workspace's automations (ADR 0095); a topic without a rule reaches none.
type automationScope struct {
	lookup *storage.EventWorkspacesRepo
}

// scopeRule resolves one topic's payload to its workspaces; every marks an instance-level event.
type scopeRule func(ctx context.Context, l *storage.EventWorkspacesRepo, raw json.RawMessage) (ids []string, every bool, err error)

// Workspaces implements automations.EventScope.
func (s automationScope) Workspaces(ctx context.Context, topic string, payload []byte) ([]string, bool, error) {
	rule, ok := scopeRules[topic]
	if !ok {
		return nil, false, nil
	}
	ids, every, err := rule(ctx, s.lookup, payload)
	if err != nil {
		return nil, false, fmt.Errorf("resolve workspace of %s: %w", topic, err)
	}
	return ids, every, nil
}

var scopeRules = map[string]scopeRule{
	"error.tracking_changed":           stackScope,
	"dns.trial_settings_changed":       instanceScope,
	"mail.settings_changed":            instanceScope,
	"instance.private_targets_changed": instanceScope,
	"instance.settings_changed":        instanceScope,
	"stack.watching_changed":           instanceScope,
	"calendar.booking_page_changed":    instanceScope,
	"passkey.renamed":                  instanceScope,
	"personal_access_token.updated":    instanceScope,
	"connector.changed":                instanceScope,
	"integration.changed":              instanceScope,
	"automation.host_changed":          instanceScope,
	"runner.enrollments_changed":       instanceScope,
	"machine.updated":                  instanceScope,
	"doc.mirror.changed":               projectScope,
	"project.issue_sync_changed":       projectScope,
	"project.ci_reports_changed":       projectScope,
	"ticket.label_colors_changed":      projectScope,
	"invitation.created":               instanceScope, "invitation.revoked": instanceScope, "invitation.redeemed": instanceScope,
	"invitation.deleted": instanceScope, "account.admitted": instanceScope, "account.disabled": instanceScope,
	"account.reactivated": instanceScope, "account.removed": instanceScope, "account.restored": instanceScope,
	"account.profile_updated": instanceScope, "account.presence_changed": instanceScope,
	"session.created": instanceScope, "session.revoked": instanceScope,
	"identity.linked": instanceScope, "identity.unlinked": instanceScope,
	"passkey.added": instanceScope, "passkey.removed": instanceScope,
	"personal_access_token.minted": instanceScope, "personal_access_token.revoked": instanceScope,
	"approval.requested": instanceScope, "approval.decided": instanceScope,
	"computer.paired": instanceScope, "computer.setup_confirmed": instanceScope,
	"computer.setup_unconfirmed": instanceScope, "computer.tunnel_created": instanceScope,
	"computer.tunnel_removed": instanceScope, "computer.tunnel_status_changed": instanceScope,
	"computer.setup_turn_changed": instanceScope, "computer.setup_finished": instanceScope,
	"computer.setup_turn_activity": instanceScope, "computer.harness_switched": instanceScope,
	"runner.connected": instanceScope, "runner.disconnected": instanceScope, "runner.heartbeat": instanceScope,
	"runner.personal_changed": instanceScope, "runner.shell_job_changed": instanceScope, "machine.deleted": instanceScope, "machine.metrics_sampled": instanceScope, "machine.threshold_crossed": instanceScope, "machine.threshold_recovered": instanceScope, "runner.facts_reported": instanceScope, "computer.facts_changed": instanceScope,
	"computer.pair_failed": instanceScope, "computer.move_requested": instanceScope, "computer.grant_changed": instanceScope,
	"computer.placement_changed": instanceScope, "computer.presence_changed": instanceScope, "computer.sessions_changed": instanceScope, "computer.team_sessions_changed": instanceScope, "computer.shell_job_changed": instanceScope,
	"computer.removed": instanceScope, "github_link.changed": instanceScope, "welcome.progress_changed": instanceScope,
	"secret_manager.token_rejected": instanceScope, "instance.upgrade_requested": instanceScope, "instance.upgrade_changed": instanceScope, "instance.license_changed": instanceScope, "instance.backup_started": instanceScope, "instance.backup_completed": instanceScope, "instance.backup_failed": instanceScope, "instance.backup_settings_changed": instanceScope, "instance.restore_changed": instanceScope, "instance.backup_proposal_changed": instanceScope, "instance.search_index_changed": instanceScope, "instance.checks_paused": instanceScope, "instance.checks_resumed": instanceScope, "instance.license_auto_refresh_changed": instanceScope, "instance.branding_changed": instanceScope, "instance.sso_changed": instanceScope, "instance.saml_changed": instanceScope, "instance.sso_expected_changed": instanceScope, "instance.audit_settings_changed": instanceScope,
	"access_review.signed_off": instanceScope, "access_review.reminder_changed": instanceScope, "access_review.due": instanceScope,
	"mail.sent": instanceScope, "mail.failed": instanceScope, "mail.dropped": projectScope,
	"mail.preference_changed": instanceScope, "project.mail_address_changed": projectScope, "calendar.feed_changed": instanceScope,
	"instance.play_traces_changed": instanceScope, "instance.image_scans_changed": instanceScope, "notification.shipped_digest_changed": instanceScope, "notification.read_changed": instanceScope, "chat.conversation.read": instanceScope,
	"secret_scan.found": projectScope, "secret_scan.changed": projectScope, "stack_sync.changed": projectScope, "new_service.changed": projectScope,
	"topology.updated": workspaceScope, "notification.created": notificationScope, "notification.destination_changed": workspaceScope, "play.mcp_servers_changed": workspaceScope, "git_host.changed": workspaceScope,
	"dns.record_changed": instanceScope, "dns.tunnel_changed": instanceScope, "dns.gateway_changed": instanceScope,
	"dns.exposure_changed": instanceScope, "dns.trial_changed": instanceScope, "instance_template.updated": instanceScope,

	"workspace.member.added": workspaceScope, "workspace.member.removed": workspaceScope,
	"workspace.member.updated": workspaceScope, "workspace.updated": workspaceScope, "role.updated": workspaceScope,
	"workspace.archived": workspaceScope, "workspace.restored": workspaceScope,
	"project.setup_changed":      workspaceScope,
	"project.updated":            workspaceScope,
	"project.created":            workspaceScope,
	"project.deleted":            workspaceScope,
	"project.reordered":          workspaceScope,
	"category.reordered":         projectScope,
	"ticket_type.reordered":      projectScope,
	"status.reordered":           projectScope,
	"ticket_view.changed":        projectScope,
	"ticket_field.changed":       projectScope,
	"visual_check.changed":       projectScope,
	"interview_template.updated": workspaceScope, "memory.deleted": workspaceScope, "play.deleted": workspaceScope,
	"interview_answer.saved": workspaceScope, "interview_answer.cleared": workspaceScope,
	"interview_source.added": workspaceScope, "interview_source.changed": workspaceScope,
	"interview_source.removed": workspaceScope, "interview_draft.saved": workspaceScope, "interview_draft.dismissed": workspaceScope,
	"memory.proposed": workspaceScope, "memory_proposal.accepted": workspaceScope, "memory_proposal.dismissed": workspaceScope,
	"play.run_started": workspaceScope, "play.run_waiting": workspaceScope, "play.run_finished": workspaceScope, "play.run_resumed": workspaceScope, "play.run_steered": workspaceScope,
	"chat.conversation.updated": workspaceScope, "chat.conversation.deleted": workspaceScope, "chat.conversation.members_changed": workspaceScope,
	"chat.scheduled_message.changed": workspaceScope,
	"botwebhook.created":             workspaceScope, "botwebhook.updated": workspaceScope, "botwebhook.deleted": workspaceScope, "botwebhook.restored": workspaceScope,
	"import.progress": nestedWorkspaceScope("import"), "export.completed": workspaceScope, "export.failed": workspaceScope,
	"play.created": nestedWorkspaceScope("play"), "play.updated": nestedWorkspaceScope("play"),
	"auto_play.created": nestedWorkspaceScope("auto_play"), "auto_play.updated": nestedWorkspaceScope("auto_play"), "auto_play.deleted": workspaceScope, "auto_play.limits_updated": workspaceScope,
	"play.queued": workspaceScope, "play.queue_updated": workspaceScope, "play.queue_resumed": workspaceScope, "play.goal_updated": workspaceScope, "play.attempts_changed": workspaceScope, "play.case_changed": workspaceScope,
	"integration.permissions_changed": instanceScope, "integration.deliveries_retried": instanceScope,
	"automation.changed": workspaceScope, "automation.event_skipped": workspaceScope, "instance.failed_events_changed": instanceScope, "pipeline.changed": workspaceScope, "pipeline.run_updated": workspaceScope, "pipeline.gate_waiting": workspaceScope, "pipeline.sent_back": workspaceScope,
	"auto_play.sweep_started": nestedWorkspaceScope("sweep"), "auto_play.sweep_finished": nestedWorkspaceScope("sweep"),
	"play.rules_changed": workspaceScope, "auto_play.caps_updated": workspaceScope, "auto_play.cap_crossed": workspaceScope,
	"auto_play.breaker_tripped": workspaceScope, "auto_play.breaker_reset": workspaceScope,
	"memory.created": nestedWorkspaceScope("memory"), "memory.updated": nestedWorkspaceScope("memory"), "memory.published": nestedWorkspaceScope("memory"), "memory.review_changed": workspaceScope,
	"chat.conversation.created": nestedWorkspaceScope("conversation"),
	"chat.message.created":      conversationScope, "chat.message.updated": conversationScope,
	"chat.message.deleted": conversationScope, "chat.message.reactions_changed": conversationScope,
	"chat.bot_message.posted": conversationScope, "voice.occupancy.changed": conversationScope,
	"voice.huddle.started": conversationScope, "voice.huddle.ended": conversationScope,
	"call_notes.changed": conversationScope, "call_notes.ready": conversationScope, "instance.speech_service_changed": instanceScope,

	"ticket.created": nestedProjectScope("ticket"), "ticket.updated": nestedProjectScope("ticket"),
	"ticket.status_changed": nestedProjectScope("ticket"), "ticket.finished": nestedProjectScope("ticket"),
	"ticket.assignee_changed": nestedProjectScope("ticket"), "ticket.developer_changed": nestedProjectScope("ticket"),
	"ticket.tester_changed": nestedProjectScope("ticket"), "ticket.due_date_changed": nestedProjectScope("ticket"), "ticket.test_passed": nestedProjectScope("ticket"),
	"ticket.test_failed": nestedProjectScope("ticket"), "ticket.test_regressed": nestedProjectScope("ticket"), "ticket.test_flaky_marked": projectScope, "ticket.test_classified": nestedProjectScope("ticket"), "ticket.deleted": projectScope, "doc.deleted": projectScope, "doc.trashed": projectScope, "doc.restored": nestedProjectScope("doc"),
	"ticket.unblocked": projectScope, "ticket.review_posted": projectScope, "ticket.evidence_changed": projectScope, "ticket.merged": projectScope, "ticket.unmerged": projectScope, "ticket.merge_proposed": projectScope, "ticket.merge_dismissed": projectScope, "ticket.intake_form_changed": projectScope, "ticket.labels_changed": nestedProjectScope("ticket"), "ticket.field_changed": nestedProjectScope("ticket"), "ticket.position_changed": projectScope, "doc.settled": nestedProjectScope("doc"),
	"release.created": nestedProjectScope("release"), "release.updated": nestedProjectScope("release"), "release.shipped": nestedProjectScope("release"), "release.deleted": nestedProjectScope("release"),
	"ticket.claimed": nestedProjectScope("ticket"), "ticket.claim_released": nestedProjectScope("ticket"), "ticket.claim_expired": nestedProjectScope("ticket"),
	"doc.created": nestedProjectScope("doc"), "doc.updated": nestedProjectScope("doc"), "doc.moved": nestedProjectScope("doc"),
	"doc.folder.created": nestedProjectScope("folder"), "doc.folder.updated": nestedProjectScope("folder"),
	"doc.folder.deleted":                    nestedProjectScope("folder"),
	"doc.watchers.changed":                  nestedProjectScope("doc"),
	"doc.share_link.created":                projectScope,
	"doc.share_link.revoked":                projectScope,
	"doc.mirror.push_failed":                projectScope,
	"doc.clarification.round_started":       nestedProjectScope("doc"),
	"doc.clarification.round_posted":        nestedProjectScope("doc"),
	"doc.clarification.round_ended":         nestedProjectScope("doc"),
	"doc.clarification.round_answered":      nestedProjectScope("doc"),
	"doc.clarification.answer_saved":        nestedProjectScope("doc"),
	"doc.clarification.answer_cleared":      nestedProjectScope("doc"),
	"doc.clarification.anything_else_saved": nestedProjectScope("doc"),
	"doc.clarification.closed":              nestedProjectScope("doc"),
	"doc.change_proposed":                   nestedProjectScope("doc"),
	"doc.change_accepted":                   nestedProjectScope("doc"),
	"doc.change_declined":                   nestedProjectScope("doc"),
	"ticket.link_created":                   linkScope, "ticket.link_deleted": linkScope, "ticket.category_changed": ticketIDScope, "ticket.project_changed": ticketIDScope,
	"attachment.added": fileScope, "attachment.deleted": fileScope,
	"category.created": boardScope("category"), "category.updated": boardScope("category"),
	"category.deleted": boardScope("category"), "ticket_type.created": boardScope("ticket_type"),
	"ticket_type.updated": boardScope("ticket_type"), "ticket_type.deleted": boardScope("ticket_type"),
	"status.created": boardScope("status"), "status.updated": boardScope("status"), "status.deleted": boardScope("status"),

	"service.created": stackScope, "service.updated": stackScope, "service.deleted": stackScope,
	"service.container_stopped": stackScope, "service.container_recovered": stackScope, "service.degraded_started": stackScope, "service.degraded_ended": stackScope, "service.status_changed": stackScope, "service.secrets_changed": stackScope,
	"stack.error_rate_crossed": stackScope, "stack.error_rate_recovered": stackScope, "stack.runbooks_changed": stackScope, "stack.waiting_push_changed": stackScope, "stack.ownership_changed": stackScope, "stack.episode_acknowledged": stackScope, "stack.episode_unacknowledged": stackScope, "stack.episode_retrospective_written": stackScope,
	"stack.check_failed": stackScope, "stack.check_recovered": stackScope, "stack.check_certificate_expiring": stackScope, "stack.checks_changed": stackScope, "stack.jobs_changed": stackScope, "stack.job_succeeded": stackScope, "stack.job_failed": stackScope, "stack.scan_completed": stackScope, "stack.findings_changed": stackScope, "stack.database_changed": stackScope, "stack.database_backup_failed": stackScope, "stack.database_restored": stackScope, "stack.slept": stackScope, "stack.woke": stackScope, "stack.wake_failed": stackScope, "stack.check_switched_off": stackScope, "stack.crash_notices_lost": stackScope, "stack.status_page_changed": projectScope, "ticket.feedback_changed": projectScope,
	"stack.rule_failing": stackScope, "stack.campaign_changed": projectScope,
	"stack.on_call_paged": stackScope, "stack.on_call_over": stackScope, "stack.on_call_changed": projectScope, "stack.on_call_assigned": projectScope, "stack.on_call_handover": projectScope, "stack.on_call_empty": projectScope,
	"error.group_created": stackScope, "error.group_updated": stackScope, "error.regressed": stackScope,
	"stack.stats_sampled": liveTickOnly,
	"deploy.requested":    deployScope, "deploy.status_changed": deployScope, "deploy.cancel_requested": deployScope,
	"deploy.retried": deployScope,
	"deploy.updated": deployScope, "deploy.build_started": deployScope, "deploy.build_progress": deployScope,
	"deploy.build_completed": deployScope, "deploy.deploy_progress": deployScope, "deploy.log": deployScope,

	"git.pr_opened": pullRequestScope, "git.pr_merged": pullRequestScope, "git.pr_closed": pullRequestScope, "git.pr_synchronized": pullRequestScope,
	"git.pr_review_submitted": repoScope, "git.pr_comment": pullRequestScope, "git.push": repoScope,
	"git.branch_deleted": repoScope, "git.issue": repoScope, "git.issue_comment": repoScope,
	"git.check_run": repoScope, "git.provider_event": providerEventScope, "review.status_changed": reviewScope,
	"review.checks_changed": reviewScope,

	"notification.push_requested": pushScope, "access.grant.changed": grantScope,

	"meeting.created": inviteesOnly, "meeting.updated": inviteesOnly, "meeting.cancelled": inviteesOnly,
	"meeting.restored": inviteesOnly, "meeting.replied": inviteesOnly, "meeting.reminder_due": inviteesOnly,
	"meeting.call_notes_saved":         inviteesOnly,
	"due_date.reminder_due":            projectScope,
	"repository.installation.assigned": workspaceScope, "repository.installation.unassigned": workspaceScope,
}

func decodeScope(raw json.RawMessage, v any) error {
	if err := json.Unmarshal(raw, v); err != nil {
		return fmt.Errorf("%w: %w", automations.ErrUnreadable, err)
	}
	return nil
}

// decodeKey reads into v the object a payload holds under key and nothing beside it, so what else an event carries, a
// mention list or a column's name, is never read as one more object. A payload without the key leaves v as it was.
func decodeKey(raw json.RawMessage, key string, v any) error {
	var fields map[string]json.RawMessage
	if err := decodeScope(raw, &fields); err != nil || fields[key] == nil {
		return err
	}
	return decodeScope(fields[key], v)
}

// one turns a single lookup into a rule result: a gone entity, or an empty id, belongs to no workspace.
func one(id string, err error) ([]string, bool, error) {
	if err != nil || id == "" {
		return nil, false, err
	}
	return []string{id}, false, nil
}

// inviteesOnly reaches no automation: a meeting shows only to its organiser and the people invited (ADR 0168).
func inviteesOnly(context.Context, *storage.EventWorkspacesRepo, json.RawMessage) ([]string, bool, error) {
	return nil, false, nil
}

// liveTickOnly reaches no automation: the frame only tells open charts to refetch, once a minute per machine.
func liveTickOnly(context.Context, *storage.EventWorkspacesRepo, json.RawMessage) ([]string, bool, error) {
	return nil, false, nil
}

func instanceScope(context.Context, *storage.EventWorkspacesRepo, json.RawMessage) ([]string, bool, error) {
	return nil, true, nil
}

func workspaceScope(_ context.Context, _ *storage.EventWorkspacesRepo, raw json.RawMessage) ([]string, bool, error) {
	var p struct {
		WorkspaceID string `json:"workspace_id"`
	}
	if err := decodeScope(raw, &p); err != nil {
		return nil, false, err
	}
	return one(p.WorkspaceID, nil)
}

func nestedWorkspaceScope(key string) scopeRule {
	return func(_ context.Context, _ *storage.EventWorkspacesRepo, raw json.RawMessage) ([]string, bool, error) {
		var p workspacePayload
		if err := decodeKey(raw, key, &p); err != nil {
			return nil, false, err
		}
		return one(p.WorkspaceID, nil)
	}
}

func projectScope(ctx context.Context, l *storage.EventWorkspacesRepo, raw json.RawMessage) ([]string, bool, error) {
	var p struct {
		ProjectID string `json:"project_id"`
	}
	if err := decodeScope(raw, &p); err != nil || p.ProjectID == "" {
		return nil, false, err
	}
	return one(l.OfProject(ctx, p.ProjectID))
}

func nestedProjectScope(key string) scopeRule {
	return func(ctx context.Context, l *storage.EventWorkspacesRepo, raw json.RawMessage) ([]string, bool, error) {
		var p projectPayload
		if err := decodeKey(raw, key, &p); err != nil || p.ProjectID == "" {
			return nil, false, err
		}
		return one(l.OfProject(ctx, p.ProjectID))
	}
}

// boardScope reads a column, type, or category's project; a delete carries only the id, so it reaches every workspace.
func boardScope(key string) scopeRule {
	return func(ctx context.Context, l *storage.EventWorkspacesRepo, raw json.RawMessage) ([]string, bool, error) {
		var p projectPayload
		if err := decodeKey(raw, key, &p); err != nil {
			return nil, false, err
		}
		if p.ProjectID == "" {
			return nil, true, nil
		}
		return one(l.OfProject(ctx, p.ProjectID))
	}
}

func ticketIDScope(ctx context.Context, l *storage.EventWorkspacesRepo, raw json.RawMessage) ([]string, bool, error) {
	var p struct {
		TicketID string `json:"ticket_id"`
	}
	if err := decodeScope(raw, &p); err != nil || p.TicketID == "" {
		return nil, false, err
	}
	return one(l.OfTicket(ctx, p.TicketID))
}

// fileScope reads the ticket or the doc a file is on.
func fileScope(ctx context.Context, l *storage.EventWorkspacesRepo, raw json.RawMessage) ([]string, bool, error) {
	var p struct {
		DocID string `json:"doc_id"`
	}
	if err := decodeScope(raw, &p); err != nil {
		return nil, false, err
	}
	if p.DocID == "" {
		return ticketIDScope(ctx, l, raw)
	}
	return one(l.OfDoc(ctx, p.DocID))
}

func linkScope(ctx context.Context, l *storage.EventWorkspacesRepo, raw json.RawMessage) ([]string, bool, error) {
	var p struct {
		Link json.RawMessage `json:"link"`
	}
	if err := decodeScope(raw, &p); err != nil || p.Link == nil {
		return nil, false, err
	}
	return ticketIDScope(ctx, l, p.Link)
}

func conversationScope(ctx context.Context, l *storage.EventWorkspacesRepo, raw json.RawMessage) ([]string, bool, error) {
	var p struct {
		ConversationID string `json:"conversation_id"`
		Message        struct {
			ConversationID string `json:"conversation_id"`
		} `json:"message"`
	}
	if err := decodeScope(raw, &p); err != nil {
		return nil, false, err
	}
	id := p.ConversationID + p.Message.ConversationID
	if id == "" {
		return nil, false, nil
	}
	return one(l.OfConversation(ctx, id))
}

// stackScope reads a stack's project; an instance stack belongs to no project and so to every workspace.
func stackScope(ctx context.Context, l *storage.EventWorkspacesRepo, raw json.RawMessage) ([]string, bool, error) {
	var p struct {
		ProjectID string `json:"project_id"`
		Stack     struct {
			ProjectID string `json:"project_id"`
		} `json:"stack"`
	}
	if err := decodeScope(raw, &p); err != nil {
		return nil, false, err
	}
	projectID := p.ProjectID + p.Stack.ProjectID
	if projectID == "" {
		return nil, true, nil
	}
	return one(l.OfProject(ctx, projectID))
}

// deployScope reads the deploy's stack; an instance stack's deploys reach every workspace.
func deployScope(ctx context.Context, l *storage.EventWorkspacesRepo, raw json.RawMessage) ([]string, bool, error) {
	var p struct {
		ID string `json:"id"`
	}
	if err := decodeScope(raw, &p); err != nil {
		return nil, false, err
	}
	id, err := l.OfDeploy(ctx, p.ID)
	if err != nil {
		return nil, false, err
	}
	if id == "" {
		return nil, true, nil
	}
	return []string{id}, false, nil
}

func repoScope(ctx context.Context, l *storage.EventWorkspacesRepo, raw json.RawMessage) ([]string, bool, error) {
	var p struct {
		Owner string `json:"owner"`
		Repo  string `json:"repo"`
	}
	if err := decodeScope(raw, &p); err != nil {
		return nil, false, err
	}
	return one(l.OfRepo(ctx, p.Owner, p.Repo))
}

// pullRequestScope reaches every workspace among the PR's linked tickets, or its repository's when it links none.
func pullRequestScope(ctx context.Context, l *storage.EventWorkspacesRepo, raw json.RawMessage) ([]string, bool, error) {
	var p struct {
		PR struct {
			LinkedTicketIDs []string `json:"linked_ticket_ids"`
		} `json:"pr"`
	}
	if err := decodeScope(raw, &p); err != nil {
		return nil, false, err
	}
	var ids []string
	for _, ticketID := range p.PR.LinkedTicketIDs {
		id, err := l.OfTicket(ctx, ticketID)
		if err != nil {
			return nil, false, err
		}
		if id != "" {
			ids = append(ids, id)
		}
	}
	if len(ids) > 0 {
		return ids, false, nil
	}
	return repoScope(ctx, l, raw)
}

func providerEventScope(ctx context.Context, l *storage.EventWorkspacesRepo, raw json.RawMessage) ([]string, bool, error) {
	var p struct {
		Repository *struct {
			Owner string `json:"owner"`
			Name  string `json:"name"`
		} `json:"repository"`
	}
	if err := decodeScope(raw, &p); err != nil || p.Repository == nil {
		return nil, false, err
	}
	return one(l.OfRepo(ctx, p.Repository.Owner, p.Repository.Name))
}

func reviewScope(ctx context.Context, l *storage.EventWorkspacesRepo, raw json.RawMessage) ([]string, bool, error) {
	var p struct {
		Repo string `json:"repo"`
	}
	if err := decodeScope(raw, &p); err != nil {
		return nil, false, err
	}
	owner, name, ok := strings.Cut(p.Repo, "/")
	if !ok {
		return nil, false, nil
	}
	return one(l.OfRepo(ctx, owner, name))
}

// pushScope reaches the workspaces of the notices being pushed; one with no workspace is the person's own, instance-wide.
func pushScope(_ context.Context, _ *storage.EventWorkspacesRepo, raw json.RawMessage) ([]string, bool, error) {
	var p struct {
		Notifications []struct {
			WorkspaceID string `json:"workspace_id"`
		} `json:"notifications"`
	}
	if err := decodeScope(raw, &p); err != nil {
		return nil, false, err
	}
	var ids []string
	for _, n := range p.Notifications {
		if n.WorkspaceID == "" {
			return nil, true, nil
		}
		ids = append(ids, n.WorkspaceID)
	}
	return ids, false, nil
}

// notificationScope reaches the notices' workspace; a notice with none is the person's own, instance-wide.
func notificationScope(_ context.Context, _ *storage.EventWorkspacesRepo, raw json.RawMessage) ([]string, bool, error) {
	var p struct {
		WorkspaceID string `json:"workspace_id"`
	}
	if err := decodeScope(raw, &p); err != nil {
		return nil, false, err
	}
	if p.WorkspaceID == "" {
		return nil, true, nil
	}
	return []string{p.WorkspaceID}, false, nil
}

// grantScope reads where the changed grant applies: a workspace, or the doc, folder, play, stack, or project it was set on.
func grantScope(ctx context.Context, l *storage.EventWorkspacesRepo, raw json.RawMessage) ([]string, bool, error) {
	var p struct {
		ResourceType string `json:"resource_type"`
		ResourceID   string `json:"resource_id"`
	}
	if err := decodeScope(raw, &p); err != nil {
		return nil, false, err
	}
	switch p.ResourceType {
	case "workspace":
		return one(p.ResourceID, nil)
	case "doc":
		return one(l.OfDoc(ctx, p.ResourceID))
	case "folder":
		return one(l.OfDocFolder(ctx, p.ResourceID))
	case "play":
		return one(l.OfPlay(ctx, p.ResourceID))
	case "stack":
		return one(l.OfStack(ctx, p.ResourceID))
	case "project":
		return one(l.OfProject(ctx, p.ResourceID))
	case "channel":
		return one(l.OfConversation(ctx, p.ResourceID))
	}
	return nil, true, nil
}
