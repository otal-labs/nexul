# A pipeline is a list of plays and gates that runs only as who started it

Plan, build, review and test are separate buttons, pressed by whoever remembers. Auto plays chain them through board
stages, but a stage can't wait for a named person's approval, and nothing says "send it back to the plan, and here is why".

Decision: a workspace keeps **pipelines**, each a named, ordered list of 1 to 20 steps. A step is a ticket play or a
**gate** a person decides. A person starts one on a ticket.

## Whose computer and tokens

ADR 0344's rule holds: an approval says what may run, an agreement says who pays, and a run needs both.

- **Starting is the agreement.** It is the starter's yes to each play in the list running once, as them, on their own
  computers, never one shared with them. It takes their own session (`identity.OwnDevice`) and the right to run every play
  in the list on that ticket, checked before the first one spends anything. The dialog shows every step, whose computer it
  runs on and who decides each gate, and the press sends the revision it showed; a list changed since is refused.
- **A gate's decision moves the pipeline and never spends someone else's.** Approving lets the next play run, which the
  starter already agreed to. Sending back makes a play run again, which they did not: sent back by the starter it runs at
  once, by anyone else it stops until the starter presses **Run it again**.
- **The yes ends with what it was given to.** Before each step the starter's account must be open, else the pipeline ends.
  A ticket that is done starts no further step, as a goal's done piece starts none. A stranger's ticket merged in after the
  starter's last yes stops the next step until they press again, since they agreed to the ticket as they read it.
- **A play that doesn't finish stops the pipeline** and says why. Nothing is tried again by itself.

## Gates

- **Who decides** is the holders of the role a gate names, or, when it names none, whoever may change the ticket. A role
  deleted later opens the gate to nobody: letting more people through than it named is a person's choice. A pipeline
  whose gate's role is already gone does not start, so no play spends tokens to reach it.
- **Only a person's own session decides**, never a token, an agent, an automation or a view-as. There is no time limit.
- **Sending back** names an earlier play step and takes a note. The play that runs again is handed the note, fenced.
- A decision names the revision its person read, so two people never both decide one gate and an old page never decides the
  next one. After 100 entries in its log a pipeline can't be sent back again.

## How it runs

- **The queue that exists.** A play step is an assigned run (ADR 0281) marked with its pipeline, so one agent per ticket,
  claims, the monthly cap, the loop breaker, computers' room and cancelling are what they were. While something else is on
  the ticket the step waits.
- **Nothing is remembered about what ended.** Before each pass the dispatcher reads, in one statement, every pipeline at a
  play step with that step's queued run and trail, so a restart loses nothing. The front of the queue asks all of it again.
  A pass that ends a step's run without starting it reads them once more before it sleeps, since such an end wakes nothing.
- **A run keeps the steps it started with** (`pipeline_runs.steps`), so changing or deleting a pipeline never opens a gate
  on a ticket. A yes is to the play, not to its text, as in ADR 0344.
- **One open pipeline per ticket**, held by a unique index. It is shown on the ticket, not on the board: a board column is a
  status, and a pipeline moves none by itself.

## Agents

`pipeline_list`, `pipeline_update` and `pipeline_delete` give agents the lists and a ticket's progress. None starts a
pipeline or decides a gate. `pipeline_update` is always asked before by a token with ask-first tools (ADR 0236), since it
decides what runs on the computer of whoever starts it. `advertisedBudget` rises by their 2,130 characters.

Rejected: a play that calls other plays, which has nowhere to wait for a person; stages alone, which can't name who
approves; and letting a gate's approver pay for the next play, since whoever approves work isn't offering a computer.

Left for later: branches and parallel steps, script steps, a pipeline as a file in the repository, starting one from a
stage or an automation, and the phone, which shows only the notices.

Decided 2026-12-22.
