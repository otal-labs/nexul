-- destructive: the rules naming someone, and their private channel seats, in a workspace they are no longer a member of,
-- so that being added again starts from nothing, as RemoveMember leaves it. A rule on what no workspace holds (a machine,
-- a computer, an instance area, a stack outside every project) stays, and so do direct messages.
DELETE FROM permission_overwrites AS o WHERE o.target = 'person' AND EXISTS (
    SELECT 1 FROM workspaces w WHERE w.id = CASE o.resource_type
        WHEN 'project' THEN (SELECT p.workspace_id FROM projects p WHERE p.id = o.resource_id)
        WHEN 'folder' THEN (SELECT p.workspace_id FROM doc_folders f JOIN projects p ON p.id = f.project_id WHERE f.id = o.resource_id)
        WHEN 'doc' THEN (SELECT p.workspace_id FROM docs d JOIN projects p ON p.id = d.project_id WHERE d.id = o.resource_id)
        WHEN 'stack' THEN (SELECT p.workspace_id FROM stacks s JOIN projects p ON p.id = s.project_id WHERE s.id = o.resource_id)
        WHEN 'play' THEN (SELECT pl.workspace_id FROM plays pl WHERE pl.id = o.resource_id)
        WHEN 'channel' THEN (SELECT c.workspace_id FROM conversations c WHERE c.id = o.resource_id)
    END AND NOT EXISTS (SELECT 1 FROM workspace_members m WHERE m.workspace_id = w.id AND m.user_id = o.user_id));

DELETE FROM conversation_participants AS s WHERE EXISTS (
    SELECT 1 FROM conversations c WHERE c.id = s.conversation_id AND c.private = 1 AND c.kind IN ('channel', 'voice_channel')
      AND NOT EXISTS (SELECT 1 FROM workspace_members m WHERE m.workspace_id = c.workspace_id AND m.user_id = s.user_id));
