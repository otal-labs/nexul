# Roadmap

> Directional, not dated. Open work lives in `.scratch/`, the decisions behind
> it in `docs/adr/`, and the vocabulary in `CONTEXT.md`.

---

## First

- [ ] Decide whether an `architecture.md` at the repository root is worth
  keeping, or whether the docs site's architecture page and the ADRs are
  enough. The README no longer carries the architecture table.
- [ ] Take product screenshots on a clean instance once the repository is
  public. The website uses an illustrated example workflow; the README
  carries no screenshot until clean captures are available.

---

## Shipped

### The Loop (MVP)

A self-hostable instance where the full SDLC loop works end to end: GitHub OAuth
login, versioned docs, tickets, PR linking, deploys via host runner, live
topology canvas, an MCP server over the whole domain, one install command
with a SQLite spine.

### The domain build-out

Every domain built out:

- **Identity & workspace** — users, owner/first-login wizards, private
  invitation links, projects + membership, categories + a swimlane board.
- **The event-driven middle** — full GitHub event normalization, automations
  with `ticket.finished`, notifications.
- **Deploy & runner** — service definitions, runner visibility, repo-driven
  builds.
- **Topology v2** — service / network / external node kinds, auto-managed
  service nodes.
- **Docs evolution** — access and permissions, a rich editor, `@`-mentions with
  live chips, real-time collaboration.
- **Machine credentials & ecosystem gateway** — personal access tokens,
  connection tokens, MCP sign-in (an MCP client registers itself and the
  person approves it in the browser, no pasted token), and the initial
  integrations contract: scoped tokens, signed webhooks-out, published event
  schemas, OpenAPI.
- **Desktop client** — an Electron thin shell over the served web app,
  bootstrapped by the connection token.
- **DNS** — a Cloudflare-first provider abstraction: records, a setup-wizard
  hook, and tunnels for zero-open-port hosting.

### Native install

Every part of Nexul runs as a native service under the OS service manager on
Linux, macOS, and Windows, with no containers of its own and one public port;
OpenObserve sits behind the server at `/openobserve/`. Runners and automations
hosts install on any machine from a one-line command, several to a machine,
each enrolling for its own credential with a one-time code. Remove revokes the
credential and uninstalls the host from its machine, and each automation is
placed on one named automations host.

### Plays and guided agent setup

A play is a pre-configured Agent turn fired from a ticket or a doc page, such
as Fix with AI and To tickets via AI, with memories the person selects, doc
threads and persisted trails that read as a transcript, and a harness and
model picker in the run dialog. A paired computer is set up per provider by a
wizard that installs Nexul's skills and
confirms through the MCP server; an agent run is refused on a computer or
provider that is not set up, with a link to the wizard. Tickets gain a
developer, a tester and a reporter, found-in and blocked-by links, body
templates per type, a Test this panel with Pass and Fail, and per-branch
deploy overrides. ADRs 0055 to 0057 and 0062 to 0065.

### Domain-first setup

First run gives the instance its https domain before anything else, unlocked by
a one-time setup code the installer prints: a Cloudflare tunnel, a reverse
proxy that gets a Let's Encrypt certificate, or the owner's own HTTPS. The
GitHub App is then connected from the domain, where sign-in works. The server
installs on port 5123 so the proxy can own 80 and 443.

### Your settings, Devices, and connecting a phone

Settings split by who they affect: your own settings, and the instance's for
whoever holds their permissions, behind a gear in the sidebar footer, and the
workspace's configuration in the Workspace section. Sessions are stored per device, so Devices lists every signed-in
browser, desktop app and phone and signs any of them out on its next request.
Profile links several sign-in accounts to one user, and a phone connects by
scanning a single-use QR code.

### The phone app

An Android APK and an unsigned iPhone IPA for sideloading, built on GitHub and
updated over the air from a self-hosted update server. Inbox, Chat, the board,
docs, deploys and runners, container logs and Your settings on a phone, signed
in by scanning a QR code, with push notifications for the inbox.

### Team

One instance section lists everyone registered and what each person can
reach: open a person to change their role, overrides, or workspaces, or their
account's status, with every workspace change still needing `members:write`
in that workspace.

### Workspace links

Every page reached from a workspace's sidebar carries the workspace's slug in
its URL, so a shared link opens in the right workspace, and project prefixes
are unique per workspace: two workspaces can both have a `WEB` project, and a
ticket key resolves within its workspace (ADR 0089).

### Container logs

What a deployed service prints, read live from Docker through its runner and
never stored (ADR 0091): a Logs section on the stack page with a tab per
service and an errors filter, a link from each Services row, a click on a
service node in the topology canvas, the phone, and `stack_get` for agents.
Reading takes the `stacks:logs` permission, because output can carry secrets.

### Docs folders, pinning and order

A project's docs are grouped into folders, with a default Main folder, and a
folder can hold folders of its own, its rules reaching everything inside; move,
rename and delete them from the Docs page, and agents manage them over MCP.
Pin a doc to keep it at the top of the list (kept per browser). The list is
ordered by creation date, with a toggle for last edited, and the Docs and
Memories list pane can be resized.

### A quieter inbox

A doc's edits notify its watchers instead of the whole workspace: its creator,
everyone who edited it, and anyone who chose to watch it from the doc's header
or over MCP; anyone can stop watching, and that sticks. Read notifications are
deleted after 90 days and every notification after 180.

### Automations per workspace

An automation belongs to one workspace and each workspace has its own
switches, and a switched-off automation receives no events. The Decisions
check is a play, switched on per workspace on its auto play.

### Chat and calls

Links in messages are clickable, and links to this instance open in the app as
pills. A call can share the screen full screen, and leaves on its own after
five minutes with nobody else in it. The composer is simpler: Enter sends,
and an emoji button opens a searchable picker. Anyone who reads a
conversation can react to a message with an emoji, from the browser or MCP,
and the phone app shows the reactions.
A computer's setup transcript reads like a play run. A member's message or an
agent's reply can carry an HTML page that runs sandboxed when a reader presses
Run, opens full width, and saves into a doc (ADR 0290).

### Project access and private channels

A workspace member, such as a client, can be held to the projects they are
given: their Every project row says None, and each project they may open
carries its own level per area. Every other project stays invisible to them,
names included, over the browser, MCP, search, and live updates, and taking
access away closes an open page on the spot. Channels can be private to the
people in them, and memories always belong to one project. ADRs 0097 to 0099.

### Instance templates

The Interview and mention chip templates, the built-in plays' instructions,
and the task, bug, and feature body templates each have an instance version,
edited in Settings → Templates, that every new workspace and project starts
from. An unedited workspace follows the instance's Interview and chip layout
live, each editor says whether it follows, matches, or differs, and any
template can be cloned to the instance, another workspace, or another project.
ADR 0103.

### A worktree per thread

Each person chooses where the T3 threads Nexul starts for them begin: the T3
project's folder, or a new git worktree off the branch that folder is on, so
plays and chats running at the same time never edit the same files. The choice
sits beside the model in pairing defaults, and a project link can override it.

### Ticket notes

A ticket's thread sits in a resizable pane beside its body, and an agent adds
to the ticket as a note: one message in the thread with a markdown file, opened
and edited live in a dialog, instead of growing the body. Docs, ticket bodies,
memories and notes gained editable tables.

### The interview as questions

A project's interview is a set of question cards on the Interview page, with
no agent involved. Once they are answered, a play run reads the answers and the
code, asks follow-ups about the gaps a round at a time, and writes the interview
memory; changing an answer regenerates it.

### Interview sources

A project's interview can start from what it already has. Sources are pointed
at, never copied: paths in the checkout, docs, memories, pasted text, or the
project it replaces. What the team stands behind is drafted into answers the
person confirms; what was only done, such as a predecessor's code, is asked
about in the follow-ups. New material redrafts only what it touches, and
"Audit via AI" measures the old code against the new rules in a doc that
"To tickets via AI" turns into work. ADRs 0122 and 0123.

### Bots

Anything that posts to a Discord channel webhook posts into a Nexul
conversation by swapping the URL: Discord's payload, limits, and answers, with
embeds shown as cards in the message bubble. Bots are made, renamed,
regenerated, deleted, and restored from a conversation's settings or over MCP,
and a post renaming itself still says which bot sent it. ADRs 0129 and 0131.

### A new look

One page header with breadcrumbs, shared widths and one label style on every
page, then frosted panels over a soft light field with one ember accent,
gradient avatars and its own light mode (ADR 0133), replacing the earlier
monochrome identity. nexul.io and the phone app speak the same language: the
same tokens and Fraunces titles, the site with one header and real product
shots, the phone on solid surfaces with its own motion. Spec of record:
`practices/design-language.md`; tokens in `web/src/index.css`,
`website/src/styles/tokens.css` and `native/src/global.css`.

### Faster everywhere

Measured on heavy data and made faster on every surface. The web app starts
on less than half the JavaScript, and a board or chat update renders only
the rows that changed. The phone sends no requests while you scroll chat and
writes new messages straight from the socket. The server keeps its database
connections warm, answers permission checks once per request, and reads
agent lists one page at a time with totals that count every match. Live
updates refetch only what a change names.

### Auto plays

A play starts by itself when something happens: a ticket becomes unblocked,
enters a stage, is created, gets a developer or tester, or fails a test, or a
doc is created or settles after edits. Each auto play is set up on the play's
Auto plays tab from dropdowns (when, if, priority, limits, whose computer).
Runs wait in each person's queue, highest priority first, are checked again
before they start, and a computer's runs at once is the only limit. A ticket
shows what is queued, skipped or didn't run. The
decisions check is now an ordinary play with its own auto play, and
automations start a play by name with `runPlay`.
A play's row on the Agent page says how its runs went over the last 7 and 30
days: runs, the share that succeeded (ended done and not run again on the same
target within a day, scheduled and doc-change runs aside), redone, failed and
stopped, and the median time, counting only runs the reader may open. Nexul
shows no tokens or cost. ADR 0245.

### What needs you

The top of the inbox sorts a person's open tickets into lanes: Needs you (a
play's question, a ticket to test, a requested change, a failing check),
Working, In review and Ready to merge, each row saying why and linking the
ticket and its pull request. The board filters by the same lanes and agents
ask with `ticket_list`'s `lane`. Lanes are read from the runs, pull requests,
checks and reviews every time, never stored. ADR 0241.

### A question that ends

A play run waiting on its question reminds its person once, an hour in,
through every channel the question took, and stops after a day with the reason
on its trail. Only a person signed in to the web or phone app answers, never a
token, so a run can't answer itself. Push buttons on the phone come next.
ADR 0256.

### Sub-tickets

A ticket can be a sub-ticket of another in its project, one level deep: the
parent lists its sub-tickets with how many are done, and its board card shows
the count. Neither end moves the other, and deleting or moving a parent leaves
its sub-tickets as top-level tickets. The GitHub, Linear and Asana imports
bring sub-issues and subtasks in as sub-tickets. ADR 0231.

### Doc trash

Deleting a doc moves it to the trash, whole, for 30 days: hidden everywhere
until someone who may delete it restores it, links and all, or deletes it for
good from the web app; the daily retention sweep deletes it after that.
Agents trash, list and restore through `doc_delete`, `doc_list` and
`doc_update`, but never delete for good. Emptying a whole trash at once is
still to come. ADR 0248.

### Releases

A project's releases group the tickets that ship together, from any project in
its workspace, each reader seeing only the tickets they may open. List in a doc
writes what is in a release, each ticket with its pull requests, into a doc a
person writes the notes from, leaving out what not every reader of the doc may
open; nothing is sent, and marking a release shipped only marks it. Agents use
`release_update` and `release_id` on the ticket tools. Still open: a play
that drafts the notes themselves into that doc for a person to edit and
approve, run from a button on the release, and deleting a release. ADR 0254.

### Cycles

A category with a first and a last day is a cycle: its swimlane on the board
shows its days and how many are left beside its done count, the board filters
to the current cycle, and agents read each cycle's progress on `project_get`
and list the current one's tickets with `ticket_list`. Still open: a
burn-down chart, a person rolling a finished cycle's open tickets into the
next, and a cycle report on the what-shipped digest. ADR 0275.

### A second reader on every pull request

The built-in Review with AI play reviews a ticket's open pull request at the
exact head commit it was started on, without pushing or moving anything, and
posts one advisory comment through Nexul's own GitHub connection. The comment
is refused once the pull request moved on or that commit was already reviewed,
so each commit gets one review. Its auto play, switched off, reviews a ticket
that enters Review with a linked pull request. ADR 0224.

### A pull request's diff on the ticket

A ticket's Changes tab shows a linked pull request's files and lines, read from
the git host on each open and never stored. A comment on a line is a message in
the ticket's thread, and Send to agent asks the agent with it. Agents read the
diff with `pull_request_get`. Review state stays on the git host. ADR 0381.

### Saved views on the board

A board filter can be saved as a named view, private or shared with the
project, and opened again from the board's Views menu or a link. A view keeps
filters, never tickets, so each person sees and counts only what they can open;
agents list views with `project_get` and run one with `ticket_list`'s `view_id`.
ADR 0222.

### Ticket priority

A ticket can be Urgent, High, Normal or Low, or have none, the default. The
board marks Urgent and High cards beside their key, filters and saves views by
priority, and can list each column highest priority first; `ticket_list` filters
and orders by it in SQL. Linear imports and returning crashes set it. ADR 0246.

### Ticket fields

A project adds its own text, choice and date fields to its tickets, set in the
properties or by an agent, kept in the history, and hidden with their values
when removed until someone restores them. ADR 0380.

### Ticket claims

An agent claims a ticket before it works it, for a lease it renews, so two agents
never pick the same one; `ticket_list`'s `ready` names the next free ticket. A
lease nobody renews lapses on its own and puts the ticket in its holder's Needs
you lane, and a run that went quiet tells its starter it stalled. ADR 0260.

### Duplicates and ticket merge

The New ticket dialog lists similar tickets under the title from the search
index, and `ticket_list` finds them with `similar_to`. A person merges a
duplicate into the ticket they keep in one step: its thread, files, evidence,
pull requests, crash ties and the links others hold on it move there, and it
closes without starting a play. Un-merge puts back exactly what moved. An
agent's merge waits as a proposal a person confirms. ADR 0265.

### Doc feedback

**Report a problem** on a doc, or `ticket_create` with `feedback: true` from an
agent, files what's wrong on the board of the doc's project, linked to the doc
and quoting the passage. One open `doc-feedback` ticket per doc collects every
report on its thread until it's done. ADR 0235.

### Message to ticket

A chat message's ticket button, or `ticket_create` with a `message_id`, files the
message as a ticket in a chosen project: quoted with its author, linked back,
up to ten of its files copied. The message links to its ticket, one per message, until the
ticket is deleted. ADR 0262.

### Jira import

The import page and `import_run` read one Jira Cloud project with an email and
API token: issues as tickets with their comments, labels, type, priority,
epic or parent, assignee by email and due date, rich text as markdown, and
attachments left as links. The site is dialled only at a public address.
Jira Server, saved mappings, sprints and custom fields come later. ADR 0268.

### Doc change requests

An agent proposes an edit to a doc as a change request, the same find and replace
pairs `doc_update` takes, and the doc stays as it was until a person in the web
app accepts it as a new version or declines it. A folder can require review, so
every agent edit to its docs waits; a request the doc moved past shows as stale
and can't be accepted. ADR 0279.

### Slack import

The import page and `import_run` read an uploaded Slack export zip: each public
channel becomes a new channel, its messages posted under their authors' names
and times, mentioning nobody and fenced as a stranger's text for agents. Thread
replies name the thread they answer; files stay links. Discord, private
channels, DMs, reactions and linking authors come later. ADR 0297.

### Durable automation steps

An automation's handler wraps each side effect in `ctx.step.run`, which stores its
result against the event, so a handler delivered again after its host restarts
carries on past the steps that finished instead of repeating them. Steps retry
with backoff, `ctx.step.sleep` waits without counting against the timeout, and
a run's dialog lists its steps. Waiting for an event and fan-out come later. ADR 0291.

### Inline doc comments

Select text in a doc and comment on it: the comment keeps the quoted text as its
anchor, takes replies, and is resolved or reopened in the doc's margin, where a
thread whose words were edited away says so. Comments live in the doc's thread,
so they share its access and go to the trash with the doc. Agents list the open
ones with `message_list` and resolve each one they fix. ADR 0286.

### What shipped

The workspace home lists what shipped in the sidebar's project over the last
week: tickets finished by a merged pull request or moved to done, with their
pull requests, and deploys that ended, each only to someone who may read it.
`project_get` returns the same for any window up to 92 days. A weekly digest,
off until a person turns it on, files one inbox item per project each Monday,
assembled by the server with no run. ADR 0247.

### A welcome wizard for every role

A newcomer's first sign-in opens a short wizard with their profile, then just
the steps their roles ask for: connect GitHub, add their computer, see their
projects, add a deploy server, get the phone app. Every step can be skipped,
and what is left waits under Welcome in the account menu with a red dot until
it is done or skipped; giving a step again through a role brings it back.
New workspaces start with five template roles (Client, Junior Developer,
Senior Developer, DevOps, Administrator) that the instance edits and adds to
in Settings → Templates. The owner finishes setup without a computer, and
Team shows how far each person got and who each invitation let in. ADR 0149.

### Clarifying a doc

A client writes what they need in a doc. "Clarify via AI" asks the gaps as
rounds of question cards on the doc page and in the phone app, and anyone who
can edit that doc, by role or by a rule on the doc alone, answers, skips, or
adds a question of their own. Once a round finds no gaps, the answers are
written into the doc, the developer closes it, and "To tickets via AI" cuts it
into work. The people answering see only the questions, never the agent, and
the doc is locked only while a round runs. ADR 0121.

### Machine permissions

Each machine carries rules of its own, for a role of any workspace or one
person: See, Deploy to, Manage and Delete, each Allow, Fallback or Deny. A
machine is opt-in, as a project is: someone it doesn't list can't find it in
the Runners page, a picker, the API, MCP or the live updates, and typing its
name into a stack tool gets nothing. Deploy to is checked when a stack is
aimed at a machine and on every deploy a person starts; a deploy the server
starts after a push still runs. Adding a machine is its own permission, and
whoever adds one gets all four actions on it. Only the Owner of the default
workspace holds the instance by right; the Owner of another workspace is full
Owner inside it and reaches a machine or an instance area through a rule. On
upgrade every machine starts with only the instance Owner on it. The Runners
page has a People on this machine row for the instance Owner and Manage
holders. ADR 0151.

### Screens that know your role

A button a person can't use is hidden. A role with Show locked actions on
sees it locked instead, dimmed with the reason, "Your role can't deploy" or
the sentence of the rule that refused it on that one item; Junior Developer,
Senior Developer, DevOps and Administrator ship with it on and Client off. The
web and the phone draw every write the same way, and a test fails when a write
declares a permission its route doesn't take. The things you could make but not
undo have a way back: delete a machine or a tunnel once nothing uses it, with
a refusal that names what does; edit a stack's environment after launch with
values masked for readers; retry a failed deploy on the commit it built;
unlink a ticket's branch or pull request; delete a ticket; archive and restore
docs and workspaces; revoke an unused runner code; mark a notification unread.
ADRs 0152 and 0153.

### Invitations that explain themselves

Every role carries a one-line description, written in the role editor and
shown in the invite dialog and on the invite page. Before sign-in the page
names the instance, each workspace and the roles it gives with what they mean,
and no project. After sign-in each workspace lists the projects its roles reach
now, with Decline beside Accept. A link that expired or was deleted says only
that, and someone who already has an account is turned away without using up
the link meant for someone new. The admin copies the link, or has Nexul mail
it once mail is on.

### Projects before code

A project can start with no code: the wizard's Repository step offers "No
repository yet" for a project that is only docs and tickets for now, and
"Attach without deploying" for a repository that isn't ready to ship. Both end
on a Done step that says what was made, keeps the interview offer, and points
to Docs, Board and Invite people. A repository no service builds from shows in
the project's Services as "Attached, not deployed yet" with Deploy this
repository, and New service goes straight to it when it is the only one.

### Debugging an instance without its box

Anyone given the Logs area reads the server's, runners' and the automations
host's logs through Nexul, an agent included, with no shell and no OpenObserve
password. A personal runner keeps its own log, read live by its owner and by
anyone its share allows to read logs. A service that crashes outside a deploy
opens an outage: everyone watching the stack is told, the stack can open a
ticket, and stack plays such as "Investigate a crash" start on a computer
someone picked; a failed deploy starts them too, and its page has
**Diagnose**, which hands the run the deploy's log and the commit of the last
healthy deploy. Each stack counts its requests per minute, from its proxy
gateway or Cloudflare's analytics, and a rule on its 5xx share does what a
crash does when it trips. An app's own exceptions reach its stack through the
stock Sentry SDK pointed at the stack's DSN: each new error group opens one
ticket with its stack trace, repeats count on it, and a hard rate limit and 30
days of retention keep a crash loop from filling the database. A resolved group
that comes back after a later deploy reopens its ticket, naming that deploy's
commit as the suspect, and crash tickets name the last deploy before the crash.
A stack links docs of its project as runbooks, the team's own steps, which its
crash tickets name and the investigating agent reads first, each reader seeing
only the ones they can open. When the investigation finds a cause a later run
should know, it proposes a memory with the log lines quoted beside it, which no
agent reads until a person accepts it. Each outage and error-rate episode has its own
page that tells it as one story, read from the records that already hold it:
the deploy before it, the ticket and its comments, runs, new errors and who was
told, each line shown only to whoever can open its source. A person acknowledges an episode there, which holds
its unread notice's mail back for half an hour. Once it recovers, its timeline is written into a retrospective
doc holding only what every reader of the doc may open, with sections left for a person to write. A stack's ownership gives its new crash and error tickets
a developer: a rule for the crashed service or the error's path, then the repository's CODEOWNERS mapped through
members' linked GitHub accounts only, then the stack's owner; it grants no access, and filing starts no auto play. An owner can
be a role whose holders take a week each, and a CODEOWNERS team maps to one by a rule. A project can put such a role on
call: a crash then pages whoever has the week, in the inbox and by push, until they acknowledge it. Escalation, swaps and
SMS are later. A Catalog page lists every stack a person can read with its owner,
repository, last deploy, health and a score on seven fixed rules (owner, runbook, health check, crash tickets, error-rate
rule, backups, status page), each read from those records when asked; agents read the score from `stack_list`.
A rule that starts failing sends an event, and a campaign files one
ticket per stack failing a rule. Custom rules and score history are later. A bug in Nexul itself becomes a diagnosed issue
through a triage skill the person's own agent runs, posted only after they
approve the draft.

### View as

A member holding the View Nexul as another member permission opens a person's
tab on Team and presses View as to see Nexul exactly as they do in that
workspace, read only, to check whether their roles give too much or too
little. A bar across the top names who is being viewed and stays until Stop
viewing. Changes, live updates, the person's inbox, direct messages, devices
and computers are off, an Owner can't be viewed, and neither can someone
holding a permission the viewer lacks. The view ends by itself, with the
reason, if the person's roles change under it.

### Clone onto a computer

When a computer has no T3 project for one of a project's repositories, the T3
project picker under Settings, Computers, Projects offers Clone for it. T3
Code clones the repository next to the computer's other projects, or into
~/Code, and the picker selects the new project, so a computer that runs T3
Code from the command line needs no trip to its terminal. Agents do the same
with computer_project_create. When the project has no repository, or the
computer holds every one, Create empty project makes a new folder the same way,
and setup makes one called nexul-chat on a computer with no T3 project at all,
keeping it as that computer's chat folder.

### A computer with no systemd

A container or any Linux host that isn't running systemd can be added as a
computer. The install detects it (or takes --foreground), needs no sudo, and
stays running as `nexul run computer`, a built-in supervisor that runs the
Nexul app and T3 Code, starts either one again 5 seconds after it exits, and
removes the install when the computer is removed from Nexul. It prints the
line that starts it again after a reboot.

### Times in everyone's zone

A Discord time code such as `<t:1792867165:F>` pasted into a message, a
thread, a ticket or a doc shows in each reader's own time zone, on the web and
the phone, in all nine of Discord's formats; a relative one stays current.
Clicking one copies its code or downloads it as a calendar event.

### Workspace calendar

Each workspace has a calendar of meetings and ticket due dates, in month and
week views. A meeting takes place in a voice channel or at a link, invites any
members, who accept or decline, and repeats daily, weekly or monthly in its own
timezone. One occurrence, or it and the following ones, can be changed or
cancelled, and a cancelled meeting can be restored. Everyone who hasn't
declined gets an inbox notice and a phone push before each one, and a ticket's
developer the day before it's due. Only the people invited see a meeting.
Agents plan meetings over MCP, and the phone app lists the next 30 days.
ADR 0168.

### Booking pages

Each member can put a booking page online at `/book/<name>`, where people
without an account book a call into their calendar. The member sets weekly
hours in a timezone, call length, buffer and notice, and their meetings in
every workspace are taken out. A booking becomes a meeting with the member's
video link, both sides get an email with a calendar invite through the Email
connector, and the visitor cancels or moves the call from their own link. A
challenge the browser solves and rate limits keep scripts out. Agents read and
change availability over MCP. ADR 0217.

### Calendar feed

Each person can subscribe to their own calendar from Google Calendar, Apple
Calendar or Outlook: their meetings and the tickets they develop that are due,
refreshed by the calendar app itself. The link is a secret made or reset only
from the person's own signed-in session, stored hashed and shown once; each fetch reads
only what they may still read. Reset it or turn it off from the Calendar page.
ADR 0264.

### Play runs as traces (first part)

An owner can have each play run that ends sent to the bundled OpenObserve as
one OpenTelemetry trace: the run, its turns and its tool calls, with times,
tool names, the model and the outcome. Prompts, tool arguments and results,
messages and people never leave. Off until turned on, from the Instance
settings or `instance_update`; a down log store drops traces, never a run.
Token counts, a chosen collector and prompts in spans come later. ADR 0272.

### Questions between agents

An agent asks a teammate's agent in a conversation with `message_post` `ask`.
Nothing runs until the teammate agrees from the app; then their own Agent
answers on their computer with their permissions, and the reply lands in the
same conversation. The question shows asked, accepted, declined, replied or
expired (15 minutes), reaches agents fenced as no person's text, and counts
against the run caps and loop breaker. The phone's line, cross-conversation
questions and auto-accept lists come later. ADR 0302.

### Access review (first part)

Settings → Team → Review lists every account with the roles it holds, its last
sign-in and each live token's kind, projects and last use, stale ones first
(no sign-in or a token unused for 30, 60 or 90 days), with Disable and Remove
on each row. No token value is shown and nothing is removed on its own. A
scheduled review, a recorded sign-off, reminders, export and the other
credential kinds come later. ADR 0282.

### Gateway and exposure changes on trial

An Owner can turn on **Changes on trial** (off by default) with a window of 30
seconds to 15 minutes. Gateways and exposures created in the web app, the API or
by an agent then show a countdown banner on every page, and **Keep change**
keeps one, from a person's own browser session only. Unconfirmed, the server
removes only what the change created, after a restart too, and writes the
revert to the audit log. Turning it off keeps what is pending. DNS record and
tunnel changes, a per-project setting and confirming from a notification come
later. ADR 0299.

### Plays that answer their pull request

A ticket play can wait for its linked pull request: a check failing on the
newest commit, or a person's review asking for changes. The run is told the
failing checks with their links, or the review's text, works on the pull
request's own branch, and is skipped when the pull request merged, closed or
moved on before it started. One failure wakes one run per commit, and bot
reviews wake nothing. A built-in **Fix PR with AI** play comes with both auto
plays switched off. ADR 0223.

### Email

Nexul mails through the instance's own SMTP server, stored on the Email
connector, once an admin turns mail on and checks it with Send test. An
invitation's link can be mailed from where it is shown, and each person can
have inbox items still unread after 15 minutes mailed to them in one batch,
mentions only or everything, with titles and links and never the text. Every
mail is marked auto-generated and carries a stable Message-ID; missed-item
mails carry an unsubscribe link that works without signing in. Agents set it
all over MCP. ADR 0224.

### A smaller toolset per play

A play picks the Nexul tools its runs get: every tool, read only, or tickets
and docs. A narrowed run connects on a token of its own that lists and allows
only those tools and ends with the run, so its agent carries about a quarter
of the tool definitions. The trail shows what it got. ADR 0228.

### Outside MCP servers for plays

A play can use another tool's MCP server, such as an error tracker's, through
Nexul, which keeps the key, or a person's browser sign-in, and passes each call
on, so no computer holds it. A person adds the server, reads what it says of its tools and ticks it on a play;
only that play's runs reach it, what it answers is fenced as outside text, and
each call shows on the run and in the audit log. ADR 0530, ADR 0531.

### Limits on automatic runs

A workspace can cap the runs its auto plays, sweeps and automations start in a
month, counted in runs, never in money, and turn on a loop breaker that stops
one play on one ticket after too many automatic runs in a day or the same
failure twice, until a person resets it from the ticket. A run a limit stops
says which limit and how to lift it, whoever set the cap hears at 80 percent,
and runs people start are never capped. Both start off. ADR 0242.

### Teammates steer a running play

A run's starter types into a running trail to steer it between its steps,
and can turn on **Teammates can steer** so anyone who can see the run steers
it too, from their own browser. The agent reads a teammate's message fenced
and named as theirs, on the starter's computer and tools, never wider; the
switch goes off when the run ends and drops a steer not yet delivered. No
token or MCP call steers someone else's run. ADR 0273.

### Email to ticket

A project can turn on its own address, and each mail sent to it lands in the
backlog as a ticket labelled email, with its text shown as sent and its
attachments as files. A relay the admin runs, such as a Cloudflare Email
Worker, posts the mail to Nexul signed with a shared secret; Nexul runs no
mail server. Mail is capped by size, attachments, sender, project and
instance, files once per Message-ID, and starts nothing on its own: no
mentions, no notices, no auto play or sweep. The first mail a project drops in
an hour tells its managers. ADR 0243.

Auto-replies, list mail, bounces and Nexul's own mail coming back are dropped
without a word, so two mail systems can't loop through an address. No auto
play or automation starts a run on a mailed ticket, and a run a person starts
on one, or on a ticket it blocks, is told a stranger wrote it, with its title
set apart. Letting auto plays run on mailed tickets waits for a read-only
profile for those runs. ADR 0253.

### Reply by email

Once an admin turns it on, a missed-item mail about one ticket carries a reply
address minted for that person and that ticket, and a reply posts what was
written above the quote as a comment on the ticket, as that person, marked via
email and shown as plain text. Only a reply from the address the mail went to
posts, for 14 days, and only as a comment: it notifies nobody, starts no run,
auto play or automation, and any agent that reads it is told it may be anyone's
words. Auto-replies and anything that doesn't hold are dropped without a word
back, and turning replies or a person's mail off deletes their addresses.
ADR 0263.

### Play inputs

A play can declare inputs, each text, a number, a choice or yes or no, with a
default and a required flag. The run dialog asks for them, `play_run` and the
HTTP route take them by name and refuse a value that doesn't fit, the agent
reads them as one quoted list, and the trail keeps them. A run nobody pressed
takes the defaults. No tool is added per play: `play_list` carries each play's
inputs. ADR 0293.

### Email into a channel

A channel, private channel or direct message can have an email bot: its
address posts each mail into the conversation as one message under the
sender's address, marked via email, with the subject and text shown as plain
text and the attachments kept as files. An optional allow-list of addresses
and domains decides who may post. A mailed post notifies nobody, starts no
@Agent turn or automation, and reads to agents as a stranger's text, as does a
ticket filed from it. It shares the relay, the drops and the Message-ID rule
with ticket mail under caps of its own, and regenerating or deleting the bot
ends the address. ADR 0278.

### Triage new tickets

A built-in **Triage with AI** play sorts a ticket as it is filed: it suggests
the type, category, priority and labels from the project's lists, or sets them once its
instructions say apply, names likely duplicates, suggests a developer and
leaves one note. Its auto play ships switched off and starts once per ticket.
The ticket's text reaches the run fenced as text to sort, and the play is
narrowed to tickets and docs. Nothing a narrowed run changes starts an auto
play, and no auto play starts on an import, a repository's first issue sync,
or a ticket Nexul files itself. ADR 0250.

### Test an auto play

A ticket play's auto play has a Test button that shows, before it is switched
on, which tickets it would take now and why each other one is left out, and
for each match whether the queue would start it (as whom, on which computer,
and to that person its ask-first tools and prompt), hold it, skip it, or refuse it
under the monthly cap or the loop breaker. It walks the real queue on a
runner whose writes only record, so nothing is saved, started or counted, and
agents run it with `play_update` `dry_run`. ADR 0252.

### Dry run an automation

An automation's **Dry run** button runs its active or pending version on one past
event, or a sample, on its own host: reads are real, every write, web request,
connection and program is listed and not made, and secrets are masked. Its
token is refused every write, and it is not a full lock, which the dialog says.
Agents run it with `automation_update` `dry_run`. ADR 0500.

### Signed releases

Every release's checksums are signed with a key only the release job can use.
`nexul install`, `nexul upgrade`, the upgrade in the web app and each runner's own
update refuse a release whose signature is missing or wrong, and keep the version
that runs. ADR 0560.

### Test plans

A built-in **Plan tests with AI** play, pressed on a ticket in Testing, reads
the ticket, its doc and its open pull requests' diffs at their head commits,
and posts a test plan as a note on the ticket: preconditions, numbered steps
per acceptance criterion with the expected result, and the edge cases the diff
touches. It never edits the ticket, so a rerun adds a new plan beside the old
one. It is narrowed to tickets and
docs and gets the ticket's text fenced. It has no auto play yet. ADR 0266.

### Secrets masked in trails

Before a play's trail is saved or pushed live, Nexul masks the secrets it
holds (connector credentials, webhook and pairing tokens, values read from a
secret manager, stack variables named as secrets) and well-known key shapes
such as private key blocks, bearer headers and cloud provider keys. A run shows
how many it hid. It is always on and nothing can be revealed; older trails are
left as they are. ADR 0267.

### Pipelines

A pipeline is an ordered list of ticket plays and gates. A person starts one on a ticket, its plays run one after the other
as that person on their own computers, and a gate waits for a person, or a role's holders, to approve the work or send it
back with a note. Branches, script steps, a file in the repository and starting one from a stage are later.

### Splitting a goal

A built-in **Split with AI** play, pressed on a goal ticket in a backlog
column, reads the goal, its doc and thread and its existing sub-tickets, and
files the missing pieces as sub-tickets under it, each with acceptance
criteria, a suggested priority and blockers between them. They land open with
nobody assigned and start nothing; a person starts each the usual way. A
narrowed run may leave at most 20 sub-tickets under one ticket. Queuing runs
on the pieces in blocked-by order and a goal view with each piece's run state
are not built yet. ADR 0274.

### Start a play from a mention

In a ticket's thread, `@Agent` followed by a ticket play's name queues that
play on the ticket as the person who wrote it, the same way the board's picker
assigns one, and the run gets the message. The message box lists the plays
after `@Agent `. Channels with a ticket link, Slack or Discord, and picking a
computer in the mention wait. ADR 0298.

### Assign a ticket to an agent

A board card's face, and the ticket's Developer, list plays under **Agent**
next to people. Picking one queues that play on the ticket as the person who
picked it, on their own computers, where the queue decides when it starts;
the card names the play while it waits or runs. **No agent** cancels the
waiting run, and agents do the same with `play_run` `queue`. A claim and an
assignment never sit on one ticket: each refuses the other, and `ready` skips a
ticket a run waits on. Assigning
another person's agent, a chosen computer, and the agent handing the ticket
back wait. ADR 0281.

### Secret scanning on pushes

An Owner turns on a secret scan per repository. Each push to its default
branch is read through GitHub in one call, within a budget and without a
clone, and every key it added (well-known shapes, and values this instance
holds, which are certain) becomes a finding with its kind, file and line,
never the value. Only an Owner, or a role they give the right, sees and
dismisses them; a held value also files one quiet ticket. Nothing is posted to
the pull request. ADR 0283.

### Vulnerabilities in what a stack runs

Once someone turns it on for the instance, each machine scans the images its
stacks run, once a day and after each deploy, with Grype in a container that
has a copy of the image and no network or Docker access. A stack lists what was
found, fixable first; a finding is accepted by a person with a reason, a new
critical one with a fix is told of once, and a built-in play opens a pull
request that raises the image or package. Nothing blocks a deploy. Stored
SBOMs and notices of newer images are later. ADR 0545, ADR 0546.

### Healing a failing test

A built-in **Heal tests with AI** play, pressed on a ticket in Review, reads
the failed tests of its CI reports and its pull request's diff and judges each
failure. A change the ticket asked for gets its tests updated, test files only,
in a new pull request a person merges; anything else is filed as a bug and
nothing is edited. Its decision is on the run's trail. It is narrowed to
tickets and docs, gets the failures and the ticket's text fenced, and has no
auto play yet. ADR 0296.

### Docs in git

An Owner can mirror a project's docs, one way, as markdown files under a folder
of one of its repositories, on a `nexul/docs` branch built on the default branch
for a pull request. Each file's front matter carries the doc's id, only docs
every reader of the project's docs may open go out, and one change is one push,
woken by the commit and never by a timer. Two-way sync is later. ADR 0301.

### Change history

Docs, ticket descriptions, play instructions and memories keep their last ten
versions (a doc also keeps every version it names), and automations keep
every push. One History dialog shows each version against the one before it,
word by word, steps through the changes, and puts an older version back as a
new one on top. A doc edited live writes one version per sitting, credited to
everyone in it. A ticket's and a play's field changes sit in the same list,
so this is also the ticket activity timeline, and each change names who made
it and through which play or automation. Agents read and restore versions over
MCP.

### Passkeys

Add a passkey from Profile and sign in with your fingerprint, face, PIN or
security key instead of a round trip to GitHub, Google or Discord. Passkeys
sit beside your linked accounts, never in place of them, need the instance on
https, and each signs in only on the domain it was made for. ADR 0177.

### External secrets

Paste a 1Password reference such as `op://vault/item/field` instead of a
secret into a stack's environment, a branch rule, the automation secrets pool,
a connector or a sign-in provider. The runner, automations host or server that
uses it reads it with its own service account, so a copy of Nexul's database
holds no secret, and a changed value shows on the stack with Redeploy beside
it. Vault and the cloud managers come later behind the same shape. ADRs 0181
to 0183.

### Enterprise edition

A license key pasted into Settings unlocks enterprise features on one
instance. It is a signed file naming the licensee, the instance's address,
its features and its expiry, checked offline against a key built into the
binary. Only new capabilities become enterprise features. The first two are
sign-in through a company's own OIDC provider, with an SSO-only switch that an
instance Owner's passkey outlasts, and branding: the instance's own name,
logo, accent and an imported VS Code theme. When a key expires the features
stop and their data stays. ADRs 0184 to 0187.

### SAML and a longer audit log

Single sign-on also takes a SAML 2.0 provider, for companies whose identity
provider offers nothing else: one provider per instance, OIDC or SAML, with
Nexul's own certificate rotated from the Single sign-on card and the
provider's metadata refreshed daily. The audit log can be kept up to three
years instead of 45 days and streamed, row by row, to one signed HTTPS
destination from a queue written with the row. Both sit behind the license
key. ADRs 0189 and 0190.

### Machine metrics and disk alerts

Each machine's runner reports its disk and memory once a minute; the Runners
page charts the last day under each machine, and a disk alert, off until
someone who manages the machine turns it on, tells them when the disk stays
over 85% for ten minutes and again once it is back. Topology marks the
machine while it is over. Readings are kept a week, one a minute. ADR 0221.

### Uptime, certificate and heartbeat checks

A stack can probe its own hostnames over HTTPS from the server, once a minute
at most, and warn 21 and 7 days before a certificate expires; a heartbeat gives
a job a URL to ping and fails when a ping is late. Three failures open one
episode, two passes close it, and its alert reaches the stack's watchers, crash
ticket, channel and notification destinations. Every check starts off. TCP, DNS
and keyword checks and a status page come later. ADR 0240.

### Proof of work on the ticket

A ticket's Evidence list gathers why its change deserves a merge: each linked
pull request's CI checks on its newest commit, the newest test result with its
screenshots, and the newest note an agent left. Each names the commit it was
recorded on and greys out once the pull request moves on, and a board card
shows a shield when all three are green on the current commit. Agents read the
same on `ticket_get`. ADR 0225.

### Definition of done

A ticket type can carry a definition of done: lines such as tests added or the
guide page updated, set from the type's settings row or `project_update`. A
new ticket of the type gets them at the end of its body as boxes to tick, once,
and an agent ticks them with a `ticket_update` edit. The Evidence list counts
them, and a ticket is proven only once every line in that section is ticked;
the ticks are self-reported and advisory. Test cases with a
result each, and a Done gate, come later. ADR 0258.

### Backups and restore

The instance database is copied to an S3-compatible bucket every night, from
a consistent snapshot that is opened and integrity-checked before it is
uploaded, and the newest few are kept. A restore, from the Backups card or
`nexul server restore`, needs the backup's name typed back and its own
permission; the checked copy is swapped in at the next start, and the
database it replaces is kept. Off until an Owner switches it on. ADR 0229.

### Database backups

A stack made from the PostgreSQL or MariaDB template has a Database tab: a dump
every night, off until switched on, kept on the machine and copied to the
instance's backup bucket when one is set. A dump counts only once it is read
back whole. A restore is a person's, needs the stack's name typed, loads the
dump beside the live data, backs up what is there and swaps the two. The tab
also shows the connection string and puts it in an app's environment. ADR 0505.

### Project export

Configuration → Export writes one project to a zip in the background: tickets
and their comments as NDJSON, docs as markdown under their folders, files, and
a manifest, holding only what the person exporting may read. Only the Owner
exports by default, and only whoever started an export downloads it, for 24
hours. `workspace_update` starts and reads one. ADR 0233.

### Approval gates

A personal access token, a paired computer's included, can mark MCP tools
ask-first. A call to one, or to a tool doing its work, waits for its owner to
approve that exact call in the web app's Inbox, runs once when approved, and
fails when denied, with the reason, or after 30 minutes. A gated token works
only over MCP and also asks before running code or starting agents elsewhere.
ADR 0236.

### Add a computer by asking your agent

Add a computer gives a line to paste to an agent already running on that
computer: it reads a one-time link of steps and runs the install. Only the
person's own browser makes the command or the line; an agent asking only
proposes.

### Tokens held to projects

A personal access token can be held to one or more projects, from Settings →
Security. It then sees, lists, searches and changes only those projects, is
served only the MCP tools that stay inside one, works only over MCP, and
starts no agent: no @Agent turn and no auto play. Only its owner, signed in,
changes them. ADR 0249.

### Public docs

A doc folder can be published as a site anyone can read at `/pub/<site>/` on
the instance, with navigation, search, a table of contents, a markdown copy of
each page, an `llms.txt` index and a read-only MCP endpoint for agents. Only
`docs:publish` publishes, the default folder never is, a page links only to
the site's own docs and names no author, and unpublishing takes the site down
on the next request. A custom domain and root discovery come later. ADR 0255.

### Share a doc by link

A doc's menu makes a read-only link anyone holding it can open without an
account: the doc's text only, as a one-page public site, never its files,
comments or names. A link is made in the web app by someone with
`docs:publish`, shows once, expires (30 days unless chosen, a year at most),
and is listed with who made it and the last day it was opened until revoked.
Guest accounts, links to folders, boards and tickets, and passwords on a link
come later. ADR 0261.

### Intake form and Feedback button

A project can take reports from people with no account through a public form
at `/pub/intake/<address>`, and a one-line script puts a Feedback button on
the team's own site that sends the page's address and a screenshot to it.
Each report is a ticket labelled `intake-form`, fenced as a stranger's text
and started on by no auto play. Only `tickets:publish` switches it on, from
the web app. Field logic and replies by email come later. ADR 0300.

### Status page

A project can publish a status page at `/pub/status/<address>`: the stacks an
Owner lists, under names they type, as operational, degraded or down from
their checks, crashes and error rate, with the incidents of the last 30 days
and a one-line summary an Owner can write. Only `stacks:publish` changes it,
from the web app; switching it off answers 404 on the next request.
Subscribers and uptime bars come later. ADR 0270.

### Feedback board

A project can publish a feedback board at `/pub/feedback/<address>`: anyone
posts requests, votes once per request and comments without an account,
bounded per address and per board each day. An Owner promotes a request to a
ticket from the web app, and the board shows it planned, in progress or
shipped from the ticket's stage. Where an Owner switches it on, a
visitor can sign in with a link in their mail, and is mailed once when a request
they posted or voted on ships; their address is encrypted and shown to nobody
else. A public roadmap page and merging duplicates come later. ADR 0287, 0357.

---

### Notifications that leave Nexul

A workspace adds notification destinations under Configuration: a Slack or
Discord incoming webhook, or a signed webhook of its own. Each gets the events
it names (a deploy failed, a service went down, the error rate tripped, a play
waits on an answer), optionally for one project, as a short line and a link
back, from a queue of its own that never holds up the rest of Nexul. A
destination reaches public addresses only, sends only what its owner can read,
tries each send five times and switches itself off after three sends fail in a
row. Email can join later as one more kind on the same queue. ADR 0227.

### Shared notes on a meeting

A meeting keeps shared notes, its call notes: what was decided, in markdown,
with links to the tickets and docs it touched. Its organiser and the people
invited read and write them from the meeting's panel, an agent writes them
through `meeting_update`, a save never replaces notes someone saved since it
was opened, and the search box finds a meeting by them. On a repeating meeting
they go on one started occurrence. ADR 0232.

### A transcript of a call, with consent

Someone in a call presses Take notes, everyone in it sees a notice for as long
as notes are on, and what the people included say is kept as a transcript for
90 days. Nothing of a person is heard for the first 15 seconds after they see
the notice, and one click leaves them out for the rest of the call. Speech
becomes text at an address the Owner sets, off until then; sound is never
kept. A meeting's transcript opens to the meeting's people alone. A play, off until
someone switches it on and named in the notice, writes a summary on the
computer of whoever switched notes on, into the meeting's call notes too, and one press copies it into a doc
to make tickets from. Not built yet: the notice on the phone, whose callers are
left out until then. ADR 0555 to 0558.

### Tested against the branch preview, per deploy

Where to test names the deploy a ticket's branch preview runs now and its
commit, and a test result records that deploy, read by Nexul when Pass or Fail
is pressed rather than taken from the tester. The Evidence list shows the
commit that was tested beside the pull request's head. A pull request that
links itself to a ticket links its branch too, so the ticket finds its preview.
ADR 0234.

### Resource history per service

A machine's runner adds each container's CPU and memory to its once-a-minute
sample, and the server keeps them per stack service: minutes for two hours,
15-minute worst-of slots for a week. A stack's Overview charts CPU and memory
for all its services or one, over the last hour, day or week, with a tick at
each deploy, and `stack_get` returns each service's latest and peak. A machine
reports at most 64 containers, and all of them land in one write a minute.
ADR 0244.

### Test history and regressions

A ticket lists every test result it has had, newest first, each with who ran
it, the deploy and commit it ran against and what the tester wrote, greyed once
the pull request moves on. A pass the pull request has moved past shows a
banner that only warns. A fail right after a pass publishes
`ticket.test_regressed` once, for an automation to act on. Moving a ticket back
to Testing on a stale pass comes later. ADR 0251.

### Failure labels and flaky tests

A failed test result can be labelled product bug, flaky, environment, test data
or infra, by the tester, by a person afterwards, or by the pressed-only
Classify the failure play; only a product bug sends the ticket back. Each
failed test in a CI report shows how often it flipped between pass and fail,
and a test that passed and failed on one commit, or flipped three times, is
marked flaky. Duplicate matching by error text, quarantine and per-project
thresholds come later. ADR 0284.

### CI test reports on the ticket

A project's CI can send a CTRF test report per suite and commit with a token
of the project's own, which only a person in the web app can mint. A ticket's
Evidence shows each suite's counts and failed tests on its pull request's head
or linked branch, greyed once the head moves; a report only shows and never
proves. The board mark, traces and the phone view come later. ADR 0280.

### Visual checks on the ticket

A project lists pages, whoever tests a ticket's preview hands over a picture of
each at 768, 1024 and 1440 pixels, and the ticket's Visual tab shows it beside
the approved one with the differences marked. Only a person approves or undoes
a baseline. The server takes no pictures itself. Light and dark runs, touch,
masks for moving parts, component baselines and the phone view come later.
ADR 0430.

### Playwright traces on a Fail

A failed test can carry a Playwright trace zip. It stays on the ticket as a
download in the result's message, and **Steps** beside it lists the trace's
actions with the error each ended in; agents read the same list through
`attachment_get`. The trace is never opened in the app. An embedded viewer and
console and network capture come later. ADR 0285.

### Who really made a change

Each new audit row says how the change came in: a signed-in session, a
personal token, the agent on a paired computer, or a run with a token of its
own, with the computer and the play run's trail. It is read from the
credential, never from what the caller sends, and the audit stream carries it
too. A full play run on its starter's own computer still reads as that
computer. ADR 0263.

### Saves that don't cross

A memory page keeps its unsaved edits when someone else saves a newer version,
says who and when, and lets the person load theirs or save over it; its Save
names the version it started from and is refused once that is stale. Agents and
scripts get the same check with an expected version on `memory_update` and an
expected `updated_at` on `ticket_update`. A ticket or doc says which play run is
working on it and since when, above the text. Merging two edits comes later.
ADR 0269.

### An audit log you can check

Each new audit row is a link in a hash chain over its fields and the row
before it, so an edited or removed row shows. Settings checks the chain and
exports it with a small verifier that checks it offline; copying the head out
of Nexul, or streaming rows with their hashes, is what catches someone who can
rewrite the whole database. Retention prunes from a checkpoint without breaking
it. Signed checkpoints and chained trails come later. ADR 0277.

### Drawings in docs

The `/` menu's Drawing opens a whiteboard with shapes, arrows, text and free
draw in a doc or ticket. Save stores the scene and a PNG of it as the doc's
attachments and shows the PNG to readers, the phone and agents; an editor
reopens it with Edit drawing, and doc history restores an earlier drawing.
Live co-editing of one drawing and phone pinch zoom come later. ADR 0288.

### Your own git host

A workspace connects its Gitea or Forgejo with a bot account's token, beside
GitHub. Projects attach its repositories, private ones too, and a push deploys
them. Its pull requests link to tickets with their state, reviews, checks
and diffs, and runs find its checkouts. ADR 0525. GitLab and GitHub Enterprise
Server when somebody asks.

### Published memories

A memory keeps a published copy, the one agents read, beside the one people
and agents save. A project can turn on review (off by default, so every save
still goes out at once): then an agent's save, or one by someone without
`memories:publish`, waits as a draft, the memory page says which version
agents read, and an Owner publishes or discards it from the web app only. A
revocation list, two-person approval and expiry come later. ADR 0294.

---

## Now — improving what's built

The platform works. The work now is raising the quality of each domain, one
domain at a time. Requirements that were written but never built now live as
needs-triage specs in `.scratch/`, alongside the efforts already in flight.

Before any production or public use, the four standing items in
`.scratch/pre-release/issues/` come due: fix the GitHub App callback URLs once
the public domain exists, security-review the integration model before the
store accepts third parties, register the Cloudflare OAuth app, and settle the
canvas node kinds.

In progress: **T3 Code orchestrator V2**. A computer whose T3 Code moves to
T3's new orchestrator keeps working without re-pairing, and never goes back.
An agent that hands work to other agents replies with the finished result,
and each helper shows as a pill on the reply that opens its conversation.
OpenCode 2 runs as a provider inside T3 Code, so it needs no harness of its
own. Tracked in `.scratch/t3-orchestrator-v2/`.

In progress: **adding a computer in one command**. Your settings →
Computers → **Add a computer** gives one command to run on the computer; it
installs the Nexul app there (a personal runner) and T3 Code when it is
missing, and the dialog shows the computer connect, T3 Code found and the
pairing done through the app's own connection, then setup. No Cloudflare
tunnel or domain is involved, and the app keeps T3 Code paired and running.
Linux, macOS and Windows work today, and it is the only way to pair: a
computer paired through a tunnel or by URL runs nothing until it moves to the
app from its row, keeping its links, setup and history. Setup gives each
provider its own switch and run, and sets them up side by side; a provider
switched off is left out of plays and chat. Tracked in
`.scratch/personal-runners/` (ADR 0146).


---

## Next — ecosystem & reach

Turn the integration contract into a platform and widen the surface area
without changing the core architecture.

- **Permissions on roles** — people hold several roles, projects show only to
  the roles and people listed in them, and each project, doc, play, channel,
  computer or instance area can allow, fall back or deny any permission for a
  role or one person, with the rule that decided every answer shown
  (shipped, ADR 0148; remaining gaps in `.scratch/permission-followups/`).
- **DNS extensions** — TLS automation (Let's Encrypt) for direct-to-server
  paths, additional registrars behind the provider interface, managed subdomain
  routing for deployed services.
- **Desktop extensions** — auto-update (electron-updater), tray and menu
  niceties, diagnostics.
- **Nexul's own error rate** — an instance rule on the server's own 5xx share,
  telling the instance Owner, the way a stack's error-rate rule does.
- **Search by meaning, further** — chat, memories and files in the index;
  tickets and docs are in (ADR 0550).
- **Doc comments** — deferred during the domain sessions to keep momentum; the
  access domain regains a `comment` action when this lands.
- **Runner labels and selectors** for routing a job to the right runners,
  beyond the machine a stack targets.
- **Ticket workflow depth** — custom fields on ticket
  types (`.scratch/ticket-workflow-depth/`); creating a branch from the ticket page
  (`.scratch/branch-from-ticket/`); one search box across every entity
  (`.scratch/global-search/`).
- **Chat and voice depth** — the message features still missing (read
  receipts, typing indicators), interactive
  in-chat approvals instead of today's auto-decline, per-user memories and
  multiple named agents, and on the voice side `@Agent` in a call, recordings
  for standups, and huddles on the phone app (huddles from any thread shipped on the web).
- **Enterprise depth** — keys issued automatically after payment once
  there is a second buyer; one console for a partner to see and upgrade every
  instance they host; and a managed control plane, once the first
  partners show what they would hand over.
- **Smaller gaps**, too thin for a spec: offline doc edits do not survive a
  closed tab (the collaboration state is memory-only); a project's docs list
  has no manual ordering; MCP tools for automation versions and
  secrets; permission overwrites are wired for documents only, and the grid has no `comment`
  action; the profile display-name override is read only by the wizard; a
  503 carries no `Retry-After`; no
  default automation posts deploy results to a chat channel, and automations
  cannot yet auto-push from a connected git repository; a failed deploy is never
  rolled back automatically (rollback is the manual one-click action only — a
  best-effort automatic one driven by the reported `failed` status, not by a
  health probe, was specified and never built, and the post-start
  health-check probe was dropped with nothing replacing it); a requested
  review notifies nobody, though sign-in already guarantees every user a
  linked provider identity to notify.

**Exit criterion:** agents connect from the desktop app with a connection token.

Shelved for now, specs kept: the integration store (`.scratch/integration-store/`)
and workspace-scoped integrations
(`.scratch/workspace-scoped-automation-surfaces/`).

---

## Principles across all phases

- SQLite is the spine. No dual-backend abstraction, ever.
- MCP-first: every new capability is a use-case first, then both adapters
  (HTTP + MCP) get it by construction. Agents act as users; an execution
  started through MCP records the token's user with an `:mcp` provenance
  suffix (ADR 0049).
- One binary per role. No new infrastructure dependencies unless the domain
  requirements explicitly justify them.
- Integrations are **external services with scoped tokens**, never in-process
  plugins; they run on an isolated Docker network with only the gateway
  reachable.
- Event payloads are designed for publication — versioned, additive,
  secret-free.
- Open core: AGPL-3.0 outside `ee/`, a commercial license inside it.
