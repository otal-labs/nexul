# A doc share link is a one-page public site, minted only in the browser

A team needs to show one spec to a client who has no account. Publishing a folder (ADR 0255) shares a whole folder for
as long as it stays published; a screenshot or a PDF goes stale; an invitation costs a seat and a careful role.

Decision: a doc can have read-only links, each a secret address that opens that one doc for anyone holding it until it
expires or is revoked. It is served by the public sites' handler (ADR 0255) as a site of one page, so it inherits every
bound that site learned instead of standing beside it. This is links only: guest access (a named outsider who signs
in) is not built, and neither are links to a folder, a board or a ticket, or a password on a link.

- **One verb for public.** Creating or revoking a link takes `docs:publish`, the verb that publishes a folder: both make
  private writing readable without an account, and a role given **Publish** can do both. It is checked on the doc by its
  own rules, as every per-doc verb is, so a rule denying Publish on the doc (or its folder) refuses it though the role
  holds Publish in the project. No new verb, so no shipped role and no stored role gains anything: only an Owner shares
  until a role is given Publish. A scoped integration or automation token needs the `docs:publish` scope itself, and a
  call with no person behind it is refused.
- **Folder rules bind publishing too.** Publishing a folder, and putting a doc into a published one, now asks
  `docs:publish` of the folder's own rules (the answer a doc with no rule of its own there gets), not of the project
  alone; ADR 0255 checked only the project, so a rule denying Publish on the folder was ignored.
- **A person's act, in the browser.** A link is minted only on the person's own browser session: not a personal access
  token, an integration, automation or project-scoped token, an agent's sign-in grant, a view-as session or MCP (the
  check is the one deleting for good uses, ADR 0248). A link is a bearer secret; minted by an agent it lands in a
  transcript outside the instance, and a doc's own text could ask an agent to share it. So no MCP tool creates one and
  the approval table needs no row; revoking narrows access and is not asked. `doc_get` lists a doc's live links and
  `doc_update` `revoke_share_link` revokes one, which costs the tool budget nothing: the new field's text is paid for by
  cutting `doc_update`'s description where it repeated `doc_delete`'s and `revert_to_version`'s own.
- **The secret.** 32 bytes from `crypto/rand`, 43 base64url characters, a length no site id has, so the path tells the
  handler which it is. Only its SHA-256 is stored, looked up by an index on the hash: the lookup's timing depends on the
  hash, never on how much of the secret was right. The create answer is the one place the link appears; the list, the
  events and the logs never hold it (a public route's error log names its pattern, not its path).
- **Every link expires.** 30 days by default, 1 to 365 chosen at creation; there is no link that never ends. A doc holds
  at most 20 live links, so its list in the doc's menu is whole. Each shows who made it, when, when it expires, and the
  last day it was opened: a day, not a time, written only when it differs from the stored one, so a stranger causes at
  most one write a day a link and no request writes a row of its own.
- **Missing is missing.** An unknown, malformed, expired or revoked link, a link to an archived or trashed doc, and a
  link in an archived workspace all answer the same 404 "Not found." as any missing page. Revoking deletes the row, so
  the next request misses. Bringing back an archived or trashed doc that has a live link takes `docs:publish`, since the
  link opens it again; revoke it first otherwise.
- **The doc and nothing else.** The page is the public renderer's (ADR 0255) with the link as the site's one listed doc:
  a link to any other doc is plain text, a private address shows "(private link)", every mention but the doc's own is
  dropped (a person's included), an html-page block is a notice, and no author, version, thread or comment shows. The
  doc's first version leaves attachments out, so the renderer drops images and links to the doc's files and the file
  route answers 404. There is no search box, navigation, `llms.txt` or MCP endpoint: those answer 404 for a link. Its
  markdown copy is linked from the page. Every answer is `no-store`, `noindex, nofollow`, script-free, and shares the sites' per-address
  limit (IPv6 by /64), the four-at-once ceiling that waits for a place, and the 1 MiB page cut.
- **Events.** `doc.share_link.created` carries the link's id, doc, maker and dates; `doc.share_link.revoked` the link's id,
  its doc and who revoked it. Neither carries the secret. They reach the doc's readers live, so an open list follows,
  and automations by the doc's project.

Left for later: guests, links to folders, boards, tickets and board views, a password on a link, attachments and an
author line on a shared page, and one list of every live link in a workspace.

Rejected: a separate public handler for links (a second copy of the limiter, ceiling, headers and renderer to keep in
step), a new `docs:share` verb (a role editor would show two switches for one risk; one can be split out later without
widening anyone), storing the secret or encrypting it (a hash is all a lookup needs, and a leaked database then opens
no link), minting links over MCP behind an approval (the link would still land in the agent's transcript), and
stamping the last use per request (a write per anonymous request).

Decided 2026-12-10.
