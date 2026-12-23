# The first healthy deploy on another machine stops the copy a stack left

Extends ADR 0158, which removes a deleted stack's containers.

A stack that moved to another machine went on running on the one it left, and nothing in Nexul said so: a worker did its work
twice, and deleting the stack removed only the new containers.

Decision: once a deploy on another machine is healthy, the runner of each machine the stack was deployed to since it was last
healthy on the new one stops what the stack left there. It is stopped, never removed, and the deploy's log says what happened.

- **What is still to be stopped is a row** (`left_stack_copies`), so an offline machine, or a server that restarts, only delays it.
  It is tried as any runner connects and at the stack's next healthy deploy, without a timer. The row goes once a runner has
  answered, with the machine, or when the stack is healthy there again. A stack that has moved back is left alone.
- **Only what shows that Nexul started it for this stack is stopped.** A single container has the label `io.nexul.stack`, and a
  compose container names the stack's folder under `stacks/` as the one it was started from. It must also be older than the first
  deploy elsewhere. Anything else of the name is named in the log and goes on: containers a person started or imported among them.
- **Never on the Docker the stack runs on now.** Two machine names can be one host, where the containers of that name are the
  new ones. The server asks the new machine's runner which Docker it uses, and the old one's stops nothing on that very one. Both
  must be connected; in doubt nothing is stopped.
- **A hostname keeps the old copy up.** A gateway reaches only containers of its own machine, so stopping them would turn a site
  dark that until then served the old version. The log names the hostnames, and the next healthy deploy stops the copy once none
  goes through that machine. A gateway's own stack counts the hostnames of everything behind it.
- **Another stack of the name on the old machine** ends the wait: its deploys replace the containers, and a stop could hit them.

It costs a container with the restart policy `always`: Docker starts it again when Docker itself restarts, and only removing it,
or another policy, would prevent that. A stack that had already deployed healthily on its new machine before this keeps its old copy.

Rejected: sending the stop with `stack_sleep`, which goes by name alone, and which an older runner would carry out so; removing the
containers, which cannot be taken back when the new machine turns out to be the wrong one; and moving hostnames along, which
changes DNS nobody asked to change.

Decided 2026-12-23.
