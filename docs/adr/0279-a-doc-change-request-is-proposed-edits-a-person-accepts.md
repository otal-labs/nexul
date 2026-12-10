# A doc change request is proposed edits that a person accepts

An agent's `doc_update` replaces a doc's live text at once. A team that treats a doc as the source of truth (a runbook,
a spec, a policy) has no way to look at the change before readers act on it; History only shows the damage afterwards.

Decision: a **change request** is a proposed edit to one doc, held in `doc_change_requests` apart from the doc until a
person accepts or declines it. It follows the memory proposal's rule (ADR 0238): an agent proposes, a person accepts.

- **The proposal is `doc_update`'s edits.** A request stores the same find/replace pairs `doc_update` validates,
  against the doc's markdown, and the version it was made on. Accepting applies them through the ordinary save: the
  same normalising, table sizes kept, the live editing session reset, a new version that History's **Restore** undoes.
  There is no second diff or patch format. A whole-body `body` from an agent becomes one edit whose find is the whole
  current text, so any later change makes it stale.
- **Stale, never partial.** A request is stale once any of its edits no longer matches exactly once in the live text.
  The Changes view says so with the reason and Accept is refused; nothing is half applied. Accept checks the edits on
  version N and the save refuses inside its transaction if the doc is no longer at N, so a save landing in between
  cannot be overwritten. There is no rebase: the reviewer declines it and asks for a new one. Nothing notifies on stale.
- **Review is a folder setting, for agents.** A folder's **Require review** turns every text save to one of its own
  docs (not the folders inside it, as with publishing) into a refusal for anything but a person in their own web
  session: MCP, any token, an agent's sign-in grant, viewing as someone. `doc_update` with `edits` or `body` there
  saves a change request instead and answers with its id; a title change, `revert_to_version` or a Clarify round's
  `no_gaps` rewrite is refused with the reason, and so is an agent moving a doc out of the folder. The live editor is
  gated the same way twice: an edit-mode join is refused to such a caller, so the shared editing state never takes text
  that would be refused, and a collaborative commit checks again. Creating a doc in the folder (`doc_create`, a clone, a
  release's notes) is refused to them too, or an agent could replace a reviewed doc with a same-titled one; the refusal
  says to propose changes to an existing doc or ask a person to create it. Deleting stays open: the trash keeps a doc
  whole for thirty days (ADR 0248), so a delete is undone, not reviewed. An import a person started in their own web
  session writes as that person, so it fills a review folder; one started with a token is an agent's and is refused.
  People typing in the browser save live as before. Only a person in the web app with `docs:write` in the project turns the switch on or off,
  or a run could switch it off; `doc.folder.updated` carries it.
- **Anyone who may talk about a doc may propose.** Proposing on any doc, review on or not, is `doc_update` with
  `propose: true`, or `POST /api/docs/{id}/change-requests`. It needs the doc's read bit and `docs:thread`, the right to
  post in its thread, so a doc or folder rule decides it per doc. The edits must apply when proposed. At most 10 open
  requests per doc and 30 per proposer across a workspace, both counted in the insert's transaction, so one agent
  with the right on many docs cannot flood their watchers; 50 edits and 200,000 bytes each, and no Unicode format
  character, which a browser draws as nothing.
- **A person decides, in the browser.** Accept and Decline take a person's own web session and `docs:write` on that
  doc, a doc rule's deny included. A run or token never decides any request, its own or another's. The person whose
  agent proposed may accept it: that is the solo owner's way through, and the review the feature exists for. There is
  no separate review permission yet. The version an accept saves is credited to the proposer first, through the way
  they proposed it (`mcp` or the play), then to the person who accepted it, so History never reads as if the
  accepter wrote the text.
- **Text an agent wrote stays out of agents' reach until accepted.** Only a reviewer, a person in the web app who may
  write the doc, reads a request's edits; `doc_get` and the list route give everyone else the count. The Changes view
  shows them as History's code diff of plain lines, never rendered as markdown, so nothing in them can mention, link or
  embed. Events carry ids, the doc's title and the state, never the edits, and requests are neither searched nor on a
  published folder's site or its public MCP endpoint, which read only the doc.
- **Told once.** `doc.change_proposed` tells the doc's watchers in their inbox, never the proposer;
  `doc.change_accepted` or `doc.change_declined` tells the proposer, unless they decided it themself. All three push
  live to whoever reads the doc.
- **A play carries on.** A doc play in a review folder ends with its change proposed; it does not wait for the accept.

Discussion of a change happens in the doc's thread; a decision carries no note of its own.

Rejected: a draft copy of the doc (every reader would need to skip it), storing the proposed full text (conflicts would
be the whole doc, and the diff would be guessed), auto-rebasing a stale request (it would apply edits to text the
proposer never read), and a review switch per doc (a folder already carries publishing and rules, and is where teams
keep their source-of-truth docs).

Later: review for people's own edits, named reviewers and a required count, requests across several docs, suggest mode
in the editor, a project-wide queue, and the phone app.

Decided 2026-12-10.
