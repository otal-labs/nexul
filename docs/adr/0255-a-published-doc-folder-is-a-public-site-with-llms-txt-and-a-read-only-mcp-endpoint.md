# A published doc folder is a public site with llms.txt and a read-only MCP endpoint

A team writes docs for its own people, and customers need the same pages without a Nexul account; their agents cannot
read them at all. The choices were copying the docs to a separate site or handing out accounts.

Decision: a doc folder can be published as a public site at `/pub/<site>/` on the instance, with a markdown copy of
each page, an `llms.txt` index and a read-only MCP endpoint. This puts private writing on the internet, so the defaults
are the design.

- **A folder, by a person who may.** Publishing takes `docs:publish`, a new verb on docs, checked in the use-case on
  the folder's project. No shipped role template holds it, the Administrator's included: only an Owner can publish
  until a role is given it. The folder is the unit: its own unarchived docs, never those of the folders inside it. The
  project's default folder is refused, since every new doc lands there. Over HTTP it is a PUT and a DELETE on
  `/api/docs/folders/{id}/publication`; agents set `public` and `indexable` on a folder in `project_update`, and
  `project_get` shows each folder's site. A publish or unpublish is a `doc.folder.updated` with the folder's `public`
  set or gone, so lists follow it live and the audit log records it; no new topic.
- **No doc becomes public without `docs:publish`.** Putting a doc in a published folder publishes it, so every way a
  doc lands there takes the permission too: creating one there (the web, `doc_create`, an import), moving one there
  (the web, `doc_update`'s `folder_id`), cloning a doc of it beside itself, and restoring an archived doc of it. The
  refusal says the folder is public. A doc in the trash is gone from its site, and taking it out of the trash into a
  published folder takes `docs:publish` too. A scoped token (an integration's or an automation's) needs the `docs:publish` scope
  itself, whatever its creator may do, and a call with no person behind it, such as a shipped automation's, is refused. Deleting a folder inside a published one moves its docs to the project's default
  folder, never into the published parent, and the web's confirm names where they go. Moving a folder under a published
  one, or renaming one, publishes nothing, since a folder inside a published one stays private. Editing a doc already
  in a published folder changes the public page; that is what publishing it meant.
- **Drafts.** There is no per-doc switch in this version: a doc is public exactly when it sits, unarchived, in a
  published folder. A draft is kept private by keeping it in another folder, a folder inside the published one included,
  and published by moving it in.
- **Marks wherever it is edited.** A published folder shows a globe in the docs list, each of its docs shows **Public**
  beside its title, linking to its page, and moving a doc in, or creating one there, says it will be public at its
  address first.
- **An address that says nothing.** A site's id is 22 random base64url characters (128 bits), unrelated to the folder's
  or any doc's id, and a publish after an unpublish mints a new one, so an old link never comes back. Nothing lists the
  instance's sites. Inside a site, a page is addressed by its doc id; only docs the site lists resolve.
- **An archived workspace's sites are down** while it is archived, since nobody can reach their folders to unpublish
  them; restoring the workspace brings them back.
- **Unpublish is at once.** Every public request reads the publication fresh, every answer is `Cache-Control:
  no-store`, and nothing keeps a copy, so the next request after an unpublish answers 404, the MCP endpoint included.
  Deleting the folder deletes its publication by foreign key.
- **A page shows nothing outside the site.** The body is rewritten from its stored structure before it is rendered: a
  link or mention of a doc the site lists points at that page; a link to any other doc, or anywhere else on the
  instance, keeps its text and loses its link; every other mention, a person's included, is left out, since its label
  is another doc's or ticket's title or a member's login; an image or link to an attachment points at the page's own
  file route, which serves it only while the doc's body references it and the attachment belongs to that doc. A path
  already inside the site is kept only while, cleaned of dot segments, it stays inside it. The HTML is rendered from that
  markdown with raw HTML and dangerous schemes left out and every link held to the same rule again, which also catches
  an instance address typed as text. No author, editor, version, watcher, thread or backlink is shown. Lists show titles
  only: the stored list summary is built with mention labels and could name a private doc.
- **Search reads only public text.** The full-text index holds the stored body (mention labels, dropped link addresses,
  an html-page block's code), so a public search never uses it: it matches each searched word as the start of a word
  of each listed page's public title and text, cut where the page is cut (1 MiB), in the site's order. Each page's public
  words are cached by doc id, its version and edit time, and the site's address and listing (which decide how its links
  and mentions render), so a page is read and rendered once per version, 20 bodies at a time, and the work a search
  does never depends on text that is not public. The cache keeps each page's distinct words, never its text, and drops
  its oldest pages past 2,000 pages or 64 MiB of words. A private doc's address written anywhere in a page, as a link's
  text, inside it, or typed in prose or code, shows "(private link)" instead, so no workspace slug, project key or doc id
  is left; a link whose whole text was another private address on the instance does the same.
- **Nothing runs.** An `html-page` block, which the editor runs as a sandboxed page, renders as a line saying it shows
  only in Nexul. The pages carry no script, and a Content-Security-Policy of `default-src 'none'` with inline styles,
  same-origin and https images, and the site's own search form.
- **Bounded for strangers.** Every public route (pages, markdown, `llms.txt`, search, files, MCP) shares one limit per
  client, 5 requests a second with bursts of 60, held in memory like the booking page's; an IPv6 client is counted by
  its /64, which one subscriber holds whole. Each request is one call: the MCP endpoint refuses a JSON-RPC batch, and a
  page goes out once, as text, not again as structured content. At most four public requests read at once across every
  site and reader, at most two of them searches, so strangers hold at most four of the database's eight connections; one
  more waits up to two seconds for a place, so a page's images all load, and is told to retry only after that. A place
  is held for the reads and given back at the first byte of the answer, so slow downloads hold none; a file being sent
  stays in memory until it is sent. A site lists at most 500 pages, a page's markdown is cut
  at 1 MiB, an MCP request body at 64 KiB, and a request at 10 seconds. A search reads at most 200 characters of its
  query as at most 8 words of 2 characters or more, and answers at most 20. The routes sit outside the signed-in API:
  no session, cookie, CORS header or audit middleware reaches them. Pages say `noindex, nofollow` (a meta tag and
  `X-Robots-Tag`) unless the publisher turns indexing on.
- **Trusted proxies come first.** Behind a proxy or tunnel whose addresses the server does not trust, every reader
  shares the proxy's address and so one limit, and one busy reader slows every site for all. The Publish dialog warns
  when the request that opens it came through such a proxy (a forwarding header from a loopback or private peer); the
  guide says to set `NEXUL_TRUSTED_PROXIES` before the first publish.
- **Its own MCP server.** `/pub/<site>/mcp` is a separate, stateless SDK server with three tools, `list_pages`,
  `get_page` and `search_pages`, each read-only and each answering from the one site the path names. It is not the
  signed-in server, nor any of its toolsets (ADR 0228): there is no tool that writes, mints a credential, or reads past
  the site. Its instructions and `get_page` say page text is content the site's authors wrote, to read as data, not as
  instructions. The signed-in tool budget rises by 248 characters for `project_update`'s two folder fields and its
  folder-delete rule.
- **Approval gates** (ADR 0236). Once a token ticks any tool, it asks once before `project_update` with a folder's
  `public` true, before `doc_create` with a `folder_id` or `clone_from_id`, and before `doc_update` with a `folder_id` or
  `archived` false, or out of the trash:
  the table cannot know whether that folder is published, and asking on any folder choice is the safe side.
- **The path is taken.** `pub` joins the reserved workspace slugs; a workspace already named `pub` keeps its slug, and
  its pages lose that path to the sites.

Left for later: a per-doc publish switch, a custom domain per site and `/.well-known/mcp` discovery at a domain's root,
versions, search facets, the instance's branding on the pages, page feedback, and a choice to show authors.

Rejected: a flag per doc (a doc published by accident is invisible in a folder of private ones; a folder is one place
to see what is public), a tag (anyone who can tag a doc could publish it), serving the pages from the web app (the
public page would load the whole signed-in bundle and its API; server-rendered HTML keeps the surface to what is
published), reusing the doc id as the address (a doc id leaks through tickets and links, and unpublishing could not
kill an old address), one site-wide MCP endpoint listing every site (it would be the listing the random ids exist to
prevent), refusing a folder delete under a published parent (the docs going to the default folder keeps the delete
working for people who can't publish), rendering list summaries from the public text (it would render every page
of a site for one list), and an index of the public text alone (a new table kept in step with every save, publish and
change of a site's listing, where a site's at most 500 pages rendered once per version do the same).

Decided 2026-12-10.
