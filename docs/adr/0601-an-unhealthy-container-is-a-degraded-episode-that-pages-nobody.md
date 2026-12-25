# An unhealthy container is a degraded episode, told once and paging nobody

Adds a third kind of episode to ADR 0259, keeps a little container output although ADR 0091 stores none, and puts an unhealthy
container among what makes a stack degraded on a status page (ADR 0270) and in the catalog (ADR 0292).

A container whose own Docker healthcheck fails keeps running, so no outage opened and nothing in Nexul said a word: the row went
on reading "healthy", as its last deploy had left it. It is not an outage either. A healthcheck fails for a slow disk or a long
garbage collection as well as for a dead service, and waking somebody for that would teach them to ignore pages.

Decision: a container that Docker calls unhealthy for two minutes in a row, outside a deploy, opens a degraded episode
(`degraded_episodes`), a record beside outages and never one of them.

- **Who hears.** The stack's watchers, in their inbox, once when it starts and once when it is over. Nobody on call, no crash
  ticket, no channel post, no notification destination, no stack auto play. Automations get `service.degraded_started` and
  `service.degraded_ended`. It can't be acknowledged: an acknowledgement holds back repeats, and it has none.
- **How it ends.** Healthy for a minute, the same wait an outage has, so one that flaps is one episode. Or at once when the
  container is stopped, crashes or is replaced: a crash's own notice stands for the end, and the outage takes over. A container is
  never both; two containers of one service may be one each.
- **A deploy only holds the opening back.** Health that changes during one is still read, since Docker tells it once. A deploy's
  result says nothing of health: it looked at one container after another, and one may have turned since. So the runner reports
  what runs once a deploy is over. A container started well after an episode began is another one, and ends it as replaced.
- **The runner sends health as a container's state,** in `container_states`, not as a new action of `container_event`: a server
  from before this hangs up on an action it does not know, and ignores a field it does not know. The state says for how long it
  has been unhealthy, by the probe that turned it, so a server that restarted or a runner that was away goes on from the same
  moment. A whole report numbers its frames, and an episode whose container is in none of them is over; a machine with
  nothing on it sends one entry that names no container.
- **The output.** The last healthcheck's first 500 characters are kept on the episode, because the answer to "why" is one line that
  Docker drops within five probes. The stack's values are hidden as in its logs, a value cut in half too, it is read with
  `stacks:logs` like any container output, and no published event carries it. The server hides the values as the runner's report
  arrives, before it is an event of its own, since one that can't be handled is stored. A stack whose variables can't be read
  keeps none.

Known limits. Docker keeps five probes, so after a gap an episode can start later than the trouble did. A runner older than this
sends no health, and nothing changes for its machines.

Rejected: a column on `service_outages` that marks a row as degraded, since every reader that pages, files or counts outages would
have to know to skip it, and one that forgets wakes somebody; and restarting an unhealthy container, which Compose users leave to
their own tools.

Decided 2026-12-25.
