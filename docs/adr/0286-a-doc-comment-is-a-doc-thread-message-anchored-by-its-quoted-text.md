# A doc comment is a doc-thread message anchored by its quoted text

Builds on ADRs 0057 and 0093.

A reviewer wants to say "fix this sentence" and point at it. A doc had one thread (ADR 0093), so review arrived as loose
remarks an agent had to match to the text by guessing.

Decision: a doc comment is a message in the doc's own thread that carries the doc text it is about, `anchor`. A reply
carries `reply_to`, the comment it answers. A comment is resolved or reopened in place (`resolved_at`, `resolved_by`),
and stays in the thread either way, so a resolved one is history, never gone.

- **The anchor is the quoted text, not a position.** Several people and agents edit a doc live through the editor's
  shared document, so an offset is wrong after the next keystroke anywhere above it. The quote is found again by its
  words: the margin compares it with the doc's text, ignoring formatting and spacing, and marks the thread **Text
  changed** once the words are gone. An agent finds the same words in `doc_get`'s body. Repairing a lost anchor is
  later work.
- **A message, not a new table or domain.** The thread already gives comments their access (docs:thread on the doc,
  checked in the use-case for read, post and resolve, ADR 0057), events, live push, delete, and the trash: a trashed
  doc's thread is unreadable until it is restored, so its comments go and come back with it. Four nullable columns on
  `messages` (migration 0249) are the whole schema change.
- **Whoever may post may resolve, except under review.** An agent working through review resolves each comment it fixed,
  so resolving is not kept to the commenter or the doc's writers, and reopening is the way back. In a folder that
  requires review (ADR 0274), resolving someone else's comment is a person's decision: a token, an agent, an automation
  or a view-as resolves only its own there, so a run can't hide an objection from whoever accepts its change request.
  Chat asks the docs domain through a `ReviewFolders` port.
- **The anchor is the doc's text, so it takes docs:read.** A person can hold docs:thread without docs:read (a doc rule
  that denies reading only, or a role with the thread extra), and every anchor would show them the doc. Listing,
  posting, replying and resolving check docs:read on the doc beside the thread's own check.
- **A comment starts no agent turn.** An `@Agent` in a comment is plain text; review is read by a run that someone
  starts, never by a mention in the margin.
- **Agents list open threads with `message_list`.** `comments: "open"` lists a doc thread's unresolved comments with
  their anchors and replies, oldest first; `all` adds the resolved ones. `message_post` takes `anchor`, `reply_to` and
  `resolve`. `doc_get` is left alone: docs cannot read chat's messages without a new cross-domain edge, and the list is
  one call away. The new tool text raises the MCP budget by 518 characters.
- **The web reads by doc.** `GET /api/chat/docs/{docID}/comments` answers with the thread's id and its comments, empty
  when no one has commented, so opening a doc never starts its thread. The first comment starts it, as the Thread button
  does.

Not in this version: suggestion mode, mentions and notifications from comments, anchor repair, and comment search
(chat messages are not searchable yet).
