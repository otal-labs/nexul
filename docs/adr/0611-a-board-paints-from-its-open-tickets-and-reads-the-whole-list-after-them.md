# A board paints from its open tickets, and reads the whole list after them

Builds on ADRs 0139, 0140 and 0610.

A board read every ticket of its project before it showed one. Most of those are done, and Done is folded until somebody
opens it: at 8,000 tickets, 1,400 of them open, that was 564 KB compressed where the open ones are 102 KB.

Decision: a board that isn't cached asks for `GET /api/tickets?project_id=…&open=true`, which leaves out the done-stage
columns, and shows it. Then it asks for the whole list, as it did, and shows that from then on.

- **The whole list stays the only truth.** It is read whole and never put together from two parts. A ticket that changes
  column between two reads would be in both parts or in neither, and no revision or hash of one part shows that. The cost
  is the open tickets sent twice on a cold board, a fifth more; nothing after it changes.
- **The open tickets are one more list.** They are cached under the board's key with `open` added, so every rule that
  follows a ticket in a list finds them. Their columns are complete, so a drag among them is proved by its hash. A drag in
  Done can't be, and is read.
- **They keep a card that goes to Done.** It is on screen there, so a read of the open tickets, which no longer holds it,
  leaves it until the whole list comes.
- **The viewer's own change cancels the whole list that is out**, as it does a refetch, and asks again once it is saved or
  refused: an edit, a drop, a new ticket, a delete. Something is on screen, so an answer from before it would undo it. Who
  keeps changing things faster than the list comes keeps Done away until they stop.
- **A card dropped into Done gets no place there until Done is in.** A place that names no neighbour is the top, and every
  finished card would move down for it. The change of column alone puts it last.
- **They go when the whole list is here**, and with the board. An older copy that nothing follows must never come back.
- **What isn't known isn't counted.** Until the whole list is here Done has a dash for its count, lanes show no progress,
  saved views no numbers, the line under the title says "open tickets", and no board is called empty. When that read
  fails the open tickets stay, with the reason and a way to try again.

The phone does the same. A server from before `open` answers with every ticket, so a newer phone app reads such a board
twice and shows it no earlier than before.

Rejected: reading only the done tickets second, for the reason above; loading Done when it is opened, since the counts,
the search and the saved views need it.

Decided 2026-12-28.

Amended 2026-12-30: the phone's board has no search and shows no saved view's number, so it reads the whole list only once
its done tickets are wanted: a done section opened, or the board looked at by Mine, a cycle or a view. Until then it
follows the open tickets alone, keeps those on the phone (ADR 0612), and takes the count beside a folded Done from
`GET /api/projects/{id}/ticket-counts`, read again when a ticket enters or leaves a done column. On the 1,400-ticket seed
that is 219 KB a read instead of 801. Once read, the whole list stays for as long as the board is mounted, as above. A
viewer the count is refused to gets the whole list as before. The web is unchanged.
