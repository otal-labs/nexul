# An intake form files a stranger's report as a fenced ticket

Clients and testers without an account report bugs by mail or chat, and someone retypes them into tickets without the
page or a screenshot. Nexul already files mail as tickets (ADR 0243) and fences a stranger's text in prompts (ADR 0253,
ADR 0262), but had no public form and nothing a team's own site could embed.

Decision: a project can have one public **intake form** at `/pub/intake/<address>` on the instance, and a widget script
at `/pub/intake/<address>/widget.js` that sends to it.

- **Fixed fields.** Title (required, one line, at most 200 characters), description (at most 10,000), an optional email
  (a bare address, never checked) and up to three images. The widget adds the page's address (http or https only) and,
  when the reader agrees in the browser's own capture prompt, a screenshot of the tab. Show-if logic, custom fields and
  per-form mapping are later.
- **What strangers read.** The form's title, which an Owner types, and nothing else of the instance: no project name,
  member, status or ticket. The page has no script, says `noindex, nofollow`, and answers through the public gate.
- **Where a report lands.** A ticket in the project's first backlog column and first type, as a received mail does,
  labelled `intake-form`, its reporter kind `form` with the typed email as its unverified source and the page's address
  appended to its body. Its images are the ticket's attachments. A submission publishes `ticket.created` like any ticket;
  no event of its own.
- **A stranger's text.** `ListStrangerWrittenTickets` and the board's `ready` test now count reporter kind `form` beside
  `email`, so a form's ticket is fenced in every prompt with fresh markers and no auto play picks it up. There is one
  predicate; this extends it.
- **Files from strangers.** Only PNG, JPEG, GIF and WebP, by their bytes, not their name or the type the browser
  claims, each at most 2 MB. They are not scanned: the instance has no scanner, and an image is shown, never run. They
  live with the ticket's other attachments and are read only by members.
- **Abuse without a sign-in.** The public gate's per-address budget and ceiling (ADR 0255, ADR 0270), then a submit
  budget of its own per address (one every 30 seconds after a burst of 5, an IPv6 client by its /64) and per form (one
  every 6 seconds after a burst of 10, whoever sends), so a flood from many addresses still fills no backlog, and at most 200 reports and 200 MB of images per form per day,
  counted from the database so a restart forgets none, in the write that inserts the report's ticket, so reports filed
  at the same moment, by any server on the database, can't pass the count of reports. A body over 6 MB, or one that does not say its length, is refused
  before a byte of it is read. A body is read whole before it takes one of the public gate's places, so stalled senders
  shut no other public route (the doc sites' MCP route and the feedback board read theirs the same way). The gate
  gives it five seconds plus its declared length at 32 KB a second, 30 seconds at most, plus the bytes that have arrived
  at 16 KB a second, so a phone on a poor connection finishes and a stalled or trickling body is cut off; one
  address holds at most four of the sixteen bodies arriving at once and one IPv6 /56 at most eight; the bodies arriving
  hold at most 64 MB by their declared lengths, a /56 at most a quarter of that; and a refused or cut-off body's connection is
  closed with its answer, where the server would otherwise wait for the rest of it. A hidden field only a
  bot fills is thanked and files nothing. No captcha: it would send every reader's address to a third party.
- **The widget runs only from its own script tag.** It reads where to send from `document.currentScript`, which a
  page's markup can shadow with an element named `currentScript`; anything but a script element whose address ends in
  `/widget.js` and it does not start, so injected markup can't point a reader's report, email and screenshot at another host.
- **An Owner's act, in the web app.** Saving the form takes `tickets:publish`, a new verb on tickets that no shipped role
  holds (only an Owner, until a role is given it), and a person's own device session (`Actor.OnOwnDevice`): a personal
  access token, an app's grant, an automation and a view-as are refused. No MCP tool changes or reads the form, as with a
  status page: it is a person's choice of what strangers may send in, and the tools' text is at its cap. Reading the
  settings takes `tickets:read`; a save publishes `ticket.intake_form_changed`, which refetches an open settings card.
- **Nothing public until chosen, off at once.** No form exists until an Owner switches it on, which mints a 128-bit
  random address; switching it off drops it, so an old link and its widget answer 404 on the next request. Every request
  reads the form by its address fresh, so a form in an archived workspace answers as an address that never existed.
  Deleting the project deletes the form. The address is stored in the clear, as a status page's is: it is meant to be
  linked from the team's own site.
- **The widget.** One `<script>` tag. It posts with no credentials, and the submit route answers it with
  `Access-Control-Allow-Origin: *` only on `?via=widget`, so any site may embed it and none can read a member's data
  through it. The form's title reaches the script as a JSON string.

Left for later: field logic and custom fields, a reply to the submitter by email, a receipt or status link, console and
network capture, a form per project beyond one, an MCP tool, and the phone app.

Rejected: a form whose fields an Owner maps onto ticket fields (every mapped field is one more place a stranger's text
lands unfenced), accepting any file type (an HTML or SVG file is a page that runs), and a captcha service (it sends
every reader to a third party, and the rate limits bound what a bot can file).

Decided 2026-12-10.
