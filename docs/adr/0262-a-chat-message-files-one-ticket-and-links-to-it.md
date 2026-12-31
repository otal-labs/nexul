# A chat message files one ticket and links to it

Bug reports arrive in chat. Someone copied the text into a ticket by hand, lost the author and the link, and the thread
never connected to the work. Doc feedback (ADR 0235) already turns selected text into a ticket; a chat message needed
the same shape, not a second path beside it.

Decision: the message's ticket button, `POST /api/tickets/from-message` and `ticket_create` with `message_id` all call
one use-case, `tickets.Service.CreateFromMessage`. Tickets reads the message and links it through a `SourceMessages`
seam wired in `server/cmd`, so it still imports neither chat nor attachments (ADR 0017).

- **Who may.** The caller must read the message through chat's own check (a DM's participants, a private channel's
  members, a ticket or doc thread through its project or doc) and hold `tickets:write` in the chosen project. A token
  held to projects reads no DM (ADR 0249), so an agent files only messages its token can read.
- **Which project.** The person picks it; a channel has none. The dialog lists the projects they may file in, the one
  in view first, and says the message and its files become visible to everyone who can see that project's board, since
  the project's readers may not read the conversation.
- **What the ticket carries.** The message as a blockquote, then who wrote it and a link to the conversation. The web
  opens the usual New ticket dialog with that quote as its description, so the person can edit it and set the type,
  category, developer and tester; the server still ends whatever they send with the author and the link, and
  `ticket_create` takes the same fields. A person is a mention, so the usual ticket mention notice tells them, and only
  if they may read the ticket; nobody the message itself mentions is told, since a stranger's post could name anyone,
  while people the filer adds are. A bot's or outside sender's shown name is
  escaped text, never a link or mention. The title is the person's, prefilled from the
  message's first line. The first ten files the description links that belong to the message's conversation are copied onto the ticket
  through the caller's own read and write checks (the same copy as `attachment_create`'s `from_attachment_id`), so
  ticket readers can open them; more files, and links to anything else, stay as they are. Ten keeps a filing, which
  holds doc feedback's lock, to a bounded amount of copying. The copy rewrites the new ticket's body once, without a
  version or event, before anyone else can have read it. If copying fails, the new ticket is deleted again, so a
  retry files it whole. The link is part of the ticket's own write, so no ticket exists without it and a message that
  already has one takes no second.
- **Same workspace.** The project must be in the message's workspace; a project elsewhere is refused, whatever client
  asks.
- **Who filed it, and who wrote it.** The reporter is the person (`user`, or `user:mcp`). A message a bot, an outside
  sender, an agent or Nexul wrote is a stranger's text, the same as a mailed ticket (ADR 0253). One predicate says so
  for both, `ListStrangerWrittenTickets`: the reporter kind is `email`, or a message no person wrote holds the ticket
  in `messages.ticket_id`. Every guard that used the `email` reporter kind reads it: a sweep leaves the ticket out, an
  automation's play and an auto play on any later moment record a skip, and every prompt that names the ticket, as
  its own or as an origin or blocker, fences its title. Its `ticket.created` is quiet, so no auto play starts on the
  filing either. The prompt and skip texts still describe the mail case first; a person may always run a play on it
  by hand.
- **One ticket per message.** `messages.ticket_id` (unique, `ON DELETE SET NULL`) holds the link. Asking again answers
  that ticket with `joined: true`; once the message has one, its button opens it. Requests are serialized in the process
  with doc feedback's lock. A message whose ticket sits in a project the caller cannot read is refused as a conflict
  rather than filed twice.
- **The thread shows it.** Linking publishes `chat.message.updated` with `ticket_id` set, so open threads show the link
  live; a reader who cannot read the ticket sees no title. On a ticket thread synced to a GitHub issue this requeues
  the same comment body, which is harmless.
- **No reply in the thread.** The link under the message says it; a reply would be noise in the channel.
- **The way back.** Deleting the ticket clears the link in the database, the message stays, and it can be filed again.

`message_id` adds its text to tools/list, paid for by shortening `ticket_create`'s description and the repository owner
and name parameters in the tickets and projects tools; `advertisedBudget` is unchanged.

Later: a slash command, auto-triage of the new ticket, and the same action on the phone.
