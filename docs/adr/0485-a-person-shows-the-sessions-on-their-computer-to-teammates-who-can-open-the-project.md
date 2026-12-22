# A person shows the sessions on their computer to teammates who can open the project

ADR 0401 lists the live sessions on a person's own computers to that person alone, so two people could still work on the
same thing without knowing. A session's title says what somebody works on, so showing it has to be their choice.

Decision: a switch on each computer, `show_sessions`, off for every one. While it is on, **Live sessions**,
`GET /api/pairing/sessions` (`team`) and `computer_list` with `team_sessions` list its sessions to teammates.

Who reads a session, every rule holding:

- **Its owner switched it on**, from their own device (ADR 0309): no token, agent or view-as switches it either way, and no
  role gets around it, the Owner's included. The owner's account is active.
- **A person opened it, and it is the owner's.** A run somebody else started on a shared computer stays out, with what it
  opened. A thread an agent opened by itself, or forked, stays out on every computer: its title may come from anything that
  agent read, and nothing links it to where that was. T3 Code says on each thread who opened it.
- **Its folder belongs to a project of Nexul's, and the reader can open it.** That is each project the owner picked the T3
  project for, and the one whose repository it is a clone of, among those the owner can open. With two, the reader must
  open both, since nothing says which one the session is about. With none, or one the owner was taken out of, nobody
  reads it.
- **What Nexul opened is about a ticket the reader may read, and is on record as such.** A run on a doc or a stack, an
  interview, a setup session and a chat have readers of their own, whom a project does not name, so those are never shown.
  Records go: an agreed ask leaves none, and a conversation keeps only its newest thread. So no record never means "typed by
  its owner". Nexul names each thread it opens with an id of its own making (a UUIDv7, `ids.Minted`), and T3 Code
  names its own otherwise, so the id itself says for good who opened it, on threads from before this decision too.
- **The reader reads as themselves.** A person's own agent does; an automation, an integration and a view-as read none, nor
  does a token held to projects, which `computer_list` refuses.

What a teammate reads is the owner's name, the computer's name, the title, the project and the state. One started in T3
Code has a title made from whatever its person typed first, and hiding it would leave a list that says nothing; it is
shown, cut to 120 characters, and the switch says so. Known tokens are masked, also one T3 Code cut off at the title's end. The branch, the T3 project, the ids and the messages
stay with the owner, so there is nothing to act on.

**The frame says no more than the list.** `computer.team_sessions_changed` names the projects a reader has to open, and
neither the session, the computer nor its owner. It goes only to people who pass the rules above, and only when a row they
read began, ended or changed: a session nobody else reads sends none. Nexul keeps what it last showed per computer, in
memory, to tell. A page also reads the list again on the frames that move access or an account.

The trade-off: Nexul hears a computer only while its owner has Nexul open (ADR 0127), so a teammate sees nothing of
somebody working in T3 Code alone. The list never asks a teammate's computer.

Rejected: a permission to read others' sessions (a role would then decide it for them); one switch per person (a private
laptop and a work one differ); showing a two-project session to readers of either; a table of every thread Nexul opened
(it knows nothing of the threads before it, needs a rule for what removes a row, and one missed write shows a private title,
where the id can't be missed). Were T3 Code to name threads as Nexul does, theirs would be hidden, not Nexul's shown.

`team_sessions` on `computer_list` adds 55 characters to `tools/list`, and the budget rises by them.

Amends ADR 0401. Decided 2026-12-22.
