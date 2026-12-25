-- One rule per statement returning the key of each row that breaks it; `-- scope: instance` skips a test's partial world (ADR 0325).

-- name: tickets_position_unique
-- why: Two cards on one slot of a board cell swap places on every refetch.
SELECT status || '/' || COALESCE(category_id, '') || '/' || position FROM tickets
GROUP BY status, category_id, position HAVING COUNT(*) > 1;

-- name: tickets_status_in_project
-- why: A ticket whose status belongs to another project sits on no board.
SELECT t.id FROM tickets t LEFT JOIN statuses s ON s.id = t.status WHERE s.id IS NULL OR s.project_id IS NOT t.project_id;

-- name: tickets_category_in_project
-- why: A ticket in another project's lane is drawn in a lane its board does not have.
SELECT t.id FROM tickets t JOIN categories c ON c.id = t.category_id WHERE c.project_id IS NOT t.project_id;

-- name: tickets_type_in_project
-- why: A ticket typed by another project's type shows a type its project cannot pick or rename.
SELECT t.id FROM tickets t JOIN ticket_types y ON y.id = t.type_id WHERE y.project_id IS NOT t.project_id;

-- name: tickets_claim_has_holder
-- why: A live claim names who holds it; a lapsed one keeps its holder for their Needs you lane, but an expiry with no holder blocks everyone.
SELECT id FROM tickets WHERE claimed_by = '' AND claimed_until IS NOT NULL;

-- name: ticket_parent_single
-- why: A sub-ticket lives under one parent; two parents double-count its progress.
SELECT ticket_id FROM ticket_links WHERE kind = 'parent' GROUP BY ticket_id HAVING COUNT(*) > 1;

-- name: ticket_links_not_self
-- why: A ticket blocking or parenting itself can never be unblocked or finished.
SELECT ticket_id FROM ticket_links WHERE ticket_id = target_id;

-- name: ticket_blockers_acyclic
-- why: Tickets that wait on each other through blocked-by links are never ready, and nothing points at the loop.
WITH RECURSIVE reach(id, node) AS (
  SELECT ticket_id, target_id FROM ticket_links WHERE kind = 'blocked_by' AND target_id IS NOT NULL
  UNION
  SELECT r.id, l.target_id FROM reach r JOIN ticket_links l ON l.ticket_id = r.node WHERE l.kind = 'blocked_by' AND l.target_id IS NOT NULL
)
SELECT DISTINCT id FROM reach WHERE node = id;

-- name: ticket_links_same_project_parent
-- why: A sub-ticket lives in its parent's project; moving a ticket detaches it.
SELECT l.ticket_id FROM ticket_links l JOIN tickets a ON a.id = l.ticket_id JOIN tickets b ON b.id = l.target_id
WHERE l.kind = 'parent' AND a.project_id IS NOT b.project_id;

-- name: ticket_merges_state_whole
-- why: A merged duplicate records who merged it and when; a proposal records neither.
SELECT ticket_id FROM ticket_merges
WHERE (state = 'merged' AND (merged_at IS NULL OR merged_by = '')) OR (state = 'proposed' AND merged_at IS NOT NULL);

-- name: ticket_merges_not_self
-- why: A ticket merged into itself disappears from every list.
SELECT ticket_id FROM ticket_merges WHERE ticket_id = into_id;

-- name: release_tickets_same_workspace
-- why: A release gathers tickets of its own workspace; one from another workspace leaks into its notes.
SELECT r.ticket_id FROM release_tickets r JOIN tickets t ON t.id = r.ticket_id JOIN releases l ON l.id = r.release_id
JOIN projects tp ON tp.id = t.project_id JOIN projects lp ON lp.id = l.project_id
WHERE tp.workspace_id <> lp.workspace_id;

-- name: statuses_position_unique
-- why: Two columns on one slot swap places on every refetch.
SELECT project_id || '/' || position FROM statuses GROUP BY project_id, position HAVING COUNT(*) > 1;

-- name: categories_position_unique
-- why: Two lanes on one slot swap places on every refetch.
SELECT project_id || '/' || position FROM categories GROUP BY project_id, position HAVING COUNT(*) > 1;

-- name: ticket_types_position_unique
-- why: Two ticket types on one slot swap places on every refetch.
SELECT project_id || '/' || position FROM ticket_types GROUP BY project_id, position HAVING COUNT(*) > 1;

-- name: projects_position_unique
-- why: Two projects on one slot swap places in the sidebar on every refetch.
SELECT workspace_id || '/' || position FROM projects GROUP BY workspace_id, position HAVING COUNT(*) > 1;

-- name: projects_have_backlog
-- scope: instance
-- why: A new ticket lands in its project's first backlog column; a project without one cannot take a ticket.
SELECT p.id FROM projects p WHERE NOT EXISTS (SELECT 1 FROM statuses s WHERE s.project_id = p.id AND s.kind = 'backlog');

-- name: projects_have_default_folder
-- scope: instance
-- why: A doc with no folder lands in its project's default folder.
SELECT p.id FROM projects p WHERE NOT EXISTS (SELECT 1 FROM doc_folders f WHERE f.project_id = p.id AND f.is_default = 1);

-- name: categories_dates_ordered
-- why: A sprint that ends before it starts is never current.
SELECT id FROM categories WHERE starts_on <> '' AND ends_on <> '' AND ends_on < starts_on;

-- name: docs_folder_in_project
-- why: A doc filed in a missing folder, or another project's, is in no tree and its folder rules are not applied.
SELECT d.id FROM docs d LEFT JOIN doc_folders f ON f.id = d.folder_id
WHERE d.deleted_at IS NULL AND (f.id IS NULL OR f.project_id IS NOT d.project_id);

-- name: doc_folders_parent_in_project
-- why: A folder under a missing folder, or another project's, is unreachable in the tree.
SELECT f.id FROM doc_folders f LEFT JOIN doc_folders p ON p.id = f.parent_id
WHERE f.parent_id <> '' AND (p.id IS NULL OR p.project_id <> f.project_id);

-- name: doc_folders_acyclic
-- why: A folder that is its own ancestor makes every tree walk loop.
WITH RECURSIVE up(id, parent, depth) AS (
  SELECT id, parent_id, 0 FROM doc_folders WHERE parent_id <> ''
  UNION ALL
  SELECT up.id, f.parent_id, up.depth + 1 FROM up JOIN doc_folders f ON f.id = up.parent WHERE f.parent_id <> '' AND up.depth < 64
)
SELECT DISTINCT id FROM up WHERE parent = id OR depth >= 64;

-- name: docs_trash_whole
-- why: A trashed doc records who trashed it, or Trash cannot say whose it was.
SELECT id FROM docs WHERE (deleted_at IS NULL) <> (deleted_by = '');

-- name: doc_versions_not_ahead
-- why: A version numbered past the doc's counter is overwritten by the next save.
SELECT v.doc_id || '/' || v.version FROM doc_versions v JOIN docs d ON d.id = v.doc_id WHERE v.version > d.version;

-- name: memory_versions_head
-- why: The newest version holds the memory as it reads (a save matching it adds none), and none is numbered past the counter.
SELECT m.id FROM memories m
WHERE NOT EXISTS (
    SELECT 1 FROM memory_versions v WHERE v.memory_id = m.id
      AND v.version = (SELECT MAX(l.version) FROM memory_versions l WHERE l.memory_id = m.id)
      AND v.version <= m.version AND v.title = m.title AND v.when_to_use = m.when_to_use AND v.body = m.body
      AND v.always_included = m.always_included);

-- name: memory_versions_unique
-- why: Two rows for one version number make a revert pick one at random.
SELECT memory_id || '/' || version FROM memory_versions GROUP BY memory_id, version HAVING COUNT(*) > 1;

-- name: memories_published_not_ahead
-- why: A memory cannot publish a version it has not reached.
SELECT id FROM memories WHERE published_version > version;

-- name: memories_project_in_workspace
-- why: A memory belongs to a project of its own workspace, or the wrong members read it.
SELECT m.id FROM memories m JOIN projects p ON p.id = m.project_id WHERE p.workspace_id <> m.workspace_id;

-- name: collab_session_covers_updates
-- why: The next live edit takes last_seq + 1; an update past it would be replayed twice or overwritten.
SELECT s.doc_id FROM collab_sessions s WHERE s.last_seq < (SELECT COALESCE(MAX(u.seq), 0) FROM collab_updates u WHERE u.doc_id = s.doc_id);

-- name: tickets_search_indexed
-- why: Every ticket is in the search index once, and the index holds nothing else.
SELECT 'ticket ' || t.id FROM tickets t WHERE NOT EXISTS (SELECT 1 FROM tickets_fts_docsize f WHERE f.id = t.rowid)
UNION ALL
SELECT 'index row ' || f.id FROM tickets_fts_docsize f WHERE NOT EXISTS (SELECT 1 FROM tickets t WHERE t.rowid = f.id);

-- name: docs_search_indexed
-- why: Every doc is in the search index once, and the index holds nothing else.
SELECT 'doc ' || d.id FROM docs d WHERE NOT EXISTS (SELECT 1 FROM docs_fts_docsize f WHERE f.id = d.rowid)
UNION ALL
SELECT 'index row ' || f.id FROM docs_fts_docsize f WHERE NOT EXISTS (SELECT 1 FROM docs d WHERE d.rowid = f.id);

-- name: ticket_notes_search_live
-- why: A note file is indexed once, under the ticket whose thread holds it, and only while that note is not deleted.
SELECT f.attachment_id FROM ticket_notes_fts f
WHERE NOT EXISTS (
  SELECT 1 FROM messages m JOIN conversations c ON c.id = m.conversation_id
  WHERE m.attachment_id = f.attachment_id AND m.deleted_at IS NULL AND c.ticket_id = f.ticket_id)
UNION ALL
SELECT attachment_id FROM ticket_notes_fts GROUP BY attachment_id HAVING COUNT(*) > 1;

-- name: attachments_one_owner
-- why: A file belongs to exactly one doc, ticket, conversation or memory; that owner decides who may read it.
SELECT id FROM attachments
WHERE (doc_id IS NOT NULL) + (ticket_id IS NOT NULL) + (conversation_id IS NOT NULL) + (memory_id IS NOT NULL) <> 1;

-- name: attachments_size_matches
-- why: The stored size is what quotas and downloads trust.
SELECT id FROM attachments WHERE size <> length(data);

-- name: messages_attachment_exists
-- why: A message pointing at a missing file shows a broken attachment forever.
SELECT m.id FROM messages m WHERE m.attachment_id IS NOT NULL AND m.attachment_id <> ''
  AND NOT EXISTS (SELECT 1 FROM attachments a WHERE a.id = m.attachment_id);

-- name: messages_reply_in_conversation
-- why: A reply quotes a message of its own conversation, or it leaks or loses the quoted text.
SELECT m.id FROM messages m WHERE m.reply_to IS NOT NULL AND m.reply_to <> ''
  AND NOT EXISTS (SELECT 1 FROM messages r WHERE r.id = m.reply_to AND r.conversation_id = m.conversation_id);

-- name: conversations_kind_columns
-- why: A thread knows what it is the thread of; a channel is the thread of nothing.
SELECT id FROM conversations
WHERE (kind = 'ticket_thread' AND ticket_id IS NULL) OR (kind = 'doc_thread' AND doc_id IS NULL)
   OR (kind = 'interview_thread' AND project_id IS NULL)
   OR (kind IN ('channel', 'dm', 'voice_channel') AND (ticket_id IS NOT NULL OR doc_id IS NOT NULL));

-- name: conversations_project_in_workspace
-- why: A conversation's members are its workspace's; a project from another workspace shows it to the wrong people.
SELECT c.id FROM conversations c JOIN projects p ON p.id = c.project_id WHERE p.workspace_id <> c.workspace_id;

-- name: conversations_ticket_in_workspace
-- why: A ticket thread's workspace decides whose automations and webhooks get its messages; another one gets their text.
SELECT c.id FROM conversations c JOIN tickets t ON t.id = c.ticket_id JOIN projects p ON p.id = t.project_id
WHERE c.kind = 'ticket_thread' AND p.workspace_id <> c.workspace_id;

-- name: conversations_one_general
-- why: Each workspace has one general channel that new members join.
SELECT workspace_id FROM conversations WHERE is_general = 1 GROUP BY workspace_id HAVING COUNT(*) > 1;

-- name: conversations_dm_has_people
-- why: A direct message with no participant is visible to nobody.
SELECT c.id FROM conversations c WHERE c.kind = 'dm'
  AND NOT EXISTS (SELECT 1 FROM conversation_participants p WHERE p.conversation_id = c.id);

-- name: conversations_private_has_people
-- why: A private conversation with no participant is visible to nobody.
SELECT c.id FROM conversations c WHERE c.private = 1
  AND NOT EXISTS (SELECT 1 FROM conversation_participants p WHERE p.conversation_id = c.id);

-- name: workspace_has_owner
-- scope: instance
-- why: A live workspace with members but no active owner can never change its roles again.
SELECT w.id FROM workspaces w WHERE w.archived_at IS NULL
  AND EXISTS (SELECT 1 FROM workspace_members m WHERE m.workspace_id = w.id)
  AND NOT EXISTS (
    SELECT 1 FROM member_roles mr JOIN roles r ON r.id = mr.role_id JOIN users u ON u.id = mr.user_id
    WHERE mr.workspace_id = w.id AND r.is_owner_role = 1 AND u.account_status = 'active');

-- name: member_roles_same_workspace
-- why: A role grants permissions only in its own workspace.
SELECT mr.user_id || '/' || mr.workspace_id FROM member_roles mr JOIN roles r ON r.id = mr.role_id WHERE r.workspace_id <> mr.workspace_id;

-- name: members_have_role
-- scope: instance
-- why: A member with no role can see nothing and appears in every member list.
SELECT m.user_id || '/' || m.workspace_id FROM workspace_members m
WHERE NOT EXISTS (SELECT 1 FROM member_roles mr WHERE mr.user_id = m.user_id AND mr.workspace_id = m.workspace_id);

-- name: invitation_grants_same_workspace
-- why: An invitation grants a role of the workspace it admits to.
SELECT g.invitation_id FROM invitation_grants g JOIN roles r ON r.id = g.role_id WHERE r.workspace_id <> g.workspace_id;

-- name: workspace_invites_same_workspace
-- why: A pending invite grants a role of the workspace it admits to.
SELECT i.workspace_id || '/' || i.login FROM workspace_invites i JOIN roles r ON r.id = i.role_id WHERE r.workspace_id <> i.workspace_id;

-- name: invitations_redeemed_whole
-- why: A redeemed invitation names who redeemed it and when.
SELECT id FROM invitations WHERE (redeemed_at IS NULL) <> (redeemed_by IS NULL);

-- name: removed_users_signed_out
-- why: A removed person holds no session and no live token.
SELECT u.id FROM users u WHERE u.account_status = 'removed' AND (
  EXISTS (SELECT 1 FROM sessions s WHERE s.user_id = u.id)
  OR EXISTS (SELECT 1 FROM personal_access_tokens p WHERE p.user_id = u.id AND p.revoked_at IS NULL));

-- name: sessions_push_token_single
-- why: A phone gets the notices of the account signed in on it, not of an earlier one whose session never ended.
SELECT MIN(id) FROM sessions WHERE push_token IS NOT NULL AND expires_at > CAST(strftime('%s', 'now') AS INTEGER) GROUP BY push_token HAVING COUNT(*) > 1;

-- name: permission_overwrites_target_whole
-- why: A rule targets either a person or a role, never both or neither.
SELECT rowid FROM permission_overwrites
WHERE NOT ((target = 'person' AND user_id IS NOT NULL AND role_id IS NULL) OR (target = 'role' AND role_id IS NOT NULL AND user_id IS NULL));

-- name: permission_overwrites_one_state_each
-- why: An action both allowed and denied by one rule is read as either, so a list and the check it stands for disagree.
SELECT o.rowid FROM permission_overwrites o
WHERE EXISTS (SELECT 1 FROM json_each(o.allow) a JOIN json_each(o.deny) d ON d.value = a.value);

-- name: permission_overwrites_resource_exists
-- why: A rule on a deleted thing applies to whatever reuses nothing, but it hides a deny that a restore would need.
SELECT rowid FROM permission_overwrites o WHERE CASE o.resource_type
  WHEN 'project' THEN NOT EXISTS (SELECT 1 FROM projects x WHERE x.id = o.resource_id)
  WHEN 'doc' THEN NOT EXISTS (SELECT 1 FROM docs x WHERE x.id = o.resource_id)
  WHEN 'folder' THEN NOT EXISTS (SELECT 1 FROM doc_folders x WHERE x.id = o.resource_id)
  WHEN 'stack' THEN NOT EXISTS (SELECT 1 FROM stacks x WHERE x.id = o.resource_id)
  WHEN 'computer' THEN NOT EXISTS (SELECT 1 FROM pairing_computers x WHERE x.id = o.resource_id)
  WHEN 'machine' THEN NOT EXISTS (SELECT 1 FROM machines x WHERE x.id = o.resource_id)
  ELSE 0 END;

-- name: personal_tokens_projects_exist
-- why: A token limited to projects names projects that exist; a dangling id silently narrows it to nothing.
SELECT p.id FROM personal_access_tokens p, json_each(CASE WHEN json_valid(p.project_ids) THEN p.project_ids ELSE '[]' END) j
WHERE p.revoked_at IS NULL AND NOT EXISTS (SELECT 1 FROM projects x WHERE x.id = j.value);

-- name: auto_plays_memories_exist
-- why: An auto play hands its run the memories it names; a deleted one is dropped by a trigger.
SELECT a.id FROM auto_plays a, json_each(CASE WHEN json_valid(a.memory_ids) THEN a.memory_ids ELSE '[]' END) j
WHERE NOT EXISTS (SELECT 1 FROM memories m WHERE m.id = j.value);

-- name: auto_plays_same_workspace
-- why: An auto play starts a play of its own workspace.
SELECT a.id FROM auto_plays a JOIN plays p ON p.id = a.play_id WHERE p.workspace_id <> a.workspace_id;

-- name: play_trails_state_columns
-- why: A run that ended has an end time; a live one has none, or the queue never frees its slot.
SELECT id FROM play_trails
WHERE (state IN ('done', 'failed', 'interrupted') AND ended_at IS NULL)
   OR (state IN ('starting', 'running', 'waiting') AND ended_at IS NOT NULL)
   OR state NOT IN ('starting', 'running', 'waiting', 'done', 'failed', 'interrupted');

-- name: clarification_round_ends_with_its_run
-- why: A round whose run ended but still reads as running can't be answered or closed, and its doc stays locked.
SELECT r.doc_id || '/' || r.round FROM doc_clarification_rounds r JOIN play_trails t ON t.id = r.trail_id
WHERE r.running = 1 AND t.state IN ('done', 'failed', 'interrupted');

-- name: play_trails_one_going_per_target
-- why: Two runs going on one ticket, doc, interview or stack are two agents changing the same work.
SELECT MIN(id) FROM play_trails WHERE state IN ('starting', 'running', 'waiting')
GROUP BY target_type, target_id HAVING COUNT(*) > 1;

-- name: play_queue_status_columns
-- why: A started entry points at its run; a decided entry has a decision time; a waiting one has none.
SELECT id FROM play_queue
WHERE status NOT IN ('queued', 'dispatching', 'started', 'skipped', 'didnt_run', 'cancelled')
   OR (status = 'started' AND NOT EXISTS (SELECT 1 FROM play_trails t WHERE t.id = play_queue.trail_id))
   OR (status IN ('skipped', 'didnt_run', 'cancelled') AND decided_at IS NULL);

-- name: shell_jobs_state_columns
-- why: A job that ran has a start; a job that ended has an end; a queued one has neither.
SELECT id FROM runner_shell_jobs
WHERE status NOT IN ('queued', 'running', 'succeeded', 'failed', 'timed_out', 'cancelled', 'refused')
   OR (status = 'running' AND (started_at IS NULL OR ended_at IS NOT NULL))
   OR (status IN ('succeeded', 'failed', 'timed_out') AND ended_at IS NULL)
   OR (status = 'queued' AND ended_at IS NOT NULL);

-- name: backups_state_columns
-- why: A finished backup has its end time; a copy found in the bucket has no checksum, so none is required.
SELECT id FROM backups
WHERE status NOT IN ('running', 'completed', 'failed')
   OR (status IN ('completed', 'failed') AND (finished_at IS NULL OR finished_at = 0));

-- name: deploys_known_status
-- why: The deploy list and the stack page draw only these states; another one is a deploy nobody can cancel or retry.
SELECT id FROM deploys WHERE status NOT IN ('pending', 'running', 'healthy', 'failed', 'cancelled');

-- name: doc_change_requests_decided_whole
-- why: A decided change request records who decided it and when; an open one neither.
SELECT id FROM doc_change_requests
WHERE (state = 'open') = (decided_at IS NOT NULL) OR (state <> 'open' AND decided_by = '');

-- name: memory_proposals_decided_whole
-- why: A decided memory proposal records who decided it and when; an open one neither.
SELECT id FROM memory_proposals WHERE (state = 'open') = (decided_at IS NOT NULL);

-- name: tool_approvals_decided_whole
-- why: A decided approval records who decided it and when; a pending one is not yet used.
SELECT id FROM tool_approvals
WHERE (status = 'pending' AND (decided_at IS NOT NULL OR used_at IS NOT NULL))
   OR (status IN ('approved', 'denied', 'used') AND decided_at IS NULL)
   OR (status = 'used' AND used_at IS NULL);

-- name: imports_counts_add_up
-- why: An import cannot have done or failed more items than it found.
SELECT id FROM imports WHERE done + failed > total AND total > 0;

-- name: outbox_published_flag
-- why: The relay reads published = 0; any other value is an event that is never sent or sent forever.
SELECT id FROM outbox WHERE published NOT IN (0, 1);

-- name: dead_letter_not_pending
-- why: A dead letter whose event still waits in the outbox is delivered by the relay and again by a replay.
SELECT d.id FROM dead_letters d JOIN outbox o ON o.id = d.id WHERE o.published = 0;

-- name: dead_letter_topic_matches
-- why: A replay sends the dead letter's topic; it must be the event's own.
SELECT d.id FROM dead_letters d JOIN outbox o ON o.id = d.id WHERE o.topic <> d.topic;

-- name: outbox_schema_known
-- why: Every event names a topic in the event catalog, so a consumer can read it after an upgrade.
SELECT o.id FROM outbox o WHERE o.published = 0 AND EXISTS (SELECT 1 FROM event_schemas)
  AND NOT EXISTS (SELECT 1 FROM event_schemas s WHERE s.topic = o.topic);

-- name: automation_cursors_exist
-- why: A cursor belongs to an automation; a deleted automation's cursor is dead weight read on every wake.
SELECT c.automation_id FROM automation_cursors c WHERE NOT EXISTS (SELECT 1 FROM automations a WHERE a.id = c.automation_id);

-- name: pairing_project_computers_owned
-- why: A person's run order lists only computers they own or that are shared with them.
SELECT p.user_id || '/' || p.project_id || '/' || p.computer_id FROM pairing_project_computers p
JOIN pairing_computers c ON c.id = p.computer_id
WHERE c.user_id <> p.user_id AND NOT EXISTS (SELECT 1 FROM pairing_order_shares s WHERE s.user_id = p.user_id AND s.computer_id = p.computer_id);

-- name: meetings_occurrence_single
-- why: Two meetings standing in for one occurrence show it twice and remind everyone invited twice.
SELECT series_id || '/' || replaces_at FROM meetings WHERE series_id <> '' AND replaces_at IS NOT NULL
GROUP BY series_id, replaces_at HAVING COUNT(*) > 1;

-- name: meetings_end_after_start
-- why: A meeting that ends before it starts is never on a calendar.
SELECT id FROM meetings WHERE ends_at < starts_at;

-- name: episodes_end_after_start
-- why: An outage, error-rate, degraded or check episode that ends before it starts has a negative duration on every report.
SELECT 'outage ' || id FROM service_outages WHERE ended_at IS NOT NULL AND ended_at < started_at
UNION ALL SELECT 'error rate ' || id FROM error_rate_episodes WHERE ended_at IS NOT NULL AND ended_at < started_at
UNION ALL SELECT 'degraded ' || id FROM degraded_episodes WHERE ended_at IS NOT NULL AND ended_at < started_at
UNION ALL SELECT 'check ' || id FROM stack_check_episodes WHERE ended_at <> 0 AND ended_at < started_at;

-- name: runs_end_after_start
-- why: A run, job or turn that ends before it starts has a negative duration on every report.
SELECT 'trail ' || id FROM play_trails WHERE ended_at IS NOT NULL AND ended_at < started_at
UNION ALL SELECT 'shell ' || id FROM runner_shell_jobs WHERE ended_at IS NOT NULL AND started_at IS NOT NULL AND ended_at < started_at
UNION ALL SELECT 'turn ' || id FROM pairing_setup_turns WHERE ended_at IS NOT NULL AND ended_at < started_at
UNION ALL SELECT 'automation ' || id FROM automation_runs WHERE finished_at <> 0 AND finished_at < started_at
UNION ALL SELECT 'backup ' || id FROM backups WHERE finished_at <> 0 AND finished_at < started_at;

-- name: singleton_settings
-- why: Settings tables hold one row; a second is read at random.
SELECT 'instance_settings' WHERE (SELECT COUNT(*) FROM instance_settings) > 1
UNION ALL SELECT 'audit_settings' WHERE (SELECT COUNT(*) FROM audit_settings) > 1
UNION ALL SELECT 'email_settings' WHERE (SELECT COUNT(*) FROM email_settings) > 1
UNION ALL SELECT 'backup_settings' WHERE (SELECT COUNT(*) FROM backup_settings) > 1
UNION ALL SELECT 'license_settings' WHERE (SELECT COUNT(*) FROM license_settings) > 1
UNION ALL SELECT 'instance_branding' WHERE (SELECT COUNT(*) FROM instance_branding) > 1
UNION ALL SELECT 'play_trace_settings' WHERE (SELECT COUNT(*) FROM play_trace_settings) > 1
UNION ALL SELECT 'sso_settings' WHERE (SELECT COUNT(*) FROM sso_settings) > 1
UNION ALL SELECT 'saml_settings' WHERE (SELECT COUNT(*) FROM saml_settings) > 1
UNION ALL SELECT 'license_key' WHERE (SELECT COUNT(*) FROM license_key) > 1;

-- name: instance_has_owner
-- scope: instance
-- why: Once anyone has signed in, someone active must own the default workspace: nobody else holds the instance (ADR 0151).
SELECT 'no owner' WHERE EXISTS (SELECT 1 FROM users WHERE account_status = 'active') AND EXISTS (SELECT 1 FROM workspaces)
  AND NOT EXISTS (SELECT 1 FROM member_roles mr JOIN roles r ON r.id = mr.role_id JOIN users u ON u.id = mr.user_id
                  WHERE mr.workspace_id = 'workspace-default' AND r.is_owner_role = 1 AND u.account_status = 'active');

-- name: migrations_recorded_once
-- why: The runner applies a migration whose name it has not recorded; a gap or a repeat means a half-applied upgrade.
SELECT version FROM schema_migrations GROUP BY version HAVING COUNT(*) > 1;
