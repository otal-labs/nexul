# A ticket shows its pull request's diff, and a line comment is a thread message

Amends ADR 0034, which made hosting diff review a non-goal. Builds on ADRs 0172, 0220 and 0286.

A team that ships through agents spends much of its time reading what they changed, away from the ticket and the run that
explains it, and copies its feedback back by hand before the agent sees it.

Decision: a ticket with a linked pull request has a **Changes** tab with its diff, and a comment on a line is a message in
the ticket's thread carrying `diff_line`: repository, pull request, file, side, line and head commit (migration 0341, one
nullable column). What ADR 0034 decided about review state stands: only the git host's events write it, and nothing in
Nexul approves or requests changes.

- **Read, never stored.** `GET /api/repos/{owner}/{repo}/prs/{number}/diff` reads the files from the git host through
  Nexul's own connection on each open. No code is kept, not even the commented line, so a comment never shows code to
  someone who reads the ticket and not the code.
- **Source code takes its own permission**, `repos:code` ("Read source code in pull requests"), beside `repos:read`. Every
  role that reads pull requests today would otherwise start reading code through Nexul at the upgrade, which nobody chose
  for them. It is Owner-only until an Owner gives it to a role, and no stored role changes. The use-cases ask it, so the
  page, `pull_request_get`'s `diff` and a comment on a line, sent to an agent or not, all follow. Without it the ticket has
  no **Changes** tab; a line comment's file and line number stay readable by whoever reads the thread, as any message is.
- **Bounded.** 300 files, 200 KB a file and 1 MB in all; 64 KB for an agent, which can ask for one file. A patch is cut at a
  whole line, and the file and the diff say so.
- **A stranger's text.** The browser draws each line as a text node and spells out control and format characters, so a
  direction override cannot make code read as other code; so are characters fonts draw nothing for, the blank braille cell
  and every space but the plain one. A file's name in an agent's prompt is one quoted line, said to be
  its author's and no instruction. It never mentions anyone, since mentions are read from the comment alone.
- **A message, not a new table.** The thread already gives a comment its access, events, live push, edit and delete, and the
  agent. Nexul is the one place it lives: a copy on the git host would be two truths to keep in step, and would send it out.
- **Send to agent is an `@Agent` mention.** It steers the turn under way or continues the thread, on the computer and under
  the limits of any mention (ADR 0172), and the prompt says which line it is about. No new way to start a run.
- **A push never takes a comment being written.** The diff on screen stays while a composer holds text, and the new commit is
  offered; with nothing written the tab follows a push at once.
- **Pinned to the commit.** A comment whose commit is not the head shown, or whose line the diff no longer shows, is listed
  above the files with its commit; moving it to a new line would be a guess.
- **Only a linked pull request whose source code its author may read**, takes a comment. Whether the line exists is not
  checked against the host: a wrong one is listed apart and harms nothing.
- **Agents** read with `diff` on `pull_request_get` and comment with `diff_line` on `message_post`; the text was paid for by
  shortening `message_post`.

Left for later: copying a comment to the pull request, replies and resolving, files marked as viewed, syntax highlighting,
split view, and the phone app, which shows a line comment as a plain message.

Decided 2026-12-22.
