# Deleting a managed stack removes its containers through its machine's runner; an adopted stack's stay

Deleting a stack removed its rows, its exposures and its services, and the confirm promised its containers were removed.
Nothing told the runner, so a deleted cloudflared gateway kept running and its tunnel then refused to delete because it
still had active connections.

Decision: `service.deleted` carries the stack's machine, slug, strategy and whether it is managed, and the runner domain
consumes it. For a managed stack it sends the machine's runner a `stack_teardown` frame: `docker compose -p <slug> down
--remove-orphans` for a compose stack, `docker rm -f <slug>` for a run stack. The compose call names only the project, so it
needs neither the checkout nor the compose file; Docker finds the project's containers by label. Volumes and the
checkout stay. The result frame is logged, and a failure is not retried because the stack record that would carry the retry
is gone.

- **An adopted (unmanaged) stack's containers are left running.** An import adopts what an owner already ran, with no
  repository and nothing Nexul created; removing it would delete someone else's workload on the strength of a button
  labelled for Nexul's own. The confirm says so. Attaching a repository makes the stack managed, and deleting it then
  removes its containers.
- **What Nexul did not make stays** (ADR 0603). A container or a compose project of the stack's name goes only when it shows that
  it is the stack's or the server's records say so.
- **A compose project's networks go too.** Compose removes them itself, except one a gateway is still on, and Docker has
  some thirty networks to give: a machine whose branch copies came and went could start no new stack in the end. The
  runner takes the gateways off such a network and removes it. One that a container of another stack is on stays.
- **The variables go too, the checkout stays.** Compose reads the stack's variables from a `.env` the runner writes in the
  checkout, under a first line that says so. The runner removes each file with that line, and leaves one the repository ships
  or a person made. Otherwise the values would stay on the disk for good, and a new stack of the name with no variables would
  run with them. A stack from a service template keeps its file, in a folder of its own: Nexul made its passwords up, so it
  may hold the only one that opens the volume that stays.
- **What an unfinished swap left goes too.** A runner killed during a swap leaves `<slug>-next` or `<slug>-old`, which would
  run on with the stack's environment. The teardown of a run stack removes them when their label says that they are the
  stack's (ADR 0206), so a stack of that name keeps its container.
- **A stopped runner does not answer.** Its Docker commands end with it, so a failure then says nothing about the
  containers. The teardown stays kept, and is sent again as a runner connects.
- **An offline runner is caught up on connect.** The frame waits in the `pending_stack_teardowns` table, one row per
  machine and slug, and is sent when a runner on that machine connects, before queued deploys, so a slug reused in the
  meantime is cleared before it is deployed again. The row is saved before the frame goes out and dropped once a
  runner has answered it, or once a deploy of the same kind reuses the slug, so neither a lost connection nor a server restart forgets a
  deleted stack's containers, and none is ever asked for again after a new stack has the name.
- **The name stays with the runner that has the teardown.** Two runners on one machine share its Docker, so until that
  runner answers, a deploy that reuses the slug goes to no other: the teardown would remove the new container. A lost
  answer releases the name after three minutes, the teardown's own limit plus the time a cancelled job may take to stop.
  After a server restart nobody can say which runner has it, so the name waits out those three minutes for every runner.
  A new stack's deploy also waits while a runner still works on the old stack's, and while the deletion itself is being
  handled; its log says that it waits for the name.
- **A new stack that has deployed keeps its containers.** A deletion can be handled minutes late, and again after a restart,
  so who has the name is read from the stacks at that moment, not from what the runners are doing. When the new stack has
  deployed, or is deploying, and is of the same kind, no teardown is sent: its deploy replaces the old containers, and a
  teardown would remove its own. A compose project and a single container do not share a name in Docker, so a new stack
  of the other kind replaces nothing. The old teardown then goes to the runner that has the new deploy, which runs it once
  that deploy has ended. A runner too old to tell the two apart gets it when it next connects. In doubt the containers
  stay and the log says so: that is when a compose file gives a container the plain name, and when the new stack's deploy
  failed, whose next one or deletion removes them.
- **A deploy under way ends first.** The handler cancels the deleted stack's deploys, queued or running, before the frame
  goes out, to the runner that ran one. The runner holds the teardown until that job has returned, so a container the job
  still starts goes too, and holds the next job until the teardown is done. Another stack's job delays neither.
- **Personal runners refuse the frame** like every other machine job, and the runner validates the slug against the slug
  alphabet because it reaches Docker's argument list.

A Cloudflare tunnel delete now removes its connections first (`DELETE .../connections`) and then the tunnel, so a connector
that outlived its stack no longer blocks it.

Rejected: running the teardown as a deploy job, which would borrow the runner's one-job slot and report a result for a
deploy record that does not exist.

Decided: 2026-10-16
