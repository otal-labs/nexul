package mcp

// instructions is what a client shows its agent at session start, before it loads any tool schema; keep it under
// 2,048 characters, most important first, and never repeat a tool description here.
const instructions = `Nexul is a self-hosted workspace for docs, tickets, chat, and deploys. Tools act as the signed-in user, with their permissions. A browser does not share that sign-in: unless one is signed in separately, read records here and treat screenshots as evidence; a logged-out page's not found means nothing. A person may see only some projects, so not found may mean no access.

Tool families, named object_verb:
- Planning: workspace_*, project_* (project_get lists statuses, ticket types, labels, repositories, doc folders), ticket_*, doc_*, memory_*.
- Conversation: conversation_*, message_*, botwebhook_* (bots), mention_search, notification_*.
- Shipping: stack_* (a stack is what gets deployed), deploy_*, machine_*, gateway_*, exposure_*, dns_*, topology_*, repository_*, pull_request_*.
- Agents and automation: play_*, trail_* (a trail records one play run), automation_* (per workspace), computer_* (paired computers).
- Administration: account_*, invitation_*, role_*, permission_overwrite_*, instance_*, template_*, dead_letter_*.

Workflows:
- Every update is a patch: omitted fields keep their value. Doc, ticket, play, memory updates take edits, find/replace pairs in order; each find must match once or nothing saves.
- Files: attachment_create returns a markdown line for a body or message; attachment_get reads one.
- Shipping: stack_deploy returns a deploy id; poll deploy_list with it and stack_get until it settles.
- Docs: a plan, report, or product research people turn into tickets is a doc; a memory steers how code is built. A doc's or message's html-page fence runs as a page.

Ids are opaque, but a project's id or project_id takes its key such as REF, and ticket tools a key such as REF-102, plus workspace (id or slug) when two of yours share it. Lists return items, total, has_more, and next_offset (pass it back as offset); a list given an id returns that record.

Memories: before a task, read the memory_list notes whose when-to-use fits; save durable facts with memory_create, or memory_update the one that covers them.`
