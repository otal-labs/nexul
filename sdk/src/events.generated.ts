// GENERATED FILE — do not edit by hand.
// Source of truth: internal/eventcatalog/schemas.json (make event-schemas).
// Regenerate: bun run generate:events (from sdk/).

export interface EventPayloads {
  "access.grant.changed": { "resource_type": "doc" | "folder" | "play" | "project" | "channel" | "stack" | "workspace" | "instance_area" | "machine"; "resource_id": string; "target": "person" | "role"; "user_id": string; "role_id"?: string; "actor_id"?: string; };
  "access_review.due": { "month": string; };
  "access_review.reminder_changed": { "on": boolean; };
  "access_review.signed_off": { "sign_off_id": string; "user_id": string; };
  "account.admitted": { "account_id"?: string; "actor_id"?: string; "invitation_id"?: string; "user_id"?: string; "workspace_id"?: string; "reason"?: string; "role_ids_added"?: string[]; };
  "account.disabled": { "account_id": string; "actor_id"?: string; };
  "account.profile_updated": { "account_id": string; "actor_id"?: string; };
  "account.reactivated": { "account_id": string; "actor_id"?: string; };
  "account.removed": { "account_id": string; "actor_id"?: string; };
  "account.restored": { "account_id": string; "actor_id"?: string; };
  "approval.decided": { "approval_id": string; "user_id": string; "token_id": string; "token_name": string; "tool": string; "status": "pending" | "approved" | "denied"; "first"?: boolean; };
  "approval.requested": { "approval_id": string; "user_id": string; "token_id": string; "token_name": string; "tool": string; "status": "pending" | "approved" | "denied"; "first"?: boolean; };
  "attachment.added": { "attachment_id": string; "name": string; "ticket_id"?: string; "doc_id"?: string; "uploaded_by"?: string; "actor_id"?: string; };
  "attachment.deleted": { "attachment_id": string; "name": string; "ticket_id"?: string; "doc_id"?: string; "uploaded_by"?: string; "actor_id"?: string; };
  "auto_play.breaker_reset": { "id": string; "workspace_id": string; "project_id": string; "play_id": string; "play_label": string; "target_type": "ticket" | "doc" | "stack"; "target_id": string; "tripped": boolean; "reason": string; "tripped_at": string; "reset_by": string; "reset_at": null | string; };
  "auto_play.breaker_tripped": { "id": string; "workspace_id": string; "project_id": string; "play_id": string; "play_label": string; "target_type": "ticket" | "doc" | "stack"; "target_id": string; "tripped": boolean; "reason": string; "tripped_at": string; "reset_by": string; "reset_at": null | string; };
  "auto_play.cap_crossed": { "workspace_id": string; "monthly_runs": number; "used": number; "percent": number; "month_start": string; "people": string[]; };
  "auto_play.caps_updated": { "workspace_id": string; "monthly_runs": number; "breaker_runs": number; "used_this_month": number; "month_start": string; "updated_by": string; };
  "auto_play.created": { "auto_play": { "id": string; "play_id": string; "workspace_id": string; "enabled": boolean; "moment": "ticket.unblocked" | "ticket.entered_stage" | "ticket.created" | "ticket.developer_set" | "ticket.tester_set" | "ticket.test_failed" | "ticket.ci_failed" | "ticket.changes_requested" | "doc.created" | "doc.changed" | "stack.service_crashed" | "stack.service_recovered" | "stack.error_rate_crossed" | "stack.deploy_failed" | "schedule"; "moment_stage": null | "backlog" | "progress" | "review" | "testing" | "done"; "schedule": null | { "cron": string; "timezone"?: string; "stop_at"?: string; "max_runs"?: number; }; "one_at_a_time": boolean; "resource": string; "conditions": { "match": "all" | "any"; "groups": ({ "match": "all" | "any"; "rules": ({ "field": "type" | "project" | "stage" | "status" | "category" | "label" | "developer" | "tester" | "source_doc" | "linked_pr" | "blocked" | "folder" | "stack" | "service"; "op": "is" | "is_not" | "set" | "unset"; "values"?: string[]; })[]; })[]; }; "priority": { "rules": ({ "level": "high" | "normal" | "low"; "when": { "match": "all" | "any"; "rules": ({ "field": "type" | "project" | "stage" | "status" | "category" | "label" | "developer" | "tester" | "source_doc" | "linked_pr" | "blocked" | "folder" | "stack" | "service"; "op": "is" | "is_not" | "set" | "unset"; "values"?: string[]; })[]; }; })[]; "otherwise": "high" | "normal" | "low"; }; "once_within_minutes": number; "run_on": "developer" | "tester" | "causer" | "person" | "computer"; "run_as": string; "computer_rule": { "labels_in"?: string[]; "labels_out"?: string[]; "ids"?: string[]; }; "computer_ids": string[]; "computer_id": string; "memory_ids": string[]; "created_by": string; "created_at": string; "updated_at": string; }; };
  "auto_play.deleted": { "id": string; "play_id": string; "workspace_id": string; };
  "auto_play.limits_updated": { "workspace_id": string; "daily_cap_per_ticket": number; "runs_at_once_per_person": number; };
  "auto_play.sweep_finished": { "sweep": { "id": string; "workspace_id": string; "auto_play_id": string; "play_id": string; "play_label": string; "fired_at": string; "start_by": null | string; "matched": number; "over_cap": number; "counts": { "finished": number; "asked": number; "failed": number; "skipped": number; "didnt_run": number; }; "finished_at": null | string; }; "people": string[]; };
  "auto_play.sweep_started": { "sweep": { "id": string; "workspace_id": string; "auto_play_id": string; "play_id": string; "play_label": string; "fired_at": string; "start_by": null | string; "matched": number; "over_cap": number; "counts": { "finished": number; "asked": number; "failed": number; "skipped": number; "didnt_run": number; }; "finished_at": null | string; }; "people": string[]; };
  "auto_play.updated": { "auto_play": { "id": string; "play_id": string; "workspace_id": string; "enabled": boolean; "moment": "ticket.unblocked" | "ticket.entered_stage" | "ticket.created" | "ticket.developer_set" | "ticket.tester_set" | "ticket.test_failed" | "ticket.ci_failed" | "ticket.changes_requested" | "doc.created" | "doc.changed" | "stack.service_crashed" | "stack.service_recovered" | "stack.error_rate_crossed" | "stack.deploy_failed" | "schedule"; "moment_stage": null | "backlog" | "progress" | "review" | "testing" | "done"; "schedule": null | { "cron": string; "timezone"?: string; "stop_at"?: string; "max_runs"?: number; }; "one_at_a_time": boolean; "resource": string; "conditions": { "match": "all" | "any"; "groups": ({ "match": "all" | "any"; "rules": ({ "field": "type" | "project" | "stage" | "status" | "category" | "label" | "developer" | "tester" | "source_doc" | "linked_pr" | "blocked" | "folder" | "stack" | "service"; "op": "is" | "is_not" | "set" | "unset"; "values"?: string[]; })[]; })[]; }; "priority": { "rules": ({ "level": "high" | "normal" | "low"; "when": { "match": "all" | "any"; "rules": ({ "field": "type" | "project" | "stage" | "status" | "category" | "label" | "developer" | "tester" | "source_doc" | "linked_pr" | "blocked" | "folder" | "stack" | "service"; "op": "is" | "is_not" | "set" | "unset"; "values"?: string[]; })[]; }; })[]; "otherwise": "high" | "normal" | "low"; }; "once_within_minutes": number; "run_on": "developer" | "tester" | "causer" | "person" | "computer"; "run_as": string; "computer_rule": { "labels_in"?: string[]; "labels_out"?: string[]; "ids"?: string[]; }; "computer_ids": string[]; "computer_id": string; "memory_ids": string[]; "created_by": string; "created_at": string; "updated_at": string; }; };
  "automation.changed": { "workspace_id": string; "automation_id"?: string; "actor_id"?: string; };
  "automation.event_skipped": { "workspace_id": string; "automation_id": string; "name": string; "event_id": string; "event_topic": string; };
  "automation.host_changed": { "host_id": string; "machine": string; };
  "botwebhook.created": { "botwebhook_id": string; "conversation_id": string; "workspace_id": string; "name": string; "actor_id"?: string; "changes"?: ("renamed" | "avatar" | "regenerated" | "senders")[]; "members_only"?: boolean; };
  "botwebhook.deleted": { "botwebhook_id": string; "conversation_id": string; "workspace_id": string; "name": string; "actor_id"?: string; "changes"?: ("renamed" | "avatar" | "regenerated" | "senders")[]; "members_only"?: boolean; };
  "botwebhook.restored": { "botwebhook_id": string; "conversation_id": string; "workspace_id": string; "name": string; "actor_id"?: string; "changes"?: ("renamed" | "avatar" | "regenerated" | "senders")[]; "members_only"?: boolean; };
  "botwebhook.updated": { "botwebhook_id": string; "conversation_id": string; "workspace_id": string; "name": string; "actor_id"?: string; "changes"?: ("renamed" | "avatar" | "regenerated" | "senders")[]; "members_only"?: boolean; };
  "calendar.booking_page_changed": { "user_id": string; };
  "calendar.feed_changed": { "user_id": string; "on": boolean; };
  "call_notes.changed": { "conversation_id": string; "transcript_id": string; "running": boolean; "members_only": boolean; };
  "call_notes.ready": { "conversation_id": string; "transcript_id": string; "meeting_id"?: string; "started_by": string; "started_at": string; "ended_at": string; "lines": number; "members_only": boolean; };
  "category.created": { "category": { "id": string; "project_id": string; "name": string; "position": number; "color": string; "starts_on": string; "ends_on": string; "created_at": string; "updated_at": string; }; };
  "category.deleted": { "category": { "id": string; "project_id": string; "name": string; "position": number; "color": string; "starts_on": string; "ends_on": string; "created_at": string; "updated_at": string; }; };
  "category.reordered": { "project_id": string; "category_ids": string[]; "actor_id"?: string; };
  "category.updated": { "category": { "id": string; "project_id": string; "name": string; "position": number; "color": string; "starts_on": string; "ends_on": string; "created_at": string; "updated_at": string; }; };
  "chat.bot_message.posted": { "workspace_id": string; "conversation_id": string; "message_id": string; "bot_id": string; "bot_name": string; "author_name": string; "content": string; "embeds"?: unknown[]; "posted_at": string; "members_only"?: boolean; };
  "chat.conversation.created": { "conversation": { "id": string; "workspace_id": string; "kind": string; "name"?: string; "ticket_id"?: string; "doc_id"?: string; "doc_title"?: string; "ticket_key"?: string; "ticket_title"?: string; "last_message_at"?: string; "last_message"?: string; "last_author_id"?: string; "last_author_kind"?: string; "last_author_name"?: string; "project_id"?: string; "stack_id"?: string; "parent_message_id"?: string; "created_by": string; "created_at": string; "updated_at": string; "general"?: boolean; "private": boolean; "participant_ids"?: string[]; }; "members_only"?: boolean; };
  "chat.conversation.deleted": { "conversation_id": string; "workspace_id": string; "kind": "channel" | "voice_channel"; "name": string; "actor_id"?: string; "private"?: boolean; "member_ids"?: string[]; "members_only"?: boolean; };
  "chat.conversation.members_changed": { "conversation_id": string; "workspace_id": string; "private": boolean; "added_user_ids": string[]; "removed_user_ids": string[]; "actor_id"?: string; "members_only"?: boolean; };
  "chat.conversation.read": { "user_id": string; "conversation_id": string; "members_only": boolean; };
  "chat.conversation.updated": { "conversation_id": string; "workspace_id": string; "kind": "channel" | "voice_channel"; "name": string; "previous_name": string; "actor_id"?: string; "members_only"?: boolean; };
  "chat.message.created": { "message": { "id": string; "conversation_id": string; "author_id": string; "author_kind": string; "body": string; "mentions": { "kind": string; "handle": string; }[]; "attachment_id"?: string; "edited_at"?: string; "deleted_at"?: string; "created_at": string; "updated_at": string; "reactions"?: { "emoji": string; "user_ids": string[]; }[]; "handoffs"?: { "id": string; "driver": string; "model": string; "title": string; "prompt": string; "state": string; "reply": string; "steps": { "kind": string; "call_id"?: string; "tool"?: string; "summary": string; "detail"?: string; "at": string; }[]; }[]; "via"?: string; "author_name"?: string; "author_avatar_url"?: string; "embeds"?: unknown; "ticket_id"?: string; "ticket_key"?: string; "ticket_title"?: string; "anchor"?: string; "diff_line"?: { "repo": string; "number": number; "path": string; "line": number; "side"?: "new" | "old"; "commit": string; }; "reply_to"?: string; "resolved_at"?: string; "resolved_by"?: string; "ask"?: { "target_id": string; "status": "asked" | "accepted" | "declined" | "replied" | "expired" | "failed"; "decided_at"?: string; "reply_message_id"?: string; }; }; "members_only"?: boolean; "workspace_id": string; "queue"?: boolean; "computer_id"?: string; "ask_id"?: string; };
  "chat.message.deleted": { "conversation_id": string; "message_id": string; "deleted_at": string; "members_only"?: boolean; "workspace_id": string; };
  "chat.message.reactions_changed": { "conversation_id": string; "message_id": string; "user_id": string; "emoji": string; "reacted": boolean; "members_only"?: boolean; };
  "chat.message.updated": { "message": { "id": string; "conversation_id": string; "author_id": string; "author_kind": string; "body": string; "mentions": { "kind": string; "handle": string; }[]; "attachment_id"?: string; "edited_at"?: string; "deleted_at"?: string; "created_at": string; "updated_at": string; "reactions"?: { "emoji": string; "user_ids": string[]; }[]; "handoffs"?: { "id": string; "driver": string; "model": string; "title": string; "prompt": string; "state": string; "reply": string; "steps": { "kind": string; "call_id"?: string; "tool"?: string; "summary": string; "detail"?: string; "at": string; }[]; }[]; "via"?: string; "author_name"?: string; "author_avatar_url"?: string; "embeds"?: unknown; "ticket_id"?: string; "ticket_key"?: string; "ticket_title"?: string; "anchor"?: string; "diff_line"?: { "repo": string; "number": number; "path": string; "line": number; "side"?: "new" | "old"; "commit": string; }; "reply_to"?: string; "resolved_at"?: string; "resolved_by"?: string; "ask"?: { "target_id": string; "status": "asked" | "accepted" | "declined" | "replied" | "expired" | "failed"; "decided_at"?: string; "reply_message_id"?: string; }; }; "members_only"?: boolean; "mentioned_handles"?: string[]; };
  "chat.scheduled_message.changed": { "id": string; "conversation_id": string; "workspace_id": string; "user_id": string; "removed"?: boolean; "members_only": boolean; };
  "computer.facts_changed": { "computer_id": string; "user_id": string; "facts_at": string; "members_only": boolean; };
  "computer.grant_changed": { "computer_id": string; "owner_id": string; "user_id": string; "permissions": string[]; "actor_id"?: string; "members_only": boolean; };
  "computer.harness_switched": { "computer_id": string; "user_id": string; "from_kind": string; "to_kind": string; "harness_version": string; "members_only": boolean; };
  "computer.move_requested": { "computer_id": string; "user_id": string; "members_only": boolean; };
  "computer.pair_failed": { "computer_id": string; "user_id": string; "members_only": boolean; };
  "computer.paired": { "computer_id": string; "user_id": string; "server_url": string; "harness_version"?: string; "token_expires_at": string; "members_only": boolean; };
  "computer.placement_changed": { "user_id": string; "members_only": boolean; };
  "computer.presence_changed": { "computer_id": string; "user_id": string; "state": string; "members_only": boolean; };
  "computer.removed": { "computer_id": string; "user_id": string; "members_only": boolean; };
  "computer.sessions_changed": { "computer_id": string; "user_id": string; "shown"?: boolean; "members_only": boolean; };
  "computer.setup_confirmed": { "computer_id": string; "user_id": string; "provider"?: string; "confirmed_at"?: string; "skills"?: string[]; "members_only": boolean; };
  "computer.setup_finished": { "computer_id": string; "user_id": string; "run_id": string; "confirmed": boolean; "providers": ({ "provider": string; "state": "running" | "confirmed" | "failed"; "status": string; })[]; "members_only": boolean; };
  "computer.setup_turn_activity": { "computer_id": string; "user_id": string; "run_id": string; "turn_id": string; "provider": string; "status": string; "call_id"?: string; "kind"?: "tool_call" | "tool_result" | "text" | "question" | "other" | "note" | "user_message" | "reasoning"; "tool"?: string; "text"?: string; "at": string; "members_only": boolean; };
  "computer.setup_turn_changed": { "computer_id": string; "user_id": string; "run_id": string; "turn_id": string; "provider": string; "provider_name": string; "model"?: string; "state": "running" | "confirmed" | "failed"; "status": string; "started_at": string; "ended_at"?: string; "members_only": boolean; };
  "computer.setup_unconfirmed": { "computer_id": string; "user_id": string; "provider"?: string; "confirmed_at"?: string; "skills"?: string[]; "members_only": boolean; };
  "computer.shell_job_changed": { "job_id": string; "computer_id": string; "owner_id": string; "user_id": string; "status": string; "members_only": boolean; };
  "computer.team_sessions_changed": { "project_ids": string[]; "ticket_project_id"?: string; "members_only": boolean; };
  "computer.tunnel_created": { "computer_id": string; "user_id": string; "tunnel_id": string; "hostname": string; "members_only": boolean; };
  "computer.tunnel_removed": { "computer_id": string; "user_id": string; "tunnel_id": string; "hostname": string; "members_only": boolean; };
  "computer.tunnel_status_changed": { "computer_id": string; "user_id": string; "tunnel": string; "harness_reachable": boolean; "harness_version"?: string; "members_only": boolean; };
  "connector.changed": { "connector_id": string; };
  "deploy.build_completed": { "id": string; "status": string; "artifacts"?: string[]; "error"?: string; };
  "deploy.build_progress": { "id": string; "step": number; "total": number; "log"?: string; };
  "deploy.build_started": { "id": string; "total": number; "log"?: string; };
  "deploy.cancel_requested": { "id": string; };
  "deploy.deploy_progress": { "id": string; "phase": string; "log"?: string; };
  "deploy.log": { "id": string; "phase": "checkout" | "build" | "deploy"; "log": string; "ts": number; };
  "deploy.requested": { "id": string; "kind": "build" | "deploy"; "service"?: string; "target"?: string; "image"?: string; "env"?: Record<string, string>; "strategy"?: string; "repo"?: string; "ref"?: string; "compose_path"?: string; "compose_file"?: string; "new_volumes"?: string[]; "stack_id"?: string; "keep_images"?: string[]; "reuse_image"?: string; "build_on"?: string; "network"?: string; "ports"?: string[]; "mounts"?: string[]; "command"?: string[]; "dockerfile"?: string; "railpack"?: { "language"?: string; "build_command"?: string; "start_command"?: string; "port": number; "variables"?: string[]; }; "stack_slug"?: string; "stack_root"?: string; "gateway_container"?: string; "join_networks"?: string[]; "swap_services"?: string[]; "own_containers"?: string[]; "triggered_by"?: string; "requested_at"?: string; "secret_managers"?: string[]; };
  "deploy.retried": { "id": string; "retry_of": string; "stack_id": string; "ref"?: string; "image"?: string; };
  "deploy.status_changed": { "id": string; "status": "pending" | "running" | "healthy" | "failed"; "error"?: string; "address"?: string; "commit"?: string; "built_with"?: string; "services"?: { "name": string; "container_name": string; "image"?: string; "status": string; "networks"?: { "name": string; "address"?: string; "gateway_container"?: string; "join_networks"?: string[]; }[]; "ports"?: string[]; "healthcheck"?: boolean; "done"?: boolean; }[]; "services_partial"?: boolean; "old_serves"?: boolean; };
  "deploy.updated": { "id": string; "status": "pending" | "running" | "healthy" | "failed"; "stack_id": string; "created_at"?: string; };
  "dns.exposure_changed": { "exposure_id": string; "gateway_id": string; "hostname"?: string; "service"?: string; "port"?: number; "action": "created" | "deleted"; };
  "dns.gateway_changed": { "gateway_id": string; "kind"?: string; "docker_network"?: string; "action": "created" | "updated" | "deleted"; };
  "dns.record_changed": { "zone_id": string; "zone"?: string; "record_id"?: string; "action": "created" | "updated" | "deleted"; "type"?: string; "name"?: string; "service"?: string; };
  "dns.trial_changed": { "trial_id": string; "gateway_id"?: string; "exposure_id"?: string; "label"?: string; "deadline": string; "action": "pending" | "reverting" | "confirmed" | "reverted" | "failed"; };
  "dns.trial_settings_changed": { "enabled": boolean; "window_seconds": number; "actor_id"?: string; };
  "dns.tunnel_changed": { "tunnel_id": string; "name"?: string; "action": "created" | "routed" | "rotated" | "deleted"; "hostname"?: string; "service"?: string; };
  "doc.change_accepted": { "doc": { "id": string; "project_id": string; "title": string; }; "change_request_id": string; "state": string; "proposed_by": string; "actor_id"?: string; };
  "doc.change_declined": { "doc": { "id": string; "project_id": string; "title": string; }; "change_request_id": string; "state": string; "proposed_by": string; "actor_id"?: string; };
  "doc.change_proposed": { "doc": { "id": string; "project_id": string; "title": string; }; "change_request_id": string; "state": string; "proposed_by": string; "actor_id"?: string; };
  "doc.clarification.answer_cleared": { "doc": { "id": string; "project_id": string; "title": string; }; "round": number; "question_id": string; "question": string; "author_id": string; "at": string; };
  "doc.clarification.answer_saved": { "doc": { "id": string; "project_id": string; "title": string; }; "round": number; "question_id": string; "question": string; "author_id": string; "at": string; };
  "doc.clarification.anything_else_saved": { "doc": { "id": string; "project_id": string; "title": string; }; "round": number; "started_by": string; "actor_id"?: string; "removed"?: boolean; };
  "doc.clarification.closed": { "doc": { "id": string; "project_id": string; "title": string; }; "round": number; "started_by": string; "actor_id"?: string; "removed"?: boolean; };
  "doc.clarification.round_answered": { "doc": { "id": string; "project_id": string; "title": string; }; "round": number; "started_by": string; "actor_id"?: string; "removed"?: boolean; };
  "doc.clarification.round_ended": { "doc": { "id": string; "project_id": string; "title": string; }; "round": number; "started_by": string; "actor_id"?: string; "removed"?: boolean; };
  "doc.clarification.round_posted": { "doc": { "id": string; "project_id": string; "title": string; }; "round": number; "started_by": string; "actor_id"?: string; "removed"?: boolean; "question_count": number; "no_gaps": boolean; };
  "doc.clarification.round_started": { "doc": { "id": string; "project_id": string; "title": string; }; "round": number; "started_by": string; "actor_id"?: string; "removed"?: boolean; };
  "doc.created": { "doc": { "id": string; "title": string; "body": string; "project_id": string; "folder_id": string; "version": number; "archived": boolean; "locked": boolean; "created_by": string; "created_at": string; "updated_at": string; }; "actor_id"?: string; "mentioned_user_ids"?: string[]; };
  "doc.deleted": { "id": string; "title": string; "project_id": string; };
  "doc.folder.created": { "folder": { "id": string; "project_id": string; "parent_id": string; "name": string; "is_default": boolean; "review_required": boolean; "created_at": string; "updated_at": string; "public"?: { "site": string; "url": string; "indexable": boolean; "published_by": string; "published_at": string; }; }; "actor_id"?: string; };
  "doc.folder.deleted": { "folder": { "id": string; "project_id": string; "parent_id": string; "name": string; "is_default": boolean; "review_required": boolean; "created_at": string; "updated_at": string; "public"?: { "site": string; "url": string; "indexable": boolean; "published_by": string; "published_at": string; }; }; "moved_to_folder_id": string; "actor_id"?: string; };
  "doc.folder.updated": { "folder": { "id": string; "project_id": string; "parent_id": string; "name": string; "is_default": boolean; "review_required": boolean; "created_at": string; "updated_at": string; "public"?: { "site": string; "url": string; "indexable": boolean; "published_by": string; "published_at": string; }; }; "previous_name": string; "previous_parent_id": string; "actor_id"?: string; };
  "doc.mirror.changed": { "project_id": string; };
  "doc.mirror.push_failed": { "project_id": string; "repository": string; "path": string; "error": string; "updated_by": string; };
  "doc.moved": { "doc": { "id": string; "title": string; "body": string; "project_id": string; "folder_id": string; "version": number; "archived": boolean; "locked": boolean; "created_by": string; "created_at": string; "updated_at": string; }; "from_folder_id": string; "actor_id"?: string; };
  "doc.restored": { "doc": { "id": string; "title": string; "body": string; "project_id": string; "folder_id": string; "version": number; "archived": boolean; "locked": boolean; "created_by": string; "created_at": string; "updated_at": string; }; "folder_gone": boolean; "actor_id"?: string; };
  "doc.settled": { "doc": { "id": string; "project_id": string; "title": string; }; "first": boolean; "actor_id": string; };
  "doc.share_link.created": { "link": { "id": string; "doc_id": string; "created_by": string; "created_at": string; "expires_at": string; "last_used_on": string; }; "project_id": string; "actor_id"?: string; };
  "doc.share_link.revoked": { "link": { "id": string; "doc_id": string; }; "project_id": string; "actor_id": string; };
  "doc.trashed": { "id": string; "project_id": string; "actor_id"?: string; "purge_at": string; };
  "doc.updated": { "doc": { "id": string; "title": string; "body": string; "project_id": string; "folder_id": string; "version": number; "archived": boolean; "locked": boolean; "created_by": string; "created_at": string; "updated_at": string; }; "actor_id"?: string; "mentioned_user_ids"?: string[]; "lock_changed"?: boolean; };
  "doc.watchers.changed": { "doc": { "id": string; "project_id": string; "title": string; }; "user_id": string; "watching": boolean; };
  "due_date.reminder_due": { "ticket_id": string; "project_id": string; "workspace_id": string; "key": string; "title": string; "due_on": string; "user_ids": string[]; };
  "error.group_created": { "group_id": string; "stack_id": string; "project_id"?: string; "title": string; "status": "open" | "resolved" | "archived"; "count": number; "ticket_id"?: string; "actor_id"?: string; "deploy_id"?: string; "commit"?: string; };
  "error.group_updated": { "group_id": string; "stack_id": string; "project_id"?: string; "title": string; "status": "open" | "resolved" | "archived"; "count": number; "ticket_id"?: string; "actor_id"?: string; "deploy_id"?: string; "commit"?: string; };
  "error.regressed": { "group_id": string; "stack_id": string; "project_id"?: string; "title": string; "status": "open" | "resolved" | "archived"; "count": number; "ticket_id"?: string; "actor_id"?: string; "deploy_id"?: string; "commit"?: string; };
  "error.tracking_changed": { "stack_id": string; "project_id"?: string; "enabled": boolean; };
  "export.completed": { "user_id": string; "workspace_id": string; "export": { "id": string; "workspace_id": string; "project_id": string; "state": "queued" | "completed" | "failed" | "expired"; "created_by": string; "counts": { "tickets": number; "comments": number; "docs": number; "files": number; }; "size": number; "error"?: string; "created_at": string; "updated_at": string; "expires_at"?: string; "download_url"?: string; }; };
  "export.failed": { "user_id": string; "workspace_id": string; "export": { "id": string; "workspace_id": string; "project_id": string; "state": "queued" | "completed" | "failed" | "expired"; "created_by": string; "counts": { "tickets": number; "comments": number; "docs": number; "files": number; }; "size": number; "error"?: string; "created_at": string; "updated_at": string; "expires_at"?: string; "download_url"?: string; }; };
  "git.branch_deleted": { "owner": string; "repo": string; "branch": string; };
  "git.check_run": { "owner": string; "repo": string; "run": { "id": number; "name": string; "head_sha": string; "status": string; "conclusion"?: string; "html_url"?: string; }; "pr_numbers": number[]; };
  "git.issue": { "owner": string; "repo": string; "action": "opened" | "edited" | "closed" | "reopened" | "labeled" | "unlabeled" | "assigned" | "unassigned" | "deleted" | "transferred"; "issue": { "id": number; "number": number; "title": string; "body": string; "state": "open" | "closed"; "state_reason": string; "labels": string[]; "assignees": string[]; "author": string; "html_url": string; "updated_at": string; "comments": number; }; "sender": { "login": string; "type": string; }; };
  "git.issue_comment": { "owner": string; "repo": string; "issue_number": number; "action": "created" | "edited" | "deleted"; "comment": { "id": number; "body": string; "author": string; "author_avatar_url": string; "html_url": string; "created_at": string; "updated_at": string; }; "sender": { "login": string; "type": string; }; };
  "git.pr_closed": { "owner": string; "repo": string; "pr": { "number": number; "title": string; "body": string; "state": string; "merged": boolean; "head_sha": string; "base_branch": string; "author": string; "linked_ticket_ids": string[]; "head_branch"?: string; "updated_at"?: string; }; };
  "git.pr_comment": { "owner": string; "repo": string; "pr": { "number": number; }; "comment": { "body": string; "author": string; }; };
  "git.pr_merged": { "owner": string; "repo": string; "pr": { "number": number; "title": string; "body": string; "state": string; "merged": boolean; "head_sha": string; "base_branch": string; "author": string; "linked_ticket_ids": string[]; "head_branch"?: string; "updated_at"?: string; }; };
  "git.pr_opened": { "owner": string; "repo": string; "pr": { "number": number; "title": string; "body": string; "state": string; "merged": boolean; "head_sha": string; "base_branch": string; "author": string; "linked_ticket_ids": string[]; "head_branch"?: string; "updated_at"?: string; }; };
  "git.pr_review_submitted": { "owner": string; "repo": string; "pr": { "number": number; "state": string; "reviewer": string; "review_id"?: number; "body"?: string; "commit_id"?: string; "bot"?: boolean; "author_association"?: string; "fork"?: boolean; }; };
  "git.pr_synchronized": { "owner": string; "repo": string; "pr": { "number": number; "title": string; "body": string; "state": string; "merged": boolean; "head_sha": string; "base_branch": string; "author": string; "linked_ticket_ids": string[]; "head_branch"?: string; "updated_at"?: string; }; "before"?: string; };
  "git.provider_event": { "provider": string; "event_type": string; "delivery_id": string; "action"?: string; "repository"?: { "id": number; "name": string; "full_name": string; "owner": string; "html_url": string; "default_branch": string; }; "payload": Record<string, unknown>; "received_at": string; };
  "git.push": { "owner": string; "repo": string; "branch": string; "sha": string; "pusher"?: string; "before"?: string; "default_branch"?: string; };
  "git_host.changed": { "id": string; "workspace_id": string; "host": string; "removed"?: boolean; };
  "github_link.changed": { "user_id": string; "state": "connected" | "reconnect" | "none"; };
  "identity.linked": { "user_id": string; "provider": string; "login": string; };
  "identity.unlinked": { "user_id": string; "provider": string; "login": string; };
  "import.progress": { "user_id": string; "import": { "id": string; "workspace_id": string; "project_id": string; "source": string; "from": string; "state": "scanning" | "ready" | "importing" | "completed" | "failed" | "cancelled"; "created_by": string; "total": number; "done": number; "failed": number; "report": { "tickets": number; "comments": number; "docs": number; "channels"?: number; "messages"?: number; "authors"?: number; "archived": number; "people": { "login"?: string; "email"?: string; "username"?: string; "name": string; "member": string; }[]; "statuses": ({ "name": string; "kind": "backlog" | "progress" | "review" | "testing" | "done"; "column": string; "new": boolean; })[]; "skipped": number; "relations_skipped": number; "files_copied": number; "files_linked": number; "unsupported": number; "shortened"?: number; "failures": { "kind": string; "source_id": string; "title"?: string; "error": string; }[]; "error"?: string; "cursor"?: string; "waiting_children"?: Record<string, string[]>; }; "created_at": string; "updated_at": string; }; };
  "instance.audit_settings_changed": { "retention_days": number; "stream_url": string; "stream_enabled": boolean; "removed": boolean; "changed_by": string; "changed_at": string; };
  "instance.backup_completed": { "id": string; "name": string; "status": "running" | "completed" | "failed"; "origin": "schedule" | "manual"; "size_bytes": number; "error": string; "started_by": string; "started_at": string; };
  "instance.backup_failed": { "id": string; "name": string; "status": "running" | "completed" | "failed"; "origin": "schedule" | "manual"; "size_bytes": number; "error": string; "started_by": string; "started_at": string; };
  "instance.backup_proposal_changed": { "proposal_id": string; "state": "waiting" | "approved" | "dismissed"; "proposed_by": string; "token_id": string; "token_name": string; "proposed_at": string; "changed_by": string; "changed_at": string; };
  "instance.backup_settings_changed": { "enabled": boolean; "bucket": string; "keep": number; "removed": boolean; "changed_by": string; "changed_at": string; };
  "instance.backup_started": { "id": string; "name": string; "status": "running" | "completed" | "failed"; "origin": "schedule" | "manual"; "size_bytes": number; "error": string; "started_by": string; "started_at": string; };
  "instance.branding_changed": { "cleared": boolean; "changed_by": string; "changed_at": string; };
  "instance.checks_paused": { "paused_since": string; "hostnames": number; "unreachable": number; };
  "instance.checks_resumed": { "paused_since": string; "hostnames": number; "unreachable": number; };
  "instance.failed_events_changed": { "change": "replayed" | "deleted"; "count": number; "topics": string[]; "actor_id"?: string; };
  "instance.image_scans_changed": { "enabled": boolean; "changed_by": string; };
  "instance.license_auto_refresh_changed": { "enabled": boolean; "changed_by": string; "changed_at": string; };
  "instance.license_changed": { "licensee": string; "features": string[]; "expires_at"?: string; "removed": boolean; "changed_by": string; "changed_at": string; };
  "instance.play_traces_changed": { "enabled": boolean; "changed_by": string; };
  "instance.private_targets_changed": { "enabled": boolean; };
  "instance.restore_changed": { "name": string; "state": "preparing" | "applied" | "failed"; "error": string; "kept_as": string; "requested_by": string; "changed_at": string; };
  "instance.saml_changed": { "display_name": string; "entity_id": string; "only": boolean; "removed": boolean; "changed_by": string; "changed_at": string; };
  "instance.search_index_changed": { "state": "off" | "filling" | "ready" | "full" | "failing"; "changed_by": string; };
  "instance.settings_changed": { "setting": "address" | "github" | "google" | "discord"; };
  "instance.speech_service_changed": { "set": boolean; "changed_by": string; "changed_at": string; };
  "instance.sso_changed": { "display_name": string; "issuer_url": string; "only": boolean; "removed": boolean; "changed_by": string; "changed_at": string; };
  "instance.sso_expected_changed": { "account_id": string; "email": string; "removed": boolean; "used": boolean; "changed_by": string; "changed_at": string; };
  "instance.upgrade_changed": { "id": string; "from_version": string; "to_version": string; "status": "pending" | "started" | "completed" | "failed"; "error": string; "requested_by": string; "created_at": string; "updated_at": string; };
  "instance.upgrade_requested": { "id": string; "version": string; };
  "instance_template.updated": { "kind": "interview" | "mention_chip" | "play_instructions" | "ticket_body" | "agent_prompt" | "role" | "memory"; "key": string; "author_id": string; "updated_at": string; "reset": boolean; "deleted"?: boolean; };
  "integration.changed": { "install_id": string; "actor_id": string; };
  "integration.deliveries_retried": { "install_id": string; "actor_id": string; };
  "integration.permissions_changed": { "install_id": string; "scopes": string[]; "actor_id": string; };
  "interview_answer.cleared": { "workspace_id": string; "project_id": string; "round": number; "question": string; "author_id": string; "at": string; };
  "interview_answer.saved": { "workspace_id": string; "project_id": string; "round": number; "question": string; "author_id": string; "at": string; };
  "interview_draft.dismissed": { "workspace_id": string; "project_id": string; "draft_id": string; "question": string; "author_id": string; "at": string; };
  "interview_draft.saved": { "workspace_id": string; "project_id": string; "draft_id": string; "question": string; "author_id": string; "at": string; };
  "interview_source.added": { "workspace_id": string; "project_id": string; "source_id": string; "kind": "path" | "doc" | "memory" | "project" | "text"; "stance": "follow" | "question"; "author_id": string; "at": string; };
  "interview_source.changed": { "workspace_id": string; "project_id": string; "source_id": string; "kind": "path" | "doc" | "memory" | "project" | "text"; "stance": "follow" | "question"; "author_id": string; "at": string; };
  "interview_source.removed": { "workspace_id": string; "project_id": string; "source_id": string; "kind": "path" | "doc" | "memory" | "project" | "text"; "stance": "follow" | "question"; "author_id": string; "at": string; };
  "interview_template.updated": { "workspace_id": string; "author_id": string; "updated_at": string; };
  "invitation.created": { "invitation_id": string; "actor_id"?: string; "user_id"?: string; "workspace_id"?: string; "reason"?: string; "role_ids_added"?: string[]; };
  "invitation.deleted": { "invitation_id": string; "actor_id"?: string; "user_id"?: string; "workspace_id"?: string; "reason"?: string; "role_ids_added"?: string[]; };
  "invitation.redeemed": { "invitation_id": string; "actor_id"?: string; "user_id"?: string; "workspace_id"?: string; "reason"?: string; "role_ids_added"?: string[]; };
  "invitation.revoked": { "invitation_id": string; "actor_id"?: string; "user_id"?: string; "workspace_id"?: string; "reason"?: string; "role_ids_added"?: string[]; };
  "machine.deleted": { "machine_id": string; "name": string; "user_ids": string[]; };
  "machine.metrics_sampled": { "machine_id": string; "minute": string; "disk_used_percent": number; "memory_used_percent"?: number; };
  "machine.threshold_crossed": { "machine_id": string; "machine_name": string; "metric": "disk"; "used_percent": number; "limit_percent": number; "window_minutes": number; "started_at": string; "ended_at"?: string; };
  "machine.threshold_recovered": { "machine_id": string; "machine_name": string; "metric": "disk"; "used_percent": number; "limit_percent": number; "window_minutes": number; "started_at": string; "ended_at"?: string; };
  "machine.updated": { "machine_id": string; };
  "mail.dropped": { "project_id": string; "reason": string; };
  "mail.failed": { "message_id": string; "kind": string; "user_id"?: string; "error"?: string; };
  "mail.preference_changed": { "user_id": string; "level": "off" | "mentions" | "all"; };
  "mail.sent": { "message_id": string; "kind": string; "user_id"?: string; "error"?: string; };
  "mail.settings_changed": { "actor_id": string; };
  "meeting.call_notes_saved": { "meeting": { "id": string; "workspace_id": string; "organiser_id": string; "title": string; "starts_at": string; "ends_at": string; "timezone": string; "repeats": "none" | "daily" | "weekly" | "monthly"; "repeat_until"?: string; "series_id"?: string; "voice_channel_id"?: string; "link"?: string; "cancelled_at"?: string; }; "actor_id": string; "user_ids": string[]; "cleared"?: boolean; };
  "meeting.cancelled": { "meeting": { "id": string; "workspace_id": string; "organiser_id": string; "title": string; "starts_at": string; "ends_at": string; "timezone": string; "repeats": "none" | "daily" | "weekly" | "monthly"; "repeat_until"?: string; "series_id"?: string; "voice_channel_id"?: string; "link"?: string; "cancelled_at"?: string; }; "actor_id": string; "user_ids": string[]; "invited_ids": string[]; "uninvited_ids"?: string[]; "moved"?: { "starts_at": string; "ends_at": string; "was_starts_at": string; "was_ends_at": string; "new_timezone"?: boolean; }; "booked_by"?: string; "same_call"?: boolean; };
  "meeting.created": { "meeting": { "id": string; "workspace_id": string; "organiser_id": string; "title": string; "starts_at": string; "ends_at": string; "timezone": string; "repeats": "none" | "daily" | "weekly" | "monthly"; "repeat_until"?: string; "series_id"?: string; "voice_channel_id"?: string; "link"?: string; "cancelled_at"?: string; }; "actor_id": string; "user_ids": string[]; "invited_ids": string[]; "uninvited_ids"?: string[]; "moved"?: { "starts_at": string; "ends_at": string; "was_starts_at": string; "was_ends_at": string; "new_timezone"?: boolean; }; "booked_by"?: string; "same_call"?: boolean; };
  "meeting.reminder_due": { "meeting": { "id": string; "workspace_id": string; "organiser_id": string; "title": string; "starts_at": string; "ends_at": string; "timezone": string; "repeats": "none" | "daily" | "weekly" | "monthly"; "repeat_until"?: string; "series_id"?: string; "voice_channel_id"?: string; "link"?: string; "cancelled_at"?: string; }; "occurrence_starts_at": string; "user_ids": string[]; };
  "meeting.replied": { "meeting_id": string; "workspace_id": string; "actor_id": string; "reply": "accepted" | "declined"; "user_ids": string[]; };
  "meeting.restored": { "meeting": { "id": string; "workspace_id": string; "organiser_id": string; "title": string; "starts_at": string; "ends_at": string; "timezone": string; "repeats": "none" | "daily" | "weekly" | "monthly"; "repeat_until"?: string; "series_id"?: string; "voice_channel_id"?: string; "link"?: string; "cancelled_at"?: string; }; "actor_id": string; "user_ids": string[]; "invited_ids": string[]; "uninvited_ids"?: string[]; "moved"?: { "starts_at": string; "ends_at": string; "was_starts_at": string; "was_ends_at": string; "new_timezone"?: boolean; }; "booked_by"?: string; "same_call"?: boolean; };
  "meeting.updated": { "meeting": { "id": string; "workspace_id": string; "organiser_id": string; "title": string; "starts_at": string; "ends_at": string; "timezone": string; "repeats": "none" | "daily" | "weekly" | "monthly"; "repeat_until"?: string; "series_id"?: string; "voice_channel_id"?: string; "link"?: string; "cancelled_at"?: string; }; "actor_id": string; "user_ids": string[]; "invited_ids": string[]; "uninvited_ids"?: string[]; "moved"?: { "starts_at": string; "ends_at": string; "was_starts_at": string; "was_ends_at": string; "new_timezone"?: boolean; }; "booked_by"?: string; "same_call"?: boolean; };
  "memory.created": { "memory": { "id": string; "workspace_id": string; "project_id": string; "kind"?: string; "title": string; "when_to_use": string; "always_included": boolean; "footer": boolean; "version": number; "updated_at": string; }; "author_id": string; };
  "memory.deleted": { "id": string; "workspace_id": string; "project_id": string; "title": string; "author_id": string; };
  "memory.proposed": { "proposal_id": string; "workspace_id": string; "project_id": string; "ticket_id": string; "title": string; "memory_id"?: string; "author_id": string; "author_via"?: string; "at": string; };
  "memory.published": { "memory": { "id": string; "workspace_id": string; "project_id": string; "kind"?: string; "title": string; "when_to_use": string; "always_included": boolean; "footer": boolean; "version": number; "updated_at": string; }; "author_id": string; };
  "memory.review_changed": { "workspace_id": string; "project_id": string; "review_required": boolean; "author_id": string; };
  "memory.updated": { "memory": { "id": string; "workspace_id": string; "project_id": string; "kind"?: string; "title": string; "when_to_use": string; "always_included": boolean; "footer": boolean; "version": number; "updated_at": string; }; "author_id": string; "author_via"?: string; };
  "memory_proposal.accepted": { "proposal_id": string; "workspace_id": string; "project_id": string; "ticket_id": string; "title": string; "memory_id"?: string; "author_id": string; "author_via"?: string; "at": string; };
  "memory_proposal.dismissed": { "proposal_id": string; "workspace_id": string; "project_id": string; "ticket_id": string; "title": string; "memory_id"?: string; "author_id": string; "author_via"?: string; "at": string; };
  "new_service.changed": { "id": string; "project_id": string; "user_id": string; "action": "started" | "moved" | "failed" | "finished" | "dismissed"; "done": number; "steps": number; };
  "notification.created": { "user_ids": string[]; "workspace_id": string; "project_id"?: string; };
  "notification.destination_changed": { "id": string; "workspace_id": string; "removed"?: boolean; "owner_closed"?: boolean; };
  "notification.push_requested": { "notifications": { "id": string; "user_id": string; "workspace_id"?: string; "page"?: boolean; }[]; };
  "notification.read_changed": { "user_id": string; "members_only": boolean; };
  "notification.shipped_digest_changed": { "user_id": string; "on": boolean; };
  "passkey.added": { "user_id": string; "passkey_id": string; "name": string; };
  "passkey.removed": { "user_id": string; "passkey_id": string; "name": string; };
  "passkey.renamed": { "user_id": string; "passkey_id": string; "name": string; };
  "personal_access_token.minted": { "token_id": string; "user_id": string; "name": string; "computer_id"?: string; "toolset"?: "full" | "read_only" | "tickets_docs"; "writes_memories"?: boolean; };
  "personal_access_token.revoked": { "token_id": string; "user_id": string; "name": string; "computer_id"?: string; "toolset"?: "full" | "read_only" | "tickets_docs"; "writes_memories"?: boolean; };
  "personal_access_token.updated": { "token_id": string; "user_id": string; "name": string; "computer_id"?: string; "toolset"?: "full" | "read_only" | "tickets_docs"; "writes_memories"?: boolean; };
  "pipeline.changed": { "id": string; "workspace_id": string; "deleted"?: boolean; };
  "pipeline.gate_waiting": { "run_id": string; "ticket_id": string; "project_id": string; "workspace_id": string; "name": string; "step_name": string; "ticket": string; "by"?: string; "user_ids": string[]; };
  "pipeline.run_updated": { "run_id": string; "ticket_id": string; "workspace_id": string; "name": string; "step": number; "state": "running" | "waiting" | "stopped" | "done" | "cancelled"; };
  "pipeline.sent_back": { "run_id": string; "ticket_id": string; "project_id": string; "workspace_id": string; "name": string; "step_name": string; "ticket": string; "by"?: string; "user_ids": string[]; };
  "play.attempts_changed": { "attempts_id": string; "ticket_id": string; "project_id": string; "workspace_id": string; "kept_trail_id": string; };
  "play.case_changed": { "case_id": string; "play_id": string; "project_id": string; "workspace_id": string; };
  "play.created": { "play": { "id": string; "workspace_id": string; "label": string; "type": string; "description": string; "instructions": string; "enabled": boolean; "show_when_stage": null | string; "excluded_project_ids": string[]; "repository": "app" | "tests"; "needs": string[]; "toolset": "full" | "read_only" | "tickets_docs"; "writes_memories": boolean; "inputs": ({ "name": string; "type": "text" | "number" | "choice" | "boolean"; "required"?: boolean; "default"?: string; "options"?: string[]; })[]; "model"?: { "provider"?: string; "model"?: string; "options"?: { "id": string; "value": unknown; }[]; }; "builtin_key": string; "created_by": string; "created_at": string; "updated_at": string; }; };
  "play.deleted": { "id": string; "label": string; "workspace_id": string; };
  "play.goal_updated": { "goal_id": string; "project_id": string; "workspace_id": string; };
  "play.mcp_servers_changed": { "workspace_id": string; "server_id"?: string; "play_id"?: string; };
  "play.queue_resumed": { "workspace_id": string; "project_id": string; "target_type": "ticket" | "doc" | "stack"; "target_id": string; "resumed_by": string; "resumed_at": string; };
  "play.queue_updated": { "id": string; "workspace_id": string; "project_id": string; "target_type": "ticket" | "doc" | "stack"; "target_id": string; "play_id": string; "play_label": string; "auto_play_id": string; "automation_id": string; "person_id": string; "run_on": "developer" | "tester" | "causer" | "person" | "computer"; "moment": "ticket.unblocked" | "ticket.entered_stage" | "ticket.created" | "ticket.developer_set" | "ticket.tester_set" | "ticket.test_failed" | "ticket.ci_failed" | "ticket.changes_requested" | "doc.created" | "doc.changed" | "stack.service_crashed" | "stack.service_recovered" | "stack.error_rate_crossed" | "stack.deploy_failed" | "schedule" | "automation" | "ticket.assigned"; "priority": "high" | "normal" | "low"; "status": "queued" | "dispatching" | "started" | "skipped" | "didnt_run" | "cancelled"; "reason": string; "trail_id": string; "via": "web" | "mcp" | "automation" | "mention"; "queued_at": string; "decided_at": null | string; "not_before": string; "computer_ids": string[]; "computer_id": string; "service": string; "outage_id": string; "deploy_id": string; "waiting_on"?: ({ "computer_id": string; "name": string; "why": "offline" | "expired_token" | "setup_required" | "no_model" | "no_checkout" | "ambiguous_checkout" | "no_chat_folder" | "full" | "clone_failed"; "text": string; })[]; "sweep_id": string; "sweep_position": number; "start_by": null | string; "repository": string; "pull_request": number; "head_sha": string; };
  "play.queued": { "id": string; "workspace_id": string; "project_id": string; "target_type": "ticket" | "doc" | "stack"; "target_id": string; "play_id": string; "play_label": string; "auto_play_id": string; "automation_id": string; "person_id": string; "run_on": "developer" | "tester" | "causer" | "person" | "computer"; "moment": "ticket.unblocked" | "ticket.entered_stage" | "ticket.created" | "ticket.developer_set" | "ticket.tester_set" | "ticket.test_failed" | "ticket.ci_failed" | "ticket.changes_requested" | "doc.created" | "doc.changed" | "stack.service_crashed" | "stack.service_recovered" | "stack.error_rate_crossed" | "stack.deploy_failed" | "schedule" | "automation" | "ticket.assigned"; "priority": "high" | "normal" | "low"; "status": "queued" | "dispatching" | "started" | "skipped" | "didnt_run" | "cancelled"; "reason": string; "trail_id": string; "via": "web" | "mcp" | "automation" | "mention"; "queued_at": string; "decided_at": null | string; "not_before": string; "computer_ids": string[]; "computer_id": string; "service": string; "outage_id": string; "deploy_id": string; "waiting_on"?: ({ "computer_id": string; "name": string; "why": "offline" | "expired_token" | "setup_required" | "no_model" | "no_checkout" | "ambiguous_checkout" | "no_chat_folder" | "full" | "clone_failed"; "text": string; })[]; "sweep_id": string; "sweep_position": number; "start_by": null | string; "repository": string; "pull_request": number; "head_sha": string; };
  "play.rules_changed": { "workspace_id": string; "project_id": string; "rule_id": string; "action": "added" | "removed"; "actor_id": string; };
  "play.run_finished": { "trail_id": string; "play_id": string; "play_label": string; "target_type": "ticket" | "doc" | "interview" | "stack"; "target_id": string; "target_title": string; "starter_id": string; "via": "web" | "mcp" | "automation" | "mention"; "workspace_id"?: string; "outcome": "done" | "failed" | "interrupted"; "last_error"?: string; "reply_message_id"?: string; "stalled"?: boolean; "usage"?: { "input_tokens": number; "output_tokens": number; "cached_input_tokens"?: number; }; };
  "play.run_resumed": { "trail_id": string; "play_id": string; "play_label": string; "target_type": "ticket" | "doc" | "interview" | "stack"; "target_id": string; "target_title": string; "starter_id": string; "via": "web" | "mcp" | "automation" | "mention"; "workspace_id"?: string; "was": "failed" | "interrupted"; };
  "play.run_started": { "trail_id": string; "play_id": string; "play_label": string; "target_type": "ticket" | "doc" | "interview" | "stack"; "target_id": string; "target_title": string; "starter_id": string; "via": "web" | "mcp" | "automation" | "mention"; "workspace_id"?: string; "harness_session_id": string; "inputs"?: Record<string, string>; };
  "play.run_steered": { "trail_id": string; "play_id": string; "play_label": string; "target_type": "ticket" | "doc" | "interview" | "stack"; "target_id": string; "target_title": string; "starter_id": string; "via": "web" | "mcp" | "automation" | "mention"; "workspace_id"?: string; "steerer_id": string; "teammate": boolean; };
  "play.run_waiting": { "trail_id": string; "play_id": string; "play_label": string; "target_type": "ticket" | "doc" | "interview" | "stack"; "target_id": string; "target_title": string; "starter_id": string; "via": "web" | "mcp" | "automation" | "mention"; "workspace_id"?: string; "reminder"?: boolean; "waits_for"?: string; };
  "play.updated": { "play": { "id": string; "workspace_id": string; "label": string; "type": string; "description": string; "instructions": string; "enabled": boolean; "show_when_stage": null | string; "excluded_project_ids": string[]; "repository": "app" | "tests"; "needs": string[]; "toolset": "full" | "read_only" | "tickets_docs"; "writes_memories": boolean; "inputs": ({ "name": string; "type": "text" | "number" | "choice" | "boolean"; "required"?: boolean; "default"?: string; "options"?: string[]; })[]; "model"?: { "provider"?: string; "model"?: string; "options"?: { "id": string; "value": unknown; }[]; }; "builtin_key": string; "created_by": string; "created_at": string; "updated_at": string; }; };
  "project.ci_reports_changed": { "project_id": string; "enabled": boolean; };
  "project.created": { "project_id": string; "workspace_id": string; "name": string; "prefix": string; "icon": string; "actor_id"?: string; };
  "project.deleted": { "project_id"?: string; "workspace_id": string; "actor_id"?: string; };
  "project.issue_sync_changed": { "project_id": string; };
  "project.mail_address_changed": { "project_id": string; "on": boolean; "actor_id": string; };
  "project.reordered": { "workspace_id": string; "actor_id"?: string; };
  "project.setup_changed": { "project_id": string; "workspace_id": string; "setup": { "stack_id"?: string; "env_keys"?: string[]; "finished": boolean; "steps": Record<string, string>; }; };
  "project.updated": { "project_id": string; "workspace_id": string; "name": string; "icon": string; "prefix": string; "updated_at": string; "actor_id"?: string; "repositories"?: boolean; };
  "release.created": { "release": { "id": string; "project_id": string; "name": string; "date": string; "state": "planned" | "shipped"; "notes_doc_id": string; "archived": boolean; "created_by": string; "created_at": string; "updated_at": string; }; "ticket_id"?: string; "actor_id"?: string; };
  "release.deleted": { "release": { "id": string; "project_id": string; "name": string; "date": string; "state": "planned" | "shipped"; "notes_doc_id": string; "archived": boolean; "created_by": string; "created_at": string; "updated_at": string; }; "ticket_id"?: string; "actor_id"?: string; };
  "release.shipped": { "release": { "id": string; "project_id": string; "name": string; "date": string; "state": "planned" | "shipped"; "notes_doc_id": string; "archived": boolean; "created_by": string; "created_at": string; "updated_at": string; }; "ticket_id"?: string; "actor_id"?: string; };
  "release.updated": { "release": { "id": string; "project_id": string; "name": string; "date": string; "state": "planned" | "shipped"; "notes_doc_id": string; "archived": boolean; "created_by": string; "created_at": string; "updated_at": string; }; "ticket_id"?: string; "actor_id"?: string; };
  "repository.installation.assigned": { "account_id": number; "account_login": string; "workspace_id": string; "actor_id"?: string; "uninstalled"?: boolean; };
  "repository.installation.unassigned": { "account_id": number; "account_login": string; "workspace_id": string; "actor_id"?: string; "uninstalled"?: boolean; };
  "review.checks_changed": { "id": string; "repo": string; "pr_number": number; "checks": "none" | "pending" | "passing" | "failing"; "head_sha": string; };
  "review.status_changed": { "id": string; "repo": string; "pr_number": number; "status": string; "reviewer"?: string; };
  "role.updated": { "role_id": string; "workspace_id": string; "actor_id"?: string; "description": string; "welcome_steps_added": string[]; "show_locked_actions": boolean; };
  "runner.connected": { "runner_id": string; "name"?: string; "enrolled_by"?: string; "machine_id"?: string; "managers": ({ "manager": string; "state": "ready" | "token rejected" | "unreachable"; })[]; };
  "runner.disconnected": { "runner_id": string; "reason"?: string; "enrolled_by"?: string; "machine_id"?: string; };
  "runner.enrollments_changed": { "user_id": string; "machine"?: string; "computer_id"?: string; };
  "runner.facts_reported": { "runner_id": string; "computer_id": string; "user_id": string; "facts": { "hostname"?: string; "os"?: string; "arch"?: string; "runner_version"?: string; "t3": { "state": "answering" | "not_running" | "missing" | "not_loopback" | "installing"; "install"?: "service" | "command_line" | "desktop_app"; "port"?: number; "version"?: string; "restarted_at"?: string; "restart_error"?: string; }; "cloudflared"?: string; "git_name"?: string; "git_email"?: string; "github_sign_in"?: "gh" | "helper" | "none"; "free_disk_bytes"?: number; "docker"?: { "available": boolean; "version"?: string; }; "tools"?: ({ "name": "git" | "gh"; "path"?: string; "version"?: string; "install"?: string[]; })[]; "shell"?: { "enabled": boolean; }; }; "members_only": boolean; };
  "runner.heartbeat": { "runner_id": string; "ts": number; };
  "runner.personal_changed": { "runner_id": string; "computer_id": string; "user_id": string; "state": "enrolled" | "connected" | "reconnecting" | "disconnected" | "removed"; "hostname"?: string; "members_only": boolean; };
  "runner.shell_job_changed": { "job_id": string; "runner_id": string; "machine_id": string; "user_id": string; "status": "queued" | "running" | "succeeded" | "failed" | "timed_out" | "cancelled" | "refused"; };
  "secret_manager.token_rejected": { "source": "runner" | "automations_host" | "server"; "name"?: string; "machine"?: string; "manager": string; "workspace"?: string; "workspace_id"?: string; };
  "secret_scan.changed": { "project_id": string; "owner": string; "repo": string; };
  "secret_scan.found": { "project_id": string; "owner": string; "repo": string; "commit": string; "found": number; "held": number; };
  "service.container_recovered": { "workspace_id"?: string; "project_id"?: string; "stack_id": string; "stack_name": string; "service": string; "container": string; "machine": string; "outage_id": string; "exit_code": number; "oom": boolean; "restart_count": number; "started_at": string; "ended_at"?: string; "removed"?: boolean; "finished"?: boolean; };
  "service.container_stopped": { "workspace_id"?: string; "project_id"?: string; "stack_id": string; "stack_name": string; "service": string; "container": string; "machine": string; "outage_id": string; "exit_code": number; "oom": boolean; "restart_count": number; "started_at": string; "ended_at"?: string; "removed"?: boolean; "finished"?: boolean; };
  "service.created": { "stack": { "id": string; "project_id": string; "name": string; "slug": string; "machine": string; "build_machine"?: string; "strategy": string; "compose_path"?: string; "env"?: Record<string, string>; "env_masked"?: boolean; "docker_network"?: string; "ports"?: string[]; "mounts"?: string[]; "command"?: string[]; "template"?: string; "build_source"?: { "repo_owner"?: string; "repo_name"?: string; "branch"?: string; "dockerfile"?: string; "compose_path"?: string; "railpack"?: { "language"?: string; "build_command"?: string; "start_command"?: string; "port": number; "variables"?: string[]; }; }; "branch_deploy_rules"?: { "pattern": string; "docker_network": string; "hostname_template"?: string; "name_suffix"?: string; "port"?: number; "expose_all"?: boolean; "overrides"?: Record<string, string>; "require_login"?: boolean; "sleep_after_minutes"?: number; }[]; "derived_from"?: string; "branch"?: string; "require_login"?: boolean; "managed": boolean; "crash_tickets"?: boolean; "crash_notice_conversation_id"?: string; "crash_notice_bot_id"?: string; "error_rate": { "enabled": boolean; "percent": number; "minutes": number; "min_requests": number; }; "secrets_changed"?: string[]; "created_at": string; "updated_at": string; }; "services"?: { "id": string; "stack_id": string; "name": string; "declared": { "image"?: string; "build"?: string; "ports"?: string[]; "env_keys"?: string[]; }; "container_name"?: string; "image"?: string; "status": string; "networks"?: { "name": string; "address"?: string; }[]; "ports"?: string[]; "observed_at"?: string; "healthcheck"?: boolean; }[]; };
  "service.degraded_ended": { "workspace_id"?: string; "project_id"?: string; "stack_id": string; "stack_name": string; "service": string; "container": string; "machine": string; "episode_id": string; "started_at": string; "ended_at"?: string; "ended_by"?: "healthy" | "stopped" | "crashed" | "replaced"; };
  "service.degraded_started": { "workspace_id"?: string; "project_id"?: string; "stack_id": string; "stack_name": string; "service": string; "container": string; "machine": string; "episode_id": string; "started_at": string; "ended_at"?: string; "ended_by"?: "healthy" | "stopped" | "crashed" | "replaced"; };
  "service.deleted": { "id": string; "name": string; "service_ids"?: string[]; "project_id"?: string; "machine"?: string; "slug"?: string; "strategy"?: "compose" | "run"; "managed"?: boolean; "own_containers"?: string[]; };
  "service.secrets_changed": { "project_id"?: string; "stack_id": string; "stack_name": string; "variables": string[]; };
  "service.status_changed": { "stack_id": string; "service_id": string; "service": string; "stopped": boolean; };
  "service.updated": { "stack": { "id": string; "project_id": string; "name": string; "slug": string; "machine": string; "build_machine"?: string; "strategy": string; "compose_path"?: string; "env"?: Record<string, string>; "env_masked"?: boolean; "docker_network"?: string; "ports"?: string[]; "mounts"?: string[]; "command"?: string[]; "template"?: string; "build_source"?: { "repo_owner"?: string; "repo_name"?: string; "branch"?: string; "dockerfile"?: string; "compose_path"?: string; "railpack"?: { "language"?: string; "build_command"?: string; "start_command"?: string; "port": number; "variables"?: string[]; }; }; "branch_deploy_rules"?: { "pattern": string; "docker_network": string; "hostname_template"?: string; "name_suffix"?: string; "port"?: number; "expose_all"?: boolean; "overrides"?: Record<string, string>; "require_login"?: boolean; "sleep_after_minutes"?: number; }[]; "derived_from"?: string; "branch"?: string; "require_login"?: boolean; "managed": boolean; "crash_tickets"?: boolean; "crash_notice_conversation_id"?: string; "crash_notice_bot_id"?: string; "error_rate": { "enabled": boolean; "percent": number; "minutes": number; "min_requests": number; }; "secrets_changed"?: string[]; "created_at": string; "updated_at": string; }; "services"?: { "id": string; "stack_id": string; "name": string; "declared": { "image"?: string; "build"?: string; "ports"?: string[]; "env_keys"?: string[]; }; "container_name"?: string; "image"?: string; "status": string; "networks"?: { "name": string; "address"?: string; }[]; "ports"?: string[]; "observed_at"?: string; "healthcheck"?: boolean; }[]; };
  "session.created": { "session_id": string; "user_id": string; "client": "browser" | "desktop" | "phone"; "platform": string; "label": string; };
  "session.revoked": { "session_id": string; "user_id": string; "client": "browser" | "desktop" | "phone"; "platform": string; "label": string; };
  "stack.campaign_changed": { "project_id": string; "rule": "owner" | "runbook" | "health_check" | "crash_tickets" | "error_rate" | "status_page"; "enabled": boolean; "actor_id": string; };
  "stack.check_certificate_expiring": { "workspace_id": string; "project_id": string; "stack_id": string; "stack_name": string; "check_id": string; "hostname": string; "expires_at": string; "days_left": number; };
  "stack.check_failed": { "workspace_id": string; "project_id": string; "stack_id": string; "stack_name": string; "check_id": string; "check_name": string; "kind": "http" | "heartbeat"; "hostname"?: string; "episode_id": string; "status": "up" | "down" | "unreachable"; "status_code"?: number; "started_at": string; "ended_at"?: string; };
  "stack.check_recovered": { "workspace_id": string; "project_id": string; "stack_id": string; "stack_name": string; "check_id": string; "check_name": string; "kind": "http" | "heartbeat"; "hostname"?: string; "episode_id": string; "status": "up" | "down" | "unreachable"; "status_code"?: number; "started_at": string; "ended_at"?: string; };
  "stack.check_switched_off": { "workspace_id": string; "project_id": string; "stack_id": string; "stack_name": string; "check_id": string; "check_name": string; "hostname": string; };
  "stack.checks_changed": { "workspace_id": string; "project_id": string; "stack_id": string; };
  "stack.crash_notices_lost": { "workspace_id": string; "project_id": string; "stack_id": string; "stack_name": string; "conversation_id": string; "bot_id"?: string; };
  "stack.database_backup_failed": { "workspace_id": string; "project_id": string; "stack_id": string; "stack_name": string; "dump_id": string; "only_on_machine": boolean; "error": string; "started_at": string; };
  "stack.database_changed": { "workspace_id": string; "project_id": string; "stack_id": string; };
  "stack.database_restored": { "workspace_id": string; "project_id": string; "stack_id": string; "stack_name": string; "restore_id": string; "succeeded": boolean; "error"?: string; "backup_at": string; "started_by": string; };
  "stack.episode_acknowledged": { "project_id"?: string; "stack_id": string; "episode_id": string; "actor_id": string; };
  "stack.episode_retrospective_written": { "project_id"?: string; "stack_id": string; "episode_id": string; "actor_id": string; };
  "stack.episode_unacknowledged": { "project_id"?: string; "stack_id": string; "episode_id": string; "actor_id": string; };
  "stack.error_rate_crossed": { "workspace_id"?: string; "project_id"?: string; "stack_id": string; "stack_name": string; "episode_id": string; "peak_percent": number; "requests": number; "errors": number; "limit_percent": number; "window_minutes": number; "min_requests": number; "started_at": string; "ended_at"?: string; };
  "stack.error_rate_recovered": { "workspace_id"?: string; "project_id"?: string; "stack_id": string; "stack_name": string; "episode_id": string; "peak_percent": number; "requests": number; "errors": number; "limit_percent": number; "window_minutes": number; "min_requests": number; "started_at": string; "ended_at"?: string; };
  "stack.findings_changed": { "workspace_id": string; "project_id": string; "stack_id": string; };
  "stack.job_failed": { "workspace_id": string; "project_id": string; "stack_id": string; "stack_name": string; "job_id": string; "job_name": string; "run_id": string; "service": string; "exit_code"?: number; "error"?: string; "started_at": string; "duration_ms": number; };
  "stack.job_succeeded": { "workspace_id": string; "project_id": string; "stack_id": string; "stack_name": string; "job_id": string; "job_name": string; "run_id": string; "service": string; "exit_code"?: number; "error"?: string; "started_at": string; "duration_ms": number; };
  "stack.jobs_changed": { "workspace_id": string; "project_id": string; "stack_id": string; };
  "stack.on_call_assigned": { "workspace_id": string; "project_id": string; "role": string; "actor_id": string; "people": { "user_id": string; "starts_at": string; }[]; };
  "stack.on_call_changed": { "project_id": string; "role_id": string; "actor_id": string; };
  "stack.on_call_empty": { "workspace_id": string; "project_id": string; "role": string; "set_by": string; };
  "stack.on_call_handover": { "workspace_id": string; "project_id": string; "what": "asked" | "accepted" | "refused" | "withdrawn" | "unanswered" | "void" | "returned"; "from_id": string; "to_id": string; "held_by"?: string; "set_by"?: string; "starts_at": string; "ends_at": string; };
  "stack.on_call_over": { "workspace_id": string; "project_id": string; "stack_id": string; "stack_name": string; "user_id": string; "service": string; "removed"?: boolean; "finished"?: boolean; "since": string; };
  "stack.on_call_paged": { "workspace_id": string; "project_id": string; "stack_id": string; "stack_name": string; "user_id": string; "services": string[]; "reason"?: string; "page": number; "last": boolean; };
  "stack.ownership_changed": { "project_id": string; "stack_id": string; };
  "stack.rule_failing": { "workspace_id": string; "project_id": string; "stack_id": string; "stack_name": string; "rule": "owner" | "runbook" | "health_check" | "crash_tickets" | "error_rate" | "status_page"; };
  "stack.runbooks_changed": { "project_id": string; "stack_id": string; };
  "stack.scan_completed": { "workspace_id": string; "project_id": string; "stack_id": string; "stack_name": string; "status": "succeeded" | "failed"; "error"?: string; "open": number; "critical": number; "fixable": number; "new_critical": number; "new_critical_ids": string[]; };
  "stack.slept": { "workspace_id": string; "project_id": string; "stack_id": string; "stack_name": string; "base_stack_id": string; "branch": string; "error"?: string; };
  "stack.stats_sampled": { "machine": string; "stack_ids": string[]; "minute": string; };
  "stack.status_page_changed": { "workspace_id": string; "project_id": string; "public": boolean; "actor_id": string; };
  "stack.waiting_push_changed": { "stack_id": string; "project_id"?: string; };
  "stack.wake_failed": { "workspace_id": string; "project_id": string; "stack_id": string; "stack_name": string; "base_stack_id": string; "branch": string; "error"?: string; };
  "stack.watching_changed": { "user_id": string; "stack_id": string; "watching": boolean; };
  "stack.woke": { "workspace_id": string; "project_id": string; "stack_id": string; "stack_name": string; "base_stack_id": string; "branch": string; "error"?: string; };
  "stack_sync.changed": { "project_id": string; "action": "saved" | "removed" | "compared" | "failed" | "stopped" | "applied"; "differences": number; "applied": number; "actor_id"?: string; };
  "status.created": { "status": { "id": string; "project_id": string; "name": string; "position": number; "kind": string; "icon": string; "created_at": string; "updated_at": string; }; "previous_kind"?: string; };
  "status.deleted": { "status": { "id": string; "project_id": string; "name": string; "position": number; "kind": string; "icon": string; "created_at": string; "updated_at": string; }; "previous_kind"?: string; };
  "status.reordered": { "project_id": string; "status_ids": string[]; "actor_id"?: string; };
  "status.updated": { "status": { "id": string; "project_id": string; "name": string; "position": number; "kind": string; "icon": string; "created_at": string; "updated_at": string; }; "previous_kind"?: string; };
  "ticket.assignee_changed": { "ticket": { "id": string; "project_id": string; "category_id": string; "type_id": string; "title": string; "body": string; "status": string; "position": number; "number": number; "doc_id": string; "developer": string; "developer_id": string; "tester": string; "tester_id": string; "reporter": { "kind": "user" | "user:mcp" | "automation" | "github" | "import" | "email" | "public" | "form"; "login"?: string; "automation_id"?: string; "automation_name"?: string; "source"?: string; }; "due_on": string; "priority": "" | "urgent" | "high" | "normal" | "low"; "created_at": string; "updated_at": string; "revision": number; "finished_at"?: string; "labels": string[]; "claim"?: { "by": string; "until"?: string; }; "assignee": string; }; "from": string; "from_id": string; "to": string; "to_id": string; };
  "ticket.category_changed": { "ticket_id": string; "category_id": string; "project_id"?: string; "position": number; "revision": number; "updated_at": string; };
  "ticket.claim_expired": { "ticket": { "id": string; "project_id": string; "category_id": string; "type_id": string; "title": string; "body": string; "status": string; "position": number; "number": number; "doc_id": string; "developer": string; "developer_id": string; "tester": string; "tester_id": string; "reporter": { "kind": "user" | "user:mcp" | "automation" | "github" | "import" | "email" | "public" | "form"; "login"?: string; "automation_id"?: string; "automation_name"?: string; "source"?: string; }; "due_on": string; "priority": "" | "urgent" | "high" | "normal" | "low"; "created_at": string; "updated_at": string; "revision": number; "finished_at"?: string; "labels": string[]; "claim"?: { "by": string; "until"?: string; }; "assignee": string; }; "claim": { "by": string; "until"?: string; }; "actor"?: { "kind": "user" | "user:mcp" | "automation" | "play" | "play:mcp"; "automation_id"?: string; "automation_name"?: string; "play_label"?: string; "trail_id"?: string; "user_id"?: string; }; };
  "ticket.claim_released": { "ticket": { "id": string; "project_id": string; "category_id": string; "type_id": string; "title": string; "body": string; "status": string; "position": number; "number": number; "doc_id": string; "developer": string; "developer_id": string; "tester": string; "tester_id": string; "reporter": { "kind": "user" | "user:mcp" | "automation" | "github" | "import" | "email" | "public" | "form"; "login"?: string; "automation_id"?: string; "automation_name"?: string; "source"?: string; }; "due_on": string; "priority": "" | "urgent" | "high" | "normal" | "low"; "created_at": string; "updated_at": string; "revision": number; "finished_at"?: string; "labels": string[]; "claim"?: { "by": string; "until"?: string; }; "assignee": string; }; "claim": { "by": string; "until"?: string; }; "actor"?: { "kind": "user" | "user:mcp" | "automation" | "play" | "play:mcp"; "automation_id"?: string; "automation_name"?: string; "play_label"?: string; "trail_id"?: string; "user_id"?: string; }; };
  "ticket.claimed": { "ticket": { "id": string; "project_id": string; "category_id": string; "type_id": string; "title": string; "body": string; "status": string; "position": number; "number": number; "doc_id": string; "developer": string; "developer_id": string; "tester": string; "tester_id": string; "reporter": { "kind": "user" | "user:mcp" | "automation" | "github" | "import" | "email" | "public" | "form"; "login"?: string; "automation_id"?: string; "automation_name"?: string; "source"?: string; }; "due_on": string; "priority": "" | "urgent" | "high" | "normal" | "low"; "created_at": string; "updated_at": string; "revision": number; "finished_at"?: string; "labels": string[]; "claim"?: { "by": string; "until"?: string; }; "assignee": string; }; "claim": { "by": string; "until"?: string; }; "actor"?: { "kind": "user" | "user:mcp" | "automation" | "play" | "play:mcp"; "automation_id"?: string; "automation_name"?: string; "play_label"?: string; "trail_id"?: string; "user_id"?: string; }; };
  "ticket.created": { "ticket": { "id": string; "project_id": string; "category_id": string; "type_id": string; "title": string; "body": string; "status": string; "position": number; "number": number; "doc_id": string; "developer": string; "developer_id": string; "tester": string; "tester_id": string; "reporter": { "kind": "user" | "user:mcp" | "automation" | "github" | "import" | "email" | "public" | "form"; "login"?: string; "automation_id"?: string; "automation_name"?: string; "source"?: string; }; "due_on": string; "priority": "" | "urgent" | "high" | "normal" | "low"; "created_at": string; "updated_at": string; "revision": number; "finished_at"?: string; "labels": string[]; "claim"?: { "by": string; "until"?: string; }; "assignee": string; }; "mentioned_user_ids"?: string[]; "quiet"?: boolean; };
  "ticket.deleted": { "id": string; "title": string; "project_id": string; };
  "ticket.developer_changed": { "ticket": { "id": string; "project_id": string; "category_id": string; "type_id": string; "title": string; "body": string; "status": string; "position": number; "number": number; "doc_id": string; "developer": string; "developer_id": string; "tester": string; "tester_id": string; "reporter": { "kind": "user" | "user:mcp" | "automation" | "github" | "import" | "email" | "public" | "form"; "login"?: string; "automation_id"?: string; "automation_name"?: string; "source"?: string; }; "due_on": string; "priority": "" | "urgent" | "high" | "normal" | "low"; "created_at": string; "updated_at": string; "revision": number; "finished_at"?: string; "labels": string[]; "claim"?: { "by": string; "until"?: string; }; "assignee": string; }; "from": string; "from_id": string; "to": string; "to_id": string; "actor"?: { "kind": "user" | "user:mcp" | "automation" | "play" | "play:mcp"; "automation_id"?: string; "automation_name"?: string; "play_label"?: string; "trail_id"?: string; "user_id"?: string; }; };
  "ticket.due_date_changed": { "ticket": { "id": string; "project_id": string; "category_id": string; "type_id": string; "title": string; "body": string; "status": string; "position": number; "number": number; "doc_id": string; "developer": string; "developer_id": string; "tester": string; "tester_id": string; "reporter": { "kind": "user" | "user:mcp" | "automation" | "github" | "import" | "email" | "public" | "form"; "login"?: string; "automation_id"?: string; "automation_name"?: string; "source"?: string; }; "due_on": string; "priority": "" | "urgent" | "high" | "normal" | "low"; "created_at": string; "updated_at": string; "revision": number; "finished_at"?: string; "labels": string[]; "claim"?: { "by": string; "until"?: string; }; "assignee": string; }; "previous_due_on": string; "actor"?: { "kind": "user" | "user:mcp" | "automation" | "play" | "play:mcp"; "automation_id"?: string; "automation_name"?: string; "play_label"?: string; "trail_id"?: string; "user_id"?: string; }; };
  "ticket.evidence_changed": { "ticket_id": string; "project_id": string; "cause": "test" | "note" | "checks" | "link" | "review" | "checklist" | "report"; "head_sha"?: string; };
  "ticket.feedback_changed": { "project_id": string; "request_id"?: string; "change": "board" | "posted" | "voted" | "commented" | "promoted" | "archived" | "restored" | "expired"; };
  "ticket.field_changed": { "ticket": { "id": string; "project_id": string; "category_id": string; "type_id": string; "title": string; "body": string; "status": string; "position": number; "number": number; "doc_id": string; "developer": string; "developer_id": string; "tester": string; "tester_id": string; "reporter": { "kind": "user" | "user:mcp" | "automation" | "github" | "import" | "email" | "public" | "form"; "login"?: string; "automation_id"?: string; "automation_name"?: string; "source"?: string; }; "due_on": string; "priority": "" | "urgent" | "high" | "normal" | "low"; "created_at": string; "updated_at": string; "revision": number; "finished_at"?: string; "labels": string[]; "claim"?: { "by": string; "until"?: string; }; "assignee": string; }; "field_id": string; "field": string; "from": string; "to": string; "actor"?: { "kind": "user" | "user:mcp" | "automation" | "play" | "play:mcp"; "automation_id"?: string; "automation_name"?: string; "play_label"?: string; "trail_id"?: string; "user_id"?: string; }; };
  "ticket.finished": { "ticket": { "id": string; "project_id": string; "category_id": string; "type_id": string; "title": string; "body": string; "status": string; "position": number; "number": number; "doc_id": string; "developer": string; "developer_id": string; "tester": string; "tester_id": string; "reporter": { "kind": "user" | "user:mcp" | "automation" | "github" | "import" | "email" | "public" | "form"; "login"?: string; "automation_id"?: string; "automation_name"?: string; "source"?: string; }; "due_on": string; "priority": "" | "urgent" | "high" | "normal" | "low"; "created_at": string; "updated_at": string; "revision": number; "finished_at"?: string; "labels": string[]; "claim"?: { "by": string; "until"?: string; }; "assignee": string; }; };
  "ticket.intake_form_changed": { "workspace_id": string; "project_id": string; "public": boolean; "actor_id": string; };
  "ticket.label_colors_changed": { "project_id": string; "label": string; "color"?: string; };
  "ticket.labels_changed": { "ticket": { "id": string; "project_id": string; "category_id": string; "type_id": string; "title": string; "body": string; "status": string; "position": number; "number": number; "doc_id": string; "developer": string; "developer_id": string; "tester": string; "tester_id": string; "reporter": { "kind": "user" | "user:mcp" | "automation" | "github" | "import" | "email" | "public" | "form"; "login"?: string; "automation_id"?: string; "automation_name"?: string; "source"?: string; }; "due_on": string; "priority": "" | "urgent" | "high" | "normal" | "low"; "created_at": string; "updated_at": string; "revision": number; "finished_at"?: string; "labels": string[]; "claim"?: { "by": string; "until"?: string; }; "assignee": string; }; "added": string[]; "removed": string[]; "actor"?: { "kind": "user" | "user:mcp" | "automation" | "play" | "play:mcp"; "automation_id"?: string; "automation_name"?: string; "play_label"?: string; "trail_id"?: string; "user_id"?: string; }; };
  "ticket.link_created": { "link": { "ticket_id": string; "kind": "found_in" | "blocked_by" | "parent"; "target_id": string; "created_at": string; }; };
  "ticket.link_deleted": { "link": { "ticket_id": string; "kind": "found_in" | "blocked_by" | "parent"; "target_id": string; "created_at": string; }; };
  "ticket.merge_dismissed": { "ticket_id": string; "into_id": string; "project_id": string; "actor": { "kind": "user" | "user:mcp" | "automation" | "play" | "play:mcp"; "automation_id"?: string; "automation_name"?: string; "play_label"?: string; "trail_id"?: string; "user_id"?: string; }; };
  "ticket.merge_proposed": { "ticket_id": string; "into_id": string; "project_id": string; "actor": { "kind": "user" | "user:mcp" | "automation" | "play" | "play:mcp"; "automation_id"?: string; "automation_name"?: string; "play_label"?: string; "trail_id"?: string; "user_id"?: string; }; };
  "ticket.merged": { "ticket_id": string; "into_id": string; "project_id": string; "actor": { "kind": "user" | "user:mcp" | "automation" | "play" | "play:mcp"; "automation_id"?: string; "automation_name"?: string; "play_label"?: string; "trail_id"?: string; "user_id"?: string; }; };
  "ticket.position_changed": { "ticket_id": string; "project_id": string; "status": string; "category_id": string; "position": number; "revision": number; "updated_at": string; "actor"?: { "kind": "user" | "user:mcp" | "automation" | "play" | "play:mcp"; "automation_id"?: string; "automation_name"?: string; "play_label"?: string; "trail_id"?: string; "user_id"?: string; }; "order"?: { "from": number; "to": number; "by": number; "check": number; }; };
  "ticket.project_changed": { "ticket_id": string; "project_id": string; "previous_project_id": string; };
  "ticket.review_posted": { "review": { "ticket_id": string; "owner": string; "repo": string; "number": number; "head_sha": string; "html_url": string; "reviewer_id": string; "created_at": string; }; "project_id": string; };
  "ticket.status_changed": { "ticket": { "id": string; "project_id": string; "category_id": string; "type_id": string; "title": string; "body": string; "status": string; "position": number; "number": number; "doc_id": string; "developer": string; "developer_id": string; "tester": string; "tester_id": string; "reporter": { "kind": "user" | "user:mcp" | "automation" | "github" | "import" | "email" | "public" | "form"; "login"?: string; "automation_id"?: string; "automation_name"?: string; "source"?: string; }; "due_on": string; "priority": "" | "urgent" | "high" | "normal" | "low"; "created_at": string; "updated_at": string; "revision": number; "finished_at"?: string; "labels": string[]; "claim"?: { "by": string; "until"?: string; }; "assignee": string; }; "from": string; "to": string; "actor"?: { "kind": "user" | "user:mcp" | "automation" | "play" | "play:mcp"; "automation_id"?: string; "automation_name"?: string; "play_label"?: string; "trail_id"?: string; "user_id"?: string; }; "run_id"?: string; };
  "ticket.test_classified": { "ticket": { "id": string; "project_id": string; "category_id": string; "type_id": string; "title": string; "body": string; "status": string; "position": number; "number": number; "doc_id": string; "developer": string; "developer_id": string; "tester": string; "tester_id": string; "reporter": { "kind": "user" | "user:mcp" | "automation" | "github" | "import" | "email" | "public" | "form"; "login"?: string; "automation_id"?: string; "automation_name"?: string; "source"?: string; }; "due_on": string; "priority": "" | "urgent" | "high" | "normal" | "low"; "created_at": string; "updated_at": string; "revision": number; "finished_at"?: string; "labels": string[]; "claim"?: { "by": string; "until"?: string; }; "assignee": string; }; "result_id": string; "classification": "product_bug" | "flaky" | "environment" | "test_data" | "infra"; "actor": { "kind": "user" | "user:mcp" | "automation" | "play" | "play:mcp"; "automation_id"?: string; "automation_name"?: string; "play_label"?: string; "trail_id"?: string; "user_id"?: string; }; };
  "ticket.test_failed": { "ticket": { "id": string; "project_id": string; "category_id": string; "type_id": string; "title": string; "body": string; "status": string; "position": number; "number": number; "doc_id": string; "developer": string; "developer_id": string; "tester": string; "tester_id": string; "reporter": { "kind": "user" | "user:mcp" | "automation" | "github" | "import" | "email" | "public" | "form"; "login"?: string; "automation_id"?: string; "automation_name"?: string; "source"?: string; }; "due_on": string; "priority": "" | "urgent" | "high" | "normal" | "low"; "created_at": string; "updated_at": string; "revision": number; "finished_at"?: string; "labels": string[]; "claim"?: { "by": string; "until"?: string; }; "assignee": string; }; "tester": string; "report"?: string; "note"?: string; "actor": { "kind": "user" | "user:mcp" | "automation" | "play" | "play:mcp"; "automation_id"?: string; "automation_name"?: string; "play_label"?: string; "trail_id"?: string; "user_id"?: string; }; "screenshots"?: string[]; "heads": string[]; "deploy_id"?: string; "commit"?: string; "classification"?: "" | "product_bug" | "flaky" | "environment" | "test_data" | "infra"; "classified_by_person"?: boolean; };
  "ticket.test_flaky_marked": { "project_id": string; "repository": string; "branch": string; "suite": string; "name": string; "commit": string; "runs": number; "flips": number; "flake_rate": number; "flaky": boolean; };
  "ticket.test_passed": { "ticket": { "id": string; "project_id": string; "category_id": string; "type_id": string; "title": string; "body": string; "status": string; "position": number; "number": number; "doc_id": string; "developer": string; "developer_id": string; "tester": string; "tester_id": string; "reporter": { "kind": "user" | "user:mcp" | "automation" | "github" | "import" | "email" | "public" | "form"; "login"?: string; "automation_id"?: string; "automation_name"?: string; "source"?: string; }; "due_on": string; "priority": "" | "urgent" | "high" | "normal" | "low"; "created_at": string; "updated_at": string; "revision": number; "finished_at"?: string; "labels": string[]; "claim"?: { "by": string; "until"?: string; }; "assignee": string; }; "tester": string; "report"?: string; "note"?: string; "actor": { "kind": "user" | "user:mcp" | "automation" | "play" | "play:mcp"; "automation_id"?: string; "automation_name"?: string; "play_label"?: string; "trail_id"?: string; "user_id"?: string; }; "screenshots"?: string[]; "heads": string[]; "deploy_id"?: string; "commit"?: string; "classification"?: "" | "product_bug" | "flaky" | "environment" | "test_data" | "infra"; "classified_by_person"?: boolean; };
  "ticket.test_regressed": { "ticket": { "id": string; "project_id": string; "category_id": string; "type_id": string; "title": string; "body": string; "status": string; "position": number; "number": number; "doc_id": string; "developer": string; "developer_id": string; "tester": string; "tester_id": string; "reporter": { "kind": "user" | "user:mcp" | "automation" | "github" | "import" | "email" | "public" | "form"; "login"?: string; "automation_id"?: string; "automation_name"?: string; "source"?: string; }; "due_on": string; "priority": "" | "urgent" | "high" | "normal" | "low"; "created_at": string; "updated_at": string; "revision": number; "finished_at"?: string; "labels": string[]; "claim"?: { "by": string; "until"?: string; }; "assignee": string; }; "fail": { "id": string; "kind": "test" | "note"; "passed": boolean; "by_agent": boolean; "author": string; "summary": string; "heads": string[]; "stale": boolean; "message_id"?: string; "attachments": string[]; "created_at": string; "deploy_id"?: string; "commit"?: string; "note"?: string; "classification"?: "" | "product_bug" | "flaky" | "environment" | "test_data" | "infra"; "classified_by"?: string; }; "pass": { "id": string; "kind": "test" | "note"; "passed": boolean; "by_agent": boolean; "author": string; "summary": string; "heads": string[]; "stale": boolean; "message_id"?: string; "attachments": string[]; "created_at": string; "deploy_id"?: string; "commit"?: string; "note"?: string; "classification"?: "" | "product_bug" | "flaky" | "environment" | "test_data" | "infra"; "classified_by"?: string; }; };
  "ticket.tester_changed": { "ticket": { "id": string; "project_id": string; "category_id": string; "type_id": string; "title": string; "body": string; "status": string; "position": number; "number": number; "doc_id": string; "developer": string; "developer_id": string; "tester": string; "tester_id": string; "reporter": { "kind": "user" | "user:mcp" | "automation" | "github" | "import" | "email" | "public" | "form"; "login"?: string; "automation_id"?: string; "automation_name"?: string; "source"?: string; }; "due_on": string; "priority": "" | "urgent" | "high" | "normal" | "low"; "created_at": string; "updated_at": string; "revision": number; "finished_at"?: string; "labels": string[]; "claim"?: { "by": string; "until"?: string; }; "assignee": string; }; "from": string; "from_id": string; "to": string; "to_id": string; "actor"?: { "kind": "user" | "user:mcp" | "automation" | "play" | "play:mcp"; "automation_id"?: string; "automation_name"?: string; "play_label"?: string; "trail_id"?: string; "user_id"?: string; }; };
  "ticket.unblocked": { "ticket_id": string; "project_id": string; "blocker_id": string; "cause": "blocker_done" | "link_deleted" | "blocker_deleted" | "blocker_finished"; "actor": { "kind": "user" | "user:mcp" | "automation" | "play" | "play:mcp"; "automation_id"?: string; "automation_name"?: string; "play_label"?: string; "trail_id"?: string; "user_id"?: string; }; };
  "ticket.unmerged": { "ticket_id": string; "into_id": string; "project_id": string; "actor": { "kind": "user" | "user:mcp" | "automation" | "play" | "play:mcp"; "automation_id"?: string; "automation_name"?: string; "play_label"?: string; "trail_id"?: string; "user_id"?: string; }; };
  "ticket.updated": { "ticket": { "id": string; "project_id": string; "category_id": string; "type_id": string; "title": string; "body": string; "status": string; "position": number; "number": number; "doc_id": string; "developer": string; "developer_id": string; "tester": string; "tester_id": string; "reporter": { "kind": "user" | "user:mcp" | "automation" | "github" | "import" | "email" | "public" | "form"; "login"?: string; "automation_id"?: string; "automation_name"?: string; "source"?: string; }; "due_on": string; "priority": "" | "urgent" | "high" | "normal" | "low"; "created_at": string; "updated_at": string; "revision": number; "finished_at"?: string; "labels": string[]; "claim"?: { "by": string; "until"?: string; }; "assignee": string; }; "actor_id"?: string; "mentioned_user_ids"?: string[]; };
  "ticket_field.changed": { "project_id": string; "field_id": string; };
  "ticket_type.created": { "ticket_type": { "id": string; "project_id": string; "name": string; "position": number; "color": string; "body_template": string; "done_checklist": string[]; "created_at": string; "updated_at": string; }; };
  "ticket_type.deleted": { "ticket_type": { "id": string; "project_id": string; "name": string; "position": number; "color": string; "body_template": string; "done_checklist": string[]; "created_at": string; "updated_at": string; }; };
  "ticket_type.reordered": { "project_id": string; "ticket_type_ids": string[]; "actor_id"?: string; };
  "ticket_type.updated": { "ticket_type": { "id": string; "project_id": string; "name": string; "position": number; "color": string; "body_template": string; "done_checklist": string[]; "created_at": string; "updated_at": string; }; };
  "ticket_view.changed": { "view_id": string; "project_id": string; "owner_id": string; "shared": boolean; "deleted"?: boolean; };
  "topology.updated": { "environment": string; "workspace_id"?: string; "canvas": { "schema_version": number; "nodes": { "id": string; "type": string; "position": { "x": number; "y": number; }; "data": { "service_id"?: string; "name"?: string; "runtime"?: string; "url"?: string; "status"?: string; "replicas"?: number; "volume"?: string; "address"?: string; "label"?: string; }; }[]; "edges": { "id": string; "source": string; "target": string; "type": string; "data": { "kind": string; }; }[]; "viewport"?: { "x": number; "y": number; "zoom": number; "width"?: number; }; "layout"?: number; }; };
  "visual_check.changed": { "project_id": string; "ticket_id"?: string; "path"?: string; "width"?: number; "change": "pages" | "captured" | "approved" | "undone"; "actor"?: { "kind": "user" | "user:mcp" | "automation" | "play" | "play:mcp"; "automation_id"?: string; "automation_name"?: string; "play_label"?: string; "trail_id"?: string; "user_id"?: string; }; };
  "voice.huddle.ended": { "conversation_id": string; "started_by": string; "started_at": string; "ended_at": string; "people": { "identity": string; "name": string; }[]; "members_only"?: boolean; };
  "voice.huddle.started": { "conversation_id": string; "started_by": string; "started_at": string; "members_only"?: boolean; };
  "voice.occupancy.changed": { "conversation_id": string; "occupants": { "identity": string; "name": string; }[]; "members_only"?: boolean; };
  "welcome.progress_changed": { "user_id": string; };
  "workspace.archived": { "workspace_id": string; "name": string; "slug": string; "actor_id"?: string; "user_ids": string[]; };
  "workspace.member.added": { "invitation_id"?: string; "actor_id"?: string; "user_id"?: string; "workspace_id"?: string; "reason"?: string; "role_ids_added"?: string[]; "project_ids"?: string[]; };
  "workspace.member.removed": { "user_id": string; "workspace_id": string; "actor_id"?: string; "project_ids"?: string[]; "role_ids_added"?: string[]; };
  "workspace.member.updated": { "user_id": string; "workspace_id": string; "actor_id"?: string; "project_ids"?: string[]; "role_ids_added"?: string[]; };
  "workspace.restored": { "workspace_id": string; "name": string; "slug": string; "actor_id"?: string; "user_ids": string[]; };
  "workspace.updated": { "workspace_id": string; "name": string; "slug": string; "actor_id"?: string; };
}

export type Topic = keyof EventPayloads;

export const TOPICS: Topic[] = [
  "access.grant.changed",
  "access_review.due",
  "access_review.reminder_changed",
  "access_review.signed_off",
  "account.admitted",
  "account.disabled",
  "account.profile_updated",
  "account.reactivated",
  "account.removed",
  "account.restored",
  "approval.decided",
  "approval.requested",
  "attachment.added",
  "attachment.deleted",
  "auto_play.breaker_reset",
  "auto_play.breaker_tripped",
  "auto_play.cap_crossed",
  "auto_play.caps_updated",
  "auto_play.created",
  "auto_play.deleted",
  "auto_play.limits_updated",
  "auto_play.sweep_finished",
  "auto_play.sweep_started",
  "auto_play.updated",
  "automation.changed",
  "automation.event_skipped",
  "automation.host_changed",
  "botwebhook.created",
  "botwebhook.deleted",
  "botwebhook.restored",
  "botwebhook.updated",
  "calendar.booking_page_changed",
  "calendar.feed_changed",
  "call_notes.changed",
  "call_notes.ready",
  "category.created",
  "category.deleted",
  "category.reordered",
  "category.updated",
  "chat.bot_message.posted",
  "chat.conversation.created",
  "chat.conversation.deleted",
  "chat.conversation.members_changed",
  "chat.conversation.read",
  "chat.conversation.updated",
  "chat.message.created",
  "chat.message.deleted",
  "chat.message.reactions_changed",
  "chat.message.updated",
  "chat.scheduled_message.changed",
  "computer.facts_changed",
  "computer.grant_changed",
  "computer.harness_switched",
  "computer.move_requested",
  "computer.pair_failed",
  "computer.paired",
  "computer.placement_changed",
  "computer.presence_changed",
  "computer.removed",
  "computer.sessions_changed",
  "computer.setup_confirmed",
  "computer.setup_finished",
  "computer.setup_turn_activity",
  "computer.setup_turn_changed",
  "computer.setup_unconfirmed",
  "computer.shell_job_changed",
  "computer.team_sessions_changed",
  "computer.tunnel_created",
  "computer.tunnel_removed",
  "computer.tunnel_status_changed",
  "connector.changed",
  "deploy.build_completed",
  "deploy.build_progress",
  "deploy.build_started",
  "deploy.cancel_requested",
  "deploy.deploy_progress",
  "deploy.log",
  "deploy.requested",
  "deploy.retried",
  "deploy.status_changed",
  "deploy.updated",
  "dns.exposure_changed",
  "dns.gateway_changed",
  "dns.record_changed",
  "dns.trial_changed",
  "dns.trial_settings_changed",
  "dns.tunnel_changed",
  "doc.change_accepted",
  "doc.change_declined",
  "doc.change_proposed",
  "doc.clarification.answer_cleared",
  "doc.clarification.answer_saved",
  "doc.clarification.anything_else_saved",
  "doc.clarification.closed",
  "doc.clarification.round_answered",
  "doc.clarification.round_ended",
  "doc.clarification.round_posted",
  "doc.clarification.round_started",
  "doc.created",
  "doc.deleted",
  "doc.folder.created",
  "doc.folder.deleted",
  "doc.folder.updated",
  "doc.mirror.changed",
  "doc.mirror.push_failed",
  "doc.moved",
  "doc.restored",
  "doc.settled",
  "doc.share_link.created",
  "doc.share_link.revoked",
  "doc.trashed",
  "doc.updated",
  "doc.watchers.changed",
  "due_date.reminder_due",
  "error.group_created",
  "error.group_updated",
  "error.regressed",
  "error.tracking_changed",
  "export.completed",
  "export.failed",
  "git.branch_deleted",
  "git.check_run",
  "git.issue",
  "git.issue_comment",
  "git.pr_closed",
  "git.pr_comment",
  "git.pr_merged",
  "git.pr_opened",
  "git.pr_review_submitted",
  "git.pr_synchronized",
  "git.provider_event",
  "git.push",
  "git_host.changed",
  "github_link.changed",
  "identity.linked",
  "identity.unlinked",
  "import.progress",
  "instance.audit_settings_changed",
  "instance.backup_completed",
  "instance.backup_failed",
  "instance.backup_proposal_changed",
  "instance.backup_settings_changed",
  "instance.backup_started",
  "instance.branding_changed",
  "instance.checks_paused",
  "instance.checks_resumed",
  "instance.failed_events_changed",
  "instance.image_scans_changed",
  "instance.license_auto_refresh_changed",
  "instance.license_changed",
  "instance.play_traces_changed",
  "instance.private_targets_changed",
  "instance.restore_changed",
  "instance.saml_changed",
  "instance.search_index_changed",
  "instance.settings_changed",
  "instance.speech_service_changed",
  "instance.sso_changed",
  "instance.sso_expected_changed",
  "instance.upgrade_changed",
  "instance.upgrade_requested",
  "instance_template.updated",
  "integration.changed",
  "integration.deliveries_retried",
  "integration.permissions_changed",
  "interview_answer.cleared",
  "interview_answer.saved",
  "interview_draft.dismissed",
  "interview_draft.saved",
  "interview_source.added",
  "interview_source.changed",
  "interview_source.removed",
  "interview_template.updated",
  "invitation.created",
  "invitation.deleted",
  "invitation.redeemed",
  "invitation.revoked",
  "machine.deleted",
  "machine.metrics_sampled",
  "machine.threshold_crossed",
  "machine.threshold_recovered",
  "machine.updated",
  "mail.dropped",
  "mail.failed",
  "mail.preference_changed",
  "mail.sent",
  "mail.settings_changed",
  "meeting.call_notes_saved",
  "meeting.cancelled",
  "meeting.created",
  "meeting.reminder_due",
  "meeting.replied",
  "meeting.restored",
  "meeting.updated",
  "memory.created",
  "memory.deleted",
  "memory.proposed",
  "memory.published",
  "memory.review_changed",
  "memory.updated",
  "memory_proposal.accepted",
  "memory_proposal.dismissed",
  "new_service.changed",
  "notification.created",
  "notification.destination_changed",
  "notification.push_requested",
  "notification.read_changed",
  "notification.shipped_digest_changed",
  "passkey.added",
  "passkey.removed",
  "passkey.renamed",
  "personal_access_token.minted",
  "personal_access_token.revoked",
  "personal_access_token.updated",
  "pipeline.changed",
  "pipeline.gate_waiting",
  "pipeline.run_updated",
  "pipeline.sent_back",
  "play.attempts_changed",
  "play.case_changed",
  "play.created",
  "play.deleted",
  "play.goal_updated",
  "play.mcp_servers_changed",
  "play.queue_resumed",
  "play.queue_updated",
  "play.queued",
  "play.rules_changed",
  "play.run_finished",
  "play.run_resumed",
  "play.run_started",
  "play.run_steered",
  "play.run_waiting",
  "play.updated",
  "project.ci_reports_changed",
  "project.created",
  "project.deleted",
  "project.issue_sync_changed",
  "project.mail_address_changed",
  "project.reordered",
  "project.setup_changed",
  "project.updated",
  "release.created",
  "release.deleted",
  "release.shipped",
  "release.updated",
  "repository.installation.assigned",
  "repository.installation.unassigned",
  "review.checks_changed",
  "review.status_changed",
  "role.updated",
  "runner.connected",
  "runner.disconnected",
  "runner.enrollments_changed",
  "runner.facts_reported",
  "runner.heartbeat",
  "runner.personal_changed",
  "runner.shell_job_changed",
  "secret_manager.token_rejected",
  "secret_scan.changed",
  "secret_scan.found",
  "service.container_recovered",
  "service.container_stopped",
  "service.created",
  "service.degraded_ended",
  "service.degraded_started",
  "service.deleted",
  "service.secrets_changed",
  "service.status_changed",
  "service.updated",
  "session.created",
  "session.revoked",
  "stack.campaign_changed",
  "stack.check_certificate_expiring",
  "stack.check_failed",
  "stack.check_recovered",
  "stack.check_switched_off",
  "stack.checks_changed",
  "stack.crash_notices_lost",
  "stack.database_backup_failed",
  "stack.database_changed",
  "stack.database_restored",
  "stack.episode_acknowledged",
  "stack.episode_retrospective_written",
  "stack.episode_unacknowledged",
  "stack.error_rate_crossed",
  "stack.error_rate_recovered",
  "stack.findings_changed",
  "stack.job_failed",
  "stack.job_succeeded",
  "stack.jobs_changed",
  "stack.on_call_assigned",
  "stack.on_call_changed",
  "stack.on_call_empty",
  "stack.on_call_handover",
  "stack.on_call_over",
  "stack.on_call_paged",
  "stack.ownership_changed",
  "stack.rule_failing",
  "stack.runbooks_changed",
  "stack.scan_completed",
  "stack.slept",
  "stack.stats_sampled",
  "stack.status_page_changed",
  "stack.waiting_push_changed",
  "stack.wake_failed",
  "stack.watching_changed",
  "stack.woke",
  "stack_sync.changed",
  "status.created",
  "status.deleted",
  "status.reordered",
  "status.updated",
  "ticket.assignee_changed",
  "ticket.category_changed",
  "ticket.claim_expired",
  "ticket.claim_released",
  "ticket.claimed",
  "ticket.created",
  "ticket.deleted",
  "ticket.developer_changed",
  "ticket.due_date_changed",
  "ticket.evidence_changed",
  "ticket.feedback_changed",
  "ticket.field_changed",
  "ticket.finished",
  "ticket.intake_form_changed",
  "ticket.label_colors_changed",
  "ticket.labels_changed",
  "ticket.link_created",
  "ticket.link_deleted",
  "ticket.merge_dismissed",
  "ticket.merge_proposed",
  "ticket.merged",
  "ticket.position_changed",
  "ticket.project_changed",
  "ticket.review_posted",
  "ticket.status_changed",
  "ticket.test_classified",
  "ticket.test_failed",
  "ticket.test_flaky_marked",
  "ticket.test_passed",
  "ticket.test_regressed",
  "ticket.tester_changed",
  "ticket.unblocked",
  "ticket.unmerged",
  "ticket.updated",
  "ticket_field.changed",
  "ticket_type.created",
  "ticket_type.deleted",
  "ticket_type.reordered",
  "ticket_type.updated",
  "ticket_view.changed",
  "topology.updated",
  "visual_check.changed",
  "voice.huddle.ended",
  "voice.huddle.started",
  "voice.occupancy.changed",
  "welcome.progress_changed",
  "workspace.archived",
  "workspace.member.added",
  "workspace.member.removed",
  "workspace.member.updated",
  "workspace.restored",
  "workspace.updated",
];

export const eventFixtures: { [K in Topic]: EventPayloads[K] } = {
  "access.grant.changed": {"resource_type":"doc","resource_id":"fixture-resource_id","target":"person","user_id":"fixture-user_id","role_id":"fixture-role_id","actor_id":"fixture-actor_id"},
  "access_review.due": {"month":"fixture-month"},
  "access_review.reminder_changed": {"on":false},
  "access_review.signed_off": {"sign_off_id":"fixture-sign_off_id","user_id":"fixture-user_id"},
  "account.admitted": {"account_id":"fixture-account_id","actor_id":"fixture-actor_id","invitation_id":"fixture-invitation_id","user_id":"fixture-user_id","workspace_id":"fixture-workspace_id","reason":"fixture-reason","role_ids_added":["fixture-role_ids_added"]},
  "account.disabled": {"account_id":"fixture-account_id","actor_id":"fixture-actor_id"},
  "account.profile_updated": {"account_id":"fixture-account_id","actor_id":"fixture-actor_id"},
  "account.reactivated": {"account_id":"fixture-account_id","actor_id":"fixture-actor_id"},
  "account.removed": {"account_id":"fixture-account_id","actor_id":"fixture-actor_id"},
  "account.restored": {"account_id":"fixture-account_id","actor_id":"fixture-actor_id"},
  "approval.decided": {"approval_id":"fixture-approval_id","user_id":"fixture-user_id","token_id":"fixture-token_id","token_name":"fixture-token_name","tool":"fixture-tool","status":"pending","first":false},
  "approval.requested": {"approval_id":"fixture-approval_id","user_id":"fixture-user_id","token_id":"fixture-token_id","token_name":"fixture-token_name","tool":"fixture-tool","status":"pending","first":false},
  "attachment.added": {"attachment_id":"fixture-attachment_id","name":"fixture-name","ticket_id":"fixture-ticket_id","doc_id":"fixture-doc_id","uploaded_by":"fixture-uploaded_by","actor_id":"fixture-actor_id"},
  "attachment.deleted": {"attachment_id":"fixture-attachment_id","name":"fixture-name","ticket_id":"fixture-ticket_id","doc_id":"fixture-doc_id","uploaded_by":"fixture-uploaded_by","actor_id":"fixture-actor_id"},
  "auto_play.breaker_reset": {"id":"fixture-id","workspace_id":"fixture-workspace_id","project_id":"fixture-project_id","play_id":"fixture-play_id","play_label":"fixture-play_label","target_type":"ticket","target_id":"fixture-target_id","tripped":false,"reason":"fixture-reason","tripped_at":"2026-01-01T00:00:00Z","reset_by":"fixture-reset_by","reset_at":"2026-01-01T00:00:00Z"},
  "auto_play.breaker_tripped": {"id":"fixture-id","workspace_id":"fixture-workspace_id","project_id":"fixture-project_id","play_id":"fixture-play_id","play_label":"fixture-play_label","target_type":"ticket","target_id":"fixture-target_id","tripped":false,"reason":"fixture-reason","tripped_at":"2026-01-01T00:00:00Z","reset_by":"fixture-reset_by","reset_at":"2026-01-01T00:00:00Z"},
  "auto_play.cap_crossed": {"workspace_id":"fixture-workspace_id","monthly_runs":1,"used":1,"percent":1,"month_start":"2026-01-01T00:00:00Z","people":["fixture-people"]},
  "auto_play.caps_updated": {"workspace_id":"fixture-workspace_id","monthly_runs":1,"breaker_runs":1,"used_this_month":1,"month_start":"2026-01-01T00:00:00Z","updated_by":"fixture-updated_by"},
  "auto_play.created": {"auto_play":{"id":"fixture-id","play_id":"fixture-play_id","workspace_id":"fixture-workspace_id","enabled":false,"moment":"ticket.unblocked","moment_stage":"backlog","schedule":{"cron":"fixture-cron","timezone":"fixture-timezone","stop_at":"fixture-stop_at","max_runs":1},"one_at_a_time":false,"resource":"fixture-resource","conditions":{"match":"all","groups":[{"match":"all","rules":[{"field":"type","op":"is","values":["fixture-values"]}]}]},"priority":{"rules":[{"level":"high","when":{"match":"all","rules":[{"field":"type","op":"is","values":["fixture-values"]}]}}],"otherwise":"high"},"once_within_minutes":1,"run_on":"developer","run_as":"fixture-run_as","computer_rule":{"labels_in":["fixture-labels_in"],"labels_out":["fixture-labels_out"],"ids":["fixture-ids"]},"computer_ids":["fixture-computer_ids"],"computer_id":"fixture-computer_id","memory_ids":["fixture-memory_ids"],"created_by":"fixture-created_by","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z"}},
  "auto_play.deleted": {"id":"fixture-id","play_id":"fixture-play_id","workspace_id":"fixture-workspace_id"},
  "auto_play.limits_updated": {"workspace_id":"fixture-workspace_id","daily_cap_per_ticket":1,"runs_at_once_per_person":1},
  "auto_play.sweep_finished": {"sweep":{"id":"fixture-id","workspace_id":"fixture-workspace_id","auto_play_id":"fixture-auto_play_id","play_id":"fixture-play_id","play_label":"fixture-play_label","fired_at":"2026-01-01T00:00:00Z","start_by":"2026-01-01T00:00:00Z","matched":1,"over_cap":1,"counts":{"finished":1,"asked":1,"failed":1,"skipped":1,"didnt_run":1},"finished_at":"2026-01-01T00:00:00Z"},"people":["fixture-people"]},
  "auto_play.sweep_started": {"sweep":{"id":"fixture-id","workspace_id":"fixture-workspace_id","auto_play_id":"fixture-auto_play_id","play_id":"fixture-play_id","play_label":"fixture-play_label","fired_at":"2026-01-01T00:00:00Z","start_by":"2026-01-01T00:00:00Z","matched":1,"over_cap":1,"counts":{"finished":1,"asked":1,"failed":1,"skipped":1,"didnt_run":1},"finished_at":"2026-01-01T00:00:00Z"},"people":["fixture-people"]},
  "auto_play.updated": {"auto_play":{"id":"fixture-id","play_id":"fixture-play_id","workspace_id":"fixture-workspace_id","enabled":false,"moment":"ticket.unblocked","moment_stage":"backlog","schedule":{"cron":"fixture-cron","timezone":"fixture-timezone","stop_at":"fixture-stop_at","max_runs":1},"one_at_a_time":false,"resource":"fixture-resource","conditions":{"match":"all","groups":[{"match":"all","rules":[{"field":"type","op":"is","values":["fixture-values"]}]}]},"priority":{"rules":[{"level":"high","when":{"match":"all","rules":[{"field":"type","op":"is","values":["fixture-values"]}]}}],"otherwise":"high"},"once_within_minutes":1,"run_on":"developer","run_as":"fixture-run_as","computer_rule":{"labels_in":["fixture-labels_in"],"labels_out":["fixture-labels_out"],"ids":["fixture-ids"]},"computer_ids":["fixture-computer_ids"],"computer_id":"fixture-computer_id","memory_ids":["fixture-memory_ids"],"created_by":"fixture-created_by","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z"}},
  "automation.changed": {"workspace_id":"fixture-workspace_id","automation_id":"fixture-automation_id","actor_id":"fixture-actor_id"},
  "automation.event_skipped": {"workspace_id":"fixture-workspace_id","automation_id":"fixture-automation_id","name":"fixture-name","event_id":"fixture-event_id","event_topic":"fixture-event_topic"},
  "automation.host_changed": {"host_id":"fixture-host_id","machine":"fixture-machine"},
  "botwebhook.created": {"botwebhook_id":"fixture-botwebhook_id","conversation_id":"fixture-conversation_id","workspace_id":"fixture-workspace_id","name":"fixture-name","actor_id":"fixture-actor_id","changes":["renamed"],"members_only":false},
  "botwebhook.deleted": {"botwebhook_id":"fixture-botwebhook_id","conversation_id":"fixture-conversation_id","workspace_id":"fixture-workspace_id","name":"fixture-name","actor_id":"fixture-actor_id","changes":["renamed"],"members_only":false},
  "botwebhook.restored": {"botwebhook_id":"fixture-botwebhook_id","conversation_id":"fixture-conversation_id","workspace_id":"fixture-workspace_id","name":"fixture-name","actor_id":"fixture-actor_id","changes":["renamed"],"members_only":false},
  "botwebhook.updated": {"botwebhook_id":"fixture-botwebhook_id","conversation_id":"fixture-conversation_id","workspace_id":"fixture-workspace_id","name":"fixture-name","actor_id":"fixture-actor_id","changes":["renamed"],"members_only":false},
  "calendar.booking_page_changed": {"user_id":"fixture-user_id"},
  "calendar.feed_changed": {"user_id":"fixture-user_id","on":false},
  "call_notes.changed": {"conversation_id":"fixture-conversation_id","transcript_id":"fixture-transcript_id","running":false,"members_only":false},
  "call_notes.ready": {"conversation_id":"fixture-conversation_id","transcript_id":"fixture-transcript_id","meeting_id":"fixture-meeting_id","started_by":"fixture-started_by","started_at":"2026-01-01T00:00:00Z","ended_at":"2026-01-01T00:00:00Z","lines":1,"members_only":false},
  "category.created": {"category":{"id":"fixture-id","project_id":"fixture-project_id","name":"fixture-name","position":1,"color":"fixture-color","starts_on":"fixture-starts_on","ends_on":"fixture-ends_on","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z"}},
  "category.deleted": {"category":{"id":"fixture-id","project_id":"fixture-project_id","name":"fixture-name","position":1,"color":"fixture-color","starts_on":"fixture-starts_on","ends_on":"fixture-ends_on","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z"}},
  "category.reordered": {"project_id":"fixture-project_id","category_ids":["fixture-category_ids"],"actor_id":"fixture-actor_id"},
  "category.updated": {"category":{"id":"fixture-id","project_id":"fixture-project_id","name":"fixture-name","position":1,"color":"fixture-color","starts_on":"fixture-starts_on","ends_on":"fixture-ends_on","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z"}},
  "chat.bot_message.posted": {"workspace_id":"fixture-workspace_id","conversation_id":"fixture-conversation_id","message_id":"fixture-message_id","bot_id":"fixture-bot_id","bot_name":"fixture-bot_name","author_name":"fixture-author_name","content":"fixture-content","embeds":[],"posted_at":"2026-01-01T00:00:00Z","members_only":false},
  "chat.conversation.created": {"conversation":{"id":"fixture-id","workspace_id":"fixture-workspace_id","kind":"fixture-kind","name":"fixture-name","ticket_id":"fixture-ticket_id","doc_id":"fixture-doc_id","doc_title":"fixture-doc_title","ticket_key":"fixture-ticket_key","ticket_title":"fixture-ticket_title","last_message_at":"2026-01-01T00:00:00Z","last_message":"fixture-last_message","last_author_id":"fixture-last_author_id","last_author_kind":"fixture-last_author_kind","last_author_name":"fixture-last_author_name","project_id":"fixture-project_id","stack_id":"fixture-stack_id","parent_message_id":"fixture-parent_message_id","created_by":"fixture-created_by","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z","general":false,"private":false,"participant_ids":["fixture-participant_ids"]},"members_only":false},
  "chat.conversation.deleted": {"conversation_id":"fixture-conversation_id","workspace_id":"fixture-workspace_id","kind":"channel","name":"fixture-name","actor_id":"fixture-actor_id","private":false,"member_ids":["fixture-member_ids"],"members_only":false},
  "chat.conversation.members_changed": {"conversation_id":"fixture-conversation_id","workspace_id":"fixture-workspace_id","private":false,"added_user_ids":["fixture-added_user_ids"],"removed_user_ids":["fixture-removed_user_ids"],"actor_id":"fixture-actor_id","members_only":false},
  "chat.conversation.read": {"user_id":"fixture-user_id","conversation_id":"fixture-conversation_id","members_only":false},
  "chat.conversation.updated": {"conversation_id":"fixture-conversation_id","workspace_id":"fixture-workspace_id","kind":"channel","name":"fixture-name","previous_name":"fixture-previous_name","actor_id":"fixture-actor_id","members_only":false},
  "chat.message.created": {"message":{"id":"fixture-id","conversation_id":"fixture-conversation_id","author_id":"fixture-author_id","author_kind":"fixture-author_kind","body":"fixture-body","mentions":[{"kind":"fixture-kind","handle":"fixture-handle"}],"attachment_id":"fixture-attachment_id","edited_at":"2026-01-01T00:00:00Z","deleted_at":"2026-01-01T00:00:00Z","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z","reactions":[{"emoji":"fixture-emoji","user_ids":["fixture-user_ids"]}],"handoffs":[{"id":"fixture-id","driver":"fixture-driver","model":"fixture-model","title":"fixture-title","prompt":"fixture-prompt","state":"fixture-state","reply":"fixture-reply","steps":[{"kind":"fixture-kind","call_id":"fixture-call_id","tool":"fixture-tool","summary":"fixture-summary","detail":"fixture-detail","at":"2026-01-01T00:00:00Z"}]}],"via":"fixture-via","author_name":"fixture-author_name","author_avatar_url":"fixture-author_avatar_url","embeds":null,"ticket_id":"fixture-ticket_id","ticket_key":"fixture-ticket_key","ticket_title":"fixture-ticket_title","anchor":"fixture-anchor","diff_line":{"repo":"fixture-repo","number":1,"path":"fixture-path","line":1,"side":"new","commit":"fixture-commit"},"reply_to":"fixture-reply_to","resolved_at":"2026-01-01T00:00:00Z","resolved_by":"fixture-resolved_by","ask":{"target_id":"fixture-target_id","status":"asked","decided_at":"2026-01-01T00:00:00Z","reply_message_id":"fixture-reply_message_id"}},"members_only":false,"workspace_id":"fixture-workspace_id","queue":false,"computer_id":"fixture-computer_id","ask_id":"fixture-ask_id"},
  "chat.message.deleted": {"conversation_id":"fixture-conversation_id","message_id":"fixture-message_id","deleted_at":"2026-01-01T00:00:00Z","members_only":false,"workspace_id":"fixture-workspace_id"},
  "chat.message.reactions_changed": {"conversation_id":"fixture-conversation_id","message_id":"fixture-message_id","user_id":"fixture-user_id","emoji":"fixture-emoji","reacted":false,"members_only":false},
  "chat.message.updated": {"message":{"id":"fixture-id","conversation_id":"fixture-conversation_id","author_id":"fixture-author_id","author_kind":"fixture-author_kind","body":"fixture-body","mentions":[{"kind":"fixture-kind","handle":"fixture-handle"}],"attachment_id":"fixture-attachment_id","edited_at":"2026-01-01T00:00:00Z","deleted_at":"2026-01-01T00:00:00Z","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z","reactions":[{"emoji":"fixture-emoji","user_ids":["fixture-user_ids"]}],"handoffs":[{"id":"fixture-id","driver":"fixture-driver","model":"fixture-model","title":"fixture-title","prompt":"fixture-prompt","state":"fixture-state","reply":"fixture-reply","steps":[{"kind":"fixture-kind","call_id":"fixture-call_id","tool":"fixture-tool","summary":"fixture-summary","detail":"fixture-detail","at":"2026-01-01T00:00:00Z"}]}],"via":"fixture-via","author_name":"fixture-author_name","author_avatar_url":"fixture-author_avatar_url","embeds":null,"ticket_id":"fixture-ticket_id","ticket_key":"fixture-ticket_key","ticket_title":"fixture-ticket_title","anchor":"fixture-anchor","diff_line":{"repo":"fixture-repo","number":1,"path":"fixture-path","line":1,"side":"new","commit":"fixture-commit"},"reply_to":"fixture-reply_to","resolved_at":"2026-01-01T00:00:00Z","resolved_by":"fixture-resolved_by","ask":{"target_id":"fixture-target_id","status":"asked","decided_at":"2026-01-01T00:00:00Z","reply_message_id":"fixture-reply_message_id"}},"members_only":false,"mentioned_handles":["fixture-mentioned_handles"]},
  "chat.scheduled_message.changed": {"id":"fixture-id","conversation_id":"fixture-conversation_id","workspace_id":"fixture-workspace_id","user_id":"fixture-user_id","removed":false,"members_only":false},
  "computer.facts_changed": {"computer_id":"fixture-computer_id","user_id":"fixture-user_id","facts_at":"2026-01-01T00:00:00Z","members_only":false},
  "computer.grant_changed": {"computer_id":"fixture-computer_id","owner_id":"fixture-owner_id","user_id":"fixture-user_id","permissions":["fixture-permissions"],"actor_id":"fixture-actor_id","members_only":false},
  "computer.harness_switched": {"computer_id":"fixture-computer_id","user_id":"fixture-user_id","from_kind":"fixture-from_kind","to_kind":"fixture-to_kind","harness_version":"fixture-harness_version","members_only":false},
  "computer.move_requested": {"computer_id":"fixture-computer_id","user_id":"fixture-user_id","members_only":false},
  "computer.pair_failed": {"computer_id":"fixture-computer_id","user_id":"fixture-user_id","members_only":false},
  "computer.paired": {"computer_id":"fixture-computer_id","user_id":"fixture-user_id","server_url":"fixture-server_url","harness_version":"fixture-harness_version","token_expires_at":"2026-01-01T00:00:00Z","members_only":false},
  "computer.placement_changed": {"user_id":"fixture-user_id","members_only":false},
  "computer.presence_changed": {"computer_id":"fixture-computer_id","user_id":"fixture-user_id","state":"fixture-state","members_only":false},
  "computer.removed": {"computer_id":"fixture-computer_id","user_id":"fixture-user_id","members_only":false},
  "computer.sessions_changed": {"computer_id":"fixture-computer_id","user_id":"fixture-user_id","shown":false,"members_only":false},
  "computer.setup_confirmed": {"computer_id":"fixture-computer_id","user_id":"fixture-user_id","provider":"fixture-provider","confirmed_at":"2026-01-01T00:00:00Z","skills":["fixture-skills"],"members_only":false},
  "computer.setup_finished": {"computer_id":"fixture-computer_id","user_id":"fixture-user_id","run_id":"fixture-run_id","confirmed":false,"providers":[{"provider":"fixture-provider","state":"running","status":"fixture-status"}],"members_only":false},
  "computer.setup_turn_activity": {"computer_id":"fixture-computer_id","user_id":"fixture-user_id","run_id":"fixture-run_id","turn_id":"fixture-turn_id","provider":"fixture-provider","status":"fixture-status","call_id":"fixture-call_id","kind":"tool_call","tool":"fixture-tool","text":"fixture-text","at":"2026-01-01T00:00:00Z","members_only":false},
  "computer.setup_turn_changed": {"computer_id":"fixture-computer_id","user_id":"fixture-user_id","run_id":"fixture-run_id","turn_id":"fixture-turn_id","provider":"fixture-provider","provider_name":"fixture-provider_name","model":"fixture-model","state":"running","status":"fixture-status","started_at":"2026-01-01T00:00:00Z","ended_at":"2026-01-01T00:00:00Z","members_only":false},
  "computer.setup_unconfirmed": {"computer_id":"fixture-computer_id","user_id":"fixture-user_id","provider":"fixture-provider","confirmed_at":"2026-01-01T00:00:00Z","skills":["fixture-skills"],"members_only":false},
  "computer.shell_job_changed": {"job_id":"fixture-job_id","computer_id":"fixture-computer_id","owner_id":"fixture-owner_id","user_id":"fixture-user_id","status":"fixture-status","members_only":false},
  "computer.team_sessions_changed": {"project_ids":["fixture-project_ids"],"ticket_project_id":"fixture-ticket_project_id","members_only":false},
  "computer.tunnel_created": {"computer_id":"fixture-computer_id","user_id":"fixture-user_id","tunnel_id":"fixture-tunnel_id","hostname":"fixture-hostname","members_only":false},
  "computer.tunnel_removed": {"computer_id":"fixture-computer_id","user_id":"fixture-user_id","tunnel_id":"fixture-tunnel_id","hostname":"fixture-hostname","members_only":false},
  "computer.tunnel_status_changed": {"computer_id":"fixture-computer_id","user_id":"fixture-user_id","tunnel":"fixture-tunnel","harness_reachable":false,"harness_version":"fixture-harness_version","members_only":false},
  "connector.changed": {"connector_id":"fixture-connector_id"},
  "deploy.build_completed": {"id":"fixture-id","status":"fixture-status","artifacts":["fixture-artifacts"],"error":"fixture-error"},
  "deploy.build_progress": {"id":"fixture-id","step":1,"total":1,"log":"fixture-log"},
  "deploy.build_started": {"id":"fixture-id","total":1,"log":"fixture-log"},
  "deploy.cancel_requested": {"id":"fixture-id"},
  "deploy.deploy_progress": {"id":"fixture-id","phase":"fixture-phase","log":"fixture-log"},
  "deploy.log": {"id":"fixture-id","phase":"checkout","log":"fixture-log","ts":1},
  "deploy.requested": {"id":"fixture-id","kind":"build","service":"fixture-service","target":"fixture-target","image":"fixture-image","env":{},"strategy":"fixture-strategy","repo":"fixture-repo","ref":"fixture-ref","compose_path":"fixture-compose_path","compose_file":"fixture-compose_file","new_volumes":["fixture-new_volumes"],"stack_id":"fixture-stack_id","keep_images":["fixture-keep_images"],"reuse_image":"fixture-reuse_image","build_on":"fixture-build_on","network":"fixture-network","ports":["fixture-ports"],"mounts":["fixture-mounts"],"command":["fixture-command"],"dockerfile":"fixture-dockerfile","railpack":{"language":"fixture-language","build_command":"fixture-build_command","start_command":"fixture-start_command","port":1,"variables":["fixture-variables"]},"stack_slug":"fixture-stack_slug","stack_root":"fixture-stack_root","gateway_container":"fixture-gateway_container","join_networks":["fixture-join_networks"],"swap_services":["fixture-swap_services"],"own_containers":["fixture-own_containers"],"triggered_by":"fixture-triggered_by","requested_at":"2026-01-01T00:00:00Z","secret_managers":["fixture-secret_managers"]},
  "deploy.retried": {"id":"fixture-id","retry_of":"fixture-retry_of","stack_id":"fixture-stack_id","ref":"fixture-ref","image":"fixture-image"},
  "deploy.status_changed": {"id":"fixture-id","status":"pending","error":"fixture-error","address":"fixture-address","commit":"fixture-commit","built_with":"fixture-built_with","services":[{"name":"fixture-name","container_name":"fixture-container_name","image":"fixture-image","status":"fixture-status","networks":[{"name":"fixture-name","address":"fixture-address","gateway_container":"fixture-gateway_container","join_networks":["fixture-join_networks"]}],"ports":["fixture-ports"],"healthcheck":false,"done":false}],"services_partial":false,"old_serves":false},
  "deploy.updated": {"id":"fixture-id","status":"pending","stack_id":"fixture-stack_id","created_at":"2026-01-01T00:00:00Z"},
  "dns.exposure_changed": {"exposure_id":"fixture-exposure_id","gateway_id":"fixture-gateway_id","hostname":"fixture-hostname","service":"fixture-service","port":1,"action":"created"},
  "dns.gateway_changed": {"gateway_id":"fixture-gateway_id","kind":"fixture-kind","docker_network":"fixture-docker_network","action":"created"},
  "dns.record_changed": {"zone_id":"fixture-zone_id","zone":"fixture-zone","record_id":"fixture-record_id","action":"created","type":"fixture-type","name":"fixture-name","service":"fixture-service"},
  "dns.trial_changed": {"trial_id":"fixture-trial_id","gateway_id":"fixture-gateway_id","exposure_id":"fixture-exposure_id","label":"fixture-label","deadline":"2026-01-01T00:00:00Z","action":"pending"},
  "dns.trial_settings_changed": {"enabled":false,"window_seconds":1,"actor_id":"fixture-actor_id"},
  "dns.tunnel_changed": {"tunnel_id":"fixture-tunnel_id","name":"fixture-name","action":"created","hostname":"fixture-hostname","service":"fixture-service"},
  "doc.change_accepted": {"doc":{"id":"fixture-id","project_id":"fixture-project_id","title":"fixture-title"},"change_request_id":"fixture-change_request_id","state":"fixture-state","proposed_by":"fixture-proposed_by","actor_id":"fixture-actor_id"},
  "doc.change_declined": {"doc":{"id":"fixture-id","project_id":"fixture-project_id","title":"fixture-title"},"change_request_id":"fixture-change_request_id","state":"fixture-state","proposed_by":"fixture-proposed_by","actor_id":"fixture-actor_id"},
  "doc.change_proposed": {"doc":{"id":"fixture-id","project_id":"fixture-project_id","title":"fixture-title"},"change_request_id":"fixture-change_request_id","state":"fixture-state","proposed_by":"fixture-proposed_by","actor_id":"fixture-actor_id"},
  "doc.clarification.answer_cleared": {"doc":{"id":"fixture-id","project_id":"fixture-project_id","title":"fixture-title"},"round":1,"question_id":"fixture-question_id","question":"fixture-question","author_id":"fixture-author_id","at":"2026-01-01T00:00:00Z"},
  "doc.clarification.answer_saved": {"doc":{"id":"fixture-id","project_id":"fixture-project_id","title":"fixture-title"},"round":1,"question_id":"fixture-question_id","question":"fixture-question","author_id":"fixture-author_id","at":"2026-01-01T00:00:00Z"},
  "doc.clarification.anything_else_saved": {"doc":{"id":"fixture-id","project_id":"fixture-project_id","title":"fixture-title"},"round":1,"started_by":"fixture-started_by","actor_id":"fixture-actor_id","removed":false},
  "doc.clarification.closed": {"doc":{"id":"fixture-id","project_id":"fixture-project_id","title":"fixture-title"},"round":1,"started_by":"fixture-started_by","actor_id":"fixture-actor_id","removed":false},
  "doc.clarification.round_answered": {"doc":{"id":"fixture-id","project_id":"fixture-project_id","title":"fixture-title"},"round":1,"started_by":"fixture-started_by","actor_id":"fixture-actor_id","removed":false},
  "doc.clarification.round_ended": {"doc":{"id":"fixture-id","project_id":"fixture-project_id","title":"fixture-title"},"round":1,"started_by":"fixture-started_by","actor_id":"fixture-actor_id","removed":false},
  "doc.clarification.round_posted": {"doc":{"id":"fixture-id","project_id":"fixture-project_id","title":"fixture-title"},"round":1,"started_by":"fixture-started_by","actor_id":"fixture-actor_id","removed":false,"question_count":1,"no_gaps":false},
  "doc.clarification.round_started": {"doc":{"id":"fixture-id","project_id":"fixture-project_id","title":"fixture-title"},"round":1,"started_by":"fixture-started_by","actor_id":"fixture-actor_id","removed":false},
  "doc.created": {"doc":{"id":"fixture-id","title":"fixture-title","body":"fixture-body","project_id":"fixture-project_id","folder_id":"fixture-folder_id","version":1,"archived":false,"locked":false,"created_by":"fixture-created_by","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z"},"actor_id":"fixture-actor_id","mentioned_user_ids":["fixture-mentioned_user_ids"]},
  "doc.deleted": {"id":"fixture-id","title":"fixture-title","project_id":"fixture-project_id"},
  "doc.folder.created": {"folder":{"id":"fixture-id","project_id":"fixture-project_id","parent_id":"fixture-parent_id","name":"fixture-name","is_default":false,"review_required":false,"created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z","public":{"site":"fixture-site","url":"fixture-url","indexable":false,"published_by":"fixture-published_by","published_at":"2026-01-01T00:00:00Z"}},"actor_id":"fixture-actor_id"},
  "doc.folder.deleted": {"folder":{"id":"fixture-id","project_id":"fixture-project_id","parent_id":"fixture-parent_id","name":"fixture-name","is_default":false,"review_required":false,"created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z","public":{"site":"fixture-site","url":"fixture-url","indexable":false,"published_by":"fixture-published_by","published_at":"2026-01-01T00:00:00Z"}},"moved_to_folder_id":"fixture-moved_to_folder_id","actor_id":"fixture-actor_id"},
  "doc.folder.updated": {"folder":{"id":"fixture-id","project_id":"fixture-project_id","parent_id":"fixture-parent_id","name":"fixture-name","is_default":false,"review_required":false,"created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z","public":{"site":"fixture-site","url":"fixture-url","indexable":false,"published_by":"fixture-published_by","published_at":"2026-01-01T00:00:00Z"}},"previous_name":"fixture-previous_name","previous_parent_id":"fixture-previous_parent_id","actor_id":"fixture-actor_id"},
  "doc.mirror.changed": {"project_id":"fixture-project_id"},
  "doc.mirror.push_failed": {"project_id":"fixture-project_id","repository":"fixture-repository","path":"fixture-path","error":"fixture-error","updated_by":"fixture-updated_by"},
  "doc.moved": {"doc":{"id":"fixture-id","title":"fixture-title","body":"fixture-body","project_id":"fixture-project_id","folder_id":"fixture-folder_id","version":1,"archived":false,"locked":false,"created_by":"fixture-created_by","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z"},"from_folder_id":"fixture-from_folder_id","actor_id":"fixture-actor_id"},
  "doc.restored": {"doc":{"id":"fixture-id","title":"fixture-title","body":"fixture-body","project_id":"fixture-project_id","folder_id":"fixture-folder_id","version":1,"archived":false,"locked":false,"created_by":"fixture-created_by","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z"},"folder_gone":false,"actor_id":"fixture-actor_id"},
  "doc.settled": {"doc":{"id":"fixture-id","project_id":"fixture-project_id","title":"fixture-title"},"first":false,"actor_id":"fixture-actor_id"},
  "doc.share_link.created": {"link":{"id":"fixture-id","doc_id":"fixture-doc_id","created_by":"fixture-created_by","created_at":"2026-01-01T00:00:00Z","expires_at":"2026-01-01T00:00:00Z","last_used_on":"fixture-last_used_on"},"project_id":"fixture-project_id","actor_id":"fixture-actor_id"},
  "doc.share_link.revoked": {"link":{"id":"fixture-id","doc_id":"fixture-doc_id"},"project_id":"fixture-project_id","actor_id":"fixture-actor_id"},
  "doc.trashed": {"id":"fixture-id","project_id":"fixture-project_id","actor_id":"fixture-actor_id","purge_at":"2026-01-01T00:00:00Z"},
  "doc.updated": {"doc":{"id":"fixture-id","title":"fixture-title","body":"fixture-body","project_id":"fixture-project_id","folder_id":"fixture-folder_id","version":1,"archived":false,"locked":false,"created_by":"fixture-created_by","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z"},"actor_id":"fixture-actor_id","mentioned_user_ids":["fixture-mentioned_user_ids"],"lock_changed":false},
  "doc.watchers.changed": {"doc":{"id":"fixture-id","project_id":"fixture-project_id","title":"fixture-title"},"user_id":"fixture-user_id","watching":false},
  "due_date.reminder_due": {"ticket_id":"fixture-ticket_id","project_id":"fixture-project_id","workspace_id":"fixture-workspace_id","key":"fixture-key","title":"fixture-title","due_on":"fixture-due_on","user_ids":["fixture-user_ids"]},
  "error.group_created": {"group_id":"fixture-group_id","stack_id":"fixture-stack_id","project_id":"fixture-project_id","title":"fixture-title","status":"open","count":1,"ticket_id":"fixture-ticket_id","actor_id":"fixture-actor_id","deploy_id":"fixture-deploy_id","commit":"fixture-commit"},
  "error.group_updated": {"group_id":"fixture-group_id","stack_id":"fixture-stack_id","project_id":"fixture-project_id","title":"fixture-title","status":"open","count":1,"ticket_id":"fixture-ticket_id","actor_id":"fixture-actor_id","deploy_id":"fixture-deploy_id","commit":"fixture-commit"},
  "error.regressed": {"group_id":"fixture-group_id","stack_id":"fixture-stack_id","project_id":"fixture-project_id","title":"fixture-title","status":"open","count":1,"ticket_id":"fixture-ticket_id","actor_id":"fixture-actor_id","deploy_id":"fixture-deploy_id","commit":"fixture-commit"},
  "error.tracking_changed": {"stack_id":"fixture-stack_id","project_id":"fixture-project_id","enabled":false},
  "export.completed": {"user_id":"fixture-user_id","workspace_id":"fixture-workspace_id","export":{"id":"fixture-id","workspace_id":"fixture-workspace_id","project_id":"fixture-project_id","state":"queued","created_by":"fixture-created_by","counts":{"tickets":1,"comments":1,"docs":1,"files":1},"size":1,"error":"fixture-error","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z","expires_at":"2026-01-01T00:00:00Z","download_url":"fixture-download_url"}},
  "export.failed": {"user_id":"fixture-user_id","workspace_id":"fixture-workspace_id","export":{"id":"fixture-id","workspace_id":"fixture-workspace_id","project_id":"fixture-project_id","state":"queued","created_by":"fixture-created_by","counts":{"tickets":1,"comments":1,"docs":1,"files":1},"size":1,"error":"fixture-error","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z","expires_at":"2026-01-01T00:00:00Z","download_url":"fixture-download_url"}},
  "git.branch_deleted": {"owner":"fixture-owner","repo":"fixture-repo","branch":"fixture-branch"},
  "git.check_run": {"owner":"fixture-owner","repo":"fixture-repo","run":{"id":1,"name":"fixture-name","head_sha":"fixture-head_sha","status":"fixture-status","conclusion":"fixture-conclusion","html_url":"fixture-html_url"},"pr_numbers":[1]},
  "git.issue": {"owner":"fixture-owner","repo":"fixture-repo","action":"opened","issue":{"id":1,"number":1,"title":"fixture-title","body":"fixture-body","state":"open","state_reason":"fixture-state_reason","labels":["fixture-labels"],"assignees":["fixture-assignees"],"author":"fixture-author","html_url":"fixture-html_url","updated_at":"2026-01-01T00:00:00Z","comments":1},"sender":{"login":"fixture-login","type":"fixture-type"}},
  "git.issue_comment": {"owner":"fixture-owner","repo":"fixture-repo","issue_number":1,"action":"created","comment":{"id":1,"body":"fixture-body","author":"fixture-author","author_avatar_url":"fixture-author_avatar_url","html_url":"fixture-html_url","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z"},"sender":{"login":"fixture-login","type":"fixture-type"}},
  "git.pr_closed": {"owner":"fixture-owner","repo":"fixture-repo","pr":{"number":1,"title":"fixture-title","body":"fixture-body","state":"fixture-state","merged":false,"head_sha":"fixture-head_sha","base_branch":"fixture-base_branch","author":"fixture-author","linked_ticket_ids":["fixture-linked_ticket_ids"],"head_branch":"fixture-head_branch","updated_at":"2026-01-01T00:00:00Z"}},
  "git.pr_comment": {"owner":"fixture-owner","repo":"fixture-repo","pr":{"number":1},"comment":{"body":"fixture-body","author":"fixture-author"}},
  "git.pr_merged": {"owner":"fixture-owner","repo":"fixture-repo","pr":{"number":1,"title":"fixture-title","body":"fixture-body","state":"fixture-state","merged":false,"head_sha":"fixture-head_sha","base_branch":"fixture-base_branch","author":"fixture-author","linked_ticket_ids":["fixture-linked_ticket_ids"],"head_branch":"fixture-head_branch","updated_at":"2026-01-01T00:00:00Z"}},
  "git.pr_opened": {"owner":"fixture-owner","repo":"fixture-repo","pr":{"number":1,"title":"fixture-title","body":"fixture-body","state":"fixture-state","merged":false,"head_sha":"fixture-head_sha","base_branch":"fixture-base_branch","author":"fixture-author","linked_ticket_ids":["fixture-linked_ticket_ids"],"head_branch":"fixture-head_branch","updated_at":"2026-01-01T00:00:00Z"}},
  "git.pr_review_submitted": {"owner":"fixture-owner","repo":"fixture-repo","pr":{"number":1,"state":"fixture-state","reviewer":"fixture-reviewer","review_id":1,"body":"fixture-body","commit_id":"fixture-commit_id","bot":false,"author_association":"fixture-author_association","fork":false}},
  "git.pr_synchronized": {"owner":"fixture-owner","repo":"fixture-repo","pr":{"number":1,"title":"fixture-title","body":"fixture-body","state":"fixture-state","merged":false,"head_sha":"fixture-head_sha","base_branch":"fixture-base_branch","author":"fixture-author","linked_ticket_ids":["fixture-linked_ticket_ids"],"head_branch":"fixture-head_branch","updated_at":"2026-01-01T00:00:00Z"},"before":"fixture-before"},
  "git.provider_event": {"provider":"fixture-provider","event_type":"fixture-event_type","delivery_id":"fixture-delivery_id","action":"fixture-action","repository":{"id":1,"name":"fixture-name","full_name":"fixture-full_name","owner":"fixture-owner","html_url":"fixture-html_url","default_branch":"fixture-default_branch"},"payload":{},"received_at":"2026-01-01T00:00:00Z"},
  "git.push": {"owner":"fixture-owner","repo":"fixture-repo","branch":"fixture-branch","sha":"fixture-sha","pusher":"fixture-pusher","before":"fixture-before","default_branch":"fixture-default_branch"},
  "git_host.changed": {"id":"fixture-id","workspace_id":"fixture-workspace_id","host":"fixture-host","removed":false},
  "github_link.changed": {"user_id":"fixture-user_id","state":"connected"},
  "identity.linked": {"user_id":"fixture-user_id","provider":"fixture-provider","login":"fixture-login"},
  "identity.unlinked": {"user_id":"fixture-user_id","provider":"fixture-provider","login":"fixture-login"},
  "import.progress": {"user_id":"fixture-user_id","import":{"id":"fixture-id","workspace_id":"fixture-workspace_id","project_id":"fixture-project_id","source":"fixture-source","from":"fixture-from","state":"scanning","created_by":"fixture-created_by","total":1,"done":1,"failed":1,"report":{"tickets":1,"comments":1,"docs":1,"channels":1,"messages":1,"authors":1,"archived":1,"people":[{"login":"fixture-login","email":"fixture-email","username":"fixture-username","name":"fixture-name","member":"fixture-member"}],"statuses":[{"name":"fixture-name","kind":"backlog","column":"fixture-column","new":false}],"skipped":1,"relations_skipped":1,"files_copied":1,"files_linked":1,"unsupported":1,"shortened":1,"failures":[{"kind":"fixture-kind","source_id":"fixture-source_id","title":"fixture-title","error":"fixture-error"}],"error":"fixture-error","cursor":"fixture-cursor","waiting_children":{}},"created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z"}},
  "instance.audit_settings_changed": {"retention_days":1,"stream_url":"fixture-stream_url","stream_enabled":false,"removed":false,"changed_by":"fixture-changed_by","changed_at":"2026-01-01T00:00:00Z"},
  "instance.backup_completed": {"id":"fixture-id","name":"fixture-name","status":"running","origin":"schedule","size_bytes":1,"error":"fixture-error","started_by":"fixture-started_by","started_at":"2026-01-01T00:00:00Z"},
  "instance.backup_failed": {"id":"fixture-id","name":"fixture-name","status":"running","origin":"schedule","size_bytes":1,"error":"fixture-error","started_by":"fixture-started_by","started_at":"2026-01-01T00:00:00Z"},
  "instance.backup_proposal_changed": {"proposal_id":"fixture-proposal_id","state":"waiting","proposed_by":"fixture-proposed_by","token_id":"fixture-token_id","token_name":"fixture-token_name","proposed_at":"2026-01-01T00:00:00Z","changed_by":"fixture-changed_by","changed_at":"2026-01-01T00:00:00Z"},
  "instance.backup_settings_changed": {"enabled":false,"bucket":"fixture-bucket","keep":1,"removed":false,"changed_by":"fixture-changed_by","changed_at":"2026-01-01T00:00:00Z"},
  "instance.backup_started": {"id":"fixture-id","name":"fixture-name","status":"running","origin":"schedule","size_bytes":1,"error":"fixture-error","started_by":"fixture-started_by","started_at":"2026-01-01T00:00:00Z"},
  "instance.branding_changed": {"cleared":false,"changed_by":"fixture-changed_by","changed_at":"2026-01-01T00:00:00Z"},
  "instance.checks_paused": {"paused_since":"2026-01-01T00:00:00Z","hostnames":1,"unreachable":1},
  "instance.checks_resumed": {"paused_since":"2026-01-01T00:00:00Z","hostnames":1,"unreachable":1},
  "instance.failed_events_changed": {"change":"replayed","count":1,"topics":["fixture-topics"],"actor_id":"fixture-actor_id"},
  "instance.image_scans_changed": {"enabled":false,"changed_by":"fixture-changed_by"},
  "instance.license_auto_refresh_changed": {"enabled":false,"changed_by":"fixture-changed_by","changed_at":"2026-01-01T00:00:00Z"},
  "instance.license_changed": {"licensee":"fixture-licensee","features":["fixture-features"],"expires_at":"2026-01-01T00:00:00Z","removed":false,"changed_by":"fixture-changed_by","changed_at":"2026-01-01T00:00:00Z"},
  "instance.play_traces_changed": {"enabled":false,"changed_by":"fixture-changed_by"},
  "instance.private_targets_changed": {"enabled":false},
  "instance.restore_changed": {"name":"fixture-name","state":"preparing","error":"fixture-error","kept_as":"fixture-kept_as","requested_by":"fixture-requested_by","changed_at":"2026-01-01T00:00:00Z"},
  "instance.saml_changed": {"display_name":"fixture-display_name","entity_id":"fixture-entity_id","only":false,"removed":false,"changed_by":"fixture-changed_by","changed_at":"2026-01-01T00:00:00Z"},
  "instance.search_index_changed": {"state":"off","changed_by":"fixture-changed_by"},
  "instance.settings_changed": {"setting":"address"},
  "instance.speech_service_changed": {"set":false,"changed_by":"fixture-changed_by","changed_at":"2026-01-01T00:00:00Z"},
  "instance.sso_changed": {"display_name":"fixture-display_name","issuer_url":"fixture-issuer_url","only":false,"removed":false,"changed_by":"fixture-changed_by","changed_at":"2026-01-01T00:00:00Z"},
  "instance.sso_expected_changed": {"account_id":"fixture-account_id","email":"fixture-email","removed":false,"used":false,"changed_by":"fixture-changed_by","changed_at":"2026-01-01T00:00:00Z"},
  "instance.upgrade_changed": {"id":"fixture-id","from_version":"fixture-from_version","to_version":"fixture-to_version","status":"pending","error":"fixture-error","requested_by":"fixture-requested_by","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z"},
  "instance.upgrade_requested": {"id":"fixture-id","version":"fixture-version"},
  "instance_template.updated": {"kind":"interview","key":"fixture-key","author_id":"fixture-author_id","updated_at":"2026-01-01T00:00:00Z","reset":false,"deleted":false},
  "integration.changed": {"install_id":"fixture-install_id","actor_id":"fixture-actor_id"},
  "integration.deliveries_retried": {"install_id":"fixture-install_id","actor_id":"fixture-actor_id"},
  "integration.permissions_changed": {"install_id":"fixture-install_id","scopes":["fixture-scopes"],"actor_id":"fixture-actor_id"},
  "interview_answer.cleared": {"workspace_id":"fixture-workspace_id","project_id":"fixture-project_id","round":1,"question":"fixture-question","author_id":"fixture-author_id","at":"2026-01-01T00:00:00Z"},
  "interview_answer.saved": {"workspace_id":"fixture-workspace_id","project_id":"fixture-project_id","round":1,"question":"fixture-question","author_id":"fixture-author_id","at":"2026-01-01T00:00:00Z"},
  "interview_draft.dismissed": {"workspace_id":"fixture-workspace_id","project_id":"fixture-project_id","draft_id":"fixture-draft_id","question":"fixture-question","author_id":"fixture-author_id","at":"2026-01-01T00:00:00Z"},
  "interview_draft.saved": {"workspace_id":"fixture-workspace_id","project_id":"fixture-project_id","draft_id":"fixture-draft_id","question":"fixture-question","author_id":"fixture-author_id","at":"2026-01-01T00:00:00Z"},
  "interview_source.added": {"workspace_id":"fixture-workspace_id","project_id":"fixture-project_id","source_id":"fixture-source_id","kind":"path","stance":"follow","author_id":"fixture-author_id","at":"2026-01-01T00:00:00Z"},
  "interview_source.changed": {"workspace_id":"fixture-workspace_id","project_id":"fixture-project_id","source_id":"fixture-source_id","kind":"path","stance":"follow","author_id":"fixture-author_id","at":"2026-01-01T00:00:00Z"},
  "interview_source.removed": {"workspace_id":"fixture-workspace_id","project_id":"fixture-project_id","source_id":"fixture-source_id","kind":"path","stance":"follow","author_id":"fixture-author_id","at":"2026-01-01T00:00:00Z"},
  "interview_template.updated": {"workspace_id":"fixture-workspace_id","author_id":"fixture-author_id","updated_at":"2026-01-01T00:00:00Z"},
  "invitation.created": {"invitation_id":"fixture-invitation_id","actor_id":"fixture-actor_id","user_id":"fixture-user_id","workspace_id":"fixture-workspace_id","reason":"fixture-reason","role_ids_added":["fixture-role_ids_added"]},
  "invitation.deleted": {"invitation_id":"fixture-invitation_id","actor_id":"fixture-actor_id","user_id":"fixture-user_id","workspace_id":"fixture-workspace_id","reason":"fixture-reason","role_ids_added":["fixture-role_ids_added"]},
  "invitation.redeemed": {"invitation_id":"fixture-invitation_id","actor_id":"fixture-actor_id","user_id":"fixture-user_id","workspace_id":"fixture-workspace_id","reason":"fixture-reason","role_ids_added":["fixture-role_ids_added"]},
  "invitation.revoked": {"invitation_id":"fixture-invitation_id","actor_id":"fixture-actor_id","user_id":"fixture-user_id","workspace_id":"fixture-workspace_id","reason":"fixture-reason","role_ids_added":["fixture-role_ids_added"]},
  "machine.deleted": {"machine_id":"fixture-machine_id","name":"fixture-name","user_ids":["fixture-user_ids"]},
  "machine.metrics_sampled": {"machine_id":"fixture-machine_id","minute":"2026-01-01T00:00:00Z","disk_used_percent":1,"memory_used_percent":1},
  "machine.threshold_crossed": {"machine_id":"fixture-machine_id","machine_name":"fixture-machine_name","metric":"disk","used_percent":1,"limit_percent":1,"window_minutes":1,"started_at":"2026-01-01T00:00:00Z","ended_at":"2026-01-01T00:00:00Z"},
  "machine.threshold_recovered": {"machine_id":"fixture-machine_id","machine_name":"fixture-machine_name","metric":"disk","used_percent":1,"limit_percent":1,"window_minutes":1,"started_at":"2026-01-01T00:00:00Z","ended_at":"2026-01-01T00:00:00Z"},
  "machine.updated": {"machine_id":"fixture-machine_id"},
  "mail.dropped": {"project_id":"fixture-project_id","reason":"fixture-reason"},
  "mail.failed": {"message_id":"fixture-message_id","kind":"fixture-kind","user_id":"fixture-user_id","error":"fixture-error"},
  "mail.preference_changed": {"user_id":"fixture-user_id","level":"off"},
  "mail.sent": {"message_id":"fixture-message_id","kind":"fixture-kind","user_id":"fixture-user_id","error":"fixture-error"},
  "mail.settings_changed": {"actor_id":"fixture-actor_id"},
  "meeting.call_notes_saved": {"meeting":{"id":"fixture-id","workspace_id":"fixture-workspace_id","organiser_id":"fixture-organiser_id","title":"fixture-title","starts_at":"2026-01-01T00:00:00Z","ends_at":"2026-01-01T00:00:00Z","timezone":"fixture-timezone","repeats":"none","repeat_until":"2026-01-01T00:00:00Z","series_id":"fixture-series_id","voice_channel_id":"fixture-voice_channel_id","link":"fixture-link","cancelled_at":"2026-01-01T00:00:00Z"},"actor_id":"fixture-actor_id","user_ids":["fixture-user_ids"],"cleared":false},
  "meeting.cancelled": {"meeting":{"id":"fixture-id","workspace_id":"fixture-workspace_id","organiser_id":"fixture-organiser_id","title":"fixture-title","starts_at":"2026-01-01T00:00:00Z","ends_at":"2026-01-01T00:00:00Z","timezone":"fixture-timezone","repeats":"none","repeat_until":"2026-01-01T00:00:00Z","series_id":"fixture-series_id","voice_channel_id":"fixture-voice_channel_id","link":"fixture-link","cancelled_at":"2026-01-01T00:00:00Z"},"actor_id":"fixture-actor_id","user_ids":["fixture-user_ids"],"invited_ids":["fixture-invited_ids"],"uninvited_ids":["fixture-uninvited_ids"],"moved":{"starts_at":"2026-01-01T00:00:00Z","ends_at":"2026-01-01T00:00:00Z","was_starts_at":"2026-01-01T00:00:00Z","was_ends_at":"2026-01-01T00:00:00Z","new_timezone":false},"booked_by":"fixture-booked_by","same_call":false},
  "meeting.created": {"meeting":{"id":"fixture-id","workspace_id":"fixture-workspace_id","organiser_id":"fixture-organiser_id","title":"fixture-title","starts_at":"2026-01-01T00:00:00Z","ends_at":"2026-01-01T00:00:00Z","timezone":"fixture-timezone","repeats":"none","repeat_until":"2026-01-01T00:00:00Z","series_id":"fixture-series_id","voice_channel_id":"fixture-voice_channel_id","link":"fixture-link","cancelled_at":"2026-01-01T00:00:00Z"},"actor_id":"fixture-actor_id","user_ids":["fixture-user_ids"],"invited_ids":["fixture-invited_ids"],"uninvited_ids":["fixture-uninvited_ids"],"moved":{"starts_at":"2026-01-01T00:00:00Z","ends_at":"2026-01-01T00:00:00Z","was_starts_at":"2026-01-01T00:00:00Z","was_ends_at":"2026-01-01T00:00:00Z","new_timezone":false},"booked_by":"fixture-booked_by","same_call":false},
  "meeting.reminder_due": {"meeting":{"id":"fixture-id","workspace_id":"fixture-workspace_id","organiser_id":"fixture-organiser_id","title":"fixture-title","starts_at":"2026-01-01T00:00:00Z","ends_at":"2026-01-01T00:00:00Z","timezone":"fixture-timezone","repeats":"none","repeat_until":"2026-01-01T00:00:00Z","series_id":"fixture-series_id","voice_channel_id":"fixture-voice_channel_id","link":"fixture-link","cancelled_at":"2026-01-01T00:00:00Z"},"occurrence_starts_at":"2026-01-01T00:00:00Z","user_ids":["fixture-user_ids"]},
  "meeting.replied": {"meeting_id":"fixture-meeting_id","workspace_id":"fixture-workspace_id","actor_id":"fixture-actor_id","reply":"accepted","user_ids":["fixture-user_ids"]},
  "meeting.restored": {"meeting":{"id":"fixture-id","workspace_id":"fixture-workspace_id","organiser_id":"fixture-organiser_id","title":"fixture-title","starts_at":"2026-01-01T00:00:00Z","ends_at":"2026-01-01T00:00:00Z","timezone":"fixture-timezone","repeats":"none","repeat_until":"2026-01-01T00:00:00Z","series_id":"fixture-series_id","voice_channel_id":"fixture-voice_channel_id","link":"fixture-link","cancelled_at":"2026-01-01T00:00:00Z"},"actor_id":"fixture-actor_id","user_ids":["fixture-user_ids"],"invited_ids":["fixture-invited_ids"],"uninvited_ids":["fixture-uninvited_ids"],"moved":{"starts_at":"2026-01-01T00:00:00Z","ends_at":"2026-01-01T00:00:00Z","was_starts_at":"2026-01-01T00:00:00Z","was_ends_at":"2026-01-01T00:00:00Z","new_timezone":false},"booked_by":"fixture-booked_by","same_call":false},
  "meeting.updated": {"meeting":{"id":"fixture-id","workspace_id":"fixture-workspace_id","organiser_id":"fixture-organiser_id","title":"fixture-title","starts_at":"2026-01-01T00:00:00Z","ends_at":"2026-01-01T00:00:00Z","timezone":"fixture-timezone","repeats":"none","repeat_until":"2026-01-01T00:00:00Z","series_id":"fixture-series_id","voice_channel_id":"fixture-voice_channel_id","link":"fixture-link","cancelled_at":"2026-01-01T00:00:00Z"},"actor_id":"fixture-actor_id","user_ids":["fixture-user_ids"],"invited_ids":["fixture-invited_ids"],"uninvited_ids":["fixture-uninvited_ids"],"moved":{"starts_at":"2026-01-01T00:00:00Z","ends_at":"2026-01-01T00:00:00Z","was_starts_at":"2026-01-01T00:00:00Z","was_ends_at":"2026-01-01T00:00:00Z","new_timezone":false},"booked_by":"fixture-booked_by","same_call":false},
  "memory.created": {"memory":{"id":"fixture-id","workspace_id":"fixture-workspace_id","project_id":"fixture-project_id","kind":"fixture-kind","title":"fixture-title","when_to_use":"fixture-when_to_use","always_included":false,"footer":false,"version":1,"updated_at":"2026-01-01T00:00:00Z"},"author_id":"fixture-author_id"},
  "memory.deleted": {"id":"fixture-id","workspace_id":"fixture-workspace_id","project_id":"fixture-project_id","title":"fixture-title","author_id":"fixture-author_id"},
  "memory.proposed": {"proposal_id":"fixture-proposal_id","workspace_id":"fixture-workspace_id","project_id":"fixture-project_id","ticket_id":"fixture-ticket_id","title":"fixture-title","memory_id":"fixture-memory_id","author_id":"fixture-author_id","author_via":"fixture-author_via","at":"2026-01-01T00:00:00Z"},
  "memory.published": {"memory":{"id":"fixture-id","workspace_id":"fixture-workspace_id","project_id":"fixture-project_id","kind":"fixture-kind","title":"fixture-title","when_to_use":"fixture-when_to_use","always_included":false,"footer":false,"version":1,"updated_at":"2026-01-01T00:00:00Z"},"author_id":"fixture-author_id"},
  "memory.review_changed": {"workspace_id":"fixture-workspace_id","project_id":"fixture-project_id","review_required":false,"author_id":"fixture-author_id"},
  "memory.updated": {"memory":{"id":"fixture-id","workspace_id":"fixture-workspace_id","project_id":"fixture-project_id","kind":"fixture-kind","title":"fixture-title","when_to_use":"fixture-when_to_use","always_included":false,"footer":false,"version":1,"updated_at":"2026-01-01T00:00:00Z"},"author_id":"fixture-author_id","author_via":"fixture-author_via"},
  "memory_proposal.accepted": {"proposal_id":"fixture-proposal_id","workspace_id":"fixture-workspace_id","project_id":"fixture-project_id","ticket_id":"fixture-ticket_id","title":"fixture-title","memory_id":"fixture-memory_id","author_id":"fixture-author_id","author_via":"fixture-author_via","at":"2026-01-01T00:00:00Z"},
  "memory_proposal.dismissed": {"proposal_id":"fixture-proposal_id","workspace_id":"fixture-workspace_id","project_id":"fixture-project_id","ticket_id":"fixture-ticket_id","title":"fixture-title","memory_id":"fixture-memory_id","author_id":"fixture-author_id","author_via":"fixture-author_via","at":"2026-01-01T00:00:00Z"},
  "new_service.changed": {"id":"fixture-id","project_id":"fixture-project_id","user_id":"fixture-user_id","action":"started","done":1,"steps":1},
  "notification.created": {"user_ids":["fixture-user_ids"],"workspace_id":"fixture-workspace_id","project_id":"fixture-project_id"},
  "notification.destination_changed": {"id":"fixture-id","workspace_id":"fixture-workspace_id","removed":false,"owner_closed":false},
  "notification.push_requested": {"notifications":[{"id":"fixture-id","user_id":"fixture-user_id","workspace_id":"fixture-workspace_id","page":false}]},
  "notification.read_changed": {"user_id":"fixture-user_id","members_only":false},
  "notification.shipped_digest_changed": {"user_id":"fixture-user_id","on":false},
  "passkey.added": {"user_id":"fixture-user_id","passkey_id":"fixture-passkey_id","name":"fixture-name"},
  "passkey.removed": {"user_id":"fixture-user_id","passkey_id":"fixture-passkey_id","name":"fixture-name"},
  "passkey.renamed": {"user_id":"fixture-user_id","passkey_id":"fixture-passkey_id","name":"fixture-name"},
  "personal_access_token.minted": {"token_id":"fixture-token_id","user_id":"fixture-user_id","name":"fixture-name","computer_id":"fixture-computer_id","toolset":"full","writes_memories":false},
  "personal_access_token.revoked": {"token_id":"fixture-token_id","user_id":"fixture-user_id","name":"fixture-name","computer_id":"fixture-computer_id","toolset":"full","writes_memories":false},
  "personal_access_token.updated": {"token_id":"fixture-token_id","user_id":"fixture-user_id","name":"fixture-name","computer_id":"fixture-computer_id","toolset":"full","writes_memories":false},
  "pipeline.changed": {"id":"fixture-id","workspace_id":"fixture-workspace_id","deleted":false},
  "pipeline.gate_waiting": {"run_id":"fixture-run_id","ticket_id":"fixture-ticket_id","project_id":"fixture-project_id","workspace_id":"fixture-workspace_id","name":"fixture-name","step_name":"fixture-step_name","ticket":"fixture-ticket","by":"fixture-by","user_ids":["fixture-user_ids"]},
  "pipeline.run_updated": {"run_id":"fixture-run_id","ticket_id":"fixture-ticket_id","workspace_id":"fixture-workspace_id","name":"fixture-name","step":1,"state":"running"},
  "pipeline.sent_back": {"run_id":"fixture-run_id","ticket_id":"fixture-ticket_id","project_id":"fixture-project_id","workspace_id":"fixture-workspace_id","name":"fixture-name","step_name":"fixture-step_name","ticket":"fixture-ticket","by":"fixture-by","user_ids":["fixture-user_ids"]},
  "play.attempts_changed": {"attempts_id":"fixture-attempts_id","ticket_id":"fixture-ticket_id","project_id":"fixture-project_id","workspace_id":"fixture-workspace_id","kept_trail_id":"fixture-kept_trail_id"},
  "play.case_changed": {"case_id":"fixture-case_id","play_id":"fixture-play_id","project_id":"fixture-project_id","workspace_id":"fixture-workspace_id"},
  "play.created": {"play":{"id":"fixture-id","workspace_id":"fixture-workspace_id","label":"fixture-label","type":"fixture-type","description":"fixture-description","instructions":"fixture-instructions","enabled":false,"show_when_stage":"fixture-show_when_stage","excluded_project_ids":["fixture-excluded_project_ids"],"repository":"app","needs":["fixture-needs"],"toolset":"full","writes_memories":false,"inputs":[{"name":"fixture-name","type":"text","required":false,"default":"fixture-default","options":["fixture-options"]}],"model":{"provider":"fixture-provider","model":"fixture-model","options":[{"id":"fixture-id","value":null}]},"builtin_key":"fixture-builtin_key","created_by":"fixture-created_by","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z"}},
  "play.deleted": {"id":"fixture-id","label":"fixture-label","workspace_id":"fixture-workspace_id"},
  "play.goal_updated": {"goal_id":"fixture-goal_id","project_id":"fixture-project_id","workspace_id":"fixture-workspace_id"},
  "play.mcp_servers_changed": {"workspace_id":"fixture-workspace_id","server_id":"fixture-server_id","play_id":"fixture-play_id"},
  "play.queue_resumed": {"workspace_id":"fixture-workspace_id","project_id":"fixture-project_id","target_type":"ticket","target_id":"fixture-target_id","resumed_by":"fixture-resumed_by","resumed_at":"2026-01-01T00:00:00Z"},
  "play.queue_updated": {"id":"fixture-id","workspace_id":"fixture-workspace_id","project_id":"fixture-project_id","target_type":"ticket","target_id":"fixture-target_id","play_id":"fixture-play_id","play_label":"fixture-play_label","auto_play_id":"fixture-auto_play_id","automation_id":"fixture-automation_id","person_id":"fixture-person_id","run_on":"developer","moment":"ticket.unblocked","priority":"high","status":"queued","reason":"fixture-reason","trail_id":"fixture-trail_id","via":"web","queued_at":"2026-01-01T00:00:00Z","decided_at":"2026-01-01T00:00:00Z","not_before":"2026-01-01T00:00:00Z","computer_ids":["fixture-computer_ids"],"computer_id":"fixture-computer_id","service":"fixture-service","outage_id":"fixture-outage_id","deploy_id":"fixture-deploy_id","waiting_on":[{"computer_id":"fixture-computer_id","name":"fixture-name","why":"offline","text":"fixture-text"}],"sweep_id":"fixture-sweep_id","sweep_position":1,"start_by":"2026-01-01T00:00:00Z","repository":"fixture-repository","pull_request":1,"head_sha":"fixture-head_sha"},
  "play.queued": {"id":"fixture-id","workspace_id":"fixture-workspace_id","project_id":"fixture-project_id","target_type":"ticket","target_id":"fixture-target_id","play_id":"fixture-play_id","play_label":"fixture-play_label","auto_play_id":"fixture-auto_play_id","automation_id":"fixture-automation_id","person_id":"fixture-person_id","run_on":"developer","moment":"ticket.unblocked","priority":"high","status":"queued","reason":"fixture-reason","trail_id":"fixture-trail_id","via":"web","queued_at":"2026-01-01T00:00:00Z","decided_at":"2026-01-01T00:00:00Z","not_before":"2026-01-01T00:00:00Z","computer_ids":["fixture-computer_ids"],"computer_id":"fixture-computer_id","service":"fixture-service","outage_id":"fixture-outage_id","deploy_id":"fixture-deploy_id","waiting_on":[{"computer_id":"fixture-computer_id","name":"fixture-name","why":"offline","text":"fixture-text"}],"sweep_id":"fixture-sweep_id","sweep_position":1,"start_by":"2026-01-01T00:00:00Z","repository":"fixture-repository","pull_request":1,"head_sha":"fixture-head_sha"},
  "play.rules_changed": {"workspace_id":"fixture-workspace_id","project_id":"fixture-project_id","rule_id":"fixture-rule_id","action":"added","actor_id":"fixture-actor_id"},
  "play.run_finished": {"trail_id":"fixture-trail_id","play_id":"fixture-play_id","play_label":"fixture-play_label","target_type":"ticket","target_id":"fixture-target_id","target_title":"fixture-target_title","starter_id":"fixture-starter_id","via":"web","workspace_id":"fixture-workspace_id","outcome":"done","last_error":"fixture-last_error","reply_message_id":"fixture-reply_message_id","stalled":false,"usage":{"input_tokens":1,"output_tokens":1,"cached_input_tokens":1}},
  "play.run_resumed": {"trail_id":"fixture-trail_id","play_id":"fixture-play_id","play_label":"fixture-play_label","target_type":"ticket","target_id":"fixture-target_id","target_title":"fixture-target_title","starter_id":"fixture-starter_id","via":"web","workspace_id":"fixture-workspace_id","was":"failed"},
  "play.run_started": {"trail_id":"fixture-trail_id","play_id":"fixture-play_id","play_label":"fixture-play_label","target_type":"ticket","target_id":"fixture-target_id","target_title":"fixture-target_title","starter_id":"fixture-starter_id","via":"web","workspace_id":"fixture-workspace_id","harness_session_id":"fixture-harness_session_id","inputs":{}},
  "play.run_steered": {"trail_id":"fixture-trail_id","play_id":"fixture-play_id","play_label":"fixture-play_label","target_type":"ticket","target_id":"fixture-target_id","target_title":"fixture-target_title","starter_id":"fixture-starter_id","via":"web","workspace_id":"fixture-workspace_id","steerer_id":"fixture-steerer_id","teammate":false},
  "play.run_waiting": {"trail_id":"fixture-trail_id","play_id":"fixture-play_id","play_label":"fixture-play_label","target_type":"ticket","target_id":"fixture-target_id","target_title":"fixture-target_title","starter_id":"fixture-starter_id","via":"web","workspace_id":"fixture-workspace_id","reminder":false,"waits_for":"fixture-waits_for"},
  "play.updated": {"play":{"id":"fixture-id","workspace_id":"fixture-workspace_id","label":"fixture-label","type":"fixture-type","description":"fixture-description","instructions":"fixture-instructions","enabled":false,"show_when_stage":"fixture-show_when_stage","excluded_project_ids":["fixture-excluded_project_ids"],"repository":"app","needs":["fixture-needs"],"toolset":"full","writes_memories":false,"inputs":[{"name":"fixture-name","type":"text","required":false,"default":"fixture-default","options":["fixture-options"]}],"model":{"provider":"fixture-provider","model":"fixture-model","options":[{"id":"fixture-id","value":null}]},"builtin_key":"fixture-builtin_key","created_by":"fixture-created_by","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z"}},
  "project.ci_reports_changed": {"project_id":"fixture-project_id","enabled":false},
  "project.created": {"project_id":"fixture-project_id","workspace_id":"fixture-workspace_id","name":"fixture-name","prefix":"fixture-prefix","icon":"fixture-icon","actor_id":"fixture-actor_id"},
  "project.deleted": {"project_id":"fixture-project_id","workspace_id":"fixture-workspace_id","actor_id":"fixture-actor_id"},
  "project.issue_sync_changed": {"project_id":"fixture-project_id"},
  "project.mail_address_changed": {"project_id":"fixture-project_id","on":false,"actor_id":"fixture-actor_id"},
  "project.reordered": {"workspace_id":"fixture-workspace_id","actor_id":"fixture-actor_id"},
  "project.setup_changed": {"project_id":"fixture-project_id","workspace_id":"fixture-workspace_id","setup":{"stack_id":"fixture-stack_id","env_keys":["fixture-env_keys"],"finished":false,"steps":{}}},
  "project.updated": {"project_id":"fixture-project_id","workspace_id":"fixture-workspace_id","name":"fixture-name","icon":"fixture-icon","prefix":"fixture-prefix","updated_at":"2026-01-01T00:00:00Z","actor_id":"fixture-actor_id","repositories":false},
  "release.created": {"release":{"id":"fixture-id","project_id":"fixture-project_id","name":"fixture-name","date":"fixture-date","state":"planned","notes_doc_id":"fixture-notes_doc_id","archived":false,"created_by":"fixture-created_by","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z"},"ticket_id":"fixture-ticket_id","actor_id":"fixture-actor_id"},
  "release.deleted": {"release":{"id":"fixture-id","project_id":"fixture-project_id","name":"fixture-name","date":"fixture-date","state":"planned","notes_doc_id":"fixture-notes_doc_id","archived":false,"created_by":"fixture-created_by","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z"},"ticket_id":"fixture-ticket_id","actor_id":"fixture-actor_id"},
  "release.shipped": {"release":{"id":"fixture-id","project_id":"fixture-project_id","name":"fixture-name","date":"fixture-date","state":"planned","notes_doc_id":"fixture-notes_doc_id","archived":false,"created_by":"fixture-created_by","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z"},"ticket_id":"fixture-ticket_id","actor_id":"fixture-actor_id"},
  "release.updated": {"release":{"id":"fixture-id","project_id":"fixture-project_id","name":"fixture-name","date":"fixture-date","state":"planned","notes_doc_id":"fixture-notes_doc_id","archived":false,"created_by":"fixture-created_by","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z"},"ticket_id":"fixture-ticket_id","actor_id":"fixture-actor_id"},
  "repository.installation.assigned": {"account_id":1,"account_login":"fixture-account_login","workspace_id":"fixture-workspace_id","actor_id":"fixture-actor_id","uninstalled":false},
  "repository.installation.unassigned": {"account_id":1,"account_login":"fixture-account_login","workspace_id":"fixture-workspace_id","actor_id":"fixture-actor_id","uninstalled":false},
  "review.checks_changed": {"id":"fixture-id","repo":"fixture-repo","pr_number":1,"checks":"none","head_sha":"fixture-head_sha"},
  "review.status_changed": {"id":"fixture-id","repo":"fixture-repo","pr_number":1,"status":"fixture-status","reviewer":"fixture-reviewer"},
  "role.updated": {"role_id":"fixture-role_id","workspace_id":"fixture-workspace_id","actor_id":"fixture-actor_id","description":"fixture-description","welcome_steps_added":["fixture-welcome_steps_added"],"show_locked_actions":false},
  "runner.connected": {"runner_id":"fixture-runner_id","name":"fixture-name","enrolled_by":"fixture-enrolled_by","machine_id":"fixture-machine_id","managers":[{"manager":"fixture-manager","state":"ready"}]},
  "runner.disconnected": {"runner_id":"fixture-runner_id","reason":"fixture-reason","enrolled_by":"fixture-enrolled_by","machine_id":"fixture-machine_id"},
  "runner.enrollments_changed": {"user_id":"fixture-user_id","machine":"fixture-machine","computer_id":"fixture-computer_id"},
  "runner.facts_reported": {"runner_id":"fixture-runner_id","computer_id":"fixture-computer_id","user_id":"fixture-user_id","facts":{"hostname":"fixture-hostname","os":"fixture-os","arch":"fixture-arch","runner_version":"fixture-runner_version","t3":{"state":"answering","install":"service","port":1,"version":"fixture-version","restarted_at":"2026-01-01T00:00:00Z","restart_error":"fixture-restart_error"},"cloudflared":"fixture-cloudflared","git_name":"fixture-git_name","git_email":"fixture-git_email","github_sign_in":"gh","free_disk_bytes":1,"docker":{"available":false,"version":"fixture-version"},"tools":[{"name":"git","path":"fixture-path","version":"fixture-version","install":["fixture-install"]}],"shell":{"enabled":false}},"members_only":false},
  "runner.heartbeat": {"runner_id":"fixture-runner_id","ts":1},
  "runner.personal_changed": {"runner_id":"fixture-runner_id","computer_id":"fixture-computer_id","user_id":"fixture-user_id","state":"enrolled","hostname":"fixture-hostname","members_only":false},
  "runner.shell_job_changed": {"job_id":"fixture-job_id","runner_id":"fixture-runner_id","machine_id":"fixture-machine_id","user_id":"fixture-user_id","status":"queued"},
  "secret_manager.token_rejected": {"source":"runner","name":"fixture-name","machine":"fixture-machine","manager":"fixture-manager","workspace":"fixture-workspace","workspace_id":"fixture-workspace_id"},
  "secret_scan.changed": {"project_id":"fixture-project_id","owner":"fixture-owner","repo":"fixture-repo"},
  "secret_scan.found": {"project_id":"fixture-project_id","owner":"fixture-owner","repo":"fixture-repo","commit":"fixture-commit","found":1,"held":1},
  "service.container_recovered": {"workspace_id":"fixture-workspace_id","project_id":"fixture-project_id","stack_id":"fixture-stack_id","stack_name":"fixture-stack_name","service":"fixture-service","container":"fixture-container","machine":"fixture-machine","outage_id":"fixture-outage_id","exit_code":1,"oom":false,"restart_count":1,"started_at":"2026-01-01T00:00:00Z","ended_at":"2026-01-01T00:00:00Z","removed":false,"finished":false},
  "service.container_stopped": {"workspace_id":"fixture-workspace_id","project_id":"fixture-project_id","stack_id":"fixture-stack_id","stack_name":"fixture-stack_name","service":"fixture-service","container":"fixture-container","machine":"fixture-machine","outage_id":"fixture-outage_id","exit_code":1,"oom":false,"restart_count":1,"started_at":"2026-01-01T00:00:00Z","ended_at":"2026-01-01T00:00:00Z","removed":false,"finished":false},
  "service.created": {"stack":{"id":"fixture-id","project_id":"fixture-project_id","name":"fixture-name","slug":"fixture-slug","machine":"fixture-machine","build_machine":"fixture-build_machine","strategy":"fixture-strategy","compose_path":"fixture-compose_path","env":{},"env_masked":false,"docker_network":"fixture-docker_network","ports":["fixture-ports"],"mounts":["fixture-mounts"],"command":["fixture-command"],"template":"fixture-template","build_source":{"repo_owner":"fixture-repo_owner","repo_name":"fixture-repo_name","branch":"fixture-branch","dockerfile":"fixture-dockerfile","compose_path":"fixture-compose_path","railpack":{"language":"fixture-language","build_command":"fixture-build_command","start_command":"fixture-start_command","port":1,"variables":["fixture-variables"]}},"branch_deploy_rules":[{"pattern":"fixture-pattern","docker_network":"fixture-docker_network","hostname_template":"fixture-hostname_template","name_suffix":"fixture-name_suffix","port":1,"expose_all":false,"overrides":{},"require_login":false,"sleep_after_minutes":1}],"derived_from":"fixture-derived_from","branch":"fixture-branch","require_login":false,"managed":false,"crash_tickets":false,"crash_notice_conversation_id":"fixture-crash_notice_conversation_id","crash_notice_bot_id":"fixture-crash_notice_bot_id","error_rate":{"enabled":false,"percent":1,"minutes":1,"min_requests":1},"secrets_changed":["fixture-secrets_changed"],"created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z"},"services":[{"id":"fixture-id","stack_id":"fixture-stack_id","name":"fixture-name","declared":{"image":"fixture-image","build":"fixture-build","ports":["fixture-ports"],"env_keys":["fixture-env_keys"]},"container_name":"fixture-container_name","image":"fixture-image","status":"fixture-status","networks":[{"name":"fixture-name","address":"fixture-address"}],"ports":["fixture-ports"],"observed_at":"2026-01-01T00:00:00Z","healthcheck":false}]},
  "service.degraded_ended": {"workspace_id":"fixture-workspace_id","project_id":"fixture-project_id","stack_id":"fixture-stack_id","stack_name":"fixture-stack_name","service":"fixture-service","container":"fixture-container","machine":"fixture-machine","episode_id":"fixture-episode_id","started_at":"2026-01-01T00:00:00Z","ended_at":"2026-01-01T00:00:00Z","ended_by":"healthy"},
  "service.degraded_started": {"workspace_id":"fixture-workspace_id","project_id":"fixture-project_id","stack_id":"fixture-stack_id","stack_name":"fixture-stack_name","service":"fixture-service","container":"fixture-container","machine":"fixture-machine","episode_id":"fixture-episode_id","started_at":"2026-01-01T00:00:00Z","ended_at":"2026-01-01T00:00:00Z","ended_by":"healthy"},
  "service.deleted": {"id":"fixture-id","name":"fixture-name","service_ids":["fixture-service_ids"],"project_id":"fixture-project_id","machine":"fixture-machine","slug":"fixture-slug","strategy":"compose","managed":false,"own_containers":["fixture-own_containers"]},
  "service.secrets_changed": {"project_id":"fixture-project_id","stack_id":"fixture-stack_id","stack_name":"fixture-stack_name","variables":["fixture-variables"]},
  "service.status_changed": {"stack_id":"fixture-stack_id","service_id":"fixture-service_id","service":"fixture-service","stopped":false},
  "service.updated": {"stack":{"id":"fixture-id","project_id":"fixture-project_id","name":"fixture-name","slug":"fixture-slug","machine":"fixture-machine","build_machine":"fixture-build_machine","strategy":"fixture-strategy","compose_path":"fixture-compose_path","env":{},"env_masked":false,"docker_network":"fixture-docker_network","ports":["fixture-ports"],"mounts":["fixture-mounts"],"command":["fixture-command"],"template":"fixture-template","build_source":{"repo_owner":"fixture-repo_owner","repo_name":"fixture-repo_name","branch":"fixture-branch","dockerfile":"fixture-dockerfile","compose_path":"fixture-compose_path","railpack":{"language":"fixture-language","build_command":"fixture-build_command","start_command":"fixture-start_command","port":1,"variables":["fixture-variables"]}},"branch_deploy_rules":[{"pattern":"fixture-pattern","docker_network":"fixture-docker_network","hostname_template":"fixture-hostname_template","name_suffix":"fixture-name_suffix","port":1,"expose_all":false,"overrides":{},"require_login":false,"sleep_after_minutes":1}],"derived_from":"fixture-derived_from","branch":"fixture-branch","require_login":false,"managed":false,"crash_tickets":false,"crash_notice_conversation_id":"fixture-crash_notice_conversation_id","crash_notice_bot_id":"fixture-crash_notice_bot_id","error_rate":{"enabled":false,"percent":1,"minutes":1,"min_requests":1},"secrets_changed":["fixture-secrets_changed"],"created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z"},"services":[{"id":"fixture-id","stack_id":"fixture-stack_id","name":"fixture-name","declared":{"image":"fixture-image","build":"fixture-build","ports":["fixture-ports"],"env_keys":["fixture-env_keys"]},"container_name":"fixture-container_name","image":"fixture-image","status":"fixture-status","networks":[{"name":"fixture-name","address":"fixture-address"}],"ports":["fixture-ports"],"observed_at":"2026-01-01T00:00:00Z","healthcheck":false}]},
  "session.created": {"session_id":"fixture-session_id","user_id":"fixture-user_id","client":"browser","platform":"fixture-platform","label":"fixture-label"},
  "session.revoked": {"session_id":"fixture-session_id","user_id":"fixture-user_id","client":"browser","platform":"fixture-platform","label":"fixture-label"},
  "stack.campaign_changed": {"project_id":"fixture-project_id","rule":"owner","enabled":false,"actor_id":"fixture-actor_id"},
  "stack.check_certificate_expiring": {"workspace_id":"fixture-workspace_id","project_id":"fixture-project_id","stack_id":"fixture-stack_id","stack_name":"fixture-stack_name","check_id":"fixture-check_id","hostname":"fixture-hostname","expires_at":"2026-01-01T00:00:00Z","days_left":1},
  "stack.check_failed": {"workspace_id":"fixture-workspace_id","project_id":"fixture-project_id","stack_id":"fixture-stack_id","stack_name":"fixture-stack_name","check_id":"fixture-check_id","check_name":"fixture-check_name","kind":"http","hostname":"fixture-hostname","episode_id":"fixture-episode_id","status":"up","status_code":1,"started_at":"2026-01-01T00:00:00Z","ended_at":"2026-01-01T00:00:00Z"},
  "stack.check_recovered": {"workspace_id":"fixture-workspace_id","project_id":"fixture-project_id","stack_id":"fixture-stack_id","stack_name":"fixture-stack_name","check_id":"fixture-check_id","check_name":"fixture-check_name","kind":"http","hostname":"fixture-hostname","episode_id":"fixture-episode_id","status":"up","status_code":1,"started_at":"2026-01-01T00:00:00Z","ended_at":"2026-01-01T00:00:00Z"},
  "stack.check_switched_off": {"workspace_id":"fixture-workspace_id","project_id":"fixture-project_id","stack_id":"fixture-stack_id","stack_name":"fixture-stack_name","check_id":"fixture-check_id","check_name":"fixture-check_name","hostname":"fixture-hostname"},
  "stack.checks_changed": {"workspace_id":"fixture-workspace_id","project_id":"fixture-project_id","stack_id":"fixture-stack_id"},
  "stack.crash_notices_lost": {"workspace_id":"fixture-workspace_id","project_id":"fixture-project_id","stack_id":"fixture-stack_id","stack_name":"fixture-stack_name","conversation_id":"fixture-conversation_id","bot_id":"fixture-bot_id"},
  "stack.database_backup_failed": {"workspace_id":"fixture-workspace_id","project_id":"fixture-project_id","stack_id":"fixture-stack_id","stack_name":"fixture-stack_name","dump_id":"fixture-dump_id","only_on_machine":false,"error":"fixture-error","started_at":"2026-01-01T00:00:00Z"},
  "stack.database_changed": {"workspace_id":"fixture-workspace_id","project_id":"fixture-project_id","stack_id":"fixture-stack_id"},
  "stack.database_restored": {"workspace_id":"fixture-workspace_id","project_id":"fixture-project_id","stack_id":"fixture-stack_id","stack_name":"fixture-stack_name","restore_id":"fixture-restore_id","succeeded":false,"error":"fixture-error","backup_at":"2026-01-01T00:00:00Z","started_by":"fixture-started_by"},
  "stack.episode_acknowledged": {"project_id":"fixture-project_id","stack_id":"fixture-stack_id","episode_id":"fixture-episode_id","actor_id":"fixture-actor_id"},
  "stack.episode_retrospective_written": {"project_id":"fixture-project_id","stack_id":"fixture-stack_id","episode_id":"fixture-episode_id","actor_id":"fixture-actor_id"},
  "stack.episode_unacknowledged": {"project_id":"fixture-project_id","stack_id":"fixture-stack_id","episode_id":"fixture-episode_id","actor_id":"fixture-actor_id"},
  "stack.error_rate_crossed": {"workspace_id":"fixture-workspace_id","project_id":"fixture-project_id","stack_id":"fixture-stack_id","stack_name":"fixture-stack_name","episode_id":"fixture-episode_id","peak_percent":1,"requests":1,"errors":1,"limit_percent":1,"window_minutes":1,"min_requests":1,"started_at":"2026-01-01T00:00:00Z","ended_at":"2026-01-01T00:00:00Z"},
  "stack.error_rate_recovered": {"workspace_id":"fixture-workspace_id","project_id":"fixture-project_id","stack_id":"fixture-stack_id","stack_name":"fixture-stack_name","episode_id":"fixture-episode_id","peak_percent":1,"requests":1,"errors":1,"limit_percent":1,"window_minutes":1,"min_requests":1,"started_at":"2026-01-01T00:00:00Z","ended_at":"2026-01-01T00:00:00Z"},
  "stack.findings_changed": {"workspace_id":"fixture-workspace_id","project_id":"fixture-project_id","stack_id":"fixture-stack_id"},
  "stack.job_failed": {"workspace_id":"fixture-workspace_id","project_id":"fixture-project_id","stack_id":"fixture-stack_id","stack_name":"fixture-stack_name","job_id":"fixture-job_id","job_name":"fixture-job_name","run_id":"fixture-run_id","service":"fixture-service","exit_code":1,"error":"fixture-error","started_at":"2026-01-01T00:00:00Z","duration_ms":1},
  "stack.job_succeeded": {"workspace_id":"fixture-workspace_id","project_id":"fixture-project_id","stack_id":"fixture-stack_id","stack_name":"fixture-stack_name","job_id":"fixture-job_id","job_name":"fixture-job_name","run_id":"fixture-run_id","service":"fixture-service","exit_code":1,"error":"fixture-error","started_at":"2026-01-01T00:00:00Z","duration_ms":1},
  "stack.jobs_changed": {"workspace_id":"fixture-workspace_id","project_id":"fixture-project_id","stack_id":"fixture-stack_id"},
  "stack.on_call_assigned": {"workspace_id":"fixture-workspace_id","project_id":"fixture-project_id","role":"fixture-role","actor_id":"fixture-actor_id","people":[{"user_id":"fixture-user_id","starts_at":"2026-01-01T00:00:00Z"}]},
  "stack.on_call_changed": {"project_id":"fixture-project_id","role_id":"fixture-role_id","actor_id":"fixture-actor_id"},
  "stack.on_call_empty": {"workspace_id":"fixture-workspace_id","project_id":"fixture-project_id","role":"fixture-role","set_by":"fixture-set_by"},
  "stack.on_call_handover": {"workspace_id":"fixture-workspace_id","project_id":"fixture-project_id","what":"asked","from_id":"fixture-from_id","to_id":"fixture-to_id","held_by":"fixture-held_by","set_by":"fixture-set_by","starts_at":"2026-01-01T00:00:00Z","ends_at":"2026-01-01T00:00:00Z"},
  "stack.on_call_over": {"workspace_id":"fixture-workspace_id","project_id":"fixture-project_id","stack_id":"fixture-stack_id","stack_name":"fixture-stack_name","user_id":"fixture-user_id","service":"fixture-service","removed":false,"finished":false,"since":"2026-01-01T00:00:00Z"},
  "stack.on_call_paged": {"workspace_id":"fixture-workspace_id","project_id":"fixture-project_id","stack_id":"fixture-stack_id","stack_name":"fixture-stack_name","user_id":"fixture-user_id","services":["fixture-services"],"reason":"fixture-reason","page":1,"last":false},
  "stack.ownership_changed": {"project_id":"fixture-project_id","stack_id":"fixture-stack_id"},
  "stack.rule_failing": {"workspace_id":"fixture-workspace_id","project_id":"fixture-project_id","stack_id":"fixture-stack_id","stack_name":"fixture-stack_name","rule":"owner"},
  "stack.runbooks_changed": {"project_id":"fixture-project_id","stack_id":"fixture-stack_id"},
  "stack.scan_completed": {"workspace_id":"fixture-workspace_id","project_id":"fixture-project_id","stack_id":"fixture-stack_id","stack_name":"fixture-stack_name","status":"succeeded","error":"fixture-error","open":1,"critical":1,"fixable":1,"new_critical":1,"new_critical_ids":["fixture-new_critical_ids"]},
  "stack.slept": {"workspace_id":"fixture-workspace_id","project_id":"fixture-project_id","stack_id":"fixture-stack_id","stack_name":"fixture-stack_name","base_stack_id":"fixture-base_stack_id","branch":"fixture-branch","error":"fixture-error"},
  "stack.stats_sampled": {"machine":"fixture-machine","stack_ids":["fixture-stack_ids"],"minute":"2026-01-01T00:00:00Z"},
  "stack.status_page_changed": {"workspace_id":"fixture-workspace_id","project_id":"fixture-project_id","public":false,"actor_id":"fixture-actor_id"},
  "stack.waiting_push_changed": {"stack_id":"fixture-stack_id","project_id":"fixture-project_id"},
  "stack.wake_failed": {"workspace_id":"fixture-workspace_id","project_id":"fixture-project_id","stack_id":"fixture-stack_id","stack_name":"fixture-stack_name","base_stack_id":"fixture-base_stack_id","branch":"fixture-branch","error":"fixture-error"},
  "stack.watching_changed": {"user_id":"fixture-user_id","stack_id":"fixture-stack_id","watching":false},
  "stack.woke": {"workspace_id":"fixture-workspace_id","project_id":"fixture-project_id","stack_id":"fixture-stack_id","stack_name":"fixture-stack_name","base_stack_id":"fixture-base_stack_id","branch":"fixture-branch","error":"fixture-error"},
  "stack_sync.changed": {"project_id":"fixture-project_id","action":"saved","differences":1,"applied":1,"actor_id":"fixture-actor_id"},
  "status.created": {"status":{"id":"fixture-id","project_id":"fixture-project_id","name":"fixture-name","position":1,"kind":"fixture-kind","icon":"fixture-icon","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z"},"previous_kind":"fixture-previous_kind"},
  "status.deleted": {"status":{"id":"fixture-id","project_id":"fixture-project_id","name":"fixture-name","position":1,"kind":"fixture-kind","icon":"fixture-icon","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z"},"previous_kind":"fixture-previous_kind"},
  "status.reordered": {"project_id":"fixture-project_id","status_ids":["fixture-status_ids"],"actor_id":"fixture-actor_id"},
  "status.updated": {"status":{"id":"fixture-id","project_id":"fixture-project_id","name":"fixture-name","position":1,"kind":"fixture-kind","icon":"fixture-icon","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z"},"previous_kind":"fixture-previous_kind"},
  "ticket.assignee_changed": {"ticket":{"id":"fixture-id","project_id":"fixture-project_id","category_id":"fixture-category_id","type_id":"fixture-type_id","title":"fixture-title","body":"fixture-body","status":"fixture-status","position":1,"number":1,"doc_id":"fixture-doc_id","developer":"fixture-developer","developer_id":"fixture-developer_id","tester":"fixture-tester","tester_id":"fixture-tester_id","reporter":{"kind":"user","login":"fixture-login","automation_id":"fixture-automation_id","automation_name":"fixture-automation_name","source":"fixture-source"},"due_on":"fixture-due_on","priority":"","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z","revision":1,"finished_at":"2026-01-01T00:00:00Z","labels":["fixture-labels"],"claim":{"by":"fixture-by","until":"2026-01-01T00:00:00Z"},"assignee":"fixture-assignee"},"from":"fixture-from","from_id":"fixture-from_id","to":"fixture-to","to_id":"fixture-to_id"},
  "ticket.category_changed": {"ticket_id":"fixture-ticket_id","category_id":"fixture-category_id","project_id":"fixture-project_id","position":1,"revision":1,"updated_at":"2026-01-01T00:00:00Z"},
  "ticket.claim_expired": {"ticket":{"id":"fixture-id","project_id":"fixture-project_id","category_id":"fixture-category_id","type_id":"fixture-type_id","title":"fixture-title","body":"fixture-body","status":"fixture-status","position":1,"number":1,"doc_id":"fixture-doc_id","developer":"fixture-developer","developer_id":"fixture-developer_id","tester":"fixture-tester","tester_id":"fixture-tester_id","reporter":{"kind":"user","login":"fixture-login","automation_id":"fixture-automation_id","automation_name":"fixture-automation_name","source":"fixture-source"},"due_on":"fixture-due_on","priority":"","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z","revision":1,"finished_at":"2026-01-01T00:00:00Z","labels":["fixture-labels"],"claim":{"by":"fixture-by","until":"2026-01-01T00:00:00Z"},"assignee":"fixture-assignee"},"claim":{"by":"fixture-by","until":"2026-01-01T00:00:00Z"},"actor":{"kind":"user","automation_id":"fixture-automation_id","automation_name":"fixture-automation_name","play_label":"fixture-play_label","trail_id":"fixture-trail_id","user_id":"fixture-user_id"}},
  "ticket.claim_released": {"ticket":{"id":"fixture-id","project_id":"fixture-project_id","category_id":"fixture-category_id","type_id":"fixture-type_id","title":"fixture-title","body":"fixture-body","status":"fixture-status","position":1,"number":1,"doc_id":"fixture-doc_id","developer":"fixture-developer","developer_id":"fixture-developer_id","tester":"fixture-tester","tester_id":"fixture-tester_id","reporter":{"kind":"user","login":"fixture-login","automation_id":"fixture-automation_id","automation_name":"fixture-automation_name","source":"fixture-source"},"due_on":"fixture-due_on","priority":"","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z","revision":1,"finished_at":"2026-01-01T00:00:00Z","labels":["fixture-labels"],"claim":{"by":"fixture-by","until":"2026-01-01T00:00:00Z"},"assignee":"fixture-assignee"},"claim":{"by":"fixture-by","until":"2026-01-01T00:00:00Z"},"actor":{"kind":"user","automation_id":"fixture-automation_id","automation_name":"fixture-automation_name","play_label":"fixture-play_label","trail_id":"fixture-trail_id","user_id":"fixture-user_id"}},
  "ticket.claimed": {"ticket":{"id":"fixture-id","project_id":"fixture-project_id","category_id":"fixture-category_id","type_id":"fixture-type_id","title":"fixture-title","body":"fixture-body","status":"fixture-status","position":1,"number":1,"doc_id":"fixture-doc_id","developer":"fixture-developer","developer_id":"fixture-developer_id","tester":"fixture-tester","tester_id":"fixture-tester_id","reporter":{"kind":"user","login":"fixture-login","automation_id":"fixture-automation_id","automation_name":"fixture-automation_name","source":"fixture-source"},"due_on":"fixture-due_on","priority":"","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z","revision":1,"finished_at":"2026-01-01T00:00:00Z","labels":["fixture-labels"],"claim":{"by":"fixture-by","until":"2026-01-01T00:00:00Z"},"assignee":"fixture-assignee"},"claim":{"by":"fixture-by","until":"2026-01-01T00:00:00Z"},"actor":{"kind":"user","automation_id":"fixture-automation_id","automation_name":"fixture-automation_name","play_label":"fixture-play_label","trail_id":"fixture-trail_id","user_id":"fixture-user_id"}},
  "ticket.created": {"ticket":{"id":"fixture-id","project_id":"fixture-project_id","category_id":"fixture-category_id","type_id":"fixture-type_id","title":"fixture-title","body":"fixture-body","status":"fixture-status","position":1,"number":1,"doc_id":"fixture-doc_id","developer":"fixture-developer","developer_id":"fixture-developer_id","tester":"fixture-tester","tester_id":"fixture-tester_id","reporter":{"kind":"user","login":"fixture-login","automation_id":"fixture-automation_id","automation_name":"fixture-automation_name","source":"fixture-source"},"due_on":"fixture-due_on","priority":"","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z","revision":1,"finished_at":"2026-01-01T00:00:00Z","labels":["fixture-labels"],"claim":{"by":"fixture-by","until":"2026-01-01T00:00:00Z"},"assignee":"fixture-assignee"},"mentioned_user_ids":["fixture-mentioned_user_ids"],"quiet":false},
  "ticket.deleted": {"id":"fixture-id","title":"fixture-title","project_id":"fixture-project_id"},
  "ticket.developer_changed": {"ticket":{"id":"fixture-id","project_id":"fixture-project_id","category_id":"fixture-category_id","type_id":"fixture-type_id","title":"fixture-title","body":"fixture-body","status":"fixture-status","position":1,"number":1,"doc_id":"fixture-doc_id","developer":"fixture-developer","developer_id":"fixture-developer_id","tester":"fixture-tester","tester_id":"fixture-tester_id","reporter":{"kind":"user","login":"fixture-login","automation_id":"fixture-automation_id","automation_name":"fixture-automation_name","source":"fixture-source"},"due_on":"fixture-due_on","priority":"","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z","revision":1,"finished_at":"2026-01-01T00:00:00Z","labels":["fixture-labels"],"claim":{"by":"fixture-by","until":"2026-01-01T00:00:00Z"},"assignee":"fixture-assignee"},"from":"fixture-from","from_id":"fixture-from_id","to":"fixture-to","to_id":"fixture-to_id","actor":{"kind":"user","automation_id":"fixture-automation_id","automation_name":"fixture-automation_name","play_label":"fixture-play_label","trail_id":"fixture-trail_id","user_id":"fixture-user_id"}},
  "ticket.due_date_changed": {"ticket":{"id":"fixture-id","project_id":"fixture-project_id","category_id":"fixture-category_id","type_id":"fixture-type_id","title":"fixture-title","body":"fixture-body","status":"fixture-status","position":1,"number":1,"doc_id":"fixture-doc_id","developer":"fixture-developer","developer_id":"fixture-developer_id","tester":"fixture-tester","tester_id":"fixture-tester_id","reporter":{"kind":"user","login":"fixture-login","automation_id":"fixture-automation_id","automation_name":"fixture-automation_name","source":"fixture-source"},"due_on":"fixture-due_on","priority":"","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z","revision":1,"finished_at":"2026-01-01T00:00:00Z","labels":["fixture-labels"],"claim":{"by":"fixture-by","until":"2026-01-01T00:00:00Z"},"assignee":"fixture-assignee"},"previous_due_on":"fixture-previous_due_on","actor":{"kind":"user","automation_id":"fixture-automation_id","automation_name":"fixture-automation_name","play_label":"fixture-play_label","trail_id":"fixture-trail_id","user_id":"fixture-user_id"}},
  "ticket.evidence_changed": {"ticket_id":"fixture-ticket_id","project_id":"fixture-project_id","cause":"test","head_sha":"fixture-head_sha"},
  "ticket.feedback_changed": {"project_id":"fixture-project_id","request_id":"fixture-request_id","change":"board"},
  "ticket.field_changed": {"ticket":{"id":"fixture-id","project_id":"fixture-project_id","category_id":"fixture-category_id","type_id":"fixture-type_id","title":"fixture-title","body":"fixture-body","status":"fixture-status","position":1,"number":1,"doc_id":"fixture-doc_id","developer":"fixture-developer","developer_id":"fixture-developer_id","tester":"fixture-tester","tester_id":"fixture-tester_id","reporter":{"kind":"user","login":"fixture-login","automation_id":"fixture-automation_id","automation_name":"fixture-automation_name","source":"fixture-source"},"due_on":"fixture-due_on","priority":"","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z","revision":1,"finished_at":"2026-01-01T00:00:00Z","labels":["fixture-labels"],"claim":{"by":"fixture-by","until":"2026-01-01T00:00:00Z"},"assignee":"fixture-assignee"},"field_id":"fixture-field_id","field":"fixture-field","from":"fixture-from","to":"fixture-to","actor":{"kind":"user","automation_id":"fixture-automation_id","automation_name":"fixture-automation_name","play_label":"fixture-play_label","trail_id":"fixture-trail_id","user_id":"fixture-user_id"}},
  "ticket.finished": {"ticket":{"id":"fixture-id","project_id":"fixture-project_id","category_id":"fixture-category_id","type_id":"fixture-type_id","title":"fixture-title","body":"fixture-body","status":"fixture-status","position":1,"number":1,"doc_id":"fixture-doc_id","developer":"fixture-developer","developer_id":"fixture-developer_id","tester":"fixture-tester","tester_id":"fixture-tester_id","reporter":{"kind":"user","login":"fixture-login","automation_id":"fixture-automation_id","automation_name":"fixture-automation_name","source":"fixture-source"},"due_on":"fixture-due_on","priority":"","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z","revision":1,"finished_at":"2026-01-01T00:00:00Z","labels":["fixture-labels"],"claim":{"by":"fixture-by","until":"2026-01-01T00:00:00Z"},"assignee":"fixture-assignee"}},
  "ticket.intake_form_changed": {"workspace_id":"fixture-workspace_id","project_id":"fixture-project_id","public":false,"actor_id":"fixture-actor_id"},
  "ticket.label_colors_changed": {"project_id":"fixture-project_id","label":"fixture-label","color":"fixture-color"},
  "ticket.labels_changed": {"ticket":{"id":"fixture-id","project_id":"fixture-project_id","category_id":"fixture-category_id","type_id":"fixture-type_id","title":"fixture-title","body":"fixture-body","status":"fixture-status","position":1,"number":1,"doc_id":"fixture-doc_id","developer":"fixture-developer","developer_id":"fixture-developer_id","tester":"fixture-tester","tester_id":"fixture-tester_id","reporter":{"kind":"user","login":"fixture-login","automation_id":"fixture-automation_id","automation_name":"fixture-automation_name","source":"fixture-source"},"due_on":"fixture-due_on","priority":"","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z","revision":1,"finished_at":"2026-01-01T00:00:00Z","labels":["fixture-labels"],"claim":{"by":"fixture-by","until":"2026-01-01T00:00:00Z"},"assignee":"fixture-assignee"},"added":["fixture-added"],"removed":["fixture-removed"],"actor":{"kind":"user","automation_id":"fixture-automation_id","automation_name":"fixture-automation_name","play_label":"fixture-play_label","trail_id":"fixture-trail_id","user_id":"fixture-user_id"}},
  "ticket.link_created": {"link":{"ticket_id":"fixture-ticket_id","kind":"found_in","target_id":"fixture-target_id","created_at":"2026-01-01T00:00:00Z"}},
  "ticket.link_deleted": {"link":{"ticket_id":"fixture-ticket_id","kind":"found_in","target_id":"fixture-target_id","created_at":"2026-01-01T00:00:00Z"}},
  "ticket.merge_dismissed": {"ticket_id":"fixture-ticket_id","into_id":"fixture-into_id","project_id":"fixture-project_id","actor":{"kind":"user","automation_id":"fixture-automation_id","automation_name":"fixture-automation_name","play_label":"fixture-play_label","trail_id":"fixture-trail_id","user_id":"fixture-user_id"}},
  "ticket.merge_proposed": {"ticket_id":"fixture-ticket_id","into_id":"fixture-into_id","project_id":"fixture-project_id","actor":{"kind":"user","automation_id":"fixture-automation_id","automation_name":"fixture-automation_name","play_label":"fixture-play_label","trail_id":"fixture-trail_id","user_id":"fixture-user_id"}},
  "ticket.merged": {"ticket_id":"fixture-ticket_id","into_id":"fixture-into_id","project_id":"fixture-project_id","actor":{"kind":"user","automation_id":"fixture-automation_id","automation_name":"fixture-automation_name","play_label":"fixture-play_label","trail_id":"fixture-trail_id","user_id":"fixture-user_id"}},
  "ticket.position_changed": {"ticket_id":"fixture-ticket_id","project_id":"fixture-project_id","status":"fixture-status","category_id":"fixture-category_id","position":1,"revision":1,"updated_at":"2026-01-01T00:00:00Z","actor":{"kind":"user","automation_id":"fixture-automation_id","automation_name":"fixture-automation_name","play_label":"fixture-play_label","trail_id":"fixture-trail_id","user_id":"fixture-user_id"},"order":{"from":1,"to":1,"by":1,"check":1}},
  "ticket.project_changed": {"ticket_id":"fixture-ticket_id","project_id":"fixture-project_id","previous_project_id":"fixture-previous_project_id"},
  "ticket.review_posted": {"review":{"ticket_id":"fixture-ticket_id","owner":"fixture-owner","repo":"fixture-repo","number":1,"head_sha":"fixture-head_sha","html_url":"fixture-html_url","reviewer_id":"fixture-reviewer_id","created_at":"2026-01-01T00:00:00Z"},"project_id":"fixture-project_id"},
  "ticket.status_changed": {"ticket":{"id":"fixture-id","project_id":"fixture-project_id","category_id":"fixture-category_id","type_id":"fixture-type_id","title":"fixture-title","body":"fixture-body","status":"fixture-status","position":1,"number":1,"doc_id":"fixture-doc_id","developer":"fixture-developer","developer_id":"fixture-developer_id","tester":"fixture-tester","tester_id":"fixture-tester_id","reporter":{"kind":"user","login":"fixture-login","automation_id":"fixture-automation_id","automation_name":"fixture-automation_name","source":"fixture-source"},"due_on":"fixture-due_on","priority":"","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z","revision":1,"finished_at":"2026-01-01T00:00:00Z","labels":["fixture-labels"],"claim":{"by":"fixture-by","until":"2026-01-01T00:00:00Z"},"assignee":"fixture-assignee"},"from":"fixture-from","to":"fixture-to","actor":{"kind":"user","automation_id":"fixture-automation_id","automation_name":"fixture-automation_name","play_label":"fixture-play_label","trail_id":"fixture-trail_id","user_id":"fixture-user_id"},"run_id":"fixture-run_id"},
  "ticket.test_classified": {"ticket":{"id":"fixture-id","project_id":"fixture-project_id","category_id":"fixture-category_id","type_id":"fixture-type_id","title":"fixture-title","body":"fixture-body","status":"fixture-status","position":1,"number":1,"doc_id":"fixture-doc_id","developer":"fixture-developer","developer_id":"fixture-developer_id","tester":"fixture-tester","tester_id":"fixture-tester_id","reporter":{"kind":"user","login":"fixture-login","automation_id":"fixture-automation_id","automation_name":"fixture-automation_name","source":"fixture-source"},"due_on":"fixture-due_on","priority":"","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z","revision":1,"finished_at":"2026-01-01T00:00:00Z","labels":["fixture-labels"],"claim":{"by":"fixture-by","until":"2026-01-01T00:00:00Z"},"assignee":"fixture-assignee"},"result_id":"fixture-result_id","classification":"product_bug","actor":{"kind":"user","automation_id":"fixture-automation_id","automation_name":"fixture-automation_name","play_label":"fixture-play_label","trail_id":"fixture-trail_id","user_id":"fixture-user_id"}},
  "ticket.test_failed": {"ticket":{"id":"fixture-id","project_id":"fixture-project_id","category_id":"fixture-category_id","type_id":"fixture-type_id","title":"fixture-title","body":"fixture-body","status":"fixture-status","position":1,"number":1,"doc_id":"fixture-doc_id","developer":"fixture-developer","developer_id":"fixture-developer_id","tester":"fixture-tester","tester_id":"fixture-tester_id","reporter":{"kind":"user","login":"fixture-login","automation_id":"fixture-automation_id","automation_name":"fixture-automation_name","source":"fixture-source"},"due_on":"fixture-due_on","priority":"","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z","revision":1,"finished_at":"2026-01-01T00:00:00Z","labels":["fixture-labels"],"claim":{"by":"fixture-by","until":"2026-01-01T00:00:00Z"},"assignee":"fixture-assignee"},"tester":"fixture-tester","report":"fixture-report","note":"fixture-note","actor":{"kind":"user","automation_id":"fixture-automation_id","automation_name":"fixture-automation_name","play_label":"fixture-play_label","trail_id":"fixture-trail_id","user_id":"fixture-user_id"},"screenshots":["fixture-screenshots"],"heads":["fixture-heads"],"deploy_id":"fixture-deploy_id","commit":"fixture-commit","classification":"","classified_by_person":false},
  "ticket.test_flaky_marked": {"project_id":"fixture-project_id","repository":"fixture-repository","branch":"fixture-branch","suite":"fixture-suite","name":"fixture-name","commit":"fixture-commit","runs":1,"flips":1,"flake_rate":1,"flaky":false},
  "ticket.test_passed": {"ticket":{"id":"fixture-id","project_id":"fixture-project_id","category_id":"fixture-category_id","type_id":"fixture-type_id","title":"fixture-title","body":"fixture-body","status":"fixture-status","position":1,"number":1,"doc_id":"fixture-doc_id","developer":"fixture-developer","developer_id":"fixture-developer_id","tester":"fixture-tester","tester_id":"fixture-tester_id","reporter":{"kind":"user","login":"fixture-login","automation_id":"fixture-automation_id","automation_name":"fixture-automation_name","source":"fixture-source"},"due_on":"fixture-due_on","priority":"","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z","revision":1,"finished_at":"2026-01-01T00:00:00Z","labels":["fixture-labels"],"claim":{"by":"fixture-by","until":"2026-01-01T00:00:00Z"},"assignee":"fixture-assignee"},"tester":"fixture-tester","report":"fixture-report","note":"fixture-note","actor":{"kind":"user","automation_id":"fixture-automation_id","automation_name":"fixture-automation_name","play_label":"fixture-play_label","trail_id":"fixture-trail_id","user_id":"fixture-user_id"},"screenshots":["fixture-screenshots"],"heads":["fixture-heads"],"deploy_id":"fixture-deploy_id","commit":"fixture-commit","classification":"","classified_by_person":false},
  "ticket.test_regressed": {"ticket":{"id":"fixture-id","project_id":"fixture-project_id","category_id":"fixture-category_id","type_id":"fixture-type_id","title":"fixture-title","body":"fixture-body","status":"fixture-status","position":1,"number":1,"doc_id":"fixture-doc_id","developer":"fixture-developer","developer_id":"fixture-developer_id","tester":"fixture-tester","tester_id":"fixture-tester_id","reporter":{"kind":"user","login":"fixture-login","automation_id":"fixture-automation_id","automation_name":"fixture-automation_name","source":"fixture-source"},"due_on":"fixture-due_on","priority":"","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z","revision":1,"finished_at":"2026-01-01T00:00:00Z","labels":["fixture-labels"],"claim":{"by":"fixture-by","until":"2026-01-01T00:00:00Z"},"assignee":"fixture-assignee"},"fail":{"id":"fixture-id","kind":"test","passed":false,"by_agent":false,"author":"fixture-author","summary":"fixture-summary","heads":["fixture-heads"],"stale":false,"message_id":"fixture-message_id","attachments":["fixture-attachments"],"created_at":"2026-01-01T00:00:00Z","deploy_id":"fixture-deploy_id","commit":"fixture-commit","note":"fixture-note","classification":"","classified_by":"fixture-classified_by"},"pass":{"id":"fixture-id","kind":"test","passed":false,"by_agent":false,"author":"fixture-author","summary":"fixture-summary","heads":["fixture-heads"],"stale":false,"message_id":"fixture-message_id","attachments":["fixture-attachments"],"created_at":"2026-01-01T00:00:00Z","deploy_id":"fixture-deploy_id","commit":"fixture-commit","note":"fixture-note","classification":"","classified_by":"fixture-classified_by"}},
  "ticket.tester_changed": {"ticket":{"id":"fixture-id","project_id":"fixture-project_id","category_id":"fixture-category_id","type_id":"fixture-type_id","title":"fixture-title","body":"fixture-body","status":"fixture-status","position":1,"number":1,"doc_id":"fixture-doc_id","developer":"fixture-developer","developer_id":"fixture-developer_id","tester":"fixture-tester","tester_id":"fixture-tester_id","reporter":{"kind":"user","login":"fixture-login","automation_id":"fixture-automation_id","automation_name":"fixture-automation_name","source":"fixture-source"},"due_on":"fixture-due_on","priority":"","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z","revision":1,"finished_at":"2026-01-01T00:00:00Z","labels":["fixture-labels"],"claim":{"by":"fixture-by","until":"2026-01-01T00:00:00Z"},"assignee":"fixture-assignee"},"from":"fixture-from","from_id":"fixture-from_id","to":"fixture-to","to_id":"fixture-to_id","actor":{"kind":"user","automation_id":"fixture-automation_id","automation_name":"fixture-automation_name","play_label":"fixture-play_label","trail_id":"fixture-trail_id","user_id":"fixture-user_id"}},
  "ticket.unblocked": {"ticket_id":"fixture-ticket_id","project_id":"fixture-project_id","blocker_id":"fixture-blocker_id","cause":"blocker_done","actor":{"kind":"user","automation_id":"fixture-automation_id","automation_name":"fixture-automation_name","play_label":"fixture-play_label","trail_id":"fixture-trail_id","user_id":"fixture-user_id"}},
  "ticket.unmerged": {"ticket_id":"fixture-ticket_id","into_id":"fixture-into_id","project_id":"fixture-project_id","actor":{"kind":"user","automation_id":"fixture-automation_id","automation_name":"fixture-automation_name","play_label":"fixture-play_label","trail_id":"fixture-trail_id","user_id":"fixture-user_id"}},
  "ticket.updated": {"ticket":{"id":"fixture-id","project_id":"fixture-project_id","category_id":"fixture-category_id","type_id":"fixture-type_id","title":"fixture-title","body":"fixture-body","status":"fixture-status","position":1,"number":1,"doc_id":"fixture-doc_id","developer":"fixture-developer","developer_id":"fixture-developer_id","tester":"fixture-tester","tester_id":"fixture-tester_id","reporter":{"kind":"user","login":"fixture-login","automation_id":"fixture-automation_id","automation_name":"fixture-automation_name","source":"fixture-source"},"due_on":"fixture-due_on","priority":"","created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z","revision":1,"finished_at":"2026-01-01T00:00:00Z","labels":["fixture-labels"],"claim":{"by":"fixture-by","until":"2026-01-01T00:00:00Z"},"assignee":"fixture-assignee"},"actor_id":"fixture-actor_id","mentioned_user_ids":["fixture-mentioned_user_ids"]},
  "ticket_field.changed": {"project_id":"fixture-project_id","field_id":"fixture-field_id"},
  "ticket_type.created": {"ticket_type":{"id":"fixture-id","project_id":"fixture-project_id","name":"fixture-name","position":1,"color":"fixture-color","body_template":"fixture-body_template","done_checklist":["fixture-done_checklist"],"created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z"}},
  "ticket_type.deleted": {"ticket_type":{"id":"fixture-id","project_id":"fixture-project_id","name":"fixture-name","position":1,"color":"fixture-color","body_template":"fixture-body_template","done_checklist":["fixture-done_checklist"],"created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z"}},
  "ticket_type.reordered": {"project_id":"fixture-project_id","ticket_type_ids":["fixture-ticket_type_ids"],"actor_id":"fixture-actor_id"},
  "ticket_type.updated": {"ticket_type":{"id":"fixture-id","project_id":"fixture-project_id","name":"fixture-name","position":1,"color":"fixture-color","body_template":"fixture-body_template","done_checklist":["fixture-done_checklist"],"created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:00:00Z"}},
  "ticket_view.changed": {"view_id":"fixture-view_id","project_id":"fixture-project_id","owner_id":"fixture-owner_id","shared":false,"deleted":false},
  "topology.updated": {"environment":"fixture-environment","workspace_id":"fixture-workspace_id","canvas":{"schema_version":1,"nodes":[{"id":"fixture-id","type":"fixture-type","position":{"x":1,"y":1},"data":{"service_id":"fixture-service_id","name":"fixture-name","runtime":"fixture-runtime","url":"fixture-url","status":"fixture-status","replicas":1,"volume":"fixture-volume","address":"fixture-address","label":"fixture-label"}}],"edges":[{"id":"fixture-id","source":"fixture-source","target":"fixture-target","type":"fixture-type","data":{"kind":"fixture-kind"}}],"viewport":{"x":1,"y":1,"zoom":1,"width":1},"layout":1}},
  "visual_check.changed": {"project_id":"fixture-project_id","ticket_id":"fixture-ticket_id","path":"fixture-path","width":1,"change":"pages","actor":{"kind":"user","automation_id":"fixture-automation_id","automation_name":"fixture-automation_name","play_label":"fixture-play_label","trail_id":"fixture-trail_id","user_id":"fixture-user_id"}},
  "voice.huddle.ended": {"conversation_id":"fixture-conversation_id","started_by":"fixture-started_by","started_at":"2026-01-01T00:00:00Z","ended_at":"2026-01-01T00:00:00Z","people":[{"identity":"fixture-identity","name":"fixture-name"}],"members_only":false},
  "voice.huddle.started": {"conversation_id":"fixture-conversation_id","started_by":"fixture-started_by","started_at":"2026-01-01T00:00:00Z","members_only":false},
  "voice.occupancy.changed": {"conversation_id":"fixture-conversation_id","occupants":[{"identity":"fixture-identity","name":"fixture-name"}],"members_only":false},
  "welcome.progress_changed": {"user_id":"fixture-user_id"},
  "workspace.archived": {"workspace_id":"fixture-workspace_id","name":"fixture-name","slug":"fixture-slug","actor_id":"fixture-actor_id","user_ids":["fixture-user_ids"]},
  "workspace.member.added": {"invitation_id":"fixture-invitation_id","actor_id":"fixture-actor_id","user_id":"fixture-user_id","workspace_id":"fixture-workspace_id","reason":"fixture-reason","role_ids_added":["fixture-role_ids_added"],"project_ids":["fixture-project_ids"]},
  "workspace.member.removed": {"user_id":"fixture-user_id","workspace_id":"fixture-workspace_id","actor_id":"fixture-actor_id","project_ids":["fixture-project_ids"],"role_ids_added":["fixture-role_ids_added"]},
  "workspace.member.updated": {"user_id":"fixture-user_id","workspace_id":"fixture-workspace_id","actor_id":"fixture-actor_id","project_ids":["fixture-project_ids"],"role_ids_added":["fixture-role_ids_added"]},
  "workspace.restored": {"workspace_id":"fixture-workspace_id","name":"fixture-name","slug":"fixture-slug","actor_id":"fixture-actor_id","user_ids":["fixture-user_ids"]},
  "workspace.updated": {"workspace_id":"fixture-workspace_id","name":"fixture-name","slug":"fixture-slug","actor_id":"fixture-actor_id"},
};
