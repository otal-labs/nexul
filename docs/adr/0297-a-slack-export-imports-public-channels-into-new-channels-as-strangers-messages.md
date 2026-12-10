# A Slack export imports public channels into new channels as strangers' messages

Builds on ADRs 0201 and 0268.

A team moving to Nexul kept its old chat open just to search it: imports read tickets and docs (ADR 0201) but no
messages. Slack offers its history as an export zip a workspace admin downloads, not over an API a token reads.

Decision: `slack` is an import source read from an uploaded file. The Owner sends the zip as the body of
`POST /api/imports/uploads?project_id=`, which keeps it beside the database under the workspace's folder and returns
an id; `import_run` (or `POST /api/imports`) takes that id as `from`, scans, and writes on confirm like every source.

- **Public channels only.** `channels.json` names them; private channels, group messages and DMs in a full export are
  never opened. An archived channel is counted and left out.
- **New channels, never existing ones.** Each source channel becomes a public channel of its name, or `<name>-slack`
  (then `-slack-2` and on) when the name is taken, so imported text never lands in a channel people use, and deleting
  the channel is the way back out. The channel's import item records it, so a re-run reuses it.
- **Strangers' messages.** Each message posts as an external message (the GitHub comment path): the Slack author's name,
  the original time, via `slack`, no mentions, so nobody is notified and nothing listens for it to start a play. Every
  external message, GitHub's included, now reaches an agent fenced with fresh markers (`fence.External`), in the
  turn's history and in `message_list`, since no member wrote it here.
- **Text only.** `<@U…>` becomes `@Name` as plain text, links become markdown, a thread reply opens with whose thread
  it answers, and files stay links to Slack, which serves them only to people signed in there. Reactions, edits and
  linking authors to members come later.
- **Bounded.** The zip is read through its central directory, refused over 200,000 files, and each day file is
  decoded one message at a time, so memory holds one message, the channel list and the user names. The zip's own sizes
  are never trusted: every entry is read through a counter that fails at 256 MB a file (32 MB for the channel and user
  lists), 4 MB a message, and 32 GB inflated in all. Guard tests fail if a day file is read whole before its first
  message is handed over, or if a small zip that inflates to a 64 MB message is buffered. An export is capped at 2 GB
  and 1,000,000 messages; the file is deleted when the import ends, and an upload never started is deleted a day later,
  when the next one comes in.
- **Strangers, one predicate.** `fence.StrangerMessage` (mail, or another tool's text) decides for the automations
  dial-in, an agent's turn history and `message_list` alike, so no automation runs on an imported message.
- **The way back out keeps the records.** Deleting an import's channels leaves its import records, so the same export
  run again skips every message; a crash between making a channel and recording it leaves an empty channel, and the
  next run makes `<name>-slack`.
- **Discord later.** Discord has no first-party export; the format the doc names is a third-party tool's, so it waits.

Rejected: storing the zip as an attachment (bytes live in SQLite, capped at 10 MB), and writing into a channel of the
same name (an import could not be taken back out without deleting people's own messages).
