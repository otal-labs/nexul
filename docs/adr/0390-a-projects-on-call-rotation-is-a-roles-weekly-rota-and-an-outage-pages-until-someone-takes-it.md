# A project's on-call rotation is a role's weekly rota, and an outage pages until someone takes it

A crash told everyone who watches the stack once and nobody in particular. Someone has to be the one to act.

Decision: a project names one workspace role as its on-call rotation. Whose week it is comes from ADR 0355's rota, so the
person paged and the person a role-owned stack's ticket goes to are the same. When a service of one of the project's
stacks goes down, that person gets a **page**: an inbox notice and a push to each of their phones, again every 5 minutes.

- **Its own record, not a calendar entry.** `on_call_rotations` holds the project, the role, who set it and since when. The
  weeks are worked out, and only one handed over is stored (ADR 0579); the calendar draws them. A week that is over is not drawn: who had it isn't kept,
  and today's holders would name someone else.
- **Who may be paged.** Only someone who holds the role and reads the stack. When the week's person can't open the stack
  that is down, the next on the rota who can is paged; with nobody left the settings say so. Naming the role takes
  `stacks:write` in the project and the person's own device: a token or an agent could otherwise have people woken whom no
  person put on call.
- **What ends a page.** An acknowledgement, the service being back, or 12 pages, which is an hour. An outage nobody means
  to fix would otherwise page for good. An acknowledgement keeps ADR 0259's one meaning, so it is quiet for 30 minutes and
  an outage still open then pages again, up to the same 12.
- **A service that keeps crashing is one outage to whoever is paged.** Each crash after a recovery is a new outage row, so
  a row opened within 30 minutes of the service coming back takes over its predecessor's page count, last page and who it
  went to, and an acknowledgement quiets the service's next crash for the rest of its 30 minutes. Half an hour up starts
  over. The five minutes hold across a stack's services; an acknowledgement and the hour are each service's own, so another
  service going down still pages.
- **The person paged hears that it is over.** Once nothing on the stack that sent a page is down, the page's notice turns
  into one saying so, in place, with an ordinary push. Everyone paged since the first of them went down hears
  it, as the week may have changed hands meanwhile.
- **People hear that they were put on call**: everyone in the role when it goes on call for a project, and whoever is given
  the role later, each with who did it and the first week that is theirs. **They can't decline**, but can
  hand a week to someone else who accepts it (ADR 0579). A role's holders are put there by someone allowed to give it, and a no in the rota would leave a week nobody
  answers for. Someone who already held the role and gains sight of the project's stacks later is not told.
- **A rotation nobody is on any more says so once**, to whoever set it, or to the instance's Owners when that person can't open the
  project now: the last holder may be the one who had set it. A deleted role, a membership, a closed account and a rule on the
  project can all do it, so each of those events reads the rotations again and the row keeps that it was told (`empty_told_at`).
  Somebody being on it again starts it over. It reuses the notice kind of being put on call, which every phone app shows.
- **No storm.** One page per stack covers all its services that are down, and a service that crashes while the stack is
  already paging joins the next page. An outage from before the rotation was turned on pages nobody. A branch deployment
  pages nobody, since nobody should be woken for a preview.
- **The person paged may acknowledge** their outage with `stacks:read` alone. ADR 0259 asked for `stacks:write`, which a
  role that only takes turns may not hold. Everyone else still needs it, and it still takes a person's own device.
- **State lives on the outage** (`page_count`, `paged_at`, `paged_user_id`), and a restart neither
  forgets nor repeats a page. The first page after one waits a minute, for the runners to connect and say what came back
  meanwhile. One loop sleeps until the next page is due or a commit touches an outage or a rotation.
- **The channels are the ones there are.** The notice reuses the subject `stack`, and its title says everything, so a phone
  app from before this shows and opens it as it does any stack notice. The push says only "something is down" and the
  workspace, as no push names its subject; it asks for high priority so a sleeping phone rings.

Rejected: a repeating meeting as the rotation, whose invitees would each have to be kept in step with the role; reading the
notice as an acknowledgement, since a glance is not taking it up; and a page per service, which is a storm when a machine
restarts.

Left out: escalation to a second person, SMS or email pages, and pages for error-rate episodes and
checks.

Decided 2026-12-22.
