---
title: Create and set up a stack
description: Make a stack from a repository or a ready-made template, set its environment, decide who may see and deploy it, and delete it.
sidebar:
  order: 6
---

This page is about the [stack](/docs/guide/stacks-and-deploys/) itself: where it comes from, its variables, who may touch it, and how to remove it. To ship it, see [Deploy and roll back](/docs/guide/deploying/).

## Creating a stack

There are four ways:

- **From a repository.** The project wizard picks the repository, finds its compose file or Dockerfile, or [builds it without one](#without-a-dockerfile), asks for the machine, environment values, a hostname and branches, then deploys. See [Creating a project](/docs/guide/projects-and-repositories/#creating-a-project) for each step.
- **From a template**, below, for a service you did not write.
- **From a template repository**, [below](#a-service-from-a-template-repository), for a new service of your own that starts from your team's starter.
- **From containers already running** on a machine. See [Importing what's already running](/docs/guide/runners/#importing-whats-already-running).

### Without a Dockerfile

A repository with neither a Dockerfile nor a compose file is built by [Railpack](https://railpack.com), which knows Node, Bun, Python, Go, PHP, Ruby, Java, Rust and more. Pick the machine in the wizard's **Service** step, and Nexul reads the repository there and shows the language, the build and start command and the port. An empty field is filled in again on each build, so write only what you want to change.

- **Port**: your app is given it as the variable `PORT` and has to listen there. A `PORT` of your own in the stack's environment wins.
- **Variables the build may read**, a field under **Settings → Environment → Build** once the stack exists: the build sees none of the stack's variables but those you name, such as `NPM_TOKEN`. Their values stay out of the image's layers and show as `***` in the log. A value the build writes into its own output, such as a browser bundle, is in there for all to read.
- **Name a Dockerfile**: for one the scan did not find.

Change any of it later under **Settings → Environment → Build**, then deploy. If the repository has a `railpack.json`, what it sets goes before the stack's own fields, and a deploy that finds the two at odds says so.

**A Dockerfile wins.** Once a commit has one at the top of the repository, the deploy uses it, and the stack's page says so. A compose file there ends the deploy instead, with the running version untouched: make a new stack from it, or move it into a folder if it is only for development.

**When it can't**, the deploy fails and says why:

- Railpack does not recognise the repository, or finds no command to start it. The log lists what it looked for.
- The machine's Docker is older than version 23 or has no buildx. Install `docker-buildx-plugin` from Docker's packages, or `docker-buildx` from Ubuntu's and Debian's.
- The machine has no internet. Every such build needs it.
- The runner has not updated itself yet.

The image has no healthcheck, so a deploy [restarts the container in place](/docs/guide/deploying/#deploys-without-downtime).

Agents read the plan with `repository_scan` and `machine`, create the stack from the candidate with `stack_create`, and change a part with `stack_update` and `build_source.railpack`. The phone app shows these stacks but can't change how they build.

### From a template

For a database next to your app and the like, choose **New service** in the project's **Settings → Services**, then **Start from a template** at the foot of the step it opens on. Ten templates ship with Nexul: PostgreSQL, MariaDB, Valkey (works with every Redis client), RabbitMQ, NATS, Umami, Uptime Kuma, Mailpit, Adminer and Gitea. Each names an exact image version, and none needs a licence or an account.

Pick one, name the stack, choose the machine and press **Create & deploy**. The form shows the template's images, its port, what a backup means for it and what to do first, and asks for its values:

- **Secrets**: leave a password empty and Nexul generates one. Whoever can change the stack reads it under **Settings → Environment**. A password you type takes 8 to 200 letters, digits and `. _ ~ -`.
- **Join a Docker network**: a new stack is reachable only on its own network, `<name>_default`. Give your app's network, such as `web_default`, and the app reaches the service by the stack's name, for example `my-db:5432`. The network must exist already.
- **Host port**: opens the service on the machine itself, to everyone who can reach the machine. Leave it empty unless something outside Docker needs it. For a hostname, add an [exposure](/docs/guide/topology-and-dns/#exposures) as for any stack.

The last two can be changed later as `APP_NETWORK` and `HOST_PORT` in the environment, followed by **Deploy**. Changing a database's password there does not change it inside a database that already has data; change it in the database too. For backups and the connection string, see [Databases](/docs/guide/databases/).

If the stack was made but its first deploy could not start, the form says so and offers to deploy it again.

**Its version stays put.** The stack keeps the compose file it was made with, so a newer Nexul never changes the version it runs. To move to another image, or change anything else in the file, put a compose file in a repository and use **Attach repository** on the stack's page. Give it the same service and volume names to keep the data.

**Its data outlives it.** Deleting the stack leaves its volume on the machine, named after the stack, such as `my-db_data`. A new stack from a template never takes over such a volume: its first deploy is refused. Give the new stack another name, or have someone who knows the data is not needed run `docker volume rm my-db_data` on the machine, then deploy again.

Agents list the templates with `stack_list` and `templates`, and create a stack with `stack_create` and `template`, with the values in `env`. The phone app shows these stacks but can't create or deploy them.

### A service from a template repository

When your team starts services from a starter kept as a [template repository](https://docs.github.com/en/repositories/creating-and-managing-repositories/creating-a-template-repository) on GitHub, one form makes the new repository, attaches it to the project, makes its stack, deploys it and gives it a hostname. Choose **New service** in the project's **Settings → Services**, then **Start from a template**, then **Your own code**.

1. **Template**: search for the template repository, or type someone's public one as `owner/name`. It needs a compose file or a Dockerfile.
2. **Settings**: the GitHub account and name of the new repository, private unless you pick **Public**, the machine, and a subdomain and zone if it should answer somewhere. The stack takes the repository's name.
3. **Review**: what will be made, in order, and what stands in the way. Nothing exists yet.
4. **Make it**: each step shows whether it waits, is done or failed, with the reason.

**A step that fails stops it there.** What is ticked stays. Fix the reason and press **Carry on**: the rest is done with the same answers, and nothing is made twice. An unfinished one waits under **Not finished** on the first step, for you alone. **Dismiss** forgets it and deletes nothing. A finished one is forgotten when you start another; Nexul never deletes a repository.

**What it takes.** Creating projects in the workspace, managing this one, changing and deploying its stacks, **Deploy to** on the machine, and DNS write for a hostname. All of them are checked before the first step. The repository is made with your own [GitHub sign-in](/docs/guide/github-app/#whose-repositories-you-see), so GitHub's own rules about who may make one in an organisation hold too, and only in an account the workspace already uses: one with a repository attached to a project there.

**The GitHub App needs one more permission**, Administration, which also allows deleting repositories. The form says so when it is missing, who gives it and where; [what Nexul does with it](/docs/guide/github-app/#administration-for-new-repositories). Nothing else in Nexul needs it.

- When the App sees only selected repositories of the account, you may have to add the new one there. The form links to the page.
- When the template has an `.env.example` that names variables, the stack is made and not deployed. Set them under **Settings → Environment**, then deploy.
- A repository of that name that exists already is never taken over. Pick another name, or add it as a service the usual way.

Agents do the same with `service_create`: `plan` returns the review, and the `id` of a stopped one carries it on. It uses the GitHub sign-in of the person they act for. Automations can't. The phone app has no form for it.

## The stack page

Open a stack from its project's services, or from its node on **Topology**. Above the tabs, a status strip reads:

- **Health**: what is down, over its error-rate rule or failing a check now, and how long ago the runner last looked when that was over an hour ago.
- **Last deploy**: how the latest deploy went and when, never how the stack is doing. Under it, **live** names the image that runs now.
- **Requests**: the last hour's total and its 5xx share.
- **Hostnames**.

| Tab | What you do there |
| --- | --- |
| **Overview** | See each service's image, status and how it is reached, which are down, the [runbooks](/docs/guide/outages/#runbooks), and the [requests and resources](/docs/guide/stack-health/) |
| **Deploys** | Every build and deploy, newest first, with its log, which is kept for 45 days; **Failed** narrows the list |
| **Jobs** | [Commands on a schedule](/docs/guide/stack-jobs/) and how each run ended |
| **Vulnerabilities** | [Known vulnerabilities](/docs/guide/vulnerabilities/) in the images it runs, and what fixes them |
| **Database** | [Backups and the connection string](/docs/guide/databases/), on a stack made from the PostgreSQL or MariaDB template |
| **Logs** | [Read each container's output](/docs/guide/stack-health/#logs) live |
| **Errors** | [What the app reports going wrong](/docs/guide/error-tracking/), grouped |
| **Settings** | **Environment**, which also holds how it is built and its [Nexul access](/docs/guide/api-and-tokens/#a-token-for-an-app-you-deploy), **Alerts**, **Exposures**, **Branch deploys** and **Danger zone** |

**Logs** and **Errors** show only to whoever may read the stack's logs.

The containers table is read-only. To change a container, change the compose file or Dockerfile and deploy again.

### A terminal inside a container

A running service's row on **Overview** has a terminal button beside its logs. It opens a shell inside that container: `bash`, or `sh` when the image has no `bash`, as the image's own user, with the container's environment, secrets included. Ctrl+C, Tab and full-screen programs such as `top` work as in [a machine's terminal](/docs/guide/runners/#commands-on-a-machine).

It takes the same as a terminal on the machine, because a shell in a container can do whatever its person types:

- **Run commands** on the machine the stack runs on, besides being able to open the stack. Being able to deploy the stack is not enough. Without it the button isn't there, and the API answers with the right that is missing.
- Both switches: the runner's own (`sudo nexul shell on <runner>` on the machine) and the machine's **Run commands from Nexul**. While the machine's is off the button is locked and says so.
- A runner on the machine that is connected and up to date. An older one is refused; it updates itself, then try again.

A stack moved to another machine opens one once it has deployed there, and a container that belongs to another stack is refused.

An image without a shell, such as one built from `scratch`, can't open a terminal, and Nexul says so. When a service runs several containers, the terminal opens in the one its logs come from.

The terminal ends, with everything started in it, background programs included, when you close the dialog, after 30 minutes without typing, after 12 hours, or when you lose **Run commands** or the stack, or the machine's switch goes off. A deploy that replaces the container, a restart, or a branch copy going to sleep ends it too; the dialog then stays open and says why, with what was printed still in it. If the runner is killed outright, what runs in the terminal can stay in the container until the container stops.

Anything you change in the container is gone with the next deploy, unless it is in a volume.

Each terminal is on the machine's record, under **Commands…** on **Runners**, with who opened it, when, how it ended and which container it was in. What it printed is kept for 30 days, with the values of the stack's environment of six characters or more hidden. Any other secret you print, such as one from [a secrets manager](/docs/guide/external-secrets/), is readable to everyone who holds **Run commands** on the machine. What you type is not kept. Agents run one command in a container with [`command_run`](/docs/guide/mcp-server/), its `stack_id` and `service`, under the same right.

## Environment

**Settings → Environment** lists the stack's variables, a name and a value each. Values show as dots until you click the eye at the head of the value column. Edit a value, **Add variable**, or remove a row with the **×** beside it, then **Save**. Emptying a value keeps the variable with an empty value.

**Saving doesn't redeploy.** The running containers keep their old values, and the next deploy starts with the new ones. **Deploy now**, beside **Save**, ships it at once. It takes `deploys:write`.

- Changing the environment takes `stacks:write` on the stack. Someone who can read the stack but not change it sees the names and never the values, on the page and over the API.
- A stack built from a Dockerfile also gets these values at build time: each variable the Dockerfile declares with `ARG` is passed as that build argument. One it does not declare stays out of the build. Without a Dockerfile, [you name them](#without-a-dockerfile).
- Two people editing at once: the page shows the other person's save when it arrives, and saving replaces the whole environment with what your page holds.
- A change reaches live updates, webhooks and automations as the names only.
- **Nexul access**, under the variables, gives the app a token of its own for this project: see [A token for an app you deploy](/docs/guide/api-and-tokens/#a-token-for-an-app-you-deploy).
- A value can also be a 1Password reference, read by the runner at deploy: see [External secrets](/docs/guide/external-secrets/).

Agents list a stack's variables by name with `stack_get` and set and unset single ones with `stack_update`. A value never leaves the server over MCP, whatever the caller may do.

## Who can see and deploy a stack

A stack follows its project: whoever is in the project gets what their roles allow on its stacks. To narrow or widen that for one stack, such as letting only one role deploy production, right-click the stack in its project's services, or open **⋯** on the stack page, and pick **Permissions…**. It shows only to someone who holds `stacks:write` on the stack.

The panel sets **Read**, **Write**, **Delete** and **Read container logs** on the stack, and **Read** and **Write** on its deploys, for a role or a person, each as **Allow**, **Fallback** or **Deny**; see [how the three work](/docs/guide/people-and-access/#permissions-on-a-project-a-folder-a-doc-or-a-play). They beat the project's rules, and reach the stack's branch copies, which have none of their own.

Deny **Read** on a stack for a role and the stack is gone from that role's lists, Topology and live updates, deploys included, and its link answers not found. A refused deploy names the rule that refused it, such as `deploys:write required (Denied on stack production for role Developer)`. Deleting a stack deletes its rules.

The instance's own stacks, a gateway's, carry no rules: seeing one takes **See** on its machine and reading DNS, and deploying one takes **Deploy to** on its machine and writing DNS. Agents set the same rules with `permission_overwrite_update` and `resource_type: stack`.

## Which machines a stack can use

Putting a stack on a machine takes **Deploy to** on that [machine](/docs/guide/runners/#who-sees-a-machine), beside the stack permissions above. It is checked when you create or move a stack, import containers or set up a gateway, and again on every deploy you start. Without it a stack page hides its deploy actions, or shows them dimmed with `No Deploy to on machine <name>` for a role set to show locked actions.

Taking someone off a machine stops their next deploy there. Deploys Nexul starts itself, after a push to a branch with a deploy rule, keep running. A stack on a machine you can't see still shows that machine's name, as plain text with no link.

### Move a stack to another machine

An agent moves one with `stack_update` and `machine`; the web app has no control for it. Nothing happens until the next deploy: the stack goes on running where it is, and its [jobs](/docs/guide/stack-jobs/) wait. That deploy builds or pulls its images on the new machine and starts it there.

**The old copy is stopped once the new one is healthy.** The first healthy deploy on the new machine stops the containers the stack left on the old one, and its log says which. Nothing is removed: the containers and their volumes stay there, and you remove them by hand when you no longer need them, with `docker rm -f <container>` or `docker compose -p <stack> down`. Deleting the stack later removes only those on the new machine.

- When the runner of the old machine isn't connected, it happens once it is, unless the stack has moved back by then.
- While visitors still reach the old copy, it goes on running, and the log names the hostnames: the stack's own through a gateway on the old machine, another stack's that points at one of its containers, or a tunnel's own hostname that does. A gateway can't reach a container on another machine. Expose the stack through a gateway on the new machine and remove the old route; the next deploy then stops the old copy. A stack that is a gateway itself stays up on the old machine until you delete that gateway.
- Nexul can't see a route it didn't make, such as a proxy you run by hand a DNS record to a port on the old machine, or a tunnel that calls the machine by another name than its name in Nexul. Move those before you deploy: they go dark when the old copy stops.
- Only containers that show Nexul started them for this stack are stopped. Others of its name go on running, and the log names them: ones you imported and never deployed there, a project you run by hand, and all of them if you changed the machine's stack folder since.
- A service with `restart: always` in its compose file starts again when Docker does, after a reboot for example. Remove its container by hand.

Volumes don't move either, and the stack's old images stay on the machine it left. For a database made from a template, [restore a backup](/docs/guide/databases/#when-the-stack-changes) on the new machine.

## Changing between compose and a single container

A stack runs either a compose project or one container, and that is fixed once it has deployed: a deploy or a delete of the one kind never removes what the other started, so the old containers would run on beside the new ones. **Attach repository** says so when the file you pick is of the other kind, and `stack_update` and a [stacks file](/docs/guide/stacks-file/) are refused with the same reason. A deploy under way counts, one that failed after starting its containers counts too, and so does a [branch copy](/docs/guide/branch-deploys/) that has deployed. A stack that never got that far can still change.

To change one that has deployed:

1. Make a new stack from the repository, under another name, and deploy it.
2. Move the hostnames: **Unexpose** each on the old stack, then **Expose** it on the new one.
3. Delete the old stack. Its volumes stay on the machine, so copy the data over first if the new stack needs it.

## Deleting a stack

**Delete stack**, under **Settings → Danger zone**, removes the stack, its hostnames' routes and its services from Nexul, and keeps its deploy history. A hostname you have since routed to something else at Cloudflare keeps that route and its DNS record, and a DNS record that was [there before Nexul](/docs/guide/topology-and-dns/#exposures) stays; the confirm names it. Its [branch copies](/docs/guide/branch-deploys/) are deleted with it, in the same way; the confirm names them.

The machine's runner also removes the stack's containers, and the `.env` it wrote in the checkout with a compose stack's variables. Copy a password you still need for a volume first. A stack from a template keeps its `.env` on the machine, since Nexul made its passwords up. A deploy still under way is cancelled first. If the runner is offline, it removes them when it next connects, and a new stack with the same name on that machine waits with its first deploy until they are gone. A container of the stack's name that Nexul can't tell for the stack's stays, and the server's log names it: one you started yourself, or one last deployed by a runner older than 0.3.124 when the runner was offline at the delete. Remove it with `docker rm -f` if nobody needs it.

**Volumes and the stack's checkout stay on the machine.** Remove them there if you want the data gone. A compose stack's own networks go with it, except one that a container of another stack is on.

A stack adopted by [importing what's already running](/docs/guide/runners/#importing-whats-already-running) is the exception: its containers were started outside Nexul, so deleting the stack leaves them running, and the confirm says so.
