# Text from outside is fenced in tool answers, by one list

A prompt has put a stranger's text between marker lines since ADR 0253. A tool's answer did so only where someone
remembered: a cron job's output was fenced, a container's log beside it in the same answer was not, though a log prints
whatever strangers sent the app. The same went for error groups, pull requests, deploy logs and a dozen error texts.

Decision: `mcp.OutsideText` lists every field of a tool's answer that can hold text a stranger or a program wrote, and the
MCP adapter fences those fields as it writes the answer.

- **One place.** The use-cases, the HTTP routes and the tools' own types stay as they are; only what an agent reads changes.
  A tool's description does not grow, since the note is in the answer, and an answer with nothing to fence has no note.
- **One pair of markers per answer,** with an id nobody outside knows, and one note that says what is between them. It comes
  first, as `outside_text`.
- **A list is fenced as a whole.** The marker lines are its first and last items, so two hundred log lines cost two marker
  lines. A script that reads such a list over MCP skips those two; the HTTP API has none.
- **A ticket says who wrote it.** Members' tickets are what agents work from, so only one a stranger wrote is fenced. Its
  answer carries `stranger_wrote`, by the test the prompts use.
- **A file is fenced when no person uploaded it,** such as a mail's or an intake form's.
- **Some tools fence for themselves.** Messages, automation runs, CI reports, cases and memory drafts say more about who
  wrote the text; the list names them as such.
- **Open needs a reason.** A field left as it is stands in the list with why.
- **A test holds the list.** It plants marked text in every column a stranger or a program writes and in the live sources,
  asks every read-only tool, and fails on text outside the markers and on a row nothing shows to be right. A second fails
  on a new column named like a program's text until someone says who writes it.

Rejected: a fence in each tool, which is how the gaps came about; a line in each description, which every session pays for
and which cannot say where the text ends; fencing whole answers, which would tell an agent to distrust its own team.

Not covered: what a tool's error message quotes, docs an import brought in, and a member who pastes a stranger's text.
