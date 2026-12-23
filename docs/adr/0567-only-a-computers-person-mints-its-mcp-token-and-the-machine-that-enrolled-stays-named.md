# Only a computer's person mints its MCP token, and the machine that enrolled stays named

Builds on ADR 0295 and ADR 0309.

A paired computer's MCP token is a credential with all of its person's access that outlives whatever asked for it. Any
personal access token could mint one, over the API and with `computer_mcp_token_create`, and `computer_setup_run` minted
one on the way.

Decision: a computer's MCP token is minted only on its person's own device.

- `MintMCPToken` takes `identity.OwnDevice`. `computer_mcp_token_create` stays in the tool list and answers the refusal
  with where the person does it, so an agent sends them there.
- Setup has two callers, so it asks: it reuses the token the computer already has for anyone who may run setup, and
  mints one only for the person. An agent therefore re-runs setup, retries a provider and updates skills on every
  computer that was set up before, and is refused a computer's first setup and one after its token was revoked.
- Every mint keeps its sealed copy, **Replace** and **Mint MCP token** included, so setup reuses that token too. One
  replaced by hand before this has no copy: its person runs setup once more.
- Nothing a paired computer holds changes: its token, its providers' configs and its confirmations stay as they are.
- Revoking stays open to an agent, since it only takes access away.

A computer also keeps the hostname its machine gave as it enrolled (`enrolled_hostname`, `enrolled_at`). Facts arrive only
once a runner connects and reports, so a machine that only posted the enrollment token (the race ADR 0295 accepts) used to
leave a named computer showing nothing. It is shown until that machine's own facts arrive; facts older than the
enrollment are the last machine's and don't hide it. It is the machine's own word: characters a screen draws as nothing
are dropped and it is cut at 253.

Rejected: refusing `computer_setup_run` to every agent, which would take skill updates and retries away from computers
that work today.

Decided 2026-12-22.
