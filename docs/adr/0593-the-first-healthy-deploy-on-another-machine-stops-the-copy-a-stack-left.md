# The first healthy deploy on another machine stops the copy a stack left

Extends ADR 0158, which removes a deleted stack's containers.

A stack that moved to another machine went on running on the one it left, and nothing in Nexul said so: a worker did its work
twice, and deleting the stack removed only the new containers.

Decision: once a deploy on another machine is healthy, the runner of each machine where the stack was started since it was last
healthy on the new one stops what the stack left there. It is stopped, never removed, and the deploy's log says what happened.
In doubt it goes on running, and the log says why: a second copy costs less than somebody else's containers or a site gone dark.

- **What is still to be stopped is a row** (`left_stack_copies`), so an offline machine, or a server that restarts, only delays it.
  It is tried as any runner connects and at the stack's next healthy deploy, without a timer. The row goes once a runner has
  answered, with the machine, or when the stack is healthy there again. A stack that has moved back is left alone.
- **Where something was started** is read from the deploys: a healthy one, or a failed one whose log has the step that starts
  containers. A build that failed left nothing. Log lines go after a while, and an old failed deploy then no longer counts.
- **Only what shows that Nexul started it for this stack is stopped**, and no name is enough for that. A compose container counts
  when compose notes that it was started from the stack's checkout or template folder under the machine's own stack root, which
  the server sends. `/opt/stacks/shop`, where people keep projects they run by hand, is not that folder. While the root isn't
  known, nothing is stopped. A single container counts when it has the label `io.nexul.stack` under a name a deploy gives, and its
  image was not built for another stack: a container has the labels of its image too. Each must also be older than the first deploy
  elsewhere. Anything else of the name is named in the log and goes on: containers a person started or imported among them.
- **Never on the Docker the stack runs on now.** Two machine names can be one host, where the containers of that name are the
  new ones. The server asks the new machine's runner which Docker it uses, and the old one's stops nothing on that very one. Both
  must be connected; in doubt nothing is stopped.
- **What still serves visitors keeps the old copy up.** A gateway reaches only containers of its own machine, so stopping them would
  turn a site dark that until then served the old version. Counted are the stack's hostnames through a gateway there, another
  stack's that names one of its containers, and a tunnel's own hostname whose origin names one, or a port one opens on the
  machine, unless its connector is known to run elsewhere. A stack that is itself a gateway there, one Nexul made or one that was adopted, stays up while the gateway exists,
  since not every route of it need be known to Nexul. The log names them, and the next healthy deploy stops the copy once none is
  left. For a stack deleted meanwhile, any container name that begins with its slug counts.
- **Another stack of the name on the old machine** ends the wait: its deploys replace the containers, and a stop could hit them.

Not seen are routes made outside Nexul: a DNS record to a port the stack opens on the old machine, say, or a proxy somebody runs by
hand. Their site goes dark when the old copy stops, and starting it again brings it back.

It costs a container with the restart policy `always`: Docker starts it again when Docker itself restarts, and only removing it,
or another policy, would prevent that. A stack that had already deployed healthily on its new machine before this keeps its old copy.

Rejected: sending the stop with `stack_sleep`, which goes by name alone, and which an older runner would carry out so; removing the
containers, which cannot be taken back when the new machine turns out to be the wrong one; and moving hostnames along, which
changes DNS nobody asked to change.

Decided 2026-12-23.
