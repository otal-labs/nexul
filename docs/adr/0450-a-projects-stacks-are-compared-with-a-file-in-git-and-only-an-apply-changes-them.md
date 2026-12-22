# A project's stacks are compared with a file in git, and only an apply changes them

Builds on ADRs 0017, 0148, 0151, 0299, 0301 and 0309.

A stack is set up by clicking, so its setup can't be reviewed in a pull request, and agents edit files better than they
click. Written down in a repository it can be, but then whoever may push to that repository could change what runs on
people's machines.

Decision: a project may name one YAML file in one of its attached repositories. Nexul compares its stacks and hostnames
with that file and lists the differences. Nothing changes until someone who may change those stacks applies them.

- **A push only compares.** A push to the repository's default branch, as the git host names it, notes itself on the
  sync's row, and a loop that waits on the commit broadcast compares. The row keeps how many differences there are, or
  why the file could not be read. No push applies anything, so an unprotected branch gains nobody anything. A push to
  another branch or to a fork is not read.
- **As the person who switched it on.** A push is compared with what that person may do now. When their account is
  closed or they no longer hold `stacks:write` in the project, the sync switches itself off and says why. Switching it
  on, changing it and removing it take a person's own device; it is off until then.
- **An apply is the caller's own act.** Each step runs through the use-case a click takes, as whoever asked, so it does
  nothing they could not do by hand. It takes the digest of the plan they read, which covers the file and every
  difference, and is refused when either moved. One change that can't be made blocks the whole plan. A step that
  fails half way stops there and is reported; applying again carries on from what is left.
- **The file wins only over what was shown.** A difference shows the value in Nexul beside the file's, so an edit made
  by hand is seen before it is replaced. A key left out of the file keeps what Nexul has.
- **Nothing is removed.** A stack or a hostname that is not in the file is listed and kept. Moving a hostname to another
  service takes it down first, so the plan refuses it and a person removes it.
- **A stack is matched by name before slug.** A renamed stack keeps its first slug, so every entry is matched by its exact
  name first, and only a stack no entry names is found by its slug. A new entry whose slug another stack holds is
  blocked, as creating it by hand is. So is a name two stacks share on one machine.
- **What the file can't say.** Mounts, commands, Docker networks and branch deploy rules have no key, because each can
  reach a machine's own files or another project's containers. Paths stay inside the checkout. For the same reason a
  run stack, which needs a network, is changed from a file and never created by one, and a stack made from a service
  template is left alone.
- **What it can't reach.** A repository must be attached to the project already; applying attaches none. A stack's name
  that another project holds on the machine, a machine the caller may not deploy to, a stack whose own rule
  refuses them, and a hostname already in use each block the plan. The refusal never says whose it is. In use is an
  exposure's, a service's, a tunnel's own, the instance's, or a route on the gateway's tunnel or a DNS record made at the
  provider, since writing a route replaces the one that is there. What can't be read is refused, not guessed at. A
  hostname only a wildcard answers is allowed, and the plan names the wildcard.
- **No values.** `env` lists names. A value given to one, or a line with the shape of a secret or a value the
  instance holds, refuses the file at that line without repeating it. The file's text is never stored. A name the stack
  lacks is noted for a person to set.
- **Read whole or not at all.** An unknown key, a repeated one, an alias or a second document refuses the file with its
  line.
- **An apply deploys none of the project's stacks.** The stack's next deploy uses what changed. A new hostname works at
  once, and goes on trial where trials are on. On a machine with no gateway it deploys one first, as a click does, so
  the plan names it, the digest covers it, and whoever could not deploy it is refused. A second hostname for a gateway
  that goes on trial waits for a person to keep it.
- **The plan asks what the apply asks.** `CheckStack` and `PreviewExposures` answer for `CreateStack`, `UpdateStack` and
  `CreateExposure` without writing, and share their choice of gateway. A step that would now do something else is refused.
- **YAML, not TOML.** The proposal said TOML. The server already reads YAML, compose files are YAML, and a TOML reader
  would be a new dependency.
- **The way back** is git's: revert the commit and apply.
- **MCP.** One tool, `stack_sync`, plans, applies and exports, so `sync` joins the verbs a tool may end in. It raised
  `advertisedBudget` by its own 756 characters. For a token that asks before some tools, its `apply` counts as creating,
  changing and deploying a stack and adding a hostname.

Rejected: applying on a push, which hands the machines to whoever may push; storing the plan, which would show one
person's stacks to another; and deleting what the file leaves out.

Left for later: applying on a push behind a switch, machines, gateways, DNS and builds in the file, secret references,
and telling the person who switched it on when it stops, which only the settings card shows now.
