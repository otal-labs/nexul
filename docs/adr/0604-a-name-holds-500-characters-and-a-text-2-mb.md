# A name holds 500 characters and a text 2 MB

A member could save a 30 MB ticket title, and every list then carried it. Bodies had no limit but the request's.

Decision: `internal/platform/limits` is the one rule. A name or a title is at most 500 characters. A text is at most 2 MB
(2,000,000 bytes) as it is stored: for a doc, a memory and a ticket always the form the web editor saves, whichever they are
sent in, so what was accepted once can be edited; for the rest the text itself. A field with a smaller limit keeps it.

- **The use-case asks, so every way in does:** HTTP, MCP, an automation's token, a live editor's save. The refusal names the
  field, the limit and what was sent.
- **From outside, a text comes in shortened and marked.** An import, issue sync, mail, a crash and an agent's finished reply
  have nobody to refuse. An import counts the records it shortened in its report.
- **A longer row from before is not broken.** It is read, its other fields are saved, and it can be made shorter; only a value
  longer than both the limit and what is there is refused. Restoring an old version is never refused.
- **The live editor stops at the limit instead of losing what is typed.** It says so from 90%, and turns away an edit that
  would pass 2 MB. Two people pasting at one moment can still pass it together: the room keeps both texts and the editor says
  it saves again once it is under. A rename made meanwhile is saved without the body. The server answers such a commit as
  refused, so the browser knows it holds unsaved text, and a save from elsewhere warns whoever typed before it replaces it.
- **`server/cmd/testdata/text_limits.txt` names what holds each text column.** A test fails on a new one, and sends every
  column listed as a name or a text one past its limit.

Known limits. In a room past the limit, a save from outside the editor (an agent's `doc_update`, a restored version) still wins
over the room, as it does over any typing not saved yet; whoever has it open can copy their version. Raw HTML in a ticket's
markdown is counted as text, where the editor may read a tag as bold. Settings of a machine or a service, such as a stack's
variables and commands, and the names on the topology canvas are held only to the size of a request.

Rejected: a column limit in SQLite, which older rows would break; counting a doc by its markdown, since a list's stored form is
many times longer and the room's socket takes 16 MB a frame; and cutting what a person sends, who would not notice.

Decided 2026-12-25.
