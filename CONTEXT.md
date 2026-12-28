# Nexul

An open-source, self-hostable platform that unifies project management,
documentation, CI/CD, and deployment to your own servers — with a first-class
MCP server so LLM agents can drive the whole software development lifecycle.

This file is the project's **ubiquitous language**: the words we use and what
they mean. It is a glossary and nothing else — no specs, no implementation
detail. Decisions live in `docs/adr/`; specs and open work live in `.scratch/`.

## Language

### The product

**The Loop**:
The core product cycle: docs → tickets → code and PRs → deploy → index → repeat.
The thing that makes Nexul one product rather than three bolted together.

**Workspace**:
The top-level content and configuration boundary inside an instance. An
instance hosts multiple workspaces, each an isolation boundary for its
projects, docs, and configuration; members switch between them in the normal
UI via a picker. Sign-in itself stays instance-wide.
_Avoid_: Organization, tenant, team (the Team is the instance's people)

**Workspace slug**:
The workspace's name in every URL of its pages (`/otal/board`): lowercase
letters and digits joined by dashes, unique on the instance, derived from the
name at creation and kept through a rename unless changed on purpose, in
Configuration → General or by `workspace_update`; old links then stop working
and are not redirected. The URL decides which workspace is on screen.
_Avoid_: Workspace key, handle, subdomain

**Archived workspace**:
A workspace taken out of use without deleting anything. It leaves every list, search, inbox and live frame for the
people in it, and its address no longer resolves; its projects, tickets, docs, people and roles stay stored. An Owner
archives it (`workspaces:delete`); the instance Owner restores it (`instance:write`), which brings back all of it. The
instance's own workspace can't be archived. Nothing automatic runs in it: its automations get no events, its auto plays
queue and start nothing, and branch deploys on pushes stop; a restore resumes them without replaying what came
meanwhile. A permanent delete does not exist yet.
_Avoid_: Deleted workspace, disabled workspace

**Project**:
The grouping inside a workspace that tickets, docs, project memories,
repositories, and stacks belong to. Only the project wizard makes one
(`project_create` over MCP runs the same use-case), and it arrives with its
status columns, ticket types, and the default memories. Nothing seeds one: a new
workspace, the owner's first included, has none until the wizard runs.
_Avoid_: Board, app, default project

**Project setup**:
The project wizard's record of a project: whether Finish was pressed, and each
wizard step done or skipped. A project the wizard makes stays in setup until
Finish, and its sidebar offers Continue setup instead of its pages; one made any
other way starts set up. A signal, never a lock: every page still opens. It also
names the service the wizard made and the environment keys it detected, shown only
to someone who may read the project's stacks. Adding a service from the project's
page is not part of setup and never changes it.
_Avoid_: Onboarding, draft project, unfinished project

**Prefix**:
A project's 2-5 character tag, a letter then letters or digits, set once and
unique within its workspace; it starts the project's ticket keys.
_Avoid_: Project code, short name

**Ticket key**:
A ticket's human name, its project's prefix and its number (`WEB-12`). Unique
only within a workspace, so a key lookup names the workspace, and a key in two
of someone's workspaces is refused rather than guessed. The ticket's id stays
the one reference that needs nothing else.
_Avoid_: Ticket id (that is the UUID), ticket number (only the second half)

**Issue sync**:
A repository's GitHub issues kept in step with its project's tickets, turned on
per repository by its Issues switch. In label mode, the default, an issue
labelled `nexul` becomes a ticket; in all mode every issue does. The ticket
follows the issue's title, body, labels, first assignee who is a member, and
open or closed state, and its comments arrive on the ticket's thread from an
external author. Removing the label pauses the issue, adding it back resumes
it, and a deleted or transferred issue stops syncing while its ticket stays. A
done ticket never leaves done because its issue reopened. It runs both ways:
the ticket's title, body, labels, developer and done state, and the messages
people write on its thread, are written back to the issue by the GitHub App
once the ticket's changes rest, and adding the label to a ticket with no issue
creates one.
_Avoid_: Import (a one-shot copy), mirror, GitHub ticket

**Due date**:
The day a ticket is due, a date with no time, set or cleared by anyone who can
edit the ticket. It shows on the Calendar to whoever sees the ticket, and the
ticket's developer is reminded at 09:00 the day before in their own timezone.
_Avoid_: Deadline, due time

**Change**:
One field of a ticket or a play that a save changed, kept in its history with
what it was, what it became, who made it and when, and through which play or
automation when one did ("status Todo to In review, by Alice via Implement with
AI"). A ticket records its title, status, category, type, developer, tester,
due date, labels, links, source doc and finished date, and the one change that
says it was created, and a play its label, description, enabled switch, the
stage it shows at and its excluded projects; never the card's position or
internal fields. A save that
changes nothing writes none, and the newest hundred are kept. A change is shown,
never undone from the history: each is one edit on the ticket itself. The
description is not a change; it keeps versions.
_Avoid_: Activity, event (an event is what the bus publishes), audit entry

**Meeting**:
A planned time on a workspace's Calendar, organised by one member, who invites
other members of the workspace. It takes place in a voice channel or at a link,
and may repeat daily, weekly or monthly. Only its organiser and invitees see
it. Invitees accept or decline; who has not declined gets a reminder before
each occurrence. Cancelled, it stays on the calendar until restored.
_Avoid_: Event (that is a bus message), appointment, invite (that is joining
the instance)

**Occurrence**:
One time a meeting takes place. A meeting that doesn't repeat has one; a
repeating meeting's are worked out from its start and its repeat, and its slot
names one when a change covers it alone or it and the following ones.
_Avoid_: Instance (that is the install), recurrence

**Call notes**:
Shared notes on a meeting: what its call decided, as markdown, and the tickets
and docs it links, kept on the meeting and read and written only by its
organiser and invitees. On a repeating meeting they go on one occurrence once
it has started, which then stands on its own. People and agents write them;
what the call itself said is its Call transcript.
_Avoid_: Minutes, transcript (a transcript is recorded; call notes are written),
summary

**Call transcript**:
What people said in a call while someone had notes switched on, as text with a
name and a time per stretch, kept 90 days. It holds only the people included:
those whose page showed the notice for 15 seconds and who did not opt out. A
meeting's people read a meeting's, a conversation's readers any other
(ADR 0555).
_Avoid_: Recording (no sound is kept), minutes

**Call summary**:
What an agent wrote from a call transcript with the play Summarise a call:
decisions, action items, open questions. It stays when the transcript's words
go, and a meeting's is in its call notes too (ADR 0558).
_Avoid_: Minutes

**Note taker**:
The hidden participant the server puts in a call while notes are on; it hears
only the microphones of the people included (ADR 0556).
_Avoid_: Bot, recorder

**Booking page**:
A member's public page at `/book/<slug>` where someone without an account books
a call with them: a free slot from the member's weekly hours, less their
meetings in every workspace, then a name, company, email and note. Each booking
is a meeting the member organises in the page's workspace; the visitor cancels
or moves it from the link in their confirmation (ADR 0217).
_Avoid_: Scheduling link, calendar link, appointment page

**Public site**:
A doc folder published at `/pub/<site>/` on the instance, readable by anyone with the address: the folder's own
unarchived docs, never the folders inside it, as pages, markdown (`.md`), an `llms.txt` index and a read-only MCP
endpoint. Publishing takes `docs:publish`; the site id is random and a new publish replaces it; unpublishing answers
404 from the next request. A page links only to the site's own docs and shows no author (ADR 0255).
_Avoid_: Shared doc, public link, docs portal

**Share link**:
A secret address that opens one doc, read-only, for anyone holding it, at `/pub/<secret>/`: a public site of one page,
with no files, search, `llms.txt` or MCP endpoint. Made only in the web app by someone with `docs:publish`, shown once,
stored as a hash, and dead on expiry (30 days unless chosen, a year at most), revoke, or the doc's archive or trash
(ADR 0261). Not a guest: nobody signs in.
_Avoid_: Public link, guest link, magic link

**Intake form**:
A project's public form at `/pub/intake/<address>`, and the Feedback button its `widget.js` puts on a team's own site:
each report is a ticket labelled `intake-form` whose reporter kind is `form`, a stranger's text fenced in prompts and
started on by no auto play. Switching it on takes `tickets:publish` from a person's web session (ADR 0300).
_Avoid_: Feedback board, portal

**Status page**:
A project's public page at `/pub/status/<address>`: the stacks an Owner listed, under display names they typed, each
operational, degraded or down from its checks, outages, degraded and error-rate episodes, with its incidents and their one-line
summaries. Changing it takes `stacks:publish` from a person's web session; switching it off answers 404 from the next
request (ADR 0270).
_Avoid_: Uptime page, public dashboard

**Feedback board**:
A project's public page at `/pub/feedback/<address>` where anyone posts requests, votes and comments without an
account, bounded per address and per day. A visitor may sign in with a mailed link and be mailed when their request ships,
where an Owner switched that on (ADR 0357). A request promoted to a ticket shows that ticket's stage; the ticket is a
stranger's text. Changing the board takes `tickets:publish` from a person's web session (ADR 0287).
_Avoid_: Ideas portal, public roadmap

**Instance**:
One self-hosted install of Nexul, owned by one person or group.
Single-tenant by design.

**Enterprise feature**:
A capability that works only on an instance holding a valid license key. Only
new capabilities become enterprise features; nothing that has shipped free
ever moves behind the key.
_Avoid_: Premium, pro, paid tier

**Branding**:
The instance Owner's own look for the instance: a product name and logo that
replace Nexul's, an accent colour that changes the `brand` token's value,
a VS Code color theme imported for the whole instance, and custom CSS that
loads nothing from another address. An enterprise feature:
without a key that includes it the instance shows the default look and what
was saved stays. The imported theme and the custom CSS are the exceptions to
one design language (ADR 0187, ADR 0188).
_Avoid_: White label, skin, custom theme (a person's own palette is a theme)

**License key**:
The signed file that unlocks enterprise features on one instance. It names
its licensee, the instance's public URL, the features it unlocks, and when it
expires, and the instance checks it without contacting anyone. A key for
another URL unlocks nothing. Whoever can change it is told 14 days before it
expires; when it expires the features stop and the data they made stays.
_Avoid_: Licence, activation code, serial

**Runner**:
A named service on a machine that executes builds and deploys, connected to
the server over a WebSocket with its own host credential. A machine can run
several; the one `nexul install` puts on the instance's own server is named
`instance`. A runner that is not a personal runner builds and deploys, on a
machine.
_Avoid_: Agent, worker, executor

**Personal runner**:
The runner on a person's own computer, enrolled by that person for that
computer. It reaches the computer's harness for Nexul and reports the
computer's facts; it never builds or deploys. Removing the computer, or
disabling or removing its person's account, revokes it, and it uninstalls
itself.
_Avoid_: agent, relay, daemon, helper, connector

**Foreground supervisor**:
`nexul run computer`: on a Linux host with no systemd, such as a container, the process that runs a computer's personal
runner and T3 Code as its children, in the foreground. It starts either one again 5 seconds after it exits, passes
SIGINT and SIGTERM to both, and removes the install once the runner was removed. It starts nothing at boot.
_Avoid_: daemon, service, init

**Agent**:
The LLM participant in chat, mentioned as `@Agent`. Runs on the mentioning
user's own paired Harness and acts with only that user's permissions. Never a
Runner — a Runner executes builds; the Agent converses and drives the product
through MCP.

**Agent page**:
The workspace page, Agent in the sidebar, that holds what the Agent does by itself: the plays and their auto plays
(ADR 0211). Its Computers button opens the **Computers dialog**, on any page through the `computers` search param: your
computers in run order, the computers shared with you, and each project's run settings with Defaults first, as one list
beside the open one. Settings → Computers opens it.
_Avoid_: Plays page, Computers settings

**Steer**:
Handing a mention whose Agent turn waits in the Harness's queue to the turn
under way, whose reply then answers it; the steered turn ends with no reply of
its own (ADR 0169). The default for a mention sent while a Nexul turn is under
way; one sent to **Queue** waits its place instead (ADR 0172). A play run is
also steered from its trail, by its starter or, once they turn on **Teammates
can steer**, by a teammate in their own browser (ADR 0273).
_Avoid_: interrupt, push

**Harness**:
The agent tool running on a user's paired computer that executes an Agent
turn (T3 Code today, others later). The server talks to every harness through
one interface, `harness.Client`, with one implementation per kind. T3 Code is
two kinds, `t3code` for its original orchestrator and `t3code-v2` for
orchestrator V2; a computer moves from the first to the second once, on its
first call after T3 Code updates, and never back. A turn's
prompt names its ticket, doc, and memories for the agent to read through MCP
rather than carrying them; an image embedded in the body of the ticket or doc
a turn is about still travels to the harness as an attachment, capped at
10 MiB per image and 25 MiB per turn, and an oversized or non-image one is
left out. A Note's file reaches the turn as text. Once a ticket is done, or a
doc's clarification finds no gaps left or is closed, and no turn runs on its
thread, the harness session is settled, which moves it out of the harness's
active list until new work wakes it.
_Avoid_: Backend (that is the Go server), Runtime, Driver

**Model options**:
The per-model settings a turn runs with, such as reasoning level, context
window, and fast mode: whatever the harness lists for that model, with its
defaults, read live from the harness and never kept as a list in Nexul. They
are picked beside a model and stored with it (the defaults on Your computers, a project link,
a play's trail, a computer's setup choices); an option left unset runs on the
harness default, and picking another model starts it on its own defaults. A
run's pick also holds on a thread that already exists: on T3 Code's
orchestrator V2 a follow-up switches the thread to the run's model and options
when they differ. A run on the same provider that names no model keeps the
thread's model, one on the same model that names no options keeps its options,
and another model starts on its own defaults.
_Avoid_: Traits, knobs, model settings

**Paired computer**:
A user's own machine running a harness, attached to their Nexul account.
It is reached through its personal runner, which also pairs it, and pairs it
again before its session ends, with no one asking; one paired before personal
runners, through a tunnel or by URL, runs nothing until its owner moves it onto
one (ADR 0146). Owned by one user; nobody
else can see it or run on it, a workspace Owner included, unless its owner shares
it with them by name (Computer sharing).
_Avoid_: Device, host, runner (a runner builds and deploys)

**Command on a computer**:
One command line a paired computer's personal runner runs as its person, asked from Nexul or by an agent's
`command_run`, under two switches: the computer's own (`nexul shell on|off` there) and its owner's in Nexul (ADR 0209).
Each is recorded with who ran it and how it ended, kept forever, its output for 30 days.
_Avoid_: remote shell, terminal, exec

**Command on a machine**:
One command line a machine's runner runs as the user it runs as, root on Linux, asked from Nexul or by `command_run`
with a runner, under two switches that both start off: the runner's own (`--allow-shell` at its install, or `nexul shell
on <runner>` on the machine), which Nexul can never turn on, and the machine's in Nexul. Starting, reading and stopping
one, and the machine's switch, take Run commands on the machine (`machines:shell`, Machine rules). Recorded and kept like
a command on a computer, its record read by whoever holds Run commands there (ADR 0209).
_Avoid_: remote shell, terminal, exec, SSH

**Terminal**:
A live shell on a paired computer or a machine's runner, opened from Nexul in a dialog: the runner's default shell on a
pseudo-terminal, carried over a stream of its own, taking keys until the shell exits or the dialog closes, which ends it.
The same switches and access as a command there; recorded beside the commands with who opened it, how it ended and what
it printed, never what was typed (ADR 0212). Agents run commands, not terminals. One opens inside a stack's container too,
from the stack page, by the machine's switches and access and only for someone who may open the stack; there it closes after
30 minutes without typing (ADR 0480).
_Avoid_: console, SSH session, remote desktop

**Computer activity**:
The record of what was done on people's computers: adding, renaming, pairing or removing one, and each command run
there with who ran it, the command, the exit code and, for 30 days, the output. Read only with Read computer activity
(`computer_activity:read`), an instance area the instance Owner holds by right; the audit log leaves it out.
_Avoid_: audit trail, history

**Computer sharing**:
A paired computer's owner letting named people use it, through a rule on the
computer naming each person (ADR 0148): See this computer, Run agents, Run
commands and Read logs, each of the other three bringing See along. Only the
owner writes these rules, for people who share a workspace with them, never for a role, and none denies. No
role, Owner or permission bit reaches a computer, so to everyone no rule names it
is not found. A rule ends for good when the two share no workspace or either
account is disabled or removed. The person it is shared with sees it as
"<owner>'s <computer> (shared)", by its name and whether it is online only,
and with Read logs also its Docker containers and the logs of the runner and
the containers (Runner log). With Run agents they may also put it in their own run order, where their
runs land on it in its place, until the rule loses Run agents (ADR 0211).
_Avoid_: lend, delegate, borrow

**Runner log**:
The personal runner's own log, kept in `runner.log` beside its credential on every
OS (JSON lines, owner-only, 5 MiB and one previous file) and read live through
the runner like container logs, never stored in Nexul. Its owner reads it, and a
person its share gives Read logs; each record is one line, `time level message
key=value…`, with tokens hidden.
_Avoid_: Service log, journal

**Computer facts**:
What a paired computer's personal runner and harness last reported about it:
OS, T3 Code's state, port and version, Docker, provider versions, models and
sign-in, T3 projects, git identity, GitHub sign-in, free disk. A snapshot, stored only when it changes,
and its owner's alone: no workspace Owner and no one the computer is shared
with reads it.
_Avoid_: inventory, telemetry, specs

**Your computers**:
One person's own paired computers in their order, set by dragging in Your
settings → Computers. A run goes to the first ready one: online, set up for
its provider, offering its model, holding a project checkout, and with room
for a queued run; every computer it passed over is named with why (ADR 0165).
Placement is fill in order (the first ready) or spread (the least busy for its
size). A computer shared with the person is never in it.
_Avoid_: Default computer, pool, failover group

**Runs at once**:
How many play runs one paired computer takes at a time, 1 to 5, set by its
owner; pressed or automatic and whoever started them, never `@Agent` chats.
A queued run waits when no ready computer has room; a pressed run never waits
(ADR 0166).
_Avoid_: Slots per person, concurrency limit

**Label**:
A word on a computer saying what it has, such as `gpu` or `windows-vm`: the ones its owner sets (lowercase letters,
digits and dashes, up to 32 characters, up to 20), and the ones its facts give it, `docker` while Docker answers and
its OS as `linux`, `macos` or `windows`. A play's needs match them (ADR 0197).
_Avoid_: Tag, capability, trait

**Need**:
A label a play names that a computer must have to take its runs, its owner's or from its facts (ADR 0197); a run goes
to the first computer in its person's order that has every need, and one missing a need is passed over as
`missing_need`. A play with none runs anywhere. Needs belong to the play, so pressed and auto runs follow the same rule.
_Avoid_: Requirement, constraint, selector

**Takes plays**:
A computer's switch, set by its owner and on by default: off, no play, auto play or `@Agent` turn runs there and
placement passes it over as `no_plays`, while commands, logs and setup keep working (ADR 0211). Stored as `plays_off`.
_Avoid_: Disabled computer, paused computer

**Takes auto plays**:
A second owner switch, on by default: off, no run an auto play starts lands there (passed over as `no_auto_plays`), while a
pressed run still does (ADR 0213). Stored as `auto_plays_off`.

**Usage window**:
One limit of the account a computer's provider is signed in to, as T3 Code reports it: how much is used and when it
resets. With the computer's switch `skip_when_spent` on, a computer whose window for the run's model is used up is passed
over as `spent` (ADR 0400).
_Avoid_: Quota, rate limit, credits

**Live session**:
An agent session going on now on a computer: working, waiting for its person, or with background work left running,
started from Nexul or in T3 Code itself. Only the computer's owner sees them (ADR 0401), and with their switch
`show_sessions` on, teammates who can open the session's project (ADR 0485).
_Avoid_: Active thread, running agent

**Unfinished setup**:
A computer added but never enrolled: no name, no session, no runner. It is in no run order and no passed-over list, and
a client lists it as `unfinished` so it can be cleared (ADR 0213).
_Avoid_: Ghost computer, pending computer

**Project checkout**:
The T3 project on one computer that a project's runs in one of its
repositories use there: the one the person picked for that repository, else
the one whose git remote is that repository (ADR 0204). A run works on the
repository of the git event an automation queued it from, else its play's,
by role (app or tests), else the app's. A computer with none is passed over,
unless the person's Clone automatically is on, which clones the repository
there first. Outside a project a computer uses its chat folder instead.
_Avoid_: Checkout (that is a stack's on a machine), fallback T3 project

**Project link**:
One person's provider, model, model options, and start-in for one project
they can open, set under Where runs go in the Computers dialog, used on whichever
computer the run lands on. It follows Your computers or names its own list in
its own order (ADR 0165). Each person has their own; nobody else's turns use
it. A play pressed in a project no computer of theirs has asks where to run,
and remembers the answer as that computer's project checkout.
_Avoid_: Project pairing, shared link

**Start-in**:
Where a T3 thread Nexul creates for a person begins: the T3 project's folder,
or a new git worktree off the branch that folder is on, so play runs and
chats running side by side never edit the same files. Set in the defaults on Your
computers; a project link can override it or follow the defaults. A reused
thread stays where it began, and a T3 Code that cannot launch a worktree
starts the thread in the folder and says so.
_Avoid_: Workspace (that is the tenant boundary), env mode

**Setup confirmation**:
An agent's assessment, recorded through MCP and nowhere else, that a paired
computer is ready for agent work: once overall, and once per provider on
that computer. Unconfirmed means the provider cannot run agent work there.
Nothing ever withdraws it except an agent un-confirming it through MCP.
Each provider's confirmation also records the version of Nexul's skills it
found; an older one shows as skills out of date, a signal, never a block. A
skills update, one agent turn that rewrites the skills on the computer, records
the new version for every confirmed provider there and confirms nothing.
A provider its owner switches off in the Set up step counts as unconfirmed while
it is off: pickers leave it out and a run aimed at it is refused, and its
confirmation comes back when it is switched on again.
_Avoid_: Onboarded, verified, setup flag

**Triage skill**:
`nexul-triage`, the second skill Nexul ships beside `nexul-memory`, installed by
computer setup and served by `skill_get`. A person asks their own agent to run
it for a bug in Nexul itself; the agent gathers the instance's facts, diagnoses
against the source at the installed version, and, once the person approves the
draft, files a Triage report on `otal-labs/nexul` through the person's own
GitHub. A report never carries the instance's address or anyone's names. A
problem in a team's own app is a crash ticket on their own board instead.
_Avoid_: Bug reporter, support bot

**Memory**:
Knowledge written for agents, not people: a title, a one-line when-to-use
phrase, and a rich-text body, belonging to exactly one project. It reaches
only that project's turns, by name and never by body: every Agent turn there
names the always-included ones for the agent to read first, a play run adds
the ones the user picked, the agent finds the rest itself, and a plain chat
with no ticket or doc names none. Each memory a run reads with `memory_get` is
recorded on its trail, so the trail shows the ones it found itself and the
memory shows when a run last read it: how a team tells a when-to-use line that
works. Memories sit in two folders, Main and Footer; a play run names its
footer memories last, for the agent to read once the work is done and
conclude the run, such as deciding which column the ticket now belongs in.
A memory is the project's skill: an agent finds it by its when-to-use line,
as it would a skill, but it lives in Nexul, where the team reads and edits it,
and reaches every agent on every computer. A new project starts with the
instance's Default memories. Agents may write memories too. Every save that
changes something appends a version with its author, the last 10 are kept,
and any kept version can be restored. Cloned, never shared, to another
project. Plural in the UI: "memories".
_Avoid_: Doc (docs are for clients and requirements), skill, note

**Default memory**:
One of the memories a new project starts with, copied once from the instance
template of the same name and never rewritten: Writing a doc, Writing
tickets, Building a ticket, Reviewing a change, and Finishing a ticket, the
last always included and in Footer. Each template is a `SKILL.md`: frontmatter
with `name`, `description` and the two switches, then the body. The instance
adds its own and deletes those; the shipped ones reset. Computer setup installs
no skill set beside Nexul's own skills: these are the defaults instead.
_Avoid_: Starter memory, skill pack, preset

**Interview**:
How a project's rules for agents are established: what it is, which
tests a change needs, how a change reaches the main branch, what an agent
may do without asking, the rules no linter checks, its user interfaces, and
its vocabulary. A person answers the
workspace's Interview template, a list of questions, on the project's
Interview page, with no agent involved; the template is the instance
template until the workspace edits its own, which takes `memories:template`. Then the Interview play reads
those answers, the codebase, and the question sources, asks only what it
cannot read: skipped questions the code does not settle, gaps, anything the
code contradicts, and what a question source did that the answers do not
settle, a round at a time on the same page and at most two rounds a run,
and writes the interview memory. The page holds the questions, their stored
answers, and the memory. Running it again changes only what the changed
answers change. The answers are stored per project, one per question per
round (round 0 the template's, then one round per batch of follow-ups),
apart from the interview memory: deleting the memory keeps them, deleting the
project removes them. With follow sources, a person can first run the Draft
interview play, which reads them and drafts answers that wait on the page
until confirmed; drafts are kept apart from answers and never count as one.
The project's interview thread is plumbing that holds the run's harness
session, which no page shows, not where the interview happens.
_Avoid_: Onboarding, questionnaire, setup

**Interview source**:
Material a project's interview is pointed at instead of starting blank: a
path in its checkout, a doc, a memory, another project, or text someone
pastes. Each has a stance. Follow is what the team stands behind, and an
agent drafts answers from it; question is how something was done, not how
it should be, such as a predecessor's code, and is only ever asked about,
by the Interview play, which reads follow sources only as context.
The Draft interview play drafts from follow sources only: a template
question with no answer or a skip gets a draft where a source speaks to it,
and an answered one gets a suggested change only where the sources now
disagree with the answer. A draft is not an answer until a person confirms
it. A source is pointed at, never copied in; another project is read
through its memories and answers, plus its checkout when the person has a
project checkout of it on the run's computer.
_Avoid_: Import, context, reference material

**Interview memory**:
The project memory an interview produces, written as rules and kept short,
and named first, for the agent to read before anything else, in every Agent
turn in that project.
_Avoid_: Practices doc, guidelines, rules file

**Audit**:
A doc the Audit via AI play writes from a project's Interview page once the
interview memory exists, measuring code against that memory: a
predecessor's, the project sources under question, or with none the
project's own. Titled "Audit of <what>, <date>" in the project's Main
folder, one line per finding under the memory's headings: a verdict (Carry
over, Rebuild, or Avoid for a predecessor; Keeps or Fix for own code),
where it is, and the rule. The answers about question sources are checked
first, as the known breaks. Each run writes a new one, and To tickets via
AI turns it into work.
_Avoid_: Review, report, scan

**Decisions log**:
A project memory recording only the tickets that changed how the project
works, three lines at most per entry, with reversed decisions marked
superseded so it reads as what is true now. Found among the project's
memories when relevant, never named every turn.
_Avoid_: Changelog, history, release notes

**Memory proposal**:
A lesson drawn from a failure's ticket, waiting for a person: its title, when-to-use line and text, beside the quoted
evidence (log lines, errors) it rests on. No agent turn names it until someone who may write memories accepts it, which
saves an ordinary memory, never always included, and never with the evidence. Accepting needs the web app, signed in as
yourself. One per ticket ever, five open per project, and it expires after 14 days. The Investigate a crash play
proposes one (ADR 0238).
_Avoid_: Draft memory (a draft is a saved memory not yet published), suggested memory, auto-memory, lesson (as a stored thing)

**Published copy**:
The copy of a memory agents read, kept beside the one people and agents save. Every save publishes at once unless the
project's memory review is on (off by default); then a memory is a draft until a person holding `memories:publish`
publishes it in the web app, and has unpublished changes while the saved text differs (ADR 0294).
_Avoid_: Approved memory, live version

**Decisions check**:
A seeded ticket play, shown on done tickets, with one seeded auto play: a
ticket entering a done stage runs it on whoever moved the card, or the
ticket's developer when an automation moved it. It adds a decisions-log
entry, marks an older one superseded, or leaves the log alone. A check that
cannot start stays on the ticket as "Decisions check didn't run" with a way
to run it again. A workspace switches it on or off on the play's Auto plays
tab; it starts off.
_Avoid_: Closing summary, retrospective, done hook

**Play**:
A pre-configured Agent turn a user fires from a ticket page, a doc page, or
a project's Interview page, or that runs on a stack, with one button ("Fix with AI", "To tickets via
AI", "Run the interview"), or that starts by itself through an auto play.
Defined per workspace with a label (unique in the workspace, ignoring case,
since an automation names a play by it), a type (ticket, doc, interview, or stack),
a one-line description, base instructions, an enabled switch, an
excluded-projects list, inputs, the typed values a run asks for (ADR 0293), and
optionally the model its runs use, ahead of the project's (ADR 0609); a ticket
play also names the one stage it shows in. No default memories live on the
definition — the run dialog picks those per run, footer memories among
them. Runs on the clicking user's own paired harness and posts into the
target's thread, which for an interview is hidden plumbing and for a stack is the stack's own thread; a play never moves its ticket itself, the agent does, as
its footer memories say; with none, Fix with AI leaves its pull request open
and moves the ticket to the first review column. Every workspace,
new or existing, is seeded with the same eleven, "Fix with AI" (ticket,
progress stage, with two auto plays), "To tickets via AI" (doc), "Interview" (interview),
"Test with AI" (ticket, testing stage, with its auto play), "Draft interview" (interview),
"Clarify via AI" (doc), "Update doc via AI" (doc), "Audit via AI" (interview), "Decisions check"
(ticket, done stage, with its auto play), "Review with AI" (ticket, review stage, with its auto
play), and "Investigate a crash" (stack,
with its auto play), as ordinary plays
a member
may edit or delete; each keeps a built-in key through renames, and a new
workspace's start from the instance template of their instructions. Seen with `plays:read`, fired with `plays:run`,
managed with `plays:write` and `plays:delete`. Each play may carry Permission
overwrites for a role or a person, its own See (`plays:read`) among them: a
play someone can't see is gone from their lists and menus, and its link is not
found, while its runs stay readable to whoever started them.
_Avoid_: Agent action, button, automation (that is event-driven code)

**Auto play**:
A play starting by itself when a moment matches, set up under Starts by itself
on the play's page on the Agent page; a play can have several. Each names one moment (a ticket
becomes unblocked, enters a stage, is created, gets a developer or tester,
fails a test, has a linked pull request whose checks fail or that a person's review asks to change; a doc is created, or changed once edits have settled and not
by an agent; a stack's service crashes, or recovers), conditions on the
ticket's, doc's or stack's existing fields in all/any groups (a stack's are
its project, the stack and the service by name), a priority, limits, and whom
it runs on: the developer, the tester, whoever caused the moment (a doc has
no developer, so it offers only that), or a person, which every
play type offers and a stack play offers alone (see **Run as a person**), and memories each run reads beside the always-included ones,
only those in its target's project. The play's show-when stage does not apply; a
"Stage is" condition does that. A match waits in that person's queue, highest
priority then oldest first, until a ready computer of theirs has room
(Runs at once), and is checked again before it starts; a waiting run names
each of their computers and why it could not take the run. An auto play may carry a
**computer rule** (labels a computer must have one of, labels it must not have, and, for a person, the computers
to use), and a computer the rule leaves out is passed over under its own reason; a pressed run ignores it. A
computer's Runs at once limits how much runs, and the workspace's **Limits on automatic runs** once set. Managed with
`autoplays:read`, `autoplays:write`, `autoplays:delete`; the person it runs
on needs to see the play and hold `plays:run`. An automation starts one in code with `runPlay`. A ticket play's auto
play may instead wait for a **Schedule** and work through every ticket it takes as a **Sweep**, and any auto play may run
**One at a time**. Every workspace is seeded with the flow's three, switched off: Fix with AI on a ticket entering
progress, and on a backlog ticket becoming unblocked, one at a time, both on the developer; Test with AI on a ticket
entering testing with no tester, on whoever moved it (ADR 0195).
_Avoid_: Rule, trigger, workflow, automation (that is event-driven code)

**Assigned play**:
A ticket play a person assigned to a ticket from a card's or the Developer's picker, or `play_run` `queue`: its run
waits in that person's own queue (moment `ticket.assigned`) and starts on their computers when the queue lets it. It is
the queued run itself, never a field, and one ticket takes one at a time; cancelling the run unassigns it (ADR 0281).
_Avoid_: Agent assignee, bot user

**Schedule**:
An auto play's moment that fires on a cron expression read in a timezone, at most once an hour, such as every day at
23:00 in London, with an optional stop time and a cap on tickets per firing (ADR 0179). Offered on ticket plays only.
_Avoid_: Cron job, timer, nightly automation

**Sweep**:
One firing of a schedule: every ticket the play takes and the auto play's conditions hold for, highest priority then
board order, queued up to the cap. A ticket already running or queued is skipped, other auto plays leave a ticket alone
while the sweep's run works on it, and nothing starts after the stop time. A run that meets a decision it cannot make
hands the ticket back with a question. Once nothing of it waits or works, the people its runs went out as get one
notification opening its digest: each ticket and how it went, and the bugs found in it. It publishes
`auto_play.sweep_started` and `auto_play.sweep_finished` for automations that set up and tear down what it needs.
_Avoid_: Batch, night run, digest (that is what it sends)

**Limits on automatic runs**:
A workspace's two caps on the runs its auto plays, sweeps and automations start, counted in runs started and never in
money, both off until someone with `workspaces:write` sets them (ADR 0242): a monthly cap (UTC calendar month; whoever set
it hears at 80 percent and at the cap) and the **loop breaker**, which stops one play on one ticket, doc or stack after
N automatic runs there in 24 hours or the same failure twice, and stays tripped until the ticket's developer or an
`autoplays:write` holder resets it. A run a limit stops didn't run, with the limit and how to lift it; a pressed run is
never capped, and is told when its play's breaker is tripped.
_Avoid_: Budget, spend, cost, quota

**One at a time**:
An auto play setting that lets one of its runs go at a time, or, with a named resource such as `windows-vm`, one at a
time across every auto play that names it, for runs that share one machine. A held run waits as "one at a time"; a run
stopped on a question lets go.
_Avoid_: Lock, mutex, concurrency limit (that is the computer's Runs at once)

**Run as a person**:
An auto play's choice to run as one picked person, on their computers in their order (ADR 0197), offered on every
play type and the only one a stack play has, since a stack has no developer, tester or causer. A new one runs as its
creator; **Run as me** makes whoever saves it the person, and moves its still queued runs onto them. The trail is
theirs, the run waits in their queue, and their order, narrowed by the play's needs, decides the computer; a shared
computer takes it only once they added it to their order. They are checked again when the moment matches and at the
front of the queue. One with no person yet stays off until someone picks. Replaced naming computers on the auto play
(Run on a chosen computer) in ADR 0197.
_Avoid_: Run on a chosen computer, shared computer run, service account

**Investigate a crash**:
A seeded stack play with two seeded auto plays, on a service crashing and on a
deploy failing, each off until someone picks the person it runs as; a failed
deploy's **Diagnose** runs it by hand. It is handed the stack's state and the
failed deploy's log or the crashed service's output, fenced as output to
analyse, finds the cause against the project's repository, and writes the
findings on a ticket, writing nothing else; new workspaces seed it on the
Tickets and docs toolset, and an upgrade never changes an existing copy's
(ADR 0239). It never deploys, restarts or edits the stack, and opens a fix
pull request only if its instructions are edited to say so.
_Avoid_: Auto-fix, self-healing, incident response

**Review with AI**:
A seeded ticket play, in the review stage, with one seeded auto play off until
switched on: a ticket entering review with a linked pull request. Its run is
told each open linked pull request pinned to its head commit, reads it without
changing anything, and posts one advisory comment per head through Nexul's
own git connection; the comment is refused once the head moved or was already
reviewed. Never a required check or an approval (ADR 0220).
_Avoid_: Code review (that is the provider's review state), approve, gate

**Rule for agents**:
What a workspace, or one project of it, refuses the runs Nexul starts: a
command by its first words, or a path. Checked on the run's computer before
each tool call, from a copy that arrives with the run and leaves with it; a
person's own T3 Code sessions are never checked. It stops mistakes, not an
attacker (ADR 0510).
_Avoid_: Policy, sandbox, guardrail, permission

**Toolset**:
The Nexul MCP tools a play's runs get: full (every tool, the default), read
only, or tickets and docs. A narrowed run reaches Nexul on a token of its own
that lists and runs only those tools and ends with the run (ADR 0228).
_Avoid_: Tool profile, scope

**Outside MCP server**:
Another tool's MCP server that a workspace's plays may use through Nexul, which keeps its key or a person's sign-in there
and passes each call on (ADR 0530, ADR 0531). A person adds it, reads its tools and ticks it on a play; only that play's runs reach it.
_Avoid_: Connector (a connector is the instance's), integration, plugin

**Pipeline**:
A workspace's named, ordered list of ticket plays and gates (ADR 0391). A person starts one on a ticket; its plays run one
after the other as that person, on their own computers, and it keeps the steps it started with. A ticket has one open at a
time.
_Avoid_: Workflow, flow (the built-in auto plays' chain through stages), CI pipeline

**Gate**:
A step of a pipeline that waits until a person approves the work or sends it back to an earlier play with a note. It may name
the one role whose holders decide it.
_Avoid_: Approval (a token's call waiting on its owner), check, stage

**Attempts**:
Two or three runs of one play at one ticket from a single press, one after another, each on its own branch and pull
request; the person who pressed keeps one, and the others' runs are archived (ADR 0402).
_Avoid_: Retries, parallel runs, candidates

**Trail**:
What one press of a play leaves behind: who started it, on which ticket,
doc, or project interview, with which memories and instructions, every step the Agent took,
the memories it read by itself beside those it was told to read, and how it
ended. A step is structured (tool call, tool result, question, or assistant
text, with the tool name, an argument preview, the raw detail, and its time),
never a bare line, so the trail reads as a transcript. The
transcript is the Agent's turn as a conversation: the starter's "Started
<play>" message, one fold per turn (the live step while it runs, then
"Worked for" and what it did) holding what the Agent said between actions,
neighbouring file reads, edits and commands each under one count with
their names, a command without its leading `cd` into the run's own
directory, and any other tool by its name, the question card and the answer
where they happened, a message the starter typed in T3 Code itself as their
own bubble marked "via T3" (ADR 0126), the final reply as prose, and the lines
about the run itself (a stop, a reconnect) as muted lines.
Persisted, never ephemeral; the "Trail" section on a
ticket, doc, or Interview page lists them, and the target's thread shows the same turn
groups above the Agent's reply, question, or closing line, so the run reads
the same way in the conversation it landed in. States: `starting` at the press, `running` once
the harness accepts, `waiting` while the Agent's question to the starter is
unanswered (the ticket stays put, the silence clock pauses, answering runs
on again in the same trail and session), then one of `done`, `failed`, or
`interrupted`. Stop (the starter or a `plays:write` holder) interrupts it,
from `waiting` too; fifteen minutes of harness silence fails it and stops its turn in T3 Code. A dropped
harness connection is redialed and the turn resumed where it left off; it
fails once that keeps missing. Whenever the thread of an ended run gets new
activity in T3 Code (the run carried on, or the starter continued it there)
while its owner has Nexul open, the trail reopens and catches up
(ADR 0127). An ended trail can be continued: a message sent to its own
harness thread as its next turn, without the play's instructions again, or
the play started again as a new run when that thread is gone (ADR 0128). After a server
restart every `running` trail follows its harness thread again and ends with
the harness's own outcome (ADR 0119); a `starting` one, which no thread
accepted yet, ends `interrupted`, and a `waiting` one stays for its answer.
Also records the computer, T3 project, start-in, provider, and model the run
used, whether the starter picked them in the run dialog or they came from the
starter's own project link and Your computers (ADR 0058, ADR 0165), and the
computers it passed over and why; its answers and continues go there,
whatever the link says later.
_Avoid_: Run history, log, execution

**Doc thread**:
A doc's one conversation, the counterpart of a ticket thread: a real
conversation people reply in, and where a doc play's run lands. Gated by
`docs:thread`, so a reader of the doc need not see the work behind it.

**Clarification**:
A doc's rounds of questions and answers, filling the gaps in what someone
wrote. Each press of "Clarify via AI" is one round: the agent reads the
doc and the earlier rounds and asks a batch of questions, which anyone who
can edit the doc answers, skips, or adds their own question to, whenever
they like. The body keeps its author's words until a round finds no gaps
left and writes the answers into it, or "Update doc via AI" writes them in
without asking more. Whoever runs plays closes it, and
another round reopens it. The people answering see only the questions,
never the agent behind them.
_Avoid_: Wayfinder, questionnaire, review, interview (that is a project's rules for agents)

**Version**:
A doc's title and text as they stood when it was saved, with the time, who it
credits, and the automation or agent it came through when it was not the
browser. A save that changes nothing writes none. A doc keeps its last 10
unnamed versions; a named version, given a name when it was made, is kept for
good. Restoring one writes its text again as a new version on top, so nothing
in the list is ever rewritten.
_Avoid_: Revision, snapshot, commit

**History**:
The dialog on a doc's menu that shows its versions: the text as it read, the
list of versions newest first on the right, each compared word by word with
the one before it (added words green, removed words struck through, a bar in
the margin of each changed run of paragraphs, stepped through with `[` and
`]`), and Restore, which names the version's time. Anyone who
can read the doc sees it; restoring needs edit permission, and a locked doc
refuses it. The list is read when the dialog opens and does not update live.
_Avoid_: Changelog, activity, audit log (that records who called which route)

**Sitting**:
One stretch of live editing in a doc, which writes one version, not one per
keystroke: when the text has had no edits for 5 minutes, or when its last
editor leaves, the version is credited to everyone who edited. Saves through
the API, MCP or a restore write their own version at once and close the open
sitting first, so none of it is lost.
_Avoid_: Session (a sign-in, or a connection to the editor), edit

**Note**:
What an agent leaves on a ticket instead of growing its body: one Agent
message in the ticket's thread together with the markdown file it carries,
which anyone who may edit the ticket opens and edits live, the way a doc is
edited. Message and file are one thing: deleting the message deletes the
file. A ticket's notes also list on its own Notes tab, newest first. The body
stays the ticket's spec and changes only when a person asks.
_Avoid_: Comment, addendum, memory (a memory is written for agents)

**Evidence**:
What a ticket shows a reviewer about its change: each linked pull request's
checks on its newest commit, the newest test result and the newest note, each
naming the commits it was recorded on. A test result or note recorded before a
pull request moved on is stale. A ticket is proven when every pull request's
checks pass and its newest test passed and note were recorded on the current
commits. Every test result stays in its test history; a fail right after a pass
is a regression.
_Avoid_: Proof, verification (that is a test result's Verified by AI mark)

**Definition of done**:
A ticket type's list of closing steps, copied once into each new ticket of the
type as a **Definition of done** section of boxes to tick. The ticket's
Evidence counts the ticked lines in that section, and open lines keep it from
proven. The ticks are self-reported by anyone with ticket write and advisory;
who ticked shows only in the body's history, and removing the section drops
the condition.
_Avoid_: Checklist (any task list in a body), acceptance criteria (what the
change must do, not the steps to close it)

**Lane**:
Where one of a person's open tickets stands for them, read from its runs,
pull requests, checks, reviews and column every time it is shown, never
stored: Needs you, Working, In review or Ready to merge. A person's tickets
are those whose next move is theirs and those carrying a run they started.
_Avoid_: Queue, status (a status is a board column)

**Scheduled message**:
A message its author wrote to post in a conversation later, once or daily,
weekly or monthly, as them. Only its author sees, edits, posts early or
cancels it until it posts; at its time it posts only if they may still post
there, and is dropped otherwise.
_Avoid_: Reminder (that is a Meeting's notification to its invitees), draft
(that is the composer's unsent text)

**Attachment**:
A file uploaded onto exactly one doc, ticket, conversation, or memory, and
embedded in a body or message by its `/api/attachments/<id>` link: a raster
image renders inline, any other file is a download link. The owner's list of
attachments previews images, SVG, PDF, audio and CSV in place. Reading one takes
read on its owner, uploading one takes change; people and agents (through
`attachment_create` and `attachment_get`) share the same 10 MiB cap.
_Avoid_: Upload, asset, blob

**HTML page**:
A code block in the `html-page` language whose source runs as a page in the
body, under its code while the body is edited and in place of it when read:
charts, mockups, a styled summary. It runs sandboxed on an opaque origin, so it
never reaches the reader's session or the body around it; it may load from the
internet. It reads the app's theme as CSS variables, draws its fonts, and
fits its frame to its height (ADR 0180).
_Avoid_: Embed (a bot message's card), widget, iframe

**Reaction**:
One person's emoji on a chat message, shown as a chip with the emoji and how
many reacted with it. Anyone who reads the conversation may react; reacting
again with the same emoji takes it back. A reaction is not an edit: it never
marks the message edited and publishes its own event.
_Avoid_: Like, vote, emoji reply

**Locked doc**:
A doc set read-only for everyone as a guard against accidental edits: its
title and body refuse every change, from people and agents alike, until it
is unlocked. Locking and unlocking take `docs:lock`, a permission of its own
apart from editing. Starting a doc play locks its doc, whatever the starter
holds, and the doc stays locked after the run ends, except the lock of a
Clarify or Update doc round, which comes off when its run ends. Archiving, cloning, and
deleting to the trash still work, and a clone starts unlocked.
_Avoid_: Frozen, protected, read-only doc

**Trash**:
Where a deleted doc waits for 30 days, whole, before it is deleted for good. It differs from archiving in who sees it
and what it hides: an archived doc stays readable and linked and only leaves the list and search, while a trashed doc
reads as gone everywhere, to everyone, and shows only in the trash, to whoever may delete it (`docs:delete`), who can
restore it or delete it for good, the last only from the web app, signed in as themselves. Restoring puts it back as
it was, in its folder, or in Main if that folder is gone.
The daily retention sweep deletes it for good after 30 days.
_Avoid_: Recycle bin, bin, soft delete, deleted items

**Watcher**:
A person who gets a doc's change notifications. A doc's creator becomes one by
creating it, and anyone who saves an edit to its title or body by saving it,
through the browser, MCP, or a play acting for them. Anyone who can open the
doc may start or stop watching it, for themselves only. Stopping sticks: their
own later edits do not make them a watcher again until they choose to watch.
An edit tells every watcher but its editor; a mention tells the person
mentioned whether or not they watch, and does not make them a watcher.
_Avoid_: Follower, subscriber

**Folder**:
A group of a project's docs: every doc lives in exactly one folder of its
project, and a folder sits at the top or inside another folder of it, up to ten
deep. Each project has a default folder, Main, where a new doc lands unless it
was started in another folder; it can be renamed and hold folders but is never
moved or deleted. Deleting any other folder deletes the folders inside it and
moves all their docs to its parent, or to Main for a top-level folder, never
deleting one. A doc copied into another project lands in that project's
default folder. Made, renamed, moved, and deleted, and docs moved between them,
with `docs:write`; a reader sees only the folders holding a doc they can open
and the folders those sit inside. Its Permission overwrites reach every doc and
folder inside it, between the project's and the doc's own, the nearest folder's
winning, so moving a doc or a folder changes which reach it; they are written
with `permissions:write` on the folder and deleted with it.
_Avoid_: Category (that groups tickets on the board), section (a heading
inside a doc), collection (the retired workspace-wide doc grouping)

**Channel**:
A workspace conversation: a text channel, named with a leading `#`, or a voice
channel. Every member reads a public channel unless a Permission overwrite on
it denies a role they hold or them; a Private channel only its members read.
Posting in one takes `channels:post` from a role, which its Permission
overwrites may deny or allow a role or a person; a reader who may not post
still reads it. Its overwrites are written with `channels:write`. Created and
renamed with `channels:write`, deleted together with every message in it with
`channels:delete`. Each workspace has one `#general`, made with the workspace,
which can be renamed but never deleted.
_Avoid_: Room, group, group chat

**Voice channel**:
Chat's fifth conversation kind — a Discord-style voice room with screen
share and camera, backed by your own LiveKit server. Carries its own text
chat like any channel.

**Direct message** (DM):
A conversation between named people, read by them alone. It starts in a
workspace, between members of it, and shows in that workspace and in every
other one all its people belong to. Starting one takes `chat:write`, except
with only the workspace's Owners, which takes membership alone. Never renamed
or deleted.
_Avoid_: Private message, PM

**Bot**:
A named poster inside one conversation that outside systems drive through
a webhook URL: the URL is the credential and the binding, the payload is
Discord's webhook JSON, and the bot is the message's author with its own
name and avatar. Not a login, not an Integration, and never the Agent.
Gated by `botwebhook:read`, `botwebhook:write`, `botwebhook:delete`;
posting through the URL needs no permission of the sender, and in a channel
posts only while the bot's creator may post there.
_Avoid_: Integration (a separate service with a scoped token), Agent, app

**External author**:
Someone outside Nexul whose words reach a thread, such as a commenter on a
synced GitHub issue. Their message keeps the name and picture it arrived with
and says where it came from (via github); they are not a member, mention
nobody, and only their own host edits or deletes what they wrote.
_Avoid_: Guest, bot (a bot posts through its URL)

**Occupancy**:
Who's currently in a voice channel, shown live in the channel list without
joining.

**Lobby listener**:
The hidden, receive-nothing participant a browser connects to a voice
channel's room while its lobby row shows who is in the call, to ring whoever
is speaking. It joins as `listen:<user id>`, publishes nothing, is never
Occupancy, and disconnects when the lobby goes away or you join (ADR 0175).
_Avoid_: Spectator, observer, bot

**Topology**:
The map of your infrastructure, drawn as a canvas. The canvas JSON *is* the
infra model — not a picture of it. Each workspace has its own: its projects'
services, the gateways routing to them, and what its people drew.
_Avoid_: Diagram, graph, architecture view

**Base service**:
A deploy service definition that owns branch deploy rules. The thing being
deployed; a branch deployment is always a clone *of* a base service, never a
base service itself.

**Branch deploy rule**:
A base service's mapping from a branch pattern (`main`, or a single trailing
wildcard like `feature/*`) to a docker network, optional hostname template,
derived-service name suffix, and optional overrides of the base's settings
for that branch. Evaluated on every push; there is no
separate "environment" concept — `dev` → QA and `main` → prod are just rules.

**Branch deployment**:
The running instance a branch deploy rule maintains for one branch: either
the base service redeployed in place (an exact rule with no name suffix), or
a derived clone service record.

**Preview deployment**:
A branch deployment spawned by a *wildcard* branch deploy rule — one clone
per matching branch, torn down when the branch is deleted.

**Test target**:
Where a tester checks a ticket in a testing-stage column: the preview
deployment of a branch linked to it, else a shared test environment other
work also lands on. Never production, meaning the default branch's own
deployment or a branch deployment on its network with nothing overridden.
_Avoid_: Test URL, staging

**Nexul access**:
What a stack's own token may do in the stack's project, switched on for that stack by a person and never more than that
person may do. Each deploy brings a new token in `NEXUL_STACK_TOKEN`; the one before it ends once the deploy is healthy.
_Avoid_: Stack identity, service account, deploy token

**Stack**:
One repository's worth of deployable containers: a compose file, or a
Dockerfile as a stack of one, or neither, built by Railpack (ADR 0540). The stack is what gets deployed, rolled back,
and torn down; the services inside it are observed, not deployed on their
own. Its Permission overwrites set the stacks and deploys actions between its
project's and the stack, reach its deploys and branch deployments, and are
written with `stacks:write` on it and deleted with it; one denying
`stacks:read` hides it, deploys included. Decided 2026-09-08 for the project
wizard.
_Avoid_: Compose project, resource, application

**Instance stack**:
A stack that belongs to the instance rather than to a project: the backing
stack of a gateway, the tunnel or reverse proxy first run deploys among
them. It never builds from a repository, shows on Topology and in
Settings → DNS, and is checked like the topology: holding the stack
action in any of the caller's workspaces is enough.
_Avoid_: System stack, infrastructure project

**Stack slug**:
The DNS- and Docker-safe token derived once from a stack's name at creation,
unique per machine. It is the compose project name, a run stack's container
name, and the checkout directory under the stack root. Never generated or
suffixed: a duplicate is rejected, because every routing mechanism addresses
the container by this name.

**Stack environment**:
The variables a stack's next deploy starts its containers with, a name and a value each, and the overrides on
its branch deploy rules. Saving one redeploys nothing; Deploy now ships it. Every value is treated as secret:
whoever holds `stacks:write` on the stack is sent them, and anyone else gets the names with empty values and
`env_masked` set. An event and an MCP result never carry a value. The database holds them sealed, so a copied
file or a backup carries none.
_Avoid_: Secrets (no value is marked, all are held back), config, settings

**Backup**:
A checked copy of the instance database in the one S3-compatible bucket an Owner named, taken nightly or by Backup
now (ADR 0229). It is a plain SQLite file named `nexul-<instance>-<version>-<time>.db`; a copy the bucket held before
the instance saw it, that another instance wrote, or that dates from before a restore, is _found_: listed and
restorable, never deleted by retention. A
**snapshot** is the local copy in `data/backups/` taken before a migration; the database a restore replaced sits
beside them as `before-restore-<time>.db` and is not one.

**Database backup**:
A dump of the database in a stack made from the PostgreSQL or MariaDB template, made nightly or by Back up now by the
database's own tool in its container (ADR 0505). It is a file on the stack's machine, and an object in the instance's
backup bucket when there is one. A **restore** of it swaps databases on that machine and touches nothing of the instance's.
_Avoid_: Dump, export, archive

**Restore**:
Replacing the whole instance database with a backup: checked and staged first, swapped in at the next start, and the
replaced database kept beside the snapshots. It needs the backup's name typed back and `instance:restore`. Not the way back
from an archive, which is an _unarchive_.
_Avoid_: Rollback, import, recover

**Secret reference**:
A value that names, in full, where a secret lives in an external secrets manager, such as 1Password,
instead of holding the secret. It is kept as closely as a secret value is. Nexul stores the reference; the side that uses the secret (a runner, an automations
host, or the server) fetches the secret with its own credential at the moment it needs it.
_Avoid_: Secret link, vault path, external secret (that is the feature, not the value)

**Secret check**:
A runner's or automations host's regular re-reading of the secret references it has used, to notice a
value that changed in the secrets manager since the last deploy or connection. It reports which
variables changed, never their values or references. A stack then shows that it needs a redeploy, and
an automation is restarted.
_Avoid_: Rotation (that is what the manager's owner does), sync, refresh

**Token rejected notice**:
The one inbox notification sent when a secrets manager refuses the token a runner, an automations host or the
server holds. It goes to the people who hold Manage on the runner's or host's machine, or to the instance
Owner for the server, once each time the state changes into token rejected, and names the command that sets a
new token, never a token. A reconnect that is still rejected sends none; a recovery followed by a new
rejection sends another.
_Avoid_: Alert, warning

**Observation report**:
The list of containers a runner sends back with a terminal deploy result,
one entry per container the stack started: name, image, status, networks with
addresses, ports (published ones with their host port, the rest as reachable
on the container's networks only), and whether it has a healthcheck. The only source of a service's observed facts;
the compose file remains the only source of its declared ones.
_Avoid_: Status report, inspect result

**Retry**:
Starting a failed deploy again as a new deploy of the same commit it built,
with the stack's settings as they are now, so fixing a missing environment
variable ships on the same code even when the branch has moved on. A deploy
records its ref (what it was asked to build) and its commit (what the runner
checked out, reported with the terminal result); a deploy that failed before
the checkout retries its ref, and one that recorded neither cannot be retried.
The failed deploy stays in the history and `deploy.retried` names the new one.
_Avoid_: Redeploy (that pulls an image again), re-run

**Swap**:
How a deploy replaces a service a hostname routes to: a second container starts
beside the running one, takes its name once its healthcheck passes, and the old
one stops, so the gateway never loses it. A service that cannot run twice, or
has no healthcheck, restarts in place instead (ADR 0206).
_Avoid_: Blue-green, rolling update (one container per service, swapped once)

**Tests repository**:
A second repository a project may attach to hold its tests. Never deployed:
no stack builds from it, so a project still has one repository that ships.
Its presence, or the answer that tests live in the deployed repository, is
what the interview starts from on testing.
_Avoid_: E2E repo, QA repo, test project

**Service** (deploy):
One running container Nexul keeps a record of: name, image, networks,
address, status. A stack deploy creates or updates one service per
container it started; an import adopts one per container found running.
_Avoid_: Container (the Docker thing a service is a record of)

**Outage**:
One stretch of a service being down: its container died with a non-zero exit code or was OOM-killed, until it has
stayed running for 60 seconds, or, for a job (restart policy `on-failure`), until it has exited 0. A container that
keeps crashing and restarting is one outage whose restart count grows. Opening one publishes `service.container_stopped`
and closing one `service.container_recovered`; neither carries output lines, because event payloads are stored. Nothing is opened while a deploy of the
stack runs, for a container that exits 0, or from a personal runner.
_Avoid_: Incident, downtime, crash (one exit is not an outage)

**Degraded episode**:
One stretch of a container that runs while its own Docker healthcheck fails: it opens once Docker has called it unhealthy for two
minutes, outside a deploy, and ends when it has been healthy for a minute, or is stopped, crashes or is replaced. Opening one
publishes `service.degraded_started` and closing one `service.degraded_ended`. It tells the stack's watchers and nobody else: no
page, no ticket.
_Avoid_: Outage (its container still runs), incident

**Error-rate episode**:
One stretch of a stack answering too many requests with 5xx: it opens when the stack's error-rate rule trips (the share of
5xx above its limit over the last few minutes, with at least its floor of requests) and ends once every minute of such a
window has stayed at or under the limit. Defaults: 5% for 5 minutes with 20 requests, off until switched on, one rule per
stack. A window with a minute nobody could count neither opens nor ends one. It keeps the worst window it saw, publishes
`stack.error_rate_crossed` and `stack.error_rate_recovered`, tells the stack's watchers, opens a crash ticket when that switch
is on, and starts stack plays waiting for `stack.error_rate_crossed`. Switching the rule off ends an open one with no
recovered event. At most one is open per stack.
_Avoid_: Incident, alert, outage (that is a service being down)

**Request counts**:
How many requests a stack's hostnames served each minute, and how many answered 5xx, kept for a day and never as
requests. A reverse proxy gateway's Traefik counts them per route and the machine's runner reads them; for a Cloudflare
tunnel gateway the server asks Cloudflare's analytics. Only a stack whose error-rate rule is on is counted. A minute nobody could
count is stored as missing, which is not zero.
_Avoid_: Traffic, metrics, access log

**Crash ticket**:
The ticket a stack opens in its project when a service's outage starts, if the stack's "Open a ticket when a service
crashes" switch is on (off by default; only a stack with a project has it). It takes the project's default ticket type
and first stage, has no tester and the developer its stack's ownership names, if any, and is created by the instance. A service has one while that ticket is
open: a repeat crash or a recovery adds a comment to its thread and never closes it, and once the ticket reaches a done
stage the next crash opens a new one. A stack's error-rate episode has its own ticket the same way, titled by the 5xx share.
_Avoid_: Incident ticket, alert ticket

**Ownership**:
Who a stack's new crash, error-rate, check and error tracking tickets go to as developer: the last matching rule for the
crashed service or the error's path, then the repository's CODEOWNERS mapped through members' linked GitHub accounts,
then the stack's owner (ADR 0276). An owner is a member, or a role whose holders take a week each (ADR 0355). It picks who is asked first and grants nothing.
_Avoid_: Assignment rule, on-call, code owner (for the person)

**On-call rotation**:
The workspace role a project names to answer for its stacks being down; its holders take a week each, in the turns a role
that owns a stack uses (ADR 0390). A project has none until a person sets it.
_Avoid_: Schedule, shift plan, escalation policy

**Page**:
A notice to the person on call that a stack has services down, sent again every 5 minutes until someone acknowledges the
outage, the services are back, or an hour has passed.
_Avoid_: Alert (which goes to whoever watches the stack), alarm

**Runbook**:
A doc of a stack's project that holds the team's steps for that stack, linked from the stack's Settings → Alerts (at most
five). It is still the doc: its editor, versions and access rules are the doc's, and a reader who can't open the doc
sees no trace of it on the stack. The stack's Overview and `stack_get` list the ones the reader may open, a new crash
ticket names the ones all its readers may open, and an agent reads them first. A step in it is text: whoever runs it
runs it through that action's own path (ADR 0230).
_Avoid_: Playbook, procedure, ops doc

**Crash notice**:
A post a stack makes in the channel it names under Alerts when a service's outage starts, when it ends, and when an
error-rate episode opens and ends: one per outage, however often the container restarts, with a link to the crash
ticket when that switch is on. It posts as a bot of that channel the stack names, or as a system message; naming the
channel needs the right to post in it. A deleted channel or bot, or a bot whose creator may no longer post there,
drops the notice, and whoever may change the stack is told once.
_Avoid_: Alert, incident message, crash message

**Crash intake**:
The default automation, shipped switched off, that turns crash reports a bot posts in its configured channel
(crash-report/1: a `Crash fingerprint: <hash>` line and one embed) into bug tickets. A crash is the project's newest
ticket whose body carries its fingerprint line: none files a bug of unknown origin, an open one or one done without a
merged pull request gets a running "Seen again" note, and a done one whose every merged fix is in the report's build
gets a new high-priority bug found in it at the top of its column. A build missing a fix, or one GitHub can't place,
updates a note and files nothing (ADR 0168).
_Avoid_: Crash ticket (a stack's own), crash reporter (the app that sends the report)

**Error group**:
The events of one fingerprint on one stack, sent by an app's Sentry SDK to the stack's DSN: an exception's type and top
in-app frame, or a message with its numbers and ids masked. It keeps a count, first and last seen and its newest event's
kept fields, opens one ticket when it starts, and is open, resolved or archived; none of the three stops it counting.
A resolved one seen again under a deploy that went live after the resolve regresses: it reopens with its ticket, naming
that deploy's commit as the suspect, once per deploy (ADR 0237). Unseen for 30 days it is deleted (ADR 0226).
_Avoid_: Issue (a Sentry issue is our group; an issue here is a GitHub issue), error ticket

**DSN**:
A stack's error-tracking address, `<scheme>://<key>@<instance>/<number>`, which a stock Sentry SDK takes. Turning
tracking off ends it, and turning it on again issues a new number and key (ADR 0226).
_Avoid_: Error token, Sentry key

**Import**:
One run that brings another tool's records into a project: it scans first, counting what would come in and how people
and statuses map, waits up to 24 hours for the workspace's Owner to confirm, then writes, with live progress, and ends
completed, failed or cancelled. A workspace has one open import at a time; its credential is deleted when it ends, and a
later import of the same source skips everything an earlier one brought in. `import_run` carries every source
(ADR 0201).
_Avoid_: Migration, sync (an import runs once; sync keeps going)

**Import source**:
The tool an import reads: GitHub issues, a Linear team, a Trello board, an Asana project and Notion pages. It only
reads and describes what it finds; the import maps people by GitHub login or email, or for a source with neither by
username and then name, statuses onto columns by name or kind, the source's projects onto categories and its blocking
relations onto blocked-by links, and copies files from the source's own hosts (ADR 0203).
_Avoid_: Connector (a connector is a credential Nexul keeps), adapter

**Imported ticket**:
A ticket an import filed: its reporter is `import` with the source's name, and its comments are external messages. It
notifies nobody and starts no auto play when it arrives; after that it is an ordinary ticket.
_Avoid_: Synced ticket

**Imported doc**:
A doc an import wrote, in a folder named after the root page it came from. Its links to other imported pages are doc
mentions, and its source's files are attachments. An import that fails or is cancelled archives the docs it wrote but
never filled, and a later import writes them again.
_Avoid_: Synced doc, Notion page (once it is in, it is a doc)

**External message**:
A message written in another tool and copied into a thread by an import, shown under its author's name there and the
tool it came from. It is nobody's to edit and mentions nobody.
_Avoid_: Bot message (a bot posts live through its URL)

**Notification destination**:
A place outside Nexul a workspace's chosen events post to: a Slack or Discord incoming webhook URL, or a signed
webhook, at a public address only. It names the events it gets (deploy failed, service down, error-rate trip, play
waiting on an answer) and at most one project, and posts a short line and a link back, never logs, ticket titles or
secrets. It sends only what its owner, whoever last set its URL, events or project, can read. Its own queue sends in
order and tries each send five times; three sends given up in a row switch it off and tell its owner (ADR 0227).
_Avoid_: Notification channel (a Channel is a conversation), alert, integration

**Watching a stack**:
Getting a notification when one of its services goes down and another when it
is back. Everyone who can read a stack in a project watches it by default; the
reverse of a doc's Watcher, which is opt-in. Turning Watching off is an opt-out
kept per person and per stack, so a member who joins later starts watching, and
turning it back on removes the opt-out. Losing the right to read the stack ends
the notices, whatever the setting. A stack outside every project has no one to
tell.
_Avoid_: Subscribing, following

**Container logs**:
What a service's container prints on stdout and stderr, each line with its
timestamp and stream, read live from Docker through the machine's runner and
never stored in Nexul: a snapshot of the last lines, or a live tail that
follows new ones. The stack's own env values are masked before a line leaves
the server. Gated by `stacks:logs`. A paired computer with Docker offers the
same for its own containers through its personal runner, to its owner unmasked
and to a person its share gives Read logs with the container's own env values
masked; those containers are not services.
_Avoid_: Deploy log (the build and start output Nexul stores per deploy),
service logs (Nexul's own: Instance logs)

**Instance logs**:
Nexul's own log lines, kept in the instance's log store (OpenObserve): the
server's, the browser's errors and warnings, and those of the runners that
serve a machine and of automations hosts, which they send over their own
connection and the server stamps with where each line came from. A personal
runner's never ship. Read through Nexul, never through the log
store's own login: newest first, filtered by source, level, time range, trace,
name or text, with secret-named attributes dropped and tokens redacted. Gated
by `logs:read`, held by the instance Owner by right and handed out like any
instance area. Never a container's output (Container logs) and never stored
in Nexul's database.
_Avoid_: Service logs, server logs (only one of its sources), audit log
(that records changes)

**Image scan**:
A look at the images a stack runs against the public list of known vulnerabilities, made on the stack's own machine once a day
and after its deploys while the instance has scans on. It never stops a deploy.
_Avoid_: Security audit, SBOM

**Finding**:
One known vulnerability of one package in one image of a stack, the same one across scans and deploys. A person may accept it
with a reason, which takes it off the list until someone takes that back.
_Avoid_: Alert, issue (that is a git host's)

**Stack root**:
The directory on a machine under which every stack's persistent checkout
lives, at `stacks/<slug>/repo` beneath it. Set by the runner that creates the
machine when it enrolls, then configurable per machine; a stack's location is
fixed once it has deployed.

**Unmanaged stack**:
A stack adopted from what was already running on a machine (a manual
`docker run`, a stack some other tool deployed) with no repository attached. Its
containers can be seen, wired, and exposed, but it cannot be deployed until
a repository is attached, which makes it managed. Deleting it leaves its
containers running: Nexul did not start them (ADR 0158).

**Instance upgrade**:
Moving every Nexul service on the instance's server to the newest release of
its channel, or to a chosen one, with `nexul upgrade`: on the host, or from
the UI and the `instance_upgrade` MCP tool, which ask the `instance` runner to
start it detached from its own service. The server records a UI or MCP
upgrade and resolves the record when it boots on the target version.
_Avoid_: Update (that word is the runner's own binary swap), deploy

**Install directory**:
Where `nexul install` keeps an instance's data: `/data/nexul` on a Linux
server and `~/nexul` on a Mac or Windows PC, holding the generated `.env`,
`data/`, `logs/` and `stacks/`. The binaries and service definitions live
outside it. Uninstall keeps it unless purged, and installing into it again
brings the same instance back.
_Avoid_: Checkout (there is no git checkout of Nexul on a server)

**Machine**:
A server runners and automations hosts run on. Runners belong to a machine;
a service targets a machine and any of its runners may take the job, so the
number of runners per machine is the scaling knob. Replaces "target is the runner" from
2026-09-07 once built. Deleting one takes Delete on it and is refused while a stack or
gateway targets it or one of its runners is connected, naming each (ADR 0153); a free
machine goes with its offline runners and its rules.
_Avoid_: Host, node, server (in the UI)

**Machine metrics**:
A machine's root disk and memory, read by its runners once a minute and kept one reading per machine per minute for 7
days, pruned as readings arrive (ADR 0221). A person's computer sends none.
_Avoid_: Host metrics, telemetry

**Check**:
A stack's watch from outside it (ADR 0240): an uptime check probes one of the stack's own hostnames over HTTPS from the
server and reads its certificate's expiry, and a heartbeat waits on a ping from an outside job at its secret URL. Its
row keeps its state and newest 30 results. Three failures in a row open an episode and two passes close it (one missed
ping opens a heartbeat's, the next ping closes it); opening and closing publish `stack.check_failed` and
`stack.check_recovered`. Off until someone turns it on.
_Avoid_: Monitor, probe (the act, not the thing), uptime monitor

**Service stats**:
A stack service's CPU and memory, summed over its containers, from the machine sample its runner sends once a minute:
one row a minute kept two hours, and one per 15 minutes holding each measure's worst minute kept a week (ADR 0244).
A container no stack holds is not kept.
_Avoid_: Container metrics, resource usage

**Disk episode**:
One stretch of a machine's disk staying over its disk alert: ten minutes in a row over 85% open it, ten at or under end
it, and a window with a minute missing does neither. Off on every machine until someone with Manage turns it on. Opening
and ending publish `machine.threshold_crossed` and `machine.threshold_recovered` and tell whoever manages the machine;
switching the alert off ends an open one with no recovered event. At most one is open per machine.
_Avoid_: Disk incident, outage

**Machine rules**:
The rules a machine carries, each naming a role of any workspace or a person and
holding five permissions in Allow, Fallback or Deny: **See**, **Deploy to**,
**Manage**, **Delete** and **Run commands** (`machines:shell`, Command on a machine). Machines are opt-in, as projects are: See is held only
through a machine's rules, and a machine someone can't See is not found, and so is
every other action on it. On a machine they See, the other four come from the
union of their roles' bits across their workspaces, then the machine's rules for
those roles, of which Allow wins, then a rule naming them. The instance Owner
holds all five on every machine and is never denied; an Owner of another
workspace holds nothing here by right. The instance Owner and anyone holding
Manage on the machine write its rules, and nobody allows, or lifts a Deny on,
what they don't hold there. **Add machines** is not one of them: it is an
instance-area permission that lets a person bring in a new machine. A machine's
runners follow it: the machine list, the runner list, the queue and the live
frames of its runners leave out a machine someone can't See, and adding a runner
to a machine that exists, discovering what runs on it or removing a runner takes
Manage on it. A runner enrolled under a machine name nobody has makes the
machine, and its adder gets a rule with all five permissions in the same write;
the maker of an enrollment code is checked again when the code is used. An
automations host follows its machine the same way.
_Avoid_: Machine access

**Wizard**:
A guided multi-step flow that ends in something working, reached under
`/wizard/<context>/<step-owner>` (for example `/wizard/onboarding/owner`,
`/wizard/project/service`). Dialogs are not wizards.

**Welcome wizard**:
The wizard where a person sets up what is theirs to set up, such as their
GitHub link and their computer. The steps it shows are the ones ticked on any
Role they hold, in any workspace. It is one wizard per person, so a step done
once counts everywhere. A step counts as done when the thing it sets up exists,
not when someone clicked through it. Getting the phone app is the exception:
it stays done once a phone has connected. A step can be skipped, and the skip
lasts until the person is given that step again, either because a role they
hold gains it or because they are given a role that has it. It opens by
itself only at first sign-in. After that it stays at the top of the account
menu, which shows a dot while a step is neither done nor skipped.
_Avoid_: Onboarding, getting started, first-login wizard

**Template role**:
A Role kept as an Instance template. A new workspace starts with a copy of
each one beside its Owner role, including its one-line description and the
Welcome wizard steps it ticks.
The copy is never rewritten afterwards, so editing a template role changes
only workspaces created after the edit. Five ship with Nexul (Client, Junior
Developer, Senior Developer, DevOps and Administrator). They can be reset but
not deleted. The instance can add its own template roles and delete them.
Show locked actions is on in every shipped template role but Client.
_Avoid_: Default role, preset, starter role

**Locked action**:
An action shown dimmed with the reason it is refused, such as "Your role
can't deploy" or "Denied on stack api for bob", instead of being left out.
Only people holding a Role with **Show locked actions** on, a switch each
role carries that is off for a new role, see it; for everyone else an action
they can't take is not there. A thing they can't read
is not found either way.
_Avoid_: Disabled button, greyed out, read-only mode

**View as**:
A read-only look at Nexul as another member of one workspace, to check that
their roles give them neither too much nor too little. It takes the
permission **View Nexul as another member**, and the member must not be an
Owner and must hold nothing the viewer could not give. Everything shown is
what that member is shown in that workspace: their projects, their chat, their
answer to every action. Changes are off, their personal things (tokens,
sessions, computers, inbox) are not found, and a DM or private channel shows
only if the viewer could read it too. The record of who viewed as whom is the
audit row of the call that starts it.
_Avoid_: Impersonate, log in as, sudo, preview mode

**Automation**:
First-party event-driven code: when an event happens, a function runs. Code
that asks for it can also be **run by hand**, with the values it declares (ADR 0608).
Written in TS/JS against the SDK — **Default automations** ship with the
instance, **Custom automations** are owner-written. An automation belongs to
one workspace: it hears that workspace's events (and instance-level ones),
reads that workspace's secrets, and is switched and configured there; every
workspace has its own copy of each default. An automation connects out to the
instance and acts back through the API with its own scoped token; Nexul never
calls in to it.
_Avoid_: Rule, workflow (the v1 rule engine is gone)

**Automations host**:
A named service that runs the automations placed on it, each automation on
exactly one host. The one `nexul install` puts on the instance's own server is
named `instance` and is where new automations go; more can be installed on
other machines. A host follows its machine's rules (Machine rules): seeing it
takes See on the machine, adding or removing one takes Manage, and placing an
automation on it takes Deploy to there, beside `automations:write` in the
automation's workspace. A host on a machine Nexul doesn't know yet is the
instance Owner's alone. A host that holds a 1Password token runs one
workspace's automations only, since each of them can read its tokens.
_Avoid_: Automations container, runner (a runner builds and deploys)

**Enrollment code**:
A one-time code, valid for an hour, that lets one named runner or automations
host, or a personal runner bound to its person and computer, enroll with the
instance and receive its host credential. A personal runner's code enrolls
nothing else, and no other code enrolls a personal runner. It travels
inside the install command the instance renders and is useless once used.
Until then the person who made it, someone who manages its machine, or the
instance Owner can revoke it; a computer's code is revoked by its owner alone.
_Avoid_: Join token, registration token, runner secret

**Host credential**:
The credential one runner, personal runner or automations host authenticates
with, its own and no other host's, from enrollment until the host is removed. Removal
revokes it, and a host refused with a revoked credential uninstalls itself.
_Avoid_: Runner secret, shared secret, token (a token acts for a person, an
integration, or an automation)

**Connector**:
A third-party tool the instance holds a credential for and calls out to:
GitHub, Cloudflare, LiveKit. One credential per tool per instance, encrypted
at rest. Nexul acting as itself against someone else's API; an
Integration is the opposite direction.
_Avoid_: Integration (the other direction), OAuth app, provider

**Git host**:
A Gitea or Forgejo a workspace connected beside GitHub, with a bot account's
token. A repository there carries the host in its owner, as in
`acme@git.example.com`; one without an `@` is on GitHub. Only the workspace that
connected it reads through it.
_Avoid_: Connector (one per instance), provider, forge

**Installation**:
One account or organisation Nexul's GitHub App is installed on, granting all
of its repositories or a selection. A person sees the installations their own
GitHub link sees, never anyone else's. Attaching one of its repositories to a
project links the account to that project's workspace, by the account's
GitHub id, which survives a rename; that link is what lets background work
there (clones, webhooks, pull request reads) read the attached repositories as
the App once its private key is set, and detaching it is the way back. Nobody
links an installation by hand. One the App no longer lists is gone:
uninstalled, and its links grant nothing. Without a key, background work on
attached repositories reads as the GitHub connector's user.
_Avoid_: Install (that is the `nexul install` command), connection, grant

**Pending version**:
An automation code version that has been pushed or seeded but is not active.
Merging it activates it and respawns the worker. Shipped upgrades land here
too, so an upgrade never silently changes a default's behaviour.
_Avoid_: Draft, staged

**Self-read**:
An automation token reading its own automation record. Permitted regardless
of scopes while the automation is switched on; that is how the host loads its
state and active code.
Reading yourself is identity, not a grant.

**Integration**:
An external service that listens to signed events and calls the scoped API. A
separate service, never an in-process plugin. Third-party by positioning:
first-party event-driven code is an **Automation**.

**Bot**:
A named poster bound to one conversation and driven from outside through a
webhook URL that accepts Discord's execute-webhook JSON. The URL is the
credential; there is no login and no user behind it. A bot's messages carry
author kind `bot`. Not an **Integration**, which listens to signed events and
calls the scoped API, and not the **Agent**.
_Avoid_: Webhook (alone; integrations already send signed webhooks), app, integration

**Trust tier**:
How much an integration is vouched for — `verified` or `community`.

**Dial-in**:
An automation's outbound connection to the instance: it connects out,
announces the subscriptions its code declares, and receives events down that
connection. The opposite of the signed-webhook path integrations use.

**Stage**:
One of the five fixed, ordered buckets every status column declares:
`backlog`, `progress`, `review`, `testing`, `done`. Column names are the
owner's; stages are the product's, so rules read the stage and never the
name. Only `done` is terminal.
_Avoid_: Kind, phase, state

**Finished** (ticket):
A ticket with at least one linked PR, none still open, and at least one
merged. PRs closed unmerged are ignored. Publishes `ticket.finished`.
_Avoid_: Done (a status column's name), closed, completed

**Developer / Tester / Reporter**:
The three people on a ticket. The developer builds it and the tester checks
it, one person each and both optional. The reporter filed it, is set once,
and shows as Nexul on behalf of a person when an agent or automation filed
it.
_Avoid_: Assignee, owner, creator

**Due date** (ticket):
The day a ticket is due, a plain `YYYY-MM-DD` with no time or timezone, optional. Anyone who
can edit the ticket sets or clears it; anyone who can see the ticket sees it. Publishes
`ticket.due_date_changed`.
_Avoid_: Deadline, due time

**Priority** (ticket):
How soon a ticket needs doing: urgent, high, normal or low, or none, which every ticket starts with. Anyone who can
edit the ticket sets it; a change publishes `ticket.updated`. A `priority:*` label is only a label.
_Avoid_: Severity, importance, run priority (an auto play's own)

**Ticket field**:
A property a project adds to its own tickets: a text, a choice or a date. Whoever may change the project defines it,
whoever may edit a ticket sets its value there, and a removed one keeps its values hidden until it is restored. A value
publishes `ticket.field_changed`, the field itself `ticket_field.changed`. ADR 0380.
_Avoid_: Custom property, attribute, label

**Visual check**:
The pages a project lists, pictured at 768, 1024 and 1440 pixels by whoever tests a ticket's preview and shown on the
ticket beside each page's **baseline**, the picture a person last approved for that page and width. The server takes no
pictures. Any move publishes `visual_check.changed`. ADR 0430.
_Avoid_: Snapshot test, visual regression run, golden

**Claim** (ticket):
A lease on a ticket that an agent or a person takes before working it, so nobody else picks it up: its holder renews
it with the claim's id, and it lapses by itself when the lease ends, leaving the ticket ready again and in the holder's
Needs you lane. Anyone who can edit the ticket releases it. ADR 0260.
_Avoid_: Lock, assignment (that is the developer)

**Line comment**:
A message in a ticket's thread about one line of a linked pull request's diff, naming the repository, pull request, file,
side, line and head commit. It shows in the thread and under its line on the ticket's **Changes** tab. ADR 0381.
_Avoid_: Review comment (the git host's), annotation

**Found in**:
A bug's link to the ticket it was found in, carried by every bug unless its
reporter marked the origin unknown. A done ticket is never reopened; a bug
found after done is a new ticket found in it. A bug is a ticket whose type is
named `bug`; a type renamed away from it is an ordinary type.
_Avoid_: Regression of, caused by, parent

**Source** (ticket):
The doc a ticket was derived from, at most one and optional. Set when the
ticket is filed from a doc, and changed or cleared later from the ticket.
Only a doc can be a source.
_Avoid_: Origin (that is Found in), parent doc, spec link

**Blocked by**:
A ticket's link to another ticket that must be finished or reach done first,
in any project of the same workspace. It shows on the card and warns before a
play runs, but never stops a card moving. A ticket not yet done becomes
unblocked when its last open blocker finishes, enters a done stage, loses its
link, or is deleted. A finished blocker stays cleared wherever it moves; an
unfinished one leaving done and entering it again unblocks it again.
_Avoid_: Depends on, dependency, blocker stage

**Sub-ticket**:
A ticket whose parent link names another ticket in the same project. A
parent lists its sub-tickets with how many are done; nesting is one level
deep, and neither end moves the other. Deleting or moving the parent leaves
its sub-tickets as top-level tickets. **Split with AI** files a goal
ticket's pieces as its sub-tickets.
_Avoid_: Subtask, child issue, epic (a parent is an ordinary ticket)

**Release**:
A project's named group of tickets that ship together, with an optional day
and a state, planned or shipped. Tickets of any project in its workspace join
it, one release each; a reader sees only the ones they may open. The server can
list what is in it, each ticket with its pull requests, into a doc a person
writes the notes from; nothing is published by it.
_Avoid_: Version (that is a doc's or a ticket's saved copy), milestone, sprint

**Cycle**:
A category with a first and a last day, so its swimlane shows the days left
and its progress, done tickets against all of them. A project's cycles never
overlap; the current one holds today, read as the UTC day. Clearing both days
makes it a plain category again. Nothing moves a ticket out of a cycle that
ended.
_Avoid_: Sprint, iteration (a cycle is the one word)

**Body template**:
The markdown sections a ticket type pre-fills into a new ticket's body, edited
on the type in project settings. A new project's task, bug, and feature types
start from the instance template of the same name. Guidance only: never
validated, and editing it never rewrites a ticket already born from it.
_Avoid_: Ticket template, form, checklist

**Instance template**:
The instance's own version of a template that every workspace or project
starts from: the Interview template, the mention chip template, each built-in
play's instructions, each default ticket type's body template, each
Template role, and each Default memory. The Intro
and Footer every full Agent prompt opens and closes with are instance
templates too, but live only at the instance, with nothing below. A template
resolves code default, then instance template, then workspace or project; one
nobody edited at the instance is the code default. A workspace's Interview and
mention chip templates follow the instance's until the workspace edits its
own, while play instructions and body templates are copied in when the
workspace or project is created and never rewritten. Resetting a workspace's
or project's template gives it the instance's; resetting the instance's gives
the code default. Any template can be cloned over another of the same kind,
plays matched by their built-in key and ticket types by name. Read by every
member, edited with `templates:write`.
_Avoid_: Global template, default template (that is the code's), master copy

### Identity and access

**Permission**:
One capability, written `<domain>:<action>` where the action is `read`,
`write`, or `delete` (`docs:write`, `members:delete`), or a verb the domain
declares for an act that is neither (`plays:run`, `memories:clone`,
`roles:clone`, `docs:thread`, `docs:clone`, `docs:lock`, `stacks:logs`, `projects:create`, `projects:access`,
`memories:template`). One vocabulary for every actor: a role, a
scoped token, and the agent are checked against the same values. Checked in
the workspace the entity belongs to (a workspace's topology canvas in that workspace); DNS,
connectors, the instance's own stacks, and the instance itself (its settings,
upgrades, accounts, workspace creation), which belong to none, against every
workspace the caller is in, and then the rules on the Instance area it acts on, and a machine against the same roles and then the rules it carries (Machine rules). A member holds a set of roles, or none, and holds what any of them allows. The Owner of
any workspace therefore holds every permission outside the instance areas, and only the instance Owner holds those by right; nobody grants a permission they don't hold. What
every member reads (public channels, their own DMs and inbox, People) takes membership, not a permission. Each domain
is a project area, a workspace area, or an instance area; a role's project areas count only inside the projects the
person is In, and Create projects (`projects:create`) and Edit the workspace Interview template (`memories:template`)
are workspace permissions. Something a person cannot read is
not found for them, never forbidden (ADR 0148).
_Avoid_: Right, privilege, capability, ACL entry, instance admin (holding the
instance's permissions is what that meant)

**Permission overwrite**:
The rule on one entity (a project, doc folder, doc, stack, play, channel,
computer, or instance area) for a role or a person, holding each permission as
Allow, Fallback, or Deny. Fallback says nothing, so the answer comes from
further out. The nearer entity beats the farther one; on one entity a rule
naming the person beats the role rules, and between role rules Allow wins. Every
answer names its source, the rule that decided it, or the roles. The workspace
Owner bypasses all of it, except on a personal computer. There is no rule for
everyone and none on the workspace itself.
_Avoid_: Grant, share, ACL, override (Team's per-person override is gone),
Everyone rule

**Source**:
What decided a permission answer: the Owner role, membership, the person's
roles, or the Permission overwrite that last set Allow or Deny on the way in.
Every check carries it as ids; explaining someone's access and a forbidden
answer turn it into a sentence, such as "Denied on doc Pricing for bob" or
"Not allowed: role Client doesn't grant it". A not-found answer carries none,
so it never confirms a rule exists.
_Avoid_: Reason, cause, origin

**In this project**:
Being in a project: what the project's Permission overwrites allow, for a role
the person holds or for them by name. A project someone is not In, and
everything in it, is not found for them, its name included. Nothing else lets
anyone in, no role holds it, and the Owner is In every project. Written as
`projects:open` on a project's rules, by whoever holds Manage this project's
access (`projects:access`) there. A new project has its creator and the
creator's roles In it, and the creator manages its access. Listed on the
project's "People in this project"; its row on the project's panel reads "See
this project".
_Avoid_: Project member, project access, Every project, restricted, private
project

**Kept out**:
A person whose rule on a project denies In this project, so they are not In it
whatever roles they hold. Listed under its own heading on "People in this
project".
_Avoid_: Banned, blocked, excluded, Restricted member

**Access page**:
A workspace's page of who is In each project and which roles see each public
channel, as tick grids of projects and channels by roles. An Owner's first
visit after the upgrade that rebuilt permissions opens it as the one-time setup
"Who's in each project"; a workspace with no projects at that upgrade, and
every one made later, starts set up. Shown to anyone who may manage a project's
access, edit roles, or give them; only an Owner sees the channels grid. Its
Roles and people tab lists the workspace's roles beside the open one, which
shows who holds it, gives it (to someone here or by an invitation) and what it
allows; someone who manages no project sees that tab alone.
_Avoid_: Permissions page, project access, setup wizard (that is the instance's)

**Private channel**:
A Channel only its members see and read, rather than every member of the
workspace; to anyone else it reads as not found. Switched either way with
`channels:write`; a member adds people, `channels:write` removes them, and
anyone but the last member may leave. The workspace Owner sees every one.
Its events, a DM's too, reach no Integration or Automation.
`#general` is never private.
_Avoid_: Group, locked channel, hidden channel

**Invitation**:
A single-use bearer link that admits one person to the instance and gives
them at least one Role in each of one or more Workspaces, and nothing per
person; which projects they are In follows from those roles. The
link expires after one or seven days and is not bound to a provider identity.
Revoking it, or its roles or its maker's right to give them going away, ends it
early; an accepted or ended link stays on record.
It is only for someone with no account yet. An existing account that opens it
is turned away, and the link stays unused for the person it was meant for.
Adding an existing person to a workspace happens on Team.
_Avoid_: Allowlist entry, invite code, join link

**Account status**:
Whether a registered User may authenticate to the Instance: active, disabled,
or removed. Workspace membership and Roles remain separate.
_Avoid_: Allowlist status, membership status

**Team**:
Everyone registered on the instance and what each can reach: every account
with its Account status, whether it is online or when it was last seen, and,
per workspace, the Roles it holds, or none. A holder of `accounts:read` sees
all of it, under Instance settings. Roles show there read-only: they are given
and taken from each role on the workspace's Access page, which always needs
`members:write` there, and the Owner role is never given or taken. Nobody gives a role holding more than they
hold, or takes away one they couldn't give. Deleting a role takes it from
everyone holding it, who may be left with none.
_Avoid_: Members (one workspace's roster), registered accounts, users

**Instance settings**:
The group on the Settings page for what belongs to the whole instance rather
than one workspace: Instance, Team, Sign-in providers, Connectors, DNS, and
Templates.
Each entry shows only to a viewer holding its permission in any workspace, so
a role holding one bit reaches that entry and nothing else. Workspace-level
sections stay in Configuration.
_Avoid_: Whole instance, admin settings

**Instance area**:
One part of the instance a Permission overwrite may sit on, outside every
workspace: the instance itself (its URL, upgrades, failed events), Sign-in
providers, moving sign-ins between accounts, each Connector, DNS and gateways, Instance templates, accounts,
adding machines, the topology registry, integrations, the audit log, and the
instance's logs.
Each names the permissions its rules may set. A person holds
one of them through a role in any workspace they are in, then the area's rules
for their roles, of which Allow wins, then a rule naming them. Only the instance
Owner, the Owner of the default workspace, holds every area and is never denied
one; an Owner of another workspace holds one only like anyone else. Only the
instance Owner writes these rules, so one area is handed out without a
custom role: "bob manages DNS but not connectors". They set them from the Access
card on each instance Settings entry.
_Avoid_: Admin area, instance permission (that is the bit, not the place)

**Display name**:
What a person is called wherever they appear: the name they set in their
profile, else their sign-in account's name, else their login. The login
stays where a handle is meant: a chat @mention, a Mention written as
markdown, and the line under a name. A person's Mention chip shows the
display name.
_Avoid_: Username, nickname, name (alone, that is the sign-in account's)

**People**:
A workspace's members as any member sees them: login, display name, and
picture, and nothing else. Readable by every member of that workspace,
whatever their role; managing members is the Team's.
_Avoid_: Directory, roster, members (the managed list with roles)

**Mention**:
An @-reference in a doc, ticket, or memory body to a ticket, a doc, or a
person, stored as a node holding the target's id and shown as a live chip.
A person's holds their user id and its chip shows their picture and
display name from People; as markdown it is `[@login](/people/<user id>)`.
A link to a ticket or doc page in the same workspace becomes a Mention
when it is pasted or loaded (ADR 0120); one made from a ticket URL holds
the ticket's key. Saving a doc or ticket that newly mentions someone tells
them in their inbox. A chip of a ticket or doc its reader can't open still
shows it, locked: a doc's title, a ticket's title, status and developer,
even from a project they are not In. Chat's `@login` and `@Agent` are plain
text in the message instead.
_Avoid_: Tag, ping

**Time code**:
Discord's `<t:unix>` or `<t:unix:style>` in a message, thread or body, shown
as a chip in each reader's own time zone in one of nine styles (`t T d D f F
R s S`, no style reading as `f`). The text keeps the code itself, so it saves,
copies and reaches agents as written; inside inline code it stays as typed.
_Avoid_: Timestamp (a record's own created or updated time), date tag

**Personal access token**:
A long-lived, revocable credential (`dep_`) carrying exactly one user's own
permissions. What an agent authenticates its MCP connection with. A paired
computer has at most one of its own, "Nexul MCP on <computer>", revoked when
its setup is un-confirmed or it is removed; a saved transcript shows any
personal access token as `[redacted token]`. An MCP client that signed in
holds one too, a sign-in grant named after the client, whose access token
lasts an hour and is renewed by its refresh token (ADR 0204).

**Sign-in identity**:
One provider account attached to a user: GitHub, Google, Discord or the instance's Single sign-on provider (stored as `oidc` or `saml`), keyed by
the provider's own id, with the login it yields. A user holds one per
provider at most and signs in through any of them; the first one created is
the one their login, name and picture follow. Linked from Profile while
signed in, unlinked from there too, never down to none.
_Avoid_: Account (that is the user), login method, connected account (a
Connector is the instance's credential, not a person's)

**Single sign-on**:
An Enterprise feature: the instance's one identity provider (Okta, Entra, Google Workspace, Keycloak), over OpenID
Connect or SAML, never both at once, set by the instance Owner, that people sign in through from the button "Sign in with
<name>". The email the provider vouches for links to the account an Expected sign-in names for it, else to the account that
has it from a Google or Discord sign-in; otherwise the first sign-in makes an account in the default workspace with the
role the Owner chose. Without a License
key that unlocks it the button is off and the saved settings stay.
_Avoid_: SSO provider, IdP login

**Expected sign-in**:
An account and an email saved while moving people from one Single sign-on protocol to the other: the first sign-in through
the provider that brings the email lands on that account, ahead of the match by email, and uses it up. One per account
and per email, removed by hand or by that sign-in. Saved, with moving a sign-in onto someone's account, by a holder of
Move sign-ins between accounts (`sign_ins:move`), who may not do either for an instance Owner's account unless they are one.
_Avoid_: Pending link, reserved account, pre-link

**Service provider metadata**:
The XML a SAML identity provider registers Nexul from, served at `/auth/saml/metadata` once a SAML provider is saved:
Nexul's entity id, its assertion consumer service URL and the certificate it signs sign-in requests with (two while a
rotated one is still published). The provider's own metadata, read by URL or uploaded, is the identity provider
metadata.
_Avoid_: SP config, SAML settings (those are the whole provider)

**SSO-only**:
Single sign-on's switch that hides every other sign-in method and refuses it on the server. The instance Owner's
passkey still works, and the switch turns on only while an instance Owner holds one.
_Avoid_: Enforce SSO, SSO required

**Passkey**:
A WebAuthn credential a person makes on their own device and signs in with
by fingerprint, face, PIN or security key, from Profile and the sign-in page.
It belongs to the one domain it was made for, is never a person's only way
in (a sign-in identity always stays), and is listed, renamed and removed from
Profile. No permission bit and no MCP tool.
_Avoid_: Security key (one kind of authenticator), password, 2FA (it is a
sign-in on its own, not a second factor)

**GitHub link**:
A person's own GitHub App user token, kept encrypted from their GitHub sign-in
or from Connect GitHub (which links the GitHub sign-in to their existing
account), and refreshed as it lapses. Every repository list, search and scan
reads with it, so it shows exactly what that person can open where the App is
installed. Without one, or after GitHub refuses a refresh, nothing lists until
they connect again; Disconnect forgets it.
_Avoid_: GitHub connector (the instance's credential), personal access token
(a Nexul token)

**Session**:
One signed-in device (`ses_`): a browser, the desktop app, or a phone. Stored
as a row with its platform and label, listed on the user's Devices, signed
out one at a time or everywhere else at once, and expiring 30 days after
last use (90 for a phone). A user's own; no permission bit and no MCP tool,
so an agent can never sign a person out.
_Avoid_: Login token, JWT, cookie, refresh token

**Device**:
What a session belongs to, as the sign-in saw it: the client kind (browser,
desktop, phone), the platform ("Linux", "Android"), and a label (the browser
name, "Nexul desktop", or the phone's model). Shown as "platform · label".
_Avoid_: Paired computer (that runs a harness), machine, host

**Connect code**:
The code a phone trades for its session: twelve Crockford base32 characters
shown as `XXXX-XXXX-XXXX` and inside the QR link `nexul://connect?host=…&code=…`,
valid two minutes, single use, one live code per user with a newer one
replacing the last. Signing out the device it was made on ends it. Issued only from a signed-in device, never by a personal
access token, so no agent can sign a phone in. Only its hash is stored.
_Avoid_: Pairing code (that pairs a computer), QR token, login code

**Push token**:
The Expo token a phone registers on its own session so the instance can
reach it. One push per inbox notification per phone, titled "Nexul" with an
id-only payload the app fetches the content for; posted from a consumer of
the notification event, never from the request that made it. Signing the
session out drops the token with the row, and a device Expo reports as no
longer registered loses it.
_Avoid_: Device token, FCM token (that is Expo's concern), notification key

**Scoped token**:
The credential an integration (`int_`) or an automation (`dat_`) acts with,
minted with a chosen subset of permissions and revocable on its own. A scoped
token granted `X:write` also receives `X:read` at mint. It does what its
permissions name and no more: a route opens on the permission its use-case
checks (ADR 0599). One made before that keeps what it opened then.

**Audit log**:
The instance's record of changes: one row per change made over the HTTP
gateway or by an MCP tool that is not read-only, naming the user who made
it, kept 45 days, or up to 1,095 with the enterprise feature, whose saved days
hold after its key lapses. Reads are not recorded. Read with `audit:read`.
_Avoid_: Audit (that is the doc a play writes), activity log, access log

**Audit stream**:
The enterprise feature's sending of each audit row, as it is written, to one HTTPS destination the instance Owner sets:
a JSON POST signed with `X-Nexul-Signature`, queued in the same write as the row so none is lost, sent at least once,
retried for a few minutes, then held as failed until the Owner retries it. A receiver dedupes on the row's `id`. Only
rows written while it is on are sent.
_Avoid_: Audit webhook, log forwarding, SIEM export, log drain

**Setup code**:
The code (`nxs_`) that proves someone at the instance's own server is the one
setting it up. The server writes a fresh one on every start until the first
user exists, valid a day, and the installer prints it. Unlocking does not use
it up, so the owner can carry it from the server's address to the domain.
Gone once the first user exists.
_Avoid_: Enrollment code (that enrolls a host), invite code, admin password

**Setup pass**:
What a correct setup code unlocks: a bearer (`nxsp_`) good for an hour that
lets one browser set up the domain and the GitHub App before any user exists.
It reaches only the first-run routes and acts as the identity `setup`. Every
pass stops working the moment the first user exists.
_Avoid_: Session (that belongs to a user), setup token, bootstrap key

**Connection token**:
A signed JWT carrying server information only (instance URL, MCP endpoint,
basic settings) so a standalone client can be pointed at an instance. No
identity, no credentials, therefore not secret.

### The domains

A **domain** is a bounded context under `internal/<domain>/`. It owns its model,
storage, use-cases, events, and adapters, and never imports another domain's
internals.

**Access** — what an actor may do. Permissions and access control. A
permission is `<domain>:<read|write|delete>` (`docs:write`,
`members:delete`), or a verb a domain declares beside those three
(`plays:run`, `memories:clone`, `roles:clone`, `docs:thread`, `docs:clone`, `docs:lock`, `stacks:logs`,
`projects:create`, `projects:access`, `memories:template`), one vocabulary shared by roles, token scopes, and the
agent; `projects:open`
is held only through a project's rules. Distinct from auth.

**Auth** — who a user is. Identity and device sessions, via an owner-configured OAuth provider.
Distinct from access.

**Automations** — event-driven code: Default and Custom automations run
functions when events happen, acting through the scoped API, on the
automations hosts they are placed on.

**Bot webhooks** (`botwebhook`) — bots: their URL and token, the execute
route, limits, lifecycle, and the media proxy their messages' images load
through. Posts reach chat through one use-case chat exposes; chat never
learns what a webhook is.

**Issue sync** (`issuesync`) — a repository's GitHub issues linked to its
project's tickets: the sync settings, the issue and comment links, the
consumer of `git.issue` and `git.issue_comment`, the sweep that catches
missed deliveries, and the push loop that writes ticket changes and thread
messages back to GitHub. It reaches tickets and chat only through seams it
declares.

**Calendar** — meetings, their invitees and replies, repeats, and the
reminders before each meeting and the day before a ticket's due date.

**Chat** — conversations inside a workspace: channels, direct messages
(shown in every workspace their people share), threads, and ticket threads,
with the mentionable Agent and its memories.

**Code review** — a mirror of the provider's review state, one record per PR.
Nexul does not host review threads.

**Deploy** — stacks, the containers they run, and the act of shipping them to
a machine through a runner.

**DNS** — DNS records and domain management. Cloudflare is the first provider
and is special: it gives both records and tunnels. A **gateway** is a
Nexul-deployed service (tunnel or reverse proxy) giving one docker
network internet reachability via hostnames — the canonical term for what's
elsewhere been called an "exit node" or "entry path"; an **exposure** routes
one hostname through a gateway to a container.

**Docs** — documentation as the source of truth, grouped into each project's
folders, with `@` cross-references to tickets and other docs.

**Git provider** — the abstraction over GitHub and future providers: branches,
PRs, webhooks.

**Imports** — imports and their sources: the scan, the job and its loop, progress, the mappings of people, statuses
and files, and the record of what each import brought in. It writes through seams onto tickets, chat and attachments.

**Integrations** — the platform for external services: scoped tokens, signed
webhooks, the store.

**MCP** — the Model Context Protocol adapter, tools shaped per task over the
use-case layer, so LLM agents can drive the product.

**Memories** — the Memory entity: its table, page, permission verbs, and MCP
tools. Never shares a list, a page, or search with Docs.

**Runner** — runner enrollment and removal, the WebSocket protocol, queueing
and dispatch.

**Search** — FTS5 full-text search over docs and tickets. Not a package: each
domain registers its own index and query.

**Search by meaning** — what search adds after the word matches while the Owner
has an address set: tickets and docs close in sense, found by comparing vectors
(`internal/searchindex`, ADR 0550). The **search index** is those vectors and
the queue of texts still to be sent. _Avoid_: semantic search, AI search

**Tickets** — work items on a Kanban board, linked to docs, branches, and PRs.

**Topology** — the canvas model: nodes, edges, live status.

**Voice** — voice channel LiveKit interaction: join tokens and live
occupancy, over a bring-your-own LiveKit server.

**Workspace** — the workspace boundary itself, its members, its settings, and
notifications. Notifications are a capability here rather than a domain of
their own: every domain publishes events, and the workspace turns the ones a
member cares about into an inbox. A read notification is deleted 90 days after it was
read, and any notification 180 days after it was sent.

### How we talk about the code

**Use-case layer**:
The single source of business behaviour. Both adapters call it; neither
duplicates it.

**Adapter**:
A thin entry point over the use-case layer. There are two: the HTTP/JSON
gateway for the browser, and the MCP server for LLMs.
_Avoid_: Controller, handler (a handler is one function *inside* an adapter)

**Seam**:
A boundary designed for future splitting. The EventBus is *the* seam — the one
place a domain could later become its own process.

**Event catalog**:
The list of every event topic with the payload it carries, assembled from each
domain's own `Topics()` by `internal/eventcatalog`, which generates each
topic's published schema from its payload type. Additive-only.

**Outbox**:
Events written in the same transaction as the domain change, then relayed to
the bus — so an event can never be lost or published for a change that rolled
back.

**Access memo**:
The answers access checks have already read, kept for one request (or, in
the live hub, across frames) and dropped at the next commit, so a revoked
grant takes effect on the very next check.
_Avoid_: Permission cache, access cache

**List window**:
The page a list call reads: an offset and a limit (50 by default, 100 at
most), read in SQL after access filters, beside an honest total, the count
of exactly what all the pages hold.
_Avoid_: Cursor, page token, scan cap

**Composition root**:
A `cmd/main.go`. The only place concrete implementations are wired to
interfaces.

**MCP**:
Model Context Protocol — the standard LLM agents use to call tools. The
"MCP-first" thesis: the MCP server is a first-class adapter, not an afterthought.

### How we talk about the frontend

**Design language**:
The visual spec of record for the web app, the public site and the phone app:
raised surfaces over a still light field, opaque panels in the web app, dark
first, one ember accent (`brand`) for action and selection, focus in ink,
status in its own hues. Tokens in `web/src/index.css`,
`website/src/styles/tokens.css` and `native/src/global.css`, spec in
`practices/design-language.md` (ADR 0133).
_Avoid_: the Mono Console (the monochrome direction it replaced).

**Page → Feed → Section → Card**:
The required component hierarchy. A Page composes Feeds; a Feed lists entities;
a Section is a titled group; a Card/Row/Item is one entity.

**Defensive ordering**:
Negative checks first — loading, error, empty — each in its own `&&` block,
before the happy path.

**Live follower**:
A web domain's answer to the live frames it follows, beside its queries: per
topic, it patches the views holding the entity a frame carries or refetches
only what the frame's ids name. Always "live follower", never a bare
"follower": a person who gets a doc's notifications is a Watcher.
_Avoid_: Frame handler, topic map, live table

**Query declaration**:
A phone query defined once with the topics that refresh it and how a frame
finds its entry; the phone's live dispatch and stale times are derived from
the declarations.
_Avoid_: Topic table, live table

**Client core**:
The modules the web and phone apps both run, kept once in `client-core/`:
rules over the wire shapes, never a component, a hook, or a platform API.
_Avoid_: Shared package, common, SDK (that is what automations are written
against)

**The Frontend Commandments**:
F1–F7 in the [coding standards](https://nexul.io/docs/contributing/coding-standards/#react-the-frontend-commandments). Hard rules for anything in `web/`, not
suggestions.

**Ticker**:
A form that hands credentials or config to a third party verifies them first
as a list of named checks. Each row names one thing the provider must
accept, spins while its request runs, then ticks or crosses with the
provider's own reason, so a failure says exactly which permission or value is
wrong. Continue/Confirm/Set up only unlocks once every row is green.
_Avoid_: Checklist, health check, validation list
