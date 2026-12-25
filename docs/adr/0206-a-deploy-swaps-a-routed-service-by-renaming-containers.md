# A deploy swaps a routed service by renaming containers

A deploy ran `docker compose up -d` or `docker rm -f` then `docker run`, so a service behind a gateway dropped requests
for as long as its new container took to boot. A gateway reaches a service by its container name through Docker's
embedded DNS: a proxy gateway's Traefik routes and a tunnel gateway's Cloudflare ingress both say `http://<name>:<port>`.

Decision: the server names, on each deploy request, the stack's services some exposure routes to (`swap_services`). For
each one that changed (a compose container whose config hash and image already match is left to `up`, which leaves it
alone), can run twice (no host port, random ones included, no fixed `container_name`, one container running) and has a
healthcheck, the runner starts a second container beside it: `<slug>-next` for a run stack, a second replica through
`compose up --no-deps --no-recreate --scale <service>=2` for compose. It waits for that container's healthcheck, renames
the old container to `<name>-old` and the new one to the old name, then stops the old one. A new container that turns
unhealthy, stops, or is not healthy in five minutes is removed and fails the deploy, and the old one never stopped.
Compose's later `up` leaves the renamed container alone, since it matches the current config. Each container's
observation report says whether it has a healthcheck (`services.healthcheck`), so the stack page says which services a
deploy swaps.

A cancel stops the deploy for as long as the old version is up, and the runner answers it once nothing of the new one is
left. From the moment the old version goes down (a swap's first rename, the `rm` before an in-place `run`, or compose's
`up`, whose images are pulled before it), stopping halfway would leave nothing serving. So the deploy then goes on, its
record says what serves, and its log says the cancel came too late. The server keeps the deploy open until the runner has
answered, because only the runner knows which side of that moment the cancel met; a runner older than this answers
nothing, and its cancelled deploy ends at once, as before.

A deploy past that moment holds its machine's runner, so it still has to end when Docker hangs. A second cancel, at least
two seconds after the first so that a double click is one, ends it, and so does a single command that takes three hours.
The limit is long because a healthy command can be slow there: a compose too old for the pull flags pulls inside `up`, and
`up` waits out a `depends_on` that runs a long migration. It is only for a machine nobody watches; a person cancels again.
The record then says that what serves is unknown until the machine's next
report.

Known limit: before that moment a command has no limit at all. A healthy build may take any time, so a hung one ends only
when someone cancels it; the deploy's log names the command it is waiting on, and one cancel is enough there.

A runner killed during a swap leaves `<name>-next` or `<name>-old` behind, and another stack may have just that name. So
the runner puts the label `io.nexul.stack=<slug>` on each container of a run stack, and removes a leftover only when its
label names the stack, by its id; a compose container already carries its project's label. A deploy or a deletion of `api`
leaves a stack named `api-next` alone. While a container that does not say it is the stack's has one of the two names, the
service restarts in place instead of swapping, and the deploy's log names that container.

The container under the stack's own name goes the same way: when its label names another stack, such as the `api-next` a swap
of `api` is starting while a stack `api-next` is deployed or deleted, the deploy fails and says so, and the deletion leaves it.
One without the label is replaced only when the server's records say it is the stack's (ADR 0603): it may be from a runner older
than the label or imported from the machine, or one a person started by hand under that name.

A runner killed between the two renames leaves nothing under the name the gateway sends to. A run stack's swap is
finished as the next runner starts: when `<slug>` is missing, a labelled `<slug>-next` and any `<slug>-old` are there, and
all is the same five seconds later (another runner on the machine may be between its own renames), the new container takes
the name and a labelled old one is stopped and removed. Putting the old one back was rejected: it may be from a runner
that set no label, while the new one always has it and was healthy.

A runner killed at any other step leaves two versions running: the old container beside the new one, or a new one that never
took over beside the old. A run stack's second container is removed by the next runner that starts: a labelled `<slug>-next`
or `<slug>-old` beside a labelled `<slug>`, still the same container seven minutes later, is stopped and removed. That is longer
than a swap takes, whose new container has five minutes to turn healthy, so another runner on the machine that is in the middle
of one keeps both.

A compose container has no label that tells a swap's second one from one a person made or renamed by hand. So the runner
notes a compose swap in a file of its own, with both containers' ids and names, from before the first rename until the old
one is gone. The next start of that runner goes on from the note at once: the new container goes if it had not taken over,
and otherwise it takes the name and the old one goes. Where an id is gone or a name is not one the swap gave, somebody has
been at them since, and both stay. A runner killed while compose still starts the second container has noted nothing yet, and
the next deploy removes that one.

Known limits: a leftover without the label, from a runner older than it, stays until a person removes it, since nothing
certain tells whose it is. The runner looks once, as it starts, so when Docker does not answer then, the next deploy does it.

Rewriting the gateway's route to the new container was rejected: a tunnel's ingress lives in Cloudflare and changes in
seconds, not milliseconds, through the server, and the routes and exposures would then name a container that is gone
after the next deploy. Giving the new container the old name as a network alias from its start was rejected: Docker's
DNS answers with every container holding a name, so the gateway would send requests to it before it is healthy, and an
alias cannot be added to a running container without disconnecting it. The cost of renaming is a window of about one
`docker rename` (some 20ms) in which the name resolves to nothing, so a new connection opened then fails once;
connections already open stay on the old container. A compose container's first swap has no window, because compose
gives each container its own name as an alias, which the old one keeps through the rename.

Decided 2026-11-19.
