# An Owner locked out signs in with a link made on the server

Builds on ADR 0151, ADR 0177, ADR 0183 and ADR 0229.

A backup restored without the old `auth-secret` file reads every sign-in provider's secret as never entered. An Owner with
no passkey, or one moved to a new domain, then had no way in at all, and the guide could only warn of it.

Decision: `nexul server owner-link`, run on the machine that holds the database, prints a link that signs an Owner in.

- **The machine is the proof.** Whoever can run it as root can already read and replace the whole database, so it gives them
  nothing. It asks nothing of the server, no secret and no running process: it writes to the database beside it, as the
  owner of the data folder (ADR 0229), and refuses one whose schema is not its own.
- **Only for an active Owner of the instance's own workspace.** That person lets everyone else back in. Several are asked
  about, never guessed. It is asked again when the link is used, so one disabled meanwhile gets nothing.
- **Single use, 15 minutes, the newest alone.** Its hash is kept in the table of the phone's connect codes, which already
  holds one live code a person and takes each in one transaction; no table was added. The two share that one place, so a
  phone's code made meanwhile ends the link, and the link ends the code. A prefix inside the hashed token keeps either from
  opening what the other does.
- **Opening it uses nothing up.** Mail and chat fetch every link they show. The page has a button, and only its `POST` takes
  the token. The token sits behind a `#`, which no browser sends, so it reaches no proxy's or server's log.
- **What it opens is an ordinary session**, with the same life, row and notice as any other sign-in.
- **Two audit rows.** `via: server` when it is made, before the link exists, and `via: owner_link` when it is used, before the
  session does: neither can happen untold. The first can't name who ran the command. It is not queued for the audit
  stream (ADR 0190), whose settings only the server reads; the second is.

The web page is the only place to use it. No MCP tool makes or takes one: an agent has no device to sign in on, and one
that could make it would hold an Owner's session.

Rejected: a password for emergencies, which everyone would have to keep and nobody would test; an environment variable that
lets the first visitor in, which stays set; and letting the setup code back in, which would hand the instance to whoever
opens it first.

Decided 2026-12-25.
