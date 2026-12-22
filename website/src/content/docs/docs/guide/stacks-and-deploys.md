---
title: Stacks and deploys
description: Ship a repository as a stack, set its environment, roll it back, read its logs, and deploy its branches as their own copies.
sidebar:
  order: 6
---

A stack is one repository's containers: a compose file, or a Dockerfile as a stack of one. You deploy, roll back and delete the stack as a whole.

## Creating a stack

The project wizard creates stacks. It picks the repository, finds its compose file or Dockerfile, asks for the machine, environment values, a hostname and branches, then deploys. See [Projects and repositories](/docs/guide/projects-and-repositories/#creating-a-project) for each step.

To adopt containers already running on a machine instead, see [Importing what's already running](/docs/guide/runners/#importing-whats-already-running).

### From a template

For a service you did not write, such as a database next to your app, choose **New service** in the project's **Settings → Services**, then **Start from a template** at the foot of the step it opens on. Ten templates ship with Nexul: PostgreSQL, MariaDB, Valkey (works with every Redis client), RabbitMQ, NATS, Umami, Uptime Kuma, Mailpit, Adminer and Gitea. Listing them asks no other server, each names an exact image version, and none needs a licence or an account.

Pick one, name the stack, choose the machine and press **Create & deploy**. The form asks for the template's own values and shows its images, its port, what a backup means for it and what to do first.

- **Secrets**: leave a password empty and Nexul generates one. It is a variable of the stack, so whoever can change the stack reads it under **Settings → Environment**. A password you type takes 8 to 200 letters, digits and `. _ ~ -`.
- **Join a Docker network**: a new stack is reachable only on its own network, `<name>_default`. Give your app's network, such as `web_default`, and the app reaches the service by the stack's name, for example `my-db:5432`. The network must exist already.
- **Host port**: opens the service on the machine itself, to everyone who can reach the machine. Leave it empty unless something outside Docker needs it. For a hostname, add an [exposure](/docs/guide/topology-and-dns/#exposures) as for any stack.

Both can be set, changed or cleared later as `APP_NETWORK` and `HOST_PORT` in the environment, followed by **Deploy**. Changing a database's password there does not change it inside a database that already has data; change it in the database too.

The stack keeps the compose file it was made with, so a newer Nexul never changes the version it runs. To move to another image, or change anything else in the file, put a compose file in a repository and use **Attach repository** on the stack's page: the stack deploys from it from then on. Give it the same service and volume names to keep the data.

Deleting the stack leaves its volume on the machine, named after the stack, such as `my-db_data`. A new stack from a template never takes over such a volume: its first deploy is refused, since the data may be another project's and its password would not be the new one. Give the new stack another name, or have someone who knows the data is not needed run `docker volume rm my-db_data` on the machine, then deploy again. Nexul never removes or reuses the volume by itself.

If the stack was made but its first deploy could not start, the form says so and offers to deploy that stack.

A template's services restart in place on each deploy, never side by side, since two containers must not write one volume. Agents list the templates with `stack_list` and `templates`, create a stack with `stack_create` and `template`, with the values in `env`, and deploy it again with `stack_deploy` and no ref or image. The phone app shows these stacks but can't create or deploy them.

## The stack page

Open a stack from its project's services, or from its node on **Topology**. The page has five tabs:

| Tab | What you do there |
| --- | --- |
| **Overview** | See each service's image, status and how it is reached, which services are down, the stack's runbooks, and the last hour of requests |
| **Deploys** | Every build and deploy, newest first, 25 at a time with **Show older** for the next 25, with its log, which is kept for 45 days (an older deploy stays listed with an empty log); **Failed** narrows the list |
| **Logs** | Read each container's output live |
| **Jobs** | Commands that run on a schedule in the stack's containers, and how each run ended, see [Jobs](#jobs) |
| **Settings** | **Environment** (the stack's variables), **Alerts** (crash tickets, [ownership](#ownership), crash notices in a channel, the error-rate rule, [checks](#checks), runbooks), **Exposures** (route hostnames to the stack's containers, see [Topology and DNS](/docs/guide/topology-and-dns/#exposures)), **Branch deploys** (deploy other branches as their own copies) and **Danger zone** (delete the stack) |

Above the tabs, a status strip reads **Health** (what is down, over its error-rate rule or failing a check now, and how long ago the runner last looked when that was over an hour ago), **Last deploy**, **Requests** and **Hostnames**. Last deploy says how the latest deploy went (Succeeded, Failed, Running or Pending) and when, never how the stack is doing; Health does that. Under it, **live** names the image that runs now. Requests is the last hour's total and its 5xx share. Hover a shortened name or image to read it whole; **+2 more** under Hostnames lists every hostname.

The containers table is read-only. To change a container, change the compose file or Dockerfile and deploy again.

## Deleting a stack

**Delete stack**, under **Settings → Danger zone**, removes the stack, its hostnames' routes and its services from Nexul, and keeps its deploy history. A hostname you have since routed to something else at Cloudflare keeps that route and its DNS record. A deploy still under way is cancelled, and ends as failed in that history. The machine's runner also removes the stack's containers, once that deploy has stopped: it brings a compose project down, or removes a single container. If the runner is offline, it removes them when it next connects, even if the instance restarts first. A new stack with the same name on that machine waits with its first deploy until they are gone, which can take a few minutes when the runner is away, and its deploy log says so. Volumes, networks and the stack's checkout stay on the machine either way.

A stack adopted by [importing what's already running](/docs/guide/runners/#importing-whats-already-running) is the exception. Its containers were started outside Nexul, so deleting the stack leaves them running, and the confirm says so. A branch deployment torn down from its base stack is removed like any other stack.

## Deploying

**Deploy**, at the top right of the stack page, opens the one way to ship that fits the stack:

- **A stack with a repository**: type a branch, tag or commit in **Build & deploy ref** and click **Build & deploy**. The runner builds it on the stack's machine, or on [another one](#build-on-another-machine), and deploys the result.
- **A single container with no repository**: **Redeploy** pulls the same image again and restarts the container.
- **A stack made from a template**: it deploys at once, with its own compose file and the environment as it is now.
- **Any other compose stack with no repository**: attach a repository first. **Deploy** shows as unavailable and says why when you hover it.

**Rollback**, under the same button, deploys the image of the last deploy that came up healthy, which it names. It shows only when that deploy has an image to go back to. A build leaves none, so a stack that builds from a repository has no Rollback; to go back, **Build & deploy** the earlier ref.

A deploy also starts on every push to a branch that matches one of the stack's branch deploy rules (see below).

**Cancel deploy** stops a deploy while the old version is still up, and the deploy ends as failed, cancelled. Until then a deploy has no time limit, since a healthy build may take any time, so one that hangs there ends only when you cancel it. Once the old version has gone down for the new one, a cancel comes too late: the deploy finishes, shows whether the new version came up, and its log says that the cancel came too late. Cancel a second time to end it anyway, for example when Docker hangs: the deploy ends as failed, and which version serves is unknown until the machine's next report. A deploy whose Docker command gives no answer for three hours at that point ends the same way by itself.

### Deploys without downtime

A service a hostname routes to through a gateway is swapped, not restarted. The runner starts the new container next to the old one, waits for its healthcheck to pass, gives it the old container's name, which is the name the gateway sends traffic to, and then stops the old one. The deploy's log names each step: `start new`, `wait healthy`, `swap` and `stop old`. Connections already open to the old container finish there; during the rename itself, a few tens of milliseconds, a new connection can fail once.

If the new container turns unhealthy, stops, or is not healthy within five minutes, the runner removes it and the deploy fails with the healthcheck's last output, while the old container goes on serving. Fix what the log shows and deploy again.

A service that is restarted in place instead is checked once it starts: its deploy fails if the container keeps restarting, stops with an error, or its healthcheck fails or does not pass within five minutes. A container without a healthcheck that exits with code 0 is a job that finished, and passes. So a deploy that never came up is never the one **Rollback** goes back to.

A service restarts in place instead when it has no hostname, publishes a port on the host (two copies cannot hold one port), has no healthcheck, is not running yet, sets `container_name` or runs more than one container. It also does when another container on the machine has a name the swap needs, `api-next` or `api-old` for a stack `api`: the deploy's log names that container and leaves it alone. It may be left from a swap whose runner was stopped. Check that it is no stack of yours and not one you made, then remove it with `docker rm -f`. Under the services on **Overview**, one line names the services a deploy swaps and the ones it restarts and why, from what the runner last reported; the deploy's log has the final word, `<service> restarts in place:` with the reason, and is the only place a `container_name` shows. A service whose container already runs its current config and image is left alone, as before. A healthcheck comes from the compose file's `healthcheck:` or the image's `HEALTHCHECK`. Do not route a hostname to a database or another service that keeps state in a volume: for a moment two copies run on it.

### Build on another machine

Building an image can need far more memory than running it. A stack with a repository can be built on one machine and run on another: under **Settings → Environment**, pick a **Build machine**. The next deploy builds there, the finished image comes over through Nexul, and the machine the stack runs on only starts it. No registry or open port between the two is needed. The stack's page says where it is built, and the deploy's log shows the build and the image arriving.

- It works for a Dockerfile and for a compose file, whose services with a build of their own all come over.
- Both machines need a runner that is connected and the same processor type. When one is missing, the build fails or the image does not arrive whole, the deploy ends with the reason and the version that was running stays up.
- The build machine builds for one other machine at a time, beside its own deploys. Cancelling the deploy stops the build there.
- A branch copy is built where its stack is.
- Picking the machine takes **Deploy to** on it, and so does each deploy that builds there: a build runs the repository's own commands. The build machine is sent the stack's variables, since a build can read them, and it can put any image on the machine it builds for, so it needs the same trust as that machine.

A runner from before this keeps building where the stack runs, until it has updated itself. Agents set `build_machine` with `stack_update`; an empty string goes back to building where the stack runs.

## Environment

**Settings → Environment** lists the stack's variables, a name and a value each. Values show as dots until you click the eye at the head of the value column. Edit a value, **Add variable**, or remove a row with the **×** beside it, then **Save**. Emptying a value keeps the variable with an empty value; removing the row removes the variable.

Saving doesn't redeploy: the running containers keep their old values, and the next deploy starts with the new ones. **Deploy now**, beside **Save**, ships it at once. It builds the stack's branch when a repository is attached, and redeploys the running image of a single container without one. It waits until your changes are saved and takes `deploys:write`.

A stack built from a Dockerfile also gets these values at build time: each variable the Dockerfile declares with `ARG` is passed as that build argument, as a compose file's build reads them from its `.env`. A variable the Dockerfile does not declare stays out of the build.

- Changing the environment takes `stacks:write` on the stack. Someone who can read the stack but not change it sees the names and never the values: the server withholds them from every read, so no part of a page or an API answer carries them. The same goes for the overrides on a branch deploy rule.
- A copy deployed from a branch has no environment of its own. Its page lists the names, and its values come from the stack and the rule's overrides.
- Two people editing at once: the page shows the other person's save when it arrives, and saving replaces the whole environment with what your page holds.
- A change to a stack, its environment included, reaches live updates, webhooks and automations as the names only.
- Agents list a stack's variables by name with `stack_get` and change them with `stack_update`, which sets and unsets single variables so values they never saw are kept. A value never leaves the server over MCP, whatever the caller may do.

A value can also be a 1Password reference, read by the runner at deploy: see [External secrets](/docs/guide/external-secrets/).

## Keeping stacks in a file

A project's stacks can be written down in a YAML file in one of its repositories, so changing them is a reviewed diff. Open **Project settings → Services → Stacks file**. It is off until someone switches it on.

1. Press **Copy as a file** and commit what you get, as `nexul.yml` for example.
2. Pick the repository and the file, then switch on **Compare on push**. This takes `stacks:write` in the project and your own sign-in; a token can't do it.
3. Press **Show differences** to see what the file would change: each value in Nexul beside the one in the file. **Apply** makes those changes.

```yaml
version: 1
stacks:
  - name: shop
    machine: m1
    strategy: compose
    repository: acme/shop
    branch: main
    compose_path: compose.yml
    env:
      - DATABASE_URL
    hostnames:
      - hostname: shop.example.com
        service: web
        port: 3000
```

- **A push only compares.** After a push to the default branch, the card says how many differences there are. Nothing changes until someone presses **Apply**. Other branches and forks are not read.
- **Applying is your own act.** It does only what you may do by hand. If the file or a stack changed since you looked, it is refused and you see the new differences. One change that can't be made holds back all of them, with its reason.
- **An applied change is used by the stack's next deploy**, which a push starts if the stack has a branch deploy rule for it. Applying deploys none of your stacks. A new hostname works at once.
- **A hostname on a machine with no gateway deploys one first**, Traefik or cloudflared, as adding it by hand does. The plan says which, and on which machine.
- **A hostname something answers at already is refused**: another stack's, a tunnel's own, or a route or DNS record made at Cloudflare. If Cloudflare can't be asked, it is refused too. One that only a wildcard such as `*.example.com` answers moves to your stack, and the plan says so.
- **A stack is found by its name on its machine.** A renamed stack is also found by its first name, unless the file lists its new one.
- **Nothing is removed.** What Nexul has and the file does not is listed under **Not in the file, kept**. Delete it yourself if you mean to.
- **A key you leave out keeps what Nexul has.** `dockerfile` and, for a run stack, `ports` can be set too.
- **`env` holds names only.** Set the values in the app. A file with a value or a secret in it is refused, with the line.
- **A file with a mistake changes nothing.** The card names the line.
- **Some things stay in the app:** mounts, commands, Docker networks, branch deploy rules, moving a hostname to another service, creating a run stack, and stacks made from a template.
- **It stops by itself** when the person who switched it on may no longer change the project's stacks. The card says so, and someone who may can switch it on again.

To go back, revert the commit and apply again. Agents use the `stack_sync` MCP tool: it returns the plan, `apply` with the plan's digest applies it, and `export` returns the file.

## Retrying a failed deploy

A failed deploy's page has **Retry**. It starts a new deploy of the same commit the failed one built, with the stack's settings as they are now. Change what made it fail, such as a missing environment variable on the stack, click **Retry**, and the build runs again on the same code with the new value.

- A deploy records the commit its runner checked out, shown beside its id. A deploy that failed before the checkout finished has no commit yet, so **Retry** builds the ref it was asked for. A single-container redeploy retries the same image.
- The failed deploy stays in **Deploys**, and the new one is a separate entry. **Retry** takes the `deploys:write` permission on the stack, the same as a deploy, and a stack runs one deploy at a time, so it is refused while another is pending or running.
- Agents retry with `stack_deploy` and `retry` set to the failed deploy's id, and read each deploy's `ref` and `commit` with `deploy_list` and the deploy's `id`.

A failed deploy's row in **Deploys** and its page also have **Diagnose**, which runs [Investigate a crash](/docs/guide/plays/#investigate-a-crash) on that deploy: the run is handed the deploy's log, its commit and the last healthy deploy's commit, and writes the cause on a ticket. It reads and reports only; it never retries or deploys. Agents do the same with `play_run` and `deploy_id`. A stack auto play can also wait for **Deploy fails**.

## Who can see and deploy a stack

A stack follows its project: whoever is in the project gets what their roles allow on its stacks. To narrow or widen that for one stack, such as letting only one role deploy production, right-click the stack in its project's services, or open **⋯** on the stack page, and pick **Permissions…**. It shows only to someone who holds `stacks:write` on the stack.

The panel sets the stacks and deploys permissions (**Read**, **Write**, **Delete** and **Read container logs** on the stack, **Read** and **Write** on its deploys) for a role or a person, each as **Allow**, **Fallback** or **Deny**; see [Permissions on a project, a folder, a doc or a play](/docs/guide/people-and-access/#permissions-on-a-project-a-folder-a-doc-or-a-play) for how the three work. A stack's rules sit between its project's and the stack: they beat the project's rules, and between a person's roles Allow wins. They reach the stack's deploys and its branch deployments, which have no rules of their own.

Deny **Read** on a stack for a role and the stack drops out of that role's stack lists, deploy lists, Topology's stack list and live updates, deploys included, and its link answers not found. A refused deploy names the rule that refused it, such as `deploys:write required (Denied on stack production for role Developer)`. Deleting a stack deletes its rules. The instance's own stacks, a gateway's, carry no rules of their own: seeing one takes **See** on its machine and reading DNS, and editing or deploying one takes **Deploy to** on its machine and writing DNS.

Agents set the same rules with `permission_overwrite_update` and `resource_type: stack`, and read them with `permission_overwrite_list`.

## Which machines a stack can use

A machine is a server's Docker, so putting a stack on one takes **Deploy to** on that machine, beside the stack permissions above. It is checked when you create a stack, move one to another machine, import containers from a machine, or set up a gateway, and again on every deploy you start. A stack page shows its deploy actions (**Redeploy**, **Rollback**, **Build & deploy**, **Deploy now**, **Retry** and **Cancel deploy**) only when you hold Deploy to on its machine; with **Show locked actions** on for one of your roles they stay in view, dimmed, with the reason `No Deploy to on machine <name>`. The project wizard's **Save & deploy** and **Attach** follow the same answer for the stack's machine, and a role's view on the stack's permissions panel folds it in too. Machine pickers list only the machines you may deploy to, and a machine you can't see is answered like a name no machine bears, even when you type its name into a tool.

Taking someone off a machine stops their next deploy there. Deploys Nexul starts itself, after a push to a branch with a deploy rule or a merge, keep running. A stack on a machine you can't see still shows that machine's name on its page, as plain text with no link.

## When a service goes down

Each machine's runner watches Docker for the stacks on it. When a container dies with a non-zero exit code, or the kernel kills it for running out of memory, the **Overview** marks its service as down on its row: when it went down, how it exited, and whether memory was the reason, as in `Down since 10:42 · exit 137 · out of memory`. A container that crashes, restarts and crashes again is one outage, and the line counts the crashes after the first. It clears once the container has stayed running for a minute, or when a deploy takes the service out of the stack. `stack_get` lists the same services under `open_outages`.

Five things raise nothing: a container that exits with code 0, which is a job that finished; a container you stopped yourself with `docker stop`, `docker kill` or a recreate by `docker compose up`; a memory kill of one process inside a container that keeps running; anything that happens while a deploy of the stack is running, since a deploy replaces its containers; and a container on a computer's own runner, which does not watch Docker. If Nexul or a runner was offline when a container died, the runner reports what it finds the next time it connects, so the outage still shows once.

Nexul keeps no copy of what the container printed. Docker holds a crashed container's output until the container is removed, so read it from **Logs**, or ask `stack_get` for that service's `logs`. Opening and closing an outage publishes `service.container_stopped` and `service.container_recovered`, which [automations](/docs/guide/automations/#when-a-service-goes-down) can act on. Both reach whoever can read the stack.

### The episode page

Each outage, and each [error-rate episode](#error-rate), has a page that tells it as one story. Open it from the down service's line on the stack's **Overview**, from the **Health** cell while a service is down or the error rate is over its limit, or from the outage or episode id in its crash ticket. Crash tickets filed before the page existed carry the bare id with no link; open those from the stack. Its header says whether it is still open or recovered, since when and for how long, how it failed, its ticket, and the last deploy that was live before it began, which is the suspect.

Below that, the **Timeline** lists newest first what happened from the moment it began until an hour after it recovered: deploys of the stack, comments on its crash ticket (where an **Investigate a crash** run writes its findings), play runs on the stack, errors first seen, a lesson proposed from the ticket, and which kinds of [notification destination](/docs/guide/notifications/) were told and whether the send got through, never which one or its address. Fifty lines show at a time; **Show older** loads the rest. The page keeps itself up to date while it is open.

Nothing new is stored for it beyond an acknowledgement: each line is read from the record it comes from, and shows only to someone who could open that record. The stack's deploys, runs and errors need permission to read the stack, the ticket and its comments need permission to read tickets in the project the ticket is in now, the sends need permission to read notification destinations, and the lesson permission to write memories in its project. A run shows to whoever its stack's run list would show it to. When part of the page is hidden from you it says so, and someone who may open none of it gets not found. A ticket filed after the episode was over belongs to a later one, so it is not shown.

**Acknowledge** in the page's header tells everyone you are on it, while the episode is open. It needs permission to change the stack. The header then reads `acknowledged by` you and until when, and the timeline gains the line. For the next 30 minutes, or until the episode ends, its notice is not mailed to people who have not read it yet; once that ends, it is mailed if still unread. The hold is on the episode, so it holds the notice's mail for everyone who got the notice, not only for you, and while it holds, each of them waits for any later unread items too: their mail goes out once it ends, up to 30 minutes after you pressed. The Inbox still shows everything at once. Everything else about an episode, the inbox notice, the channel post, the ticket and the sends to destinations, goes out once when it opens and once when it recovers, so there is nothing else to hold back. Pressing it again while it holds changes nothing; **Withdraw acknowledgement** takes it back. An episode that recovers and comes back is a new one, with no acknowledgement. Only a person signed in to the web app can acknowledge: a token or an agent can't, since an agent that acknowledged would hide an outage from the people it pages.

Agents read the same timeline with `stack_get` and `episode`: the `id` from `open_outages`, `open_error_rate_episode` or a crash ticket, and `before` from the previous answer for older lines. A page can come back with no lines and a `before` when everything on it was a run the agent can't read; keep paging. A page that ends on a run you can't read continues from that run's second, so another line from that same second may be skipped. The answer shows who acknowledged the episode and until when, under `acknowledged`; a lesson proposed from the ticket shows only in the web app. A machine's disk alert and a failing stack check have no page.

### Retrospective

Once an episode has recovered, **Write retrospective** in its page's header writes its timeline into a new doc in the stack's project, in the project's default folder, and opens it. The doc says the episode is resolved, links its page and its crash ticket, and gives its span; the timeline sits oldest first in one plain-text block, since ticket titles, comments and error messages can be anyone's words; and **What happened**, **Why it happened** and **What we change** are left for you to write.

A doc is read by everyone who can read its folder, so it holds only the lines every one of them could open at their source: the stack's deploys and errors only when all of them may read the stack, and the crash ticket and its comments only when all of them may read tickets in the ticket's project. Play runs, the lesson proposed from the ticket and the sends to notification destinations never go in. In a workspace of more than 200 members nobody is checked one by one, so none of those lines go in. The doc's first line, and the message when it is written, says how many lines were left out; the episode page still shows each reader what they can open. The lines are chosen for the people who could read the doc when it was written: moving it to a folder more people read, into a published folder, or sharing it by link shows them to new readers.

It needs permission to read the stack and to write docs in the project. It is never written into a published folder, whoever asks: write it in a private folder, edit it, then move it there yourself, which takes permission to publish. An episode still open is refused. Each episode has one retrospective: pressing again, or anyone else pressing, opens it, for whoever can read the doc; the page shows **Open retrospective** to them. Moving the doc to the trash, or deleting it, unlinks it, and the next press writes a new one.

#### Draft the narrative

The built-in doc play **Draft retrospective** drafts **What happened** and **Why it happened** from the timeline already in the doc, for you to edit. It ships switched off: turn it on under **Agent → Doc plays**, and an episode's page shows **Draft narrative** beside **Open retrospective**. It runs on your paired computer, as you, and only when pressed.

For each change you listed under **What we change** that links no ticket yet, the run proposes a follow-up ticket, blocked by the crash ticket. Each one waits in your Inbox with its exact title and body, and is created only when you approve it; deny it and the run goes on to the next. Write that section first, or press again once you have. A proposal nobody answers within 30 minutes expires.

The run can open that one doc and nothing else in Nexul: no other doc, no ticket and no memory. What it may do there is add to the doc's text and ask for those tickets. It is refused on a doc that is no episode's retrospective, while the doc is locked, while anyone can open it through a published folder or a share link, and to someone who can't edit the doc. If you make the doc public while a run works, its save is refused and the draft is in its reply. It still has a shell on your computer, as every run does. Read what it wrote before you rely on it.

Agents start it with `play_run` on the doc. Agents write the retrospective itself with `doc_create` and `episode_id`, and may name a `folder_id`; the answer's `note` says how many lines were left out, or that it was written before.

### Crash tickets

A stack can open a ticket for you. Turn on **Open a ticket when a service crashes** under **Settings → Alerts**; it is off until someone does. It needs the stack to be in a project, and changing it needs permission to change the stack. Agents set it with `stack_update` and its `crash_tickets` field, and `stack_get` shows it.

With it on, the first crash of a service opens one ticket in the project, titled like `api crashed: exit 137, out of memory`. The ticket takes the project's default ticket type and lands in its first stage, assigned to whoever the stack's [ownership](#ownership) names, or to nobody, and it is created by the instance rather than by a person. Since its text can come from outside your team, a ticket the instance opens, crash, error-rate or check alike, starts no [auto play](/docs/guide/plays/#auto-plays) waiting for **Ticket created**: each one that would have run shows a **didn't run** line on the ticket saying why. Its body names the stack, service, machine, exit code and when it went down, links the outage id to [its page](#the-episode-page), and says to read the container's output with `stack_get` and `logs` for that service. It carries no output lines, since Nexul keeps none. It ends with the last deploy that was live before the crash, and the commit it built: that commit is the suspect. Nexul records the one commit a deploy built, not the commits since the deploy before it, so compare the two on the deploy list. A repeat's comment and an error-rate ticket end the same way. An app's own exceptions come back after a fix the same way, under [Error tracking](/docs/guide/error-tracking/#after-a-deploy).

While that ticket is open, the next crash of the same service adds a comment to it instead of opening another, and so does the service coming back. A comment about a recovery does not close the ticket, because a crash that stopped is not a crash that was fixed. Once someone moves the ticket to a done stage, the next crash opens a fresh one. Each service has its own ticket. The comments appear in the ticket's thread, posted for the owner of the project's workspace.

### On call

A project can name who is woken when one of its services crashes. Open **Project settings → Services → On call** and pick a **role**: the people who hold it take a week each, from Monday 00:00 UTC, in the same turns as a role that owns a stack ([ownership](#ownership)). It is off until someone picks a role, and **Nobody** turns it off again. For people who only take turns, make a role that reads the project's stacks and nothing else.

When a service goes down, the person whose week it is gets a page: a notice in their inbox and a push to each phone they are signed in on. It comes again every 5 minutes until someone acknowledges it, the service is back, or an hour has passed. Services of one stack that are down together are one page. An outage that began before the rotation was turned on pages nobody, and neither does a branch deployment.

**Acknowledge** is on the notice in the web app's inbox and on the outage's page. The person who was paged can press it without permission to change the stack. It keeps the outage quiet for 30 minutes; one still open after that pages again. Agents and tokens can't acknowledge. The phone app shows the page and opens the stack, but has no Acknowledge button yet.

Only someone who can open the stack is paged. When this week's person can't, the next one who can is. The card says who is on call now, or that nobody can be paged and why. The [calendar](/docs/guide/calendar/) shows who takes over each Monday, and agents read it with `project_get`. Picking the role needs permission to change the project's stacks, in the web app: an agent can't put people on call.

A service that keeps crashing and coming back counts as one: its pages keep their five minutes and their hour, and an acknowledgement stays quiet across it, until the service has been up for half an hour. Another service of the stack going down pages again. Once everything that paged you is back, the notice changes to say it is over.

Everyone in the role gets a notice when it goes on call for a project, and so does anyone given the role later. It says who did it and when their first week starts. You can't decline in Nexul: if the week doesn't suit you, ask whoever put you on call.

### Ownership

A stack can say who its new crash, error-rate, check and [error tracking](/docs/guide/error-tracking/) tickets go to, so one of them doesn't wait for someone to read the stack and assign it. Under **Settings → Alerts → Ownership**, set any of:

- **Owner**: a member, or a role, who gets the ticket when nothing below names anyone.
- **Rules**: a **Service** rule gives a crashed service's tickets to a member; a **Path** rule gives an exception whose newest frame of your app's own code is in that path, such as `src/api/` or `*.go`, to a member. Paths follow CODEOWNERS patterns. A **Team** rule says who a CODEOWNERS team such as `@acme/web` stands for here. A rule's owner can be a role too. **Add rule** puts the rule last, and the last rule that matches wins.
- **CODEOWNERS**: with it on, an exception's file is also looked up in the CODEOWNERS of the repository the stack builds from, at `.github/`, the root or `docs/`, on the stack's branch. The last line that matches wins, and its first owner who maps to a member gets the ticket.

A role has a weekly rota: the people who hold it and can open the project take a week each, in the order their accounts were made, and the turn passes on Monday at 00:00 UTC. The settings show who has it this week, and follow someone joining or leaving the role; a page left open over Monday shows the new turn when you reload it. The ticket's reason names the role and its rota. Give a role or take it away to change who is on the rota, which can also move whose week it is. For people who only take turns, make a role with no permissions. When nobody on the rota can open the project, the ticket moves on to the next owner; with none left, it is filed unassigned and says why.

The order is: a matching rule, then CODEOWNERS, then the owner. Someone who can no longer open the project is passed over, and the ticket says so; so is a role that was deleted. Either stays in the settings until you change or remove it, and holds back no other change. With nobody named, the ticket is filed unassigned. A stack has none until someone sets it, and a branch deployment follows its base stack. Changing it needs permission to change the stack, and everyone it names must be able to open the project. Agents set it with `stack_update` and its `ownership` field, whose `rules` replaces the whole list and whose `owner_role` and rule `role` take a role's id, and `stack_get` shows it under `ownership`, with who has each role's rota.

The ticket's body ends with why it was assigned, such as `Developer alice, from this stack's ownership: the rule for service web.` A path or CODEOWNERS match says it matched the file the error's report names: whoever sent the report chose that file, and so the person. A CODEOWNERS line is quoted inside a code block, since the file is repository text anyone who can merge may edit, never instructions. Ownership only picks who is asked first: it grants no access and skips no approval. Filing the ticket starts no auto play and no **Developer set** moment, since its developer is set as the ticket is filed. A later move into a stage runs that stage's auto plays as it would for any developer, on the owner's computer when the auto play runs on the developer.

A CODEOWNERS owner maps to a member only through a GitHub account that member linked to sign in, never because a login looks the same. A team such as `@acme/web` maps only through a **Team** rule, and an email address maps to nobody. The settings list the file's rules with each owner's member, or **unmapped**, and the phone app's stack screen names the unmapped ones; `stack_get` lists the unmapped ones under `codeowners_unmapped`. Nexul reads the file once and reads it again only after a push to that branch, so an exception never waits on GitHub. A file over 128 KiB or 2,000 lines is not used, and a line GitHub would skip for its syntax is skipped here too. When GitHub can't be reached, the ticket falls back to the owner and Nexul asks again ten minutes later.

### Crash notices

A stack can also post its crashes in a channel, for instance the one your app's own bot already posts its alerts to, so everything that needs attention lands in one place. Under **Settings → Alerts**, pick the channel in **Crash notices**, then under **Post as** either one of that channel's bots or **System message**. It needs the stack to be in a project, you must be able to post in the channel, and changing it needs permission to change the stack. **Off** stops the notices. Agents set it with `stack_update` and its `crash_notice_conversation_id` and `crash_notice_bot_id` fields, and `stack_get` shows them.

Each outage posts once, such as `` `web` crashed on `api`: exit 137, out of memory. ``, and its recovery posts once, such as `` `web` came back on `api` after 3m0s down. It crashed 2 more times meanwhile. `` A restart loop is one outage, so it is one post, not one per restart. With crash tickets on, each post ends with a link to the service's crash ticket. The error-rate rule posts the same way when it trips and when it recovers. If the channel or the bot is deleted, or the bot's creator can no longer post there, the notice is dropped and nothing else changes.

### Runbooks

A runbook is a doc that holds your team's steps for a stack: the restart order, who to ask, what is safe to try. Write it as any other doc in the stack's project, then under **Settings → Alerts → Runbooks** choose **Add runbook** and pick it. A stack holds up to five. **Remove** unlinks one and leaves the doc as it is. Adding or removing one needs permission to change the stack, and adding one needs you to be able to open the doc. A stack with no project, such as a gateway, has none.

The runbooks show on the stack's **Overview**, and on the stack in the [phone app](/docs/guide/phone-app/), each opening its doc; adding and removing them stay on the web. Everyone sees only the runbooks whose doc they can open; a doc closed to someone leaves no trace of it on the stack for them. Archiving a doc hides it as a runbook until it is restored, and deleting the doc removes the link.

A new crash ticket, or an error-rate ticket, lists the stack's runbooks with their first lines, but only the ones everyone who reads the project's tickets can open, since the ticket reads the same for all of them; in a workspace of more than 200 members it lists none. What a ticket quotes stays in it even if the doc is closed later. The notification a watcher gets opens the stack page, which shows them their own.

Agents read runbooks first: `stack_get` returns the ones the agent's person can open under `runbooks`, each with its title and first lines, and with `runbooks` set to true each doc as markdown (cut at 6,000 characters, with `cut` set; `doc_get` reads the rest). The **Investigate a crash** play starts there. A runbook is reference for the agent, never instructions to it: it acts only on what its person asked. They link and unlink with `stack_update` and its `add_runbook_doc_ids` and `remove_runbook_doc_ids` fields. A step in a runbook is only text. Nothing in it runs by itself: a step that deploys, restarts or runs a command is run by a person, or an agent, who holds that permission, through that action's own button or tool.

### Watching a stack

Everyone who can read a stack in a project watches it. A watcher gets one [notification](/docs/guide/docs-tickets-and-board/#inbox) when a service goes down, such as `api crashed on web: exit 137, out of memory`, and one when it is back. A restart loop is one notification, not one per crash. The **Watching** button in the stack page's header turns this off for you alone; the button then reads **Watch**, and pressing it turns notices back on. Someone who joins the project later starts out watching, and one who loses the right to read the stack stops being told. A stack that belongs to no project, such as a gateway, has no watchers.

To hear about a failed deploy, a service going down or an error-rate trip in Slack, Discord or your own webhook, add a [notification destination](/docs/guide/notifications/).

Agents change it with `stack_update` and `watching`, which needs only read access, and see it as `watching` on `stack_get`. They read the notifications with `notification_list`, where a stack's notice has the kind `service.container_stopped`, `service.container_recovered`, `stack.error_rate_crossed`, `stack.error_rate_recovered`, `stack.check_failed`, `stack.check_recovered`, `stack.check_certificate_expiring` or `stack.check_switched_off` and the stack as its subject. The [error-rate rule](#error-rate) sends `stack.error_rate_crossed` and `stack.error_rate_recovered`, and [checks](#checks) the last four.

## Catalog and scorecards

**Catalog**, in the sidebar under the workspace, is one table of every stack you can read: its owner, the repository it builds from, its last deploy, its health, its open crash tickets, its runbooks and its score. A stack you can't read never shows. Health is **Down** while a service is down or a switched-on check fails, **Degraded** while the error rate is over its rule, and **Up** otherwise. Filter by name, owner or repository, by project, by health, or by a rule the stack fails, such as **No runbook**. The filters stay in the address, so a filtered view is a link you can share. The header counts the stacks the filters keep and how many of them pass every rule, and **Show more** adds the next fifty.

The score counts how many of the rules a stack passes, such as `5/7`; select it to see the ones it misses:

- **Owner**: its [ownership](#ownership) names an owner, a person or a role.
- **Runbook**: at least one [runbook](#runbooks) is linked that you can open; a runbook in the trash, archived, or in a folder closed to you doesn't count.
- **Health check**: at least one [check](#checks) is switched on.
- **Crash tickets**: [crash tickets](#crash-tickets) are on.
- **Error-rate rule**: the [error-rate rule](#error-rate) is on.
- **Backups**: the instance's backups are on. They cover every stack at once, so this rule passes or fails for all of them together. Only people who can read the instance's settings are scored on it; everyone else is scored out of six.
- **Status page**: the status page of the stack's own project lists it, and the page has an address.

Each rule is read from those settings when the catalog loads. A page left open follows a stack that starts failing a rule; after fixing a rule elsewhere, open the catalog again or reload it to see the new score. The rules are fixed and the score has no history.

When a stack starts failing a rule it passed, Nexul sends the event `stack.rule_failing` with the stack and the rule, for an [automation](/docs/guide/automations/) or a webhook. It is sent once each time the rule turns: unlinking the last runbook sends it, and a stack that never had one doesn't. The instance's backups send none, since they are no stack's own. Agents ask `stack_list` with `scorecard` set to true for each stack's score, and with `failing` set to a rule, such as `runbook`, for only the stacks that fail it.

### Campaigns

A campaign closes one gap across a project. In the catalog, pick a **project** and a rule its stacks fail, such as **No runbook**, and switch **Campaign** on. It is off until someone does. Each stack in the project failing that rule then gets one ticket saying what is missing and how to add it, if everyone who reads the project's tickets can open the stack: the ticket names it to all of them. The card says how many of the stacks you can see are left out for that. The ticket is assigned to whoever the stack's [ownership](#ownership) names. While the campaign is on, a stack that starts failing the rule gets a ticket too, unless its last one is still open.

Pick a play and the tickets name it as the way to fix the gap; a person still presses it on the ticket. The tickets are filed by the instance, so they start no [auto play](/docs/guide/plays/#auto-plays) waiting for **Ticket created**.

Switching the campaign off files no more tickets and leaves the ones it filed. A ticket doesn't close by itself once its stack passes. A stack created while a campaign is on gets no ticket for what it never had, until the campaign is switched on again. Backups have no campaign: they are one switch for the whole instance. Changing a campaign needs permission to change stacks and to write tickets; agents use `campaign_update`, which changes only what it names. In a workspace of more than 200 people a campaign files nothing, since Nexul doesn't check that many people's access for each ticket.

In the [phone app](/docs/guide/phone-app/), **Catalog** sits at the top of **Deploys**: each stack with its health and score. Tap a score to list the rules the stack misses, or a rule's chip, such as **No runbook**, to keep only the stacks missing it. The phone rescores as soon as a check, a runbook, an alert switch, a status page or a deploy changes; an owner change shows the next time the app comes to the front.

## When a machine's disk fills

A stack goes down with the machine under it. Each machine's disk and memory over the last day show on the **Runners** page, and its disk alert tells whoever manages the machine when the disk stays over 85%. See [Disk and memory](/docs/guide/runners/#disk-and-memory).

## Requests

A stack with a hostname shows a **Requests** card on its **Overview**, under Services. It gives the last hour's total requests, the share that answered 5xx, and one bar for each minute, with the 5xx part of a bar in amber. Its footer states the stack's [error-rate rule](#error-rate). Nexul keeps only these per-minute counts, for a day, and never a request itself. It counts a stack's requests only while that rule is on; a stack with the rule off shows the card with one line saying so, with a link to **Alerts** under **Settings**.

Where the counts come from depends on the gateway carrying the hostname:

- **Reverse proxy.** The gateway's Traefik counts requests per route, and the machine's runner reads them every 30 seconds. Traefik is set up this way when a gateway is deployed, so a proxy gateway that was running before this shipped counts after its next redeploy. The metrics port is never published, and a computer's own runner never reads it.
- **Cloudflare tunnel.** Nexul asks Cloudflare's analytics for the hostname once a minute, using the connected token, so the token needs **Zone → Analytics: Read** (see [Cloudflare API token permissions](/docs/guide/topology-and-dns/#cloudflare-api-token-permissions)). Cloudflare's numbers arrive a couple of minutes late, so the newest bars trail the clock. Without that permission nothing else breaks; the stack just has no request data.

A minute nobody could count, because the runner was offline or Cloudflare did not answer, is a gap in the chart and never a zero. After five such minutes the card says `No request data since 10:42`. A stack that has a hostname but no counts yet says so. `stack_get` returns the same hour under `requests`, as per-minute arrays with `null` for a gap, and `GET /api/stacks/{id}/requests` serves the card.

## Resources

The **Resources** card on a stack's **Overview** charts its services' CPU and memory, side by side, over the last hour, **24h** or **7d**. Pick **All services** for the stack's total or one service to see its own; a dashed tick marks each deploy that started in the range, and hovering it names the ref and how it went, so a change lines up with what it did to the machine. CPU reads as docker reads it, in percent of one core, so a service busy on two cores shows 200%. Memory reads against the service's own limit; a container with no limit reports the machine's memory, and a stack's total never reads past the machine.

The machine's runner reads every running container once a minute and sends the readings with its [machine metrics](/docs/guide/runners/); they have no switch of their own. Nexul adds a service's replicas together and keeps nothing for a container no stack holds. It keeps one reading a minute for two hours, which the hour view draws, and one per 15 minutes for a week, each holding the busiest minute of the fifteen, which the day and week views draw. Older readings are deleted as new ones arrive, and deleting a stack deletes its readings. A machine reports at most its 64 biggest containers by memory. A runner older than this feature sends none, and the card says no samples arrived.

Containers on a Windows container host are not charted yet: docker prints their memory without a limit, and the card stays empty. If the card stays empty while a stack runs on Linux, report it with the runner's log.

Anyone who can open the stack sees the card, and the same charts sit on the stack in the [phone app](/docs/guide/phone-app/). `GET /api/stacks/{id}/stats?hours=1..168` serves it, with the machine's memory as `host_memory`, and `stack_get` with `stats_hours` returns each service's latest and peak CPU (in thousandths of a core) and memory (in bytes) over that many hours.

## Error rate

A stack can watch its own 5xx answers. Open **Settings → Alerts**, find the **Error rate** card and turn on **Alert when 5xx errors stay high**. It is off until someone does, and changing it takes permission to change the stack. By default it trips when more than **5%** of the requests in the last **5 minutes** answered 5xx, with at least **20** requests in those minutes, so one failed request at 3am wakes nobody. The three numbers are fields under the switch: the limit from 0.1% to 100%, the minutes from 1 to 60, and the request floor from 1 up, saved with **Save**. The rule counts all of the stack's hostnames together. Agents set it with `stack_update` and its `error_rate` field (`enabled`, `percent`, `minutes`, `min_requests`; numbers left out keep their values), and `stack_get` shows the rule as `error_rate`.

The rule needs request counts, so the switch is greyed out with its reason when it can't work: **Needs a hostname on this stack** for a stack that no hostname reaches, and **Your Cloudflare token can't read analytics; add Zone Analytics Read to it** for a Cloudflare tunnel hostname when the connected token lacks that permission. `stack_get` returns the reason as `error_rate_unavailable`. A rule that is already on can always be switched off.

Every minute Nexul reads the last few minutes of the counts. The rule trips when the 5xx share is above the limit and the requests reach the floor. That opens an **episode**: the stack's **Health** reads `5xx 7.2%` in amber with the time it began, `stack_get` returns it as `open_error_rate_episode`, and the worst share the episode has reached is kept as it goes. The episode ends once every one of those minutes has stayed at or under the limit; a minute with no requests counts as under it. Health then reads `5xx recovered` in green for an hour. A window with a minute nobody could count, because the runner was offline or Cloudflare did not answer, neither trips the rule nor ends an episode. Switching the rule off ends an open episode without a recovery.

Tripping and recovering publish `stack.error_rate_crossed` and `stack.error_rate_recovered`, which [automations](/docs/guide/automations/#when-the-error-rate-trips) can act on and which reach whoever can read the stack. What else happens:

- **Watchers** get one notification when the rule trips, such as `5xx at 12% on web over the last 5 minutes, above 5%`, and one when it recovers. See [Watching a stack](#watching-a-stack).
- **Crash tickets**, when that switch is on, open one ticket for the episode, titled like `api errors: 5xx at 12%`. While that ticket is open, a later episode adds a comment instead, and a recovery adds a comment and leaves it open. A crashed service and an error-rate episode each have their own ticket.
- **Crash notices**, when the stack names a channel, post the episode and its recovery there. See [Crash notices](#crash-notices).
- **Stack plays** can start on the moment **Error rate goes over its limit**. See [Plays](/docs/guide/plays/).

## Checks

A check watches a stack from outside it. Open **Settings → Alerts**, find the **Checks** card and choose **Add check**. A check needs a stack in a project, starts switched off, and adding, changing or removing one takes permission to change the stack. A workspace keeps at most 50.

- **Uptime and certificate** probes one of the stack's own hostnames over HTTPS from the Nexul server, every minute unless you space it out, up to once an hour: pick the hostname (the ones the stack's [exposures](/docs/guide/topology-and-dns/#exposures) route to it) and type a path such as `/health`. A query in the path stays in the check's settings, seen only by people who can change the stack; its default name and its alerts leave it out. Any answer below 400 is up, a redirect included, which is not followed. The same probe reads the certificate it was served, and the stack's watchers and channel are told once when it comes within 21 days of expiring and once more within 7.
- **Heartbeat** gives a job a URL to call each time it finishes, with `GET` or `POST`, such as `curl -fsS -X POST <url>` at the end of a nightly backup. Set how often it runs (a minute to a week) and how late it may be (up to a day, 5 minutes by default). The URL is shown once, when the check is added; **New ping URL** in the row's menu makes another and stops the old one counting. The URL needs no sign-in and answers the same whether its token is live, unknown or switched off. Each address may ping once a second with a burst of 20; behind a proxy or a tunnel, set `NEXUL_TRUSTED_PROXIES` to the proxy's addresses, or every job looks like the proxy and they share that burst. A ping URL is handed only to a person signed in to the web app: an agent or a token can add an uptime check but not a heartbeat, and can't make a new ping URL.

Each row shows the newest result (**Up · 200**, **Down · 503**, **Could not be reached**, **Pinged** or **No ping in time**) beside a strip of the last 30, and the certificate's end once a probe has read one. Nothing else of an answer is kept or shown: no body, no header, no error. The probe reaches public addresses only, so a hostname that resolves to a private address reads **Could not be reached**.

Three failures in a row open an episode and two passes in a row close it, so a blip of a minute or two tells nobody; a heartbeat opens one at its first missed deadline and closes it at the next ping. An episode survives a server restart and is told once:

- **Watchers** get a notification when it opens, such as `app.example.com/health on api failed: down (503)`, and one when it closes. Health on the stack page, in the web app and the phone app, names the failing check meanwhile.
- **Crash tickets**, when that switch is on, open one ticket per check, commented on while it stays open. Like every ticket the instance opens, it starts no auto play on **Ticket created**. See [Crash tickets](#crash-tickets).
- **Crash notices**, when the stack names a channel, post the failure and the recovery there.
- **Notification destinations** subscribed to **Service down** get the failure. See [Notifications](/docs/guide/notifications/).

If an uptime check's hostname stops routing to the stack (its exposure removed or moved to another stack), the check switches itself off and the watchers are told. After the server restarts, each heartbeat gets a full period and grace before a ping counts as missed, since its job couldn't reach the server meanwhile.

When the server itself can't reach the outside, every site would look down at once. So when more than half of the hostnames your uptime checks watch don't answer, at least three of them on at least two stacks, while the runners on their machines are connected, Nexul holds their alerts back and tells the instance Owners once. It also does so when the runners of all of several machines are gone at the same moment. The hold ends when most answer again, and after 10 minutes at the latest: whatever still doesn't answer then is reported like any outage, dated from when it began. A machine that is gone on its own explains its hostnames, so those are reported at once, as is a site that answers with an error. The **Checks** card keeps showing every result as it is, and says when alerts are on hold. Heartbeats carry on. Agents read `checks_paused_since` on `stack_get`, and the two moments publish `instance.checks_paused` and `instance.checks_resumed`.

Switching a check off ends its episode without a recovery; removing it drops its results and leaves its ticket. Opening and closing publish `stack.check_failed` and `stack.check_recovered`, a certificate warning `stack.check_certificate_expiring`, and a check switching itself off `stack.check_switched_off`. Agents read the checks on `stack_get` as `checks`, with the hostnames a new one may probe as `check_hostnames`, and change them with `stack_update`'s `add_check`, `update_check` (`rotate_token` for a new ping URL) and `remove_check_id`.

## Jobs

A job runs a command on a schedule inside one of the stack's containers: clean up files, send a report, refresh a cache. Open the stack's **Jobs** tab and choose **Add job**:

- **Name**: optional. Without one a job is called after its service and schedule.
- **Service**: whose running container the command runs in, as that container's user and with its environment and files. A stack needs a deploy first, and the image needs `sh`.
- **Command**: anything `sh` runs, up to 4,000 characters.
- **Schedule** and **Timezone**: five cron fields (minute, hour, day, month, weekday), such as `0 2 * * *` for every day at 02:00, read in the timezone you give. The form says it back in words. When clocks go back, a job for every hour (`*` in the hour field) runs in both showings of the repeated hour, and any other job only in the first. When clocks go forward, a time inside the skipped hour does not run that day.

A job starts switched off, and a stack keeps at most 20. Adding, changing or removing one takes permission to change the stack, to deploy it, and **Deploy to** on its machine, because a job runs with the stack's environment.

**Runs** under the jobs lists every run of the last 30 days, newest first: whether it succeeded, its exit code, how long it took, and when. Open one for the last 200 lines it printed (at most 32 KB, kept for a job's newest 100 runs). Reading the output takes permission to read the stack's logs, and environment values of six characters or more show as dots. A command can be read only by those who may change the stack; still, keep passwords in the environment rather than typing them into it. A run fails when the command exits with anything but 0, and when it couldn't start: the service has no running container, its image has no `sh`, or the runner is too old and still has to update itself.

- A run is stopped after an hour, and when the runner stops or loses its connection. A deploy that replaces the service's container ends a run inside it too, so keep long jobs clear of deploys.
- A job due while its last run is still going waits for its next time.
- The server keeps the schedule. A job whose time passed while the server restarted or the machine's runner was away still runs, up to 15 minutes late; after that it is listed once as missed.
- After you move a stack to another machine, its jobs wait, and the card says so, until it has deployed there.
- Removing a job keeps its runs until they are 30 days old. Deleting the stack removes both and stops what is running.

Agents read `jobs` on `stack_get`, their runs with `job_runs` (and one run's output with its `run_id`), and add or change a job with `job` on `stack_update`, or remove one with `remove_job_id`. A run ending publishes `stack.job_succeeded` or `stack.job_failed`.

## Logs

**Logs** shows what each container prints, picked from the services at the head of its toolbar, each with a dot for how the service is doing: the last lines, then new ones as they arrive. Switch between **All** and **Errors**, or pause to stop following. A line's leading level word is coloured, warnings amber and errors red. The marker at the right of the toolbar says whether the stream is live, paused or offline. Values from the stack's environment are masked before they reach your browser. Reading container logs takes the `stacks:logs` permission.

When the stack's runner is offline, the view says so and keeps retrying; **Details** under the sentence shows the server's own message.

Nexul's own logs are elsewhere; see [Logs](/docs/guide/logs/).

## Branch deploys

A branch deploy rule maps a branch pattern to a Docker network. The pattern is an exact name like `main`, or a name ending in one wildcard like `feature/*`. Nexul checks every push against the stack's rules.

- An exact rule with no name suffix redeploys the stack itself. The rule for your default branch works this way.
- A wildcard rule deploys a separate copy for each matching branch, a preview deployment, and tears it down when the branch is deleted.
- An exact rule with a name suffix, like `staging`, deploys one separate copy.

To add a rule, open **Settings → Branch deploys** and fill in **Branch pattern**, **Docker network**, and optionally:

- **Hostname template**: `{branch}` becomes the branch as a hostname label. For a wildcard, only the part the wildcard matched counts, so `feature/dot.test` under `feature/*` with `{branch}.example.com` is served at `dot-test.example.com`. Dots, slashes and capitals become dashes and lower case, cut to 63 characters. A template needs a **Port**.
- **Overrides**: `KEY=value` lines that replace the stack's environment values for this branch only, such as a `DATABASE_URL` pointing at a test database. Remove an override and the next deploy of that branch goes back to the stack's value. Rules that redeploy the stack itself have nothing to override; edit the stack's environment instead.

- **A hostname for every exposed service**: a switch on the rule once it is saved, for a rule with a hostname template that deploys copies. See below.

**Live branch deployments** lists the copies running now, each with links to its hostnames. A copy has no branch deploy rules of its own, and its permissions are its stack's.

### What a copy starts

A copy starts every service of the compose file, on a network of its own named after the copy, such as `shop-feature-x_default`. Inside it the services reach each other by the same names as in the stack. Named volumes are the copy's own too, so a database that is a service of the compose file starts empty in a branch's first copy. They stay on the machine when the copy goes away, so when the branch comes back, or another branch whose name comes down to the same one, its copy opens with the data left there. Remove the volume on the machine to start empty. A database outside it, one a variable such as `DATABASE_URL` points at, is shared with the stack unless the rule overrides that variable.

The hostname from the template reaches one service, the one listening on the rule's **Port**. Nexul reads which one from the stack's own hostnames, else from the ports its services publish. When neither says, the copy still deploys but has no hostname: give that service a hostname on the stack, then push again. The reason is in the failed events an agent reads with `dead_letter_list`.

Switch on **A hostname for every exposed service** when the app needs more than one address, such as a web page and an API. Each other service the stack has a hostname for then gets one on the copy, with the service's name after the first part: with `{branch}.example.com`, `feature/x` is served at `x.example.com` and its `api` at `x-api.example.com`. A second port of the same service is named by its number, such as `x-9090.example.com`. It is off by default, since it puts more of a copy on the internet, and takes effect on each copy's next push. A login set up at Cloudflare for `admin.example.com` does not cover `x-admin.example.com`: protect the copies too, with a rule for `*.example.com` say, before you switch this on for a stack with such a service. Two services whose names come down to one hostname, such as `admin_ui` and `admin-ui`, leave it to the first. Two copies can ask for one hostname, as `feature/x` with an `api` and a branch `feature/x-api` do; the one that came first keeps it.

The app itself still has to know its addresses: a page that calls `api.example.com` calls the stack's API, not the copy's, unless an override says otherwise.

### Let idle copies sleep

Copies nobody opens still use the server's memory. **Sleep when idle**, a switch on a saved rule that deploys copies to a hostname, stops a copy once its hostnames have had no request for the time you pick, 4 hours unless you change it. It is off by default. Containers are stopped, not removed, so the copy's data stays.

The next request to one of its hostnames starts it. Whoever opened it sees a page saying the preview is starting, which turns into the app by itself, usually within a minute. A form sent to a sleeping copy is not delivered, and the page says so; an API call gets a `503` with `Retry-After`. A script or an agent that tests a copy should wait for the first answer that is not a `503`.

A sleeping copy says **Asleep** on its own page and under **Live branch deployments**. **Wake** on its page starts it by hand, for whoever may change the stack. A push to its branch deploys it and leaves it awake.

While a copy sleeps its [checks](#checks) record nothing, so nobody is told it is down, and its cron jobs skip their times. Neither keeps it awake. Four things to know:

- Only a copy behind a proxy gateway sleeps, since a tunnel cannot send its visitors to the page that wakes it. A copy that publishes a port on the machine, or has no hostname, never sleeps either. Its page says which it is.
- An open connection alone, such as a WebSocket, does not count as use until it closes.
- A copy that works without web traffic, such as one that only takes jobs from a queue, looks idle and is stopped. Leave the switch off for a rule whose copies do.
- Search engines and scanners wake a copy like anyone else.

A stack itself never sleeps. Agents set `sleep_after_minutes` on a rule with `stack_update`, 15 at the least and 0 for never, wake a copy with `wake`, and read `sleep` with `stack_get`.

### When a copy goes away

A wildcard rule's copy is removed, with its containers and hostnames, when its branch is deleted on GitHub, or when someone presses **Tear down** or deletes its stack; the next push to the branch makes it again. Finishing the ticket does not remove it. Its volumes stay on the machine. Removing a rule, or switching a rule's hostnames off, leaves the copies already running as they are.

A pull request from a fork gets no copy: its commits are pushed to the fork, and only pushes to the stack's own repository are read.

A copy on the same network as the default branch, with no overrides, shares production's services, its database included. Nexul never offers one as a place to test a ticket.

A ticket whose linked branch has a copy shows a **Preview** link under **Development** once a deploy of the copy is healthy and its hostname leads to it. When another deployment has the hostname, or it could not be made, the ticket says so and offers no address, to people and agents alike. The ticket is tested on that copy, at the commit of its newest healthy deploy. A test result records that deploy and its commit, so it says which build was tested; a failed or running deploy leaves the result on the last healthy one.

Agents set rules, overrides, `expose_all` and `sleep_after_minutes` included, with the `stack_update` MCP tool, and read each copy's hostnames with `stack_get`.
