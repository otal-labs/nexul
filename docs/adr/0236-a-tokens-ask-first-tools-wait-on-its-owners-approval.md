# A token's ask-first tools wait on its owner's approval

An agent with a personal access token could do everything its person can. Nothing sat between full power and none, so
a team could not let an agent read freely and still ask before it deployed or deleted something.

Decision: a personal access token carries a list of ask-first tools, any MCP tool that changes something, set by its
owner in Your settings. An MCP call with that token to one of them does not run. Nexul records an approval bound to the
token, the tool and the call's exact arguments (keys sorted, whitespace dropped, hashed), tells the owner in their Inbox,
and holds the call open for up to 45 seconds. The owner approves or denies it in the web app's Inbox. An approved
approval lets one identical call run, once; a denied one fails the call with the reason given; one not answered within
30 minutes fails it as expired.

- **A held call that runs out of time returns, and the agent calls again.** A call held for half an hour would outlast
  every harness's tool timeout and die with the connection. One held for 45 seconds stays under the shortest one, and
  a retry with the same arguments waits on the same approval instead of asking again. The answer says so.
- **Every state change is one conditional SQL write**: asking opens at most one pending approval per call (a partial
  unique index), deciding moves only a pending, unexpired one, and running marks only an approved, unexpired, unused
  one used. A second identical call, a double click or a retry cannot run it twice, and a restart loses nothing: the
  approval is a row, and a call cut off mid-hold simply did not run.
- **Every tool is classified, in one table.** `toolRules` in `internal/auth/approval_policy.go` names every MCP tool
  that changes something as plain (asked only when ticked), always asked, refused when gated, or with argument mappings,
  and says why for every one that is not plain. The question each row answers: can this call, alone or followed by
  something the agent can do without asking (a push, a message, a later ungated call), give someone access, run code,
  deploy or expose something, send something outside, or destroy or hide data a ticked tool exists to guard? A test over
  the full registry fails for a tool missing from the table, so a new tool cannot ship unclassified; a tool the table
  does not know is always asked meanwhile.
  - Always asked: tools that run code, start agents, or grant access (`command_run`, `play_run`, `computer_pair`,
    `computer_project_create`, `instance_upgrade`, `dead_letter_replay`, `permission_overwrite_update`). A pull request
    review comment is plain: the agent could post it from its own shell unasked, so asking would guard nothing.
  - Refused: the minting tools (`error_group_update` among them, since switching tracking on issues a DSN) and
    `computer_setup_run`, plus arguments that hand out a sign-in, a secret, or send outside: `instance_update` with
    `sso`, `saml`, `email`, `audit` or `backups`, `account_update` with `expect_sign_in` or `sso_from`, and a
    notification destination's `rotate_secret`.
  - Argument mappings: a call doing another tool's work counts as it, such as a `stack_update` that shapes the next
    deploy (a push to a branch rule deploys it unasked) as `stack_deploy`, or a tunnel hostname as `exposure_create`;
    and arguments that grant access, run code or send outside are always asked, such as role permissions, an account set
    back to active, an automation switched on or given new config, a conversation made public, a missed-items address,
    or a notification destination's URL, events or scope.
  - Plain on purpose: `memory_*` with `always_included`, and `template_update` of kind memory, change what later runs
    read. The gate holds actions, not reading; a run that reads them is still held to its token's asks.
- **Reads never wait.** A tool marked read-only runs at once for a gated token; only a read that mints a credential, such
  as listing a bot's webhook URL, meets the gate, and is refused.
- **A run a held call sets off is held to the same asks.** The gate is per token, so a plain write (a ticket moved into a
  column with an enabled auto play) could start an agent on the owner's other computer under that computer's ungated
  token, acting on the ticket body and memories the gated agent wrote. So the request's context carries its token's
  ask-first list; every outbox row written under it records the list, the relay puts it on the event, and a handler
  answering that event writes under it too. An auto run the event queues keeps the list on its queue row and its
  trail, and every turn of that run reaches Nexul on a run token of its own minted with that list, on the person's own
  computer as well as on someone else's (ADR 0210, ADR 0228). An @Agent turn a held call's message starts (a chat post,
  a test report's text, or a doc feedback report, which post to a ticket's thread as the caller) opens the same way, and a scheduled @Agent
  post, which a loop would send later with no list, is refused for a gated token. A list only grows along a chain.
  An automation's calls carry the list of the event it is handling, on its own token or a host's, so a run its `runPlay`
  queues is held too. The event log it reads is the outbox, so the list was there already.
  - The list ends five minutes after the handler reports: a call the handler did not wait for arrives on a connection of
    its own, after the report. A call does not say which event it is about, so until then the next event's list joins the
    old one instead of replacing it, and a call about the next event asks before the old one's tools too.
  - Projects a token is held to (ADR 0249) are passed on beside its tools. For as long as they are, a ticket change the
    automation makes starts no auto play and says so on the ticket, as the token's own would, and a `runPlay` on a ticket
    of another project is skipped with its reason there, since its run could open nothing. Within those five minutes
    that reaches a change about an unrelated event too.
  - A hold to one doc (ADR 0343) is not passed on: it is the play run's own that wrote the event, and a run on a ticket
    could do nothing under it.
- **What the chain does not cover**, each failing toward a run with no extra asks rather than an ask that hangs:
  - Moments from outside Nexul carry no list: a pull request's failed check or requested change, a container crash, an
    error rate. A gated agent with push rights can therefore wake Fix PR with AI on code and text it wrote.
  - A schedule sweep carries none, since no call sets it off.
  - Dead letters store no list, so a person's replay of one (always asked for a gated token) runs unheld.
  - A restart revokes every run token (ADR 0228), so a held run is cut off from Nexul until its next turn mints a new
    one; it fails closed.
- **A token has at most 5 calls waiting.** Past that a call is refused, saying why, until one is answered or expires,
  so a flood of asks cannot bury a bad one. Its owner gets one Inbox notice, and so one phone push, while any call of
  the token waits; the notice opens all of them, with Deny all waiting for a run that keeps the slots full. Revoking the
  token is the way out of a run that keeps asking: it denies the calls still waiting, so none of them runs later.
- **Only the token's owner decides, signed in to a device as themselves.** A token (which is what a run holds), a
  sign-in grant, an automation, or someone viewing Nexul as them cannot. The call then runs as the owner, so it never
  does more than they could do themselves. Deciding is therefore not an MCP tool, and needs no new permission. Changing
  a token's list is the same: a signed-in session only, so one token cannot lift another's gate.
- **For now the decision is made in the web app.** The phone gets the push and its text says where to answer; the
  phone's own card is a follow-up.
- **A token with ask-first tools works only on MCP**, as a sign-in grant does (ADR 0204): the HTTP API would run the
  same use-cases with no gate. It also cannot mint a credential, which would be an ungated token, nor change its own list.
- **The gate stays with the computer.** Setting a computer up again mints its token with its newest token's list, a
  revoked one's included, and a run on someone else's computer (ADR 0210) asks before every tool any of its starter's
  tokens asks before. A run's own token is left out of that, and the lists are read in SQL: what set a run off stays
  with that run through its context, so one held run never makes the person's next pressed run ask more, and a list
  removed from every token they can see stops applying to the next run.
- **Any token minted for a run keeps the gate.** A play's narrowed toolset (ADR 0228) mints a token per narrowed run:
  it is minted with its starter's ask-first lists and the list its run was set off under, works only on MCP, and every
  call on it passes the gate in whichever toolset's server serves it. The tools a token may ask before stay computed
  from the full registry, so a list never fails or stops gating because a play hides a tool, and a narrowed toolset
  never counts as an approval.
- **A call's arguments stay on the approval row** for the card, never in an event or a log: they carry bodies and
  secrets. The card shows bidi-override and zero-width characters as escapes, so what it shows is what runs. The
  decision is audited as the HTTP request that made it; a run's own trail shows the call's answers.
- A token with no ask-first tools works exactly as before, and every existing token starts with none.

Later: a policy per play, project or tool family; approve once for the rest of a run; delegating the decision to a
role, which is when a permission for it arrives; deciding on the phone; and a gate step in a staged pipeline.

Rejected: holding the call until it is answered (dies with the connection, see above); letting the call run as whoever
approves it, which would let an agent borrow more access than its token's person has; a "never" mark, which revoking
the token's person's permission or narrowing the play's tools already gives; an MCP tool to approve, which would let
the run that asked approve itself; and gating every write that can set off an auto play, which would gate nearly every
write.

Decided 2026-12-10.
