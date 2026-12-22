# An outside MCP server's sign-in is one person's, kept by Nexul and finished as them

Builds on ADR 0530, whose rules all hold here too. Settles the second half of NEXUL-569: servers with a browser sign-in.

Many MCP servers give no key. A person signs in to them in the browser, through the authorization flow in MCP's own specification,
and gets tokens that end and renew. ADR 0530 keeps a key; this keeps a sign-in in its place.

Decision: one sign-in per server, made by a person who may manage the workspace's servers. Every play that ticks the server
acts as that account, whoever runs the play, and the page says who signed in.

- **The SDK runs the flow**: discovery, registration of an app, PKCE, the state and issuer checks, and the exchange. It waits in
  memory for the person, for ten minutes at most, one sign-in per server. A restart in between loses it, and the person starts
  again. A server that registers no apps by itself takes a client ID, and a secret, typed when it is added.
- **The person comes back to the web app, not to an open route.** The page is `/login/mcp-server`, and it hands the code on with the
  person's own session (ADR 0309). Only who started a sign-in finishes it, and a state works once. So nobody is led by a link
  into giving their account to someone else's server entry, and the instance has no new address strangers can call.
- **The tokens stay on the server**, sealed with the app's secret. They are in no answer, event, audit row or log, are masked in
  transcripts, and go only to the address the server was added with, or to the token address that gave them.
- **Every address the flow names is dialled by ADR 0530's rules**: the Owner's private-network switch, no redirect, no proxy, `http` only
  on a private network. The server names those addresses, so they get no more than its own does (ADR 0329).
- **A token is renewed a minute before its end**, or once when the server refuses it early. A server's renewals go one at a time and
  on past a caller that gave up, since most servers end a sign-in whose renewal token is used twice.
- **When a server ends the sign-in**, Nexul drops the tokens and the server says **Signed out**. A play that ticks it does not start and
  says a person has to sign in again. A renewal that fails for another reason, such as a server that is down, drops nothing.
- **Signing in again** replaces the account, and **Remove** ends the sign-in. Both tell the server to end the old tokens where it names a
  place for that at its root. Nexul's copy is gone either way.
- The choice of tools is kept through a new sign-in. Another account may see other tools; each new or reworded one waits for a person.

What stays with the person: the sign-in goes on when they leave the workspace, as a key they pasted does. Someone who manages
the servers signs in again as another account, or removes the server.

Rejected: a public callback route, as the connectors have, which would need a cookie of its own to know whose browser came back;
a sign-in per person, out of the ticket's scope; and keeping a sign-in under way in the database, for a wait of a minute.

Decided 2026-12-22.
