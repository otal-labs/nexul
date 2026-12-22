# A gateway or exposure created on trial is removed unless a person keeps it

A wrong gateway or exposure can cut a team off from the instance, and the way back in is the thing that just broke.
Gateways and exposures have only create and delete, so the change that can lock people out is a create: a new proxy
takes a machine's ports 80 and 443, and a new route can capture a hostname.

Decision: an instance setting, **Changes on trial**, off by default. When an Owner turns it on, every create through
`POST /api/dns/gateways`, `POST /api/dns/exposures`, `gateway_create` and `exposure_create` goes on trial for the
setting's window, and Nexul removes what it created unless a person keeps it in time.

- **Off by default.** Agents create exposures unattended today (setup flows, plays, automations); a rule that removed
  them a minute later would change existing behaviour on every instance at upgrade. Off, creates behave as before: no
  trial row, no banner, no trial in a result. The switch lives in `dns_trial_settings`, the single-row shape of the
  instance's other Owner switches, and takes `instance:write` from the Owner's own browser session.
- **The window** is part of the setting, 30 to 900 seconds, default 60: a person confirming an agent's change needs
  longer than one confirming their own.
- **Switching off keeps what is pending.** Each pending trial is confirmed by the Owner's act, with an audit row per
  trial; the flip never reverts anything.
- **The server decides.** The two HTTP routes and the two tools put every create on trial while the setting is on;
  clients cannot opt out. Deploys, branch deploys and other internal callers of the use-case are not on trial.
- **The instance's domain is a person's while the setting is on.** It redeploys the machine's existing proxy, which a
  revert cannot put back, so `gateway_create` with `instance_domain` and a token on `POST /api/dns/instance-proxy` are
  refused; a person sets it in the web app. Setting it on a proxy gateway still on trial keeps that trial in the same
  act, with its audit row, since the gateway becomes the instance's own; one being reverted is refused.
- **A delete during the trial is the revert.** Deleting an exposure or a gateway a pending trial made runs that
  trial's revert at once, so what existed before is put back and the audit row says what went, as at the deadline.
- **One change, one trial, from the first write.** A gateway is saved with its trial in one transaction, and so is an
  exposure. A gateway an exposure create provisions goes on trial when it is saved, and the exposure joins that trial
  when it is saved in turn, so a create that dies in between still has its gateway removed. The write reads the switch
  itself: one flipped off while the create was at the provider starts no trial.
- **What goes back.** A revert removes only what the change made: its exposure, then a gateway it provisioned. What
  existed before stays, each noted on the trial at create: a DNS record the exposure adopted, the gateway's stack when
  provisioning reused one of that name, and the tunnel route the hostname already had, which the revert puts back
  where a plain remove would take it away. It keeps the gateway when an exposure the trial did not make routes through
  it. The proxy routes follow the exposures, so they need no separate rule.
- **Nobody else lands on it.** No new exposure is saved on a gateway whose trial is pending or reverting, checked
  inside the exposure's own write, and an exposure never picks such a gateway for itself. A hostname takes one
  exposure, checked in the same write: two creates racing for one hostname would share a route and a record, and
  reverting one would take them from the one a person kept.
- **One at the provider.** An exposure's create, re-route and removal reach the provider one at a time. A hostname's
  route and record have no owner until its row is saved, so a create that adopted them and a revert that deletes them
  must not interleave. A re-route reads its row again once it has the slot and skips one removed meanwhile. With
  trials off and no revert under way there is nothing to interleave with, so one read of the switch and the open
  trials lets exposure work skip the slot and the trial reads, as on a server without the feature.
- **One decision between confirm and revert.** The revert claims the trial (`pending` → `reverting`) before deleting
  anything; a confirm succeeds only from `pending`. A revert that fails part-way stays `reverting` and is retried
  every 30 seconds, so the stored state never says kept for a change that went. A person's delete claims the trial
  before its deadline; when it fails half way the trial is made due at once, so the loop carries it on, and one a
  restart cut off is carried on at its deadline.
- **Nothing retries forever.** A revert still failing an hour past its deadline ends the trial as `failed`. Its audit
  row says what was removed, what is still there and the provider's last answer, and a gateway it left stays closed
  to new exposures, because its stack may already be gone. A failed trial stays in the banner with what it left until
  a person retries the revert (`failed` → `reverting`, which the loop then runs once) or keeps what is left
  (`failed` → `confirmed`, the same person-only keep), which opens the gateway again. Once
  everything it left was deleted by hand there is nothing to decide, and it leaves the banner.
- **Who keeps it.** DNS write, from a person's own browser session (`identity.OwnDevice`). A working session is the proof
  the change left the instance reachable, which a token or an agent cannot give.
- **The timer is the server's.** One loop sleeps until the soonest pending deadline and wakes on a commit to
  `dns_trials`, never polling; at start it reads the stored deadlines. A restart past a deadline reverts at once.
- **Recorded.** Every trial ends in `confirmed`, `reverted` or `failed` (a failed one again after a retry), and the transaction that ends it writes
  its audit row: a keep names the person, a revert (`system`) names the trial, whose create it undid, what it removed
  and what it kept. A restore keeps the trials still open in its copy, and its rows (`system`) say so. Each row a revert deletes is noted on the trial in the delete's own transaction, so a revert that
  finishes after a restart still names what the pass before it removed. `dns.trial_changed` (pending, confirmed,
  reverted, failed) drives the live banner and automations.
- **MCP text.** Both create tools say a trial may apply, and the topic joins the event list a tool advertises, which
  raised `advertisedBudget` by 91 characters after trimming `gateway_create`'s description.

The trial's life is modelled in `docs/verification/dns-trial` and checked exhaustively at small bounds: two creates through
one gateway, the revert's provider calls failing or answering not found, a crash between any two steps, a keep, and
the switch going off. Each rule above that the model could break without is one of its named fixes, and each
counterexample it found is a test in `internal/dns`.

Not checked against a real gateway or DNS zone: the revert was proven on SQLite with a fake provisioner and provider,
and on a running server with seeded gateways that had no stack behind them.

Rejected: always on, which removes agents' unattended work after the upgrade; a client-chosen trial, which a script
skips; a browser-side countdown, which dies with the connection it should protect; putting the instance domain on
trial, whose revert would delete the proxy the instance already had.

Decided 2026-12-10.
