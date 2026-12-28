# A moved card's frame says how to follow it, and proves the order

Builds on ADRs 0139 and 0140.

A drag on a board moves one card and sometimes a run of others that make room for it. `ticket.position_changed` named
the card alone, so every open board of the project read all its tickets again after each drag, the dragging one too:
895 KB for 2,000 tickets.

Decision: the frame, and the answer of `PATCH /api/tickets/{id}/position`, carry `order`: `from`, `to` and `by` say which
other positions of that column and category moved down and how far, and `check` is a hash of every card there after the
move, by id and position. A client moves the cards itself, hashes what it now shows, and keeps it only when the two are
the same. Anything else is read again, as before.

- **The hash is the proof.** A frame that was lost, came late or out of order, a card the client has never seen, and two
  cards on one place all give another hash, so the rules of when to trust a patch need not list how it can go wrong. The
  moved card's own revision is compared as well, since the hash says nothing of it.
- **One hash over the whole cell, sorted by id.** A sum of a hash per card would be cheaper to keep up to date, but in it
  two cards that move by the same amount can cancel out. It is 32-bit FNV-1a, a few lines in Go and in TypeScript; it
  guards against missed changes, not against a forger, who would have to be the server.
- **A place is shown from frames of moves, never from a save.** Making room changes a card's position and not its
  revision, so the answer to an edit can carry the place from before a drag. The next copy of a ticket that stays in its
  column and category keeps the place already shown. A copy more than one revision ahead is taken as it is: the ticket may
  have left and come back.
- **A client never makes up a revision.** `ticket.category_changed` carries the `position`, `revision` and `updated_at`
  the write stored. Each view takes them only on a copy from right before the move, and is read when it missed more. A
  revision the client counted itself could run ahead of the server's, and every later change would look old.
- **Both ways of old and new work.** `order` is optional: an app that doesn't know it reads as it did, and an app that
  gets a frame without it reads too.
- **It tells nobody anything new.** The frame goes to who may read the project's tickets, and holds positions and a hash,
  no id or title of another card. An automation or a webhook that gets the event gets the same.

A drag into another lane is followed as two frames, the move there and the place; the phone reads the first. The tab that did it reads the board
once, because the category endpoints answer with no ticket.
