# An idle branch copy sleeps until its next request

Builds on ADR 0036, ADR 0157, ADR 0240 and ADR 0361.

Every branch with a deploy rule keeps a copy of the stack running. A few days later a server holds dozens nobody opens,
each with its memory.

Decision: a branch rule that makes copies can have an idle time, 15 minutes to 7 days. A copy whose hostnames saw no
request for that long has its containers stopped, and its next request starts them again.

- **Off by default, and only copies.** A stack itself never sleeps, whatever its rules say: a rule that deploys the stack
  in place refuses an idle time, and nothing looks at a stack that is not a copy.
- **The gateway's own counts say when.** A machine's runner already reports its proxy gateways' requests every 30 seconds
  (ADR 0157's routers). Each report is where a copy is found idle, so there is no loop of its own. Time nobody counted is not
  idle: the idle time runs from the last request or from the start of the unbroken reports, whichever is later, and a report
  that leaves a proxy on the machine out breaks them.
- **The request wakes it.** While a copy sleeps, the gateway sends its hostname to the instance's
  `/pub/asleep/{container}`, with the path replaced, so no other page of the instance answers there. The request that
  arrives is what starts the copy. A person gets a page that asks again, every two seconds at first and then less often, and becomes the app; anything
  else gets a 503 with `Retry-After`. A request a reload would not repeat is told it was not delivered. The hostname goes
  to the page before the containers stop, and back once each service's healthcheck and port answer the gateway.
- **Only where a request can wake it.** A copy with no hostname, one behind a tunnel gateway, one that publishes a port on
  the machine, and one whose runner is away or predates `stack_sleep` stay awake, and `stack_get` and the copy's page say
  why. Traefik serves the page from any machine; a tunnel's ingress would have to change at Cloudflare on each sleep, and
  its counts need a token that reads analytics.
- **Uptime checks and cron jobs do not count.** While a copy may sleep, a second router takes the requests that carry the
  checks' User-Agent, so its counts are not a visitor's. A sleeping copy's checks move on and record nothing, its
  heartbeats get their full time again when it wakes, and its jobs skip their times. A job due once the idle time has
  passed does not start, so a job every minute keeps nothing awake; one already running is let finish.
- **In doubt, asleep.** A stop that failed, or whose answer was lost, may have stopped it all, so the copy stays marked asleep:
  that is the state its next request repairs. A copy the runner later reports running was never stopped, and is awake again.
- **One route update at a time.** A gateway's routes are read and sent under one lock, so a copy that wakes while another
  falls asleep never leaves either hostname on what was read before.
- **Stopped, not removed.** `docker compose stop` and `start`: volumes, containers and their names stay, so a wake pulls
  and builds nothing. The runner takes both in turn with the stack's deploys, and a deploy leaves the copy awake.
- **Anyone who can open the preview can wake it.** That is who could use it before. By hand it takes stacks:write.

Known limits: a crawler wakes a copy like a person does. A connection that stays open counts once, when it closes, so a page
that only holds a WebSocket is idle. What reaches a copy over its Docker network, without a hostname, neither counts nor wakes it.

Rejected: a page served by the runner, which containers cannot reach on every host and firewall; keeping the last request in
the gateway, which has no place for it; and holding the request until the app is up, which looks like a hang.

The text for agents was paid for by shortening `stack_update`'s own.

Decided 2026-12-22.
