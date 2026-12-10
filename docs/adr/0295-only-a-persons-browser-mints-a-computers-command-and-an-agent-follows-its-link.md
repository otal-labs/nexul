# Only a person's browser mints a computer's command, and an agent on the computer follows its link

Amends ADR 0146. Builds on ADR 0236 and ADR 0265.

A person adding a computer copies an install command into a terminal there. When they already sit in an agent session
on that computer, they would rather paste one sentence and let the agent run it. The command carries a one-time code
that adds a computer to the person's account, where agents then run with their access, so handing it out is the
person's decision. Until now any personal access token could ask `computer_create` for that command and run it, so an
agent alone could end with a new paired computer.

Decision: the install command, and a sentence for an agent that carries it, are minted only on the person's own
browser session (`identity.Actor.OnOwnDevice`), checked in `AddComputer` and `EnrollComputer`, so the HTTP route
refuses a token, a sign-in grant and a view-as session alike. Over MCP, `computer_create` only proposes: it mints
nothing, adds no computer and answers what to ask the person to do in the web app, as a ticket merge does (ADR 0265).

- **The line.** Add a computer shows, under the command, `Add this computer to my Nexul: read <link> and follow its
  steps. The link works once, until <time>.` The person pastes it to the agent. Copying it from their own browser is
  the approval.
- **The link carries the code.** `GET /api/runners/computer-steps/<token>` answers, with no sign-in, a short Markdown
  page an agent follows: the Linux and macOS command, the Windows command, and what to do when `sudo` wants a password.
  The token is the existing signed enrollment token, so the page shows nothing the token does not already make, and
  answers only while its code is unused and unexpired (one hour, single use); afterwards, or for a forged, expired or
  another computer's token, it answers not found. It sits behind the public gate's per-address budget (ADR 0255). A
  link that only pointed at a code would need a second secret and a second lookup for the same one-time use.
- **sudo.** The agent never asks for, stores or passes on a password. When `sudo` wants one it cannot type into a
  prompt, it stops and asks the person to run the line in their own terminal. Windows needs no administrator.
- **One sentence for every agent.** Any agent that can read a URL and run a shell command follows it; nothing names a
  tool.

- **The race it accepts.** The token sits in a URL path, so beyond the person's clipboard it reaches any reverse proxy's
  access log, a hosted fetch tool the agent uses, and the agent's transcript. Whoever posts it to
  `/api/runners/enroll` first, within the hour and before the person's own computer does, enrolls their machine as the
  person's computer. The install command already carried the same token in the person's terminal history; the link
  adds those readers. The list shows the hostname the runner reports beside the computer's name, so a machine the
  person doesn't know shows up, and the way out is removing the computer, which revokes that runner.

## Considered Options

- **Return the sentence from `computer_pair` or `computer_create` to a token**, as the feature first proposed. Rejected:
  a token's call would end in a new paired computer with no person deciding.
- **Hold the token's call on an approval in the Inbox (ADR 0236) and then return the sentence.** Rejected for now: the
  approval gate holds only tokens with ask-first tools, and an approved call would still put the code in the agent's
  hands. The person copying the line from their own browser decides with no new state.
- **An instructions page with no code, plus the command in the sentence.** Rejected: the sentence grows into a shell
  line the person cannot read at a glance, and the agent gets no guidance on `sudo`.

## Consequences

- A personal access token or a sign-in grant no longer gets a computer's install command over HTTP or MCP; scripts
  that added computers that way now add them in the web app. `computer_create` is read-only, so it leaves the ask-first
  table and the minting hint.
- The phone app adds a computer on its own device session, so it may show the same line; that is a separate change.
- The enrollment's JSON grows `steps_url` and `agent_prompt`.

Decided 2026-12-10.
