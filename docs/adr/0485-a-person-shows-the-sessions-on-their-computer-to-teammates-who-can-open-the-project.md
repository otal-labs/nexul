# A person shows the sessions on their computer to teammates who can open the project

ADR 0401 lists the live sessions on a person's own computers to that person alone, so two people could still work on the
same thing without knowing. A session's title says what somebody works on, so showing it has to be their choice.

Decision: a switch on each computer, `show_sessions`, off for every one. While it is on, **Live sessions**,
`GET /api/pairing/sessions` (`team`) and `computer_list` with `team_sessions` list its sessions to teammates.

Who reads a session, every rule holding:

- **Its owner switched it on**, from their own device (ADR 0309): no token, agent or view-as switches it either way, and no
  role gets around it, the Owner's included. The owner's account is active.
- **It is in the owner's own list** (ADR 0401). A run somebody else started on a shared computer, what it opened, and there
  a thread an agent opened by itself stay out, so none is read as the owner's.
- **Its folder belongs to a project of Nexul's, and the reader can open it.** That is each project the owner picked the T3
  project for, and the one whose repository it is a clone of, among those the owner can open. With two, the reader must
  open both, since nothing says which one the session is about. With none, or one the owner was taken out of, nobody
  reads it.
- **What Nexul started is about a ticket the reader may read.** A run on a doc or a stack, an interview and a chat have
  readers of their own, whom a project does not name, so those are never shown.
- **The reader reads as themselves.** A person's own agent does; an automation, an integration and a view-as read none, nor
  does a token held to projects, which `computer_list` refuses.

What a teammate reads is the owner's name, the computer's name, the title, the project and the state. One started in T3
Code has a title made from whatever its person typed, and hiding it would leave a list that says nothing; it is shown, cut
to 120 characters with known tokens masked, and the switch says so. The branch, the T3 project, the ids and the messages
stay with the owner, so there is nothing to act on.

**The frame says no more than the list.** `computer.team_sessions_changed` names the projects a reader has to open, and
neither the session, the computer nor its owner. It goes only to people who pass the rules above, and only when a row they
read began, ended or changed: a session nobody else reads sends none. Nexul keeps what it last showed per computer, in
memory, to tell. A page also reads the list again on the frames that move access or an account.

The trade-off: Nexul hears a computer only while its owner has Nexul open (ADR 0127), so a teammate sees nothing of
somebody working in T3 Code alone. The list never asks a teammate's computer.

Rejected: a permission to read others' sessions (a role would then decide it for them); one switch per person (a private
laptop and a work one differ); showing a two-project session to readers of either.

Amends ADR 0401. Decided 2026-12-22.
