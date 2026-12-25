# A deploy removes no container Nexul did not make

Changes ADR 0206, whose deploys replaced any unlabelled container of a run stack's name, and ADR 0158, whose teardown removed
one.

A new stack `api` on a machine where somebody runs a container `api` by hand removed that container at its first deploy, and
deleting the stack did it too. A compose stack took over somebody's compose project of the same name: compose tells projects
apart by name alone, so `up --remove-orphans` replaced its containers and removed the rest. The runner could not tell such a
container from the stack's own, made by a runner older than the label or found by an import. The server can: it knows what came
up and what was imported.

Decision: the server says, on each deploy request and each teardown, which containers on the machine are the stack's by its
records (`own_containers`), and the runner touches no other that does not show it is the stack's.

- **What the server claims.** The stack's slug, once a deploy of it has started containers on that machine: it stands for the run
  container of that name, or the whole compose project. And the containers an import found there, by name, and for a compose stack
  its project. On another host the stack moved to, nothing.
- **In doubt a deploy claims.** A host can be enrolled again under another name, and still run what the stack started there under
  the old one. Refusing a deploy that worked yesterday is worse than what this decision prevents, so the server rules that out
  only by what it knows. While the old machine is still there, it asks both runners which Docker they use, and only two different
  answers make two hosts. Once the old one is removed, the new one's first enrolment decides: later than the stack's last deploy on
  the old one, it may be that host again; earlier, it stood beside it and is another. A removed name alone proves nothing, since
  moving a machine's stacks away and then removing it is the order Nexul asks for. A machine renamed before deploys followed a
  rename (0.3.124) also left its old name on them; then the stack has no move on record.
- **In doubt a delete does not.** What it removes by mistake can't be brought back, while a container left running can still be
  removed. It claims only what a deploy or an import has put on record for that very machine: by its name,
  and not from before it was enrolled, since a name can go to another host.
- **What shows that a container is the stack's without a claim.** For a run stack the label `io.nexul.stack`; for a compose stack
  that one of the project's containers was started from the stack's checkout or template folder, whatever the stack root is now, or
  is claimed. One makes the whole project the stack's, since a deploy that finds a stranger's starts nothing: compose leaves a
  service that did not change as it was, so an imported project keeps containers from the folder it came from. A failed first
  deploy can be tried again, and a finished `docker compose run` stands in no deploy's way.
- **In the way is a failed deploy, before anything is taken down.** It names the container or the project and says what to do:
  rename it, remove it, or make the stack under another name. A teardown leaves it, and says so in the logs.
- **Names of a swap stay as they are:** `<slug>-next` and `<slug>-old` were only ever removed with the label.
- **A teardown that waits for its runner claims nothing.** It is kept as a name and a kind, so only what shows that it is the
  stack's goes when the runner connects. What a teardown leaves under the stack's name, the server's log names.
- **Claiming nothing is not saying nothing.** An empty list is sent as one. A server older than this leaves the field out, and
  the runner then does as before; so does a runner older than this, which does not know the field.

Known limits. A container that somebody started by hand under the stack's name after the stack had been up on the machine counts
as the stack's while it has no label. For a deploy so does one on a host enrolled since the last deploy on the old machine, or
while the old machine is offline. A run container last deployed by a runner before the label (0.3.124) outlives its stack when the
runner was offline at the delete, or the host has another name by then, and is removed by hand. Two containers of one name can't
exist, so a compose service whose container name a plain container has still fails with Docker's own message, which names it.

Rejected: comparing images, since an imported container may have been updated by hand; asking a person to confirm at the deploy,
which a push does not wait for.

Decided 2026-12-25.
