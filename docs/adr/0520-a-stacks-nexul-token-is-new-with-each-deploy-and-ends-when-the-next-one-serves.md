# A stack's Nexul token is new with each deploy and ends when the next one serves

Builds on ADR 0017, ADR 0249, ADR 0253, ADR 0309 and ADR 0421.

An app deployed on Nexul that files a ticket or posts in a channel needed a token someone made by hand. It carried that
person's rights in every project, lived for ever, and named the person for whatever the app wrote.

Decision: a stack can have access to Nexul of its own. Each deploy hands its containers a new token in
`NEXUL_STACK_TOKEN`, and the one before it ends. No token lives minutes and the runner serves none, so an app reads a
variable and needs no code to renew anything.

- **A person switches it on.** It is off for every stack. Giving rights takes `stacks:write` and the person's own device
  session (`identity.OwnDevice`); taking them away takes `stacks:write` alone, so an agent can end access and never give
  it.
- **A short list.** `tickets:read`, `tickets:write` to file new ones, `docs:read`, `docs:thread` to propose an edit a
  person accepts, and `channels:post` in one channel picked there. The giver must hold each. The token opens the routes
  in `deploy.credentialRoutes` and no other, so a new route is refused until someone lists it; MCP and sockets don't know
  the token at all.
- **Never more than the giver, now or later.** A request acts as an automation named after the stack
  (`identity.StackAutomation`) with the giver as its person, held to the stack's project (`Actor.Projects`), so the
  access layer answers each request with what the giver may do at that moment. The token is refused while their account is
  not active or the workspace is archived. A stack that changes project loses its access in that write, and coming back
  does not restore it.
- **It ends in the write that ends a deploy.** Two containers can serve at once during a swap, so the new token works from
  the moment it is minted and the old one goes on. `UpdateStatus` settles both: healthy ends every other token of the
  stack, failed or cancelled ends that deploy's own. A rollback and a retry are deploys like any other. A restart, a
  machine's reboot and a sleeping stack recreate nothing and end nothing, which is why the token has no expiry.
- **Minted as the job goes out.** The dispatch makes it last, stores its SHA-256 alone and puts the value on the frame in
  `container_env`, apart from `env`. A job sent again gets another in place of the first. The deploy's request event, its
  log, the stack's reads and MCP never have the value.
- **A build never sees it.** Env values become build arguments and lie in the folder an image copies. The runner adds
  `container_env` only once the build is over, to `docker run` or to the end of the compose `.env` (mode 0600, as the
  other values lie there), and takes earlier deploys' lines out of every `.env` in the checkout before the next build,
  since the compose file may have been elsewhere then. A build machine (ADR 0421) is
  sent `env` alone.
- **A runner too old to know `container_env` fails the deploy**, whose old containers go on with their token. Starting the
  app without it would end the old token for nothing.
- **A branch copy gets none.** It runs code nobody has merged. Neither does a template's stack, whose images read no such
  variable, or a stack outside every project.
- **What it writes is a stranger's.** An app passes on what its visitors typed. Its tickets are fenced in prompts, its
  posts are a bot's that mention nobody, it names no developer or tester, and its changes start no auto play. An
  automation subscribed to `ticket.created` hears its tickets, as it hears every ticket.
- **It is bounded.** One write a second after a burst of 30 and 500 a day, counted in the database, and two reads a second
  after a burst of 60.
- **The name can't collide.** Access is refused while the stack sets `NEXUL_STACK_TOKEN` itself, and that variable is
  refused while access is on.

What this does not bound, plainly:

- Whoever can deploy the stack, or open a shell on its machine, can use its token, as they can read its other variables.
- A deploy that had replaced the container before it failed leaves an app whose token has ended, until the next deploy. The
  same goes for one the server restarted under, which counts as failed.
- A backup restored over a newer database brings back the tokens of its day, as it does every token.

Rejected: a token that lives minutes behind an endpoint on the runner, which every app would need code for; a token signed
for outside services; and keeping a failed deploy's token for the containers it did start, which would leave two live
tokens with nothing to end them.

Decided 2026-12-22.
