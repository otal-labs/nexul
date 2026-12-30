---
title: Projects and repositories
description: Create a project with the wizard, attach the repository it deploys from, and add more services later.
sidebar:
  order: 9
---

A project holds a piece of your work: its board, docs, memories, repository, and the stacks it deploys. Split projects however suits you, by layer (frontend, backend) or by product area. A workspace starts with none.

## Creating a project

Press **New project** in the sidebar. A new workspace shows the same button on its empty board and docs list. The project wizard takes you from nothing to a deployed service, or stops at the repository step for a project that has no code to deploy yet:

1. **Name.** Name the project and give it a prefix: 2 to 5 letters or digits, starting with a letter. Ticket keys start with it, such as `BE-42`. A prefix is unique within its workspace. A number is used once in a project: after `BE-42` is deleted or moved away the next ticket is `BE-43`, so an old link or branch never points at another ticket. A ticket moved in from another project takes the next number too, unless its own is higher than any the project has used.
2. **People.** Tick the roles that can open the project. Your own roles start ticked, and you're always in. Add people by name or keep someone out later, from the project's settings.
3. **Repository.** Pick the repository the project deploys from, then say where its tests live: **The same repository** or **A separate one**. The pick is only noted here: **Continue** attaches it to the project and goes on to Deploy. A project with no code yet, such as one for a client's docs, takes **No repository yet** at the bottom of the step instead, which marks the deploy steps skipped and goes to Finish. The search lists the repositories your own GitHub account can open wherever the [GitHub App](/docs/guide/github-app/) is installed, ten at a time; **Show more** under them lists the next ten. If your GitHub isn't connected, the step shows **Connect GitHub to see your repositories** instead; **Connect GitHub** links it to your profile and brings you to **Settings → Profile**, and you come back to the wizard from there. If a repository is missing from the results, **Install the GitHub App on its account** under them installs the App somewhere new. Once the workspace connected a [Gitea or Forgejo](/docs/guide/git-hosts/), a list above the search picks where to look: **GitHub** or that host. It starts on the host while your GitHub isn't connected.
4. **Deploy.** Nexul reads the attached repository and shows what it found. **Deploy now** carries on to Service; **Later** attaches the repository, skips the deploy steps and goes to Finish, to deploy from **Settings → Services**. If the read fails, the step says why, with a link to install the GitHub App when that is the cause. A repository with no Dockerfile or compose file is [built without one](/docs/guide/creating-stacks/#without-a-dockerfile), or you name a Dockerfile the scan missed. Deploy opens the same way whenever the project has an attached repository that no service builds from, on any device. When every attached repository already deploys from a service made elsewhere, Deploy names that service and links to it instead.
5. **Service.** Check the service the scan proposes and pick the machine to run it on. See [Runners](/docs/guide/runners/). Service, Environment, Domain and Branches sit under Deploy in the list at the left.
6. **Environment.** Only if the repository has a `.env.example`: fill in its values. Revisiting a service that already exists offers **Continue** until you change a value, then **Save & deploy**.
7. **Domain.** Optional: give the service a hostname now, or later from the stack page. With no domains connected yet, **Skip for now** is the way on.
8. **Branches.** Optional: deploy other branches, such as `feature/*`, as their own copies. See [Stacks and deploys](/docs/guide/stacks-and-deploys/).
9. **Finish.** Start the project's [interview](/docs/guide/interview/), check what's left for later, then press **Finish**. A project set up without a service lists deploying as one **Deploy** row, **Open Repository** or **Deploy now** (left out once every attached repository already deploys), and offers **Docs**, **Board** and **Invite people** under **Where to next**; each finishes setup on the way there. **Test tickets as they reach Testing** switches on [Test with AI's auto play](/docs/guide/auto-plays/#the-flows-auto-plays) for the whole workspace, for whoever can change auto plays.

Skipping the interview asks if you're sure. Agents still work, but without the project's rules, and the board shows a banner until the interview is done.

### Skipping steps and coming back

Click any step in the list at the left to open it, in any order. Each one shows whether it's done, skipped, later, or not visited yet. **Skip for now** marks a step skipped and moves on to the next one. Skipping Service, or any step after it while no service exists, skips them all and goes to Finish; on the Repository step, **No repository yet** takes its place. A step that needs an earlier one, such as **Service** before a repository is picked, says so and takes you there.

The project exists from the moment you press **Continue** on the Name step, and stays in setup until you press **Finish** on the last step. **Finish** works with steps skipped; the Finish step lists them, each with a way back. Until then, the project's part of the sidebar shows only **Continue setup**, on every device and for everyone who can change the project, and it reopens the wizard at the first step that's neither done nor skipped. If setup already created a service, resuming uses that same stack even when another service was added later. Detected Environment fields and saved stack values return on another device; **Continue** stays on Service when progress cannot be saved, so it can be retried without creating again. Everyone else sees **Being set up**. The board, docs, and settings still open from a link while setup is open. Adding a service from the project's page makes a new one beside the service setup recorded and never changes the setup. Deploy and Service read the attached repository themselves, so a project set up on another device, or reopened after a reload, picks up where it stopped. Only people who can read the project's stacks see which service setup recorded.

After **Finish**, the sidebar lists the project's pages. Right-clicking the project in the sidebar or its switcher offers **Project settings** and, to whoever manages who's in it, **Permissions…**. To revisit a step later, open the project's **Settings → General** and press **Open the wizard**. The project stays set up. The repository step opens on the repository already attached and your saved answer about tests; **Continue** keeps that repository, so you can add a tests repository without picking it again, and **Change** beside it searches for another.

A project made over [MCP](/docs/guide/mcp-server/) or the API is set up straight away, unless the call asks for setup with `setup_finished` set to `false`.

## Add another service or repository

From an existing project:

- **New service**, in the project's **Settings → Services**, reopens the wizard at the repository step to deploy something else, or a ready-made service [from a template](/docs/guide/creating-stacks/#from-a-template). If exactly one attached repository has no service yet, it skips the pick and opens **Service** for that repository.
- **Deploy** sits in **Settings → Services** under **Not deployed**, beside each attached repository no service builds from, marked **Attached, not deployed yet**. It opens **Service** for that repository, and the row goes once a service deploys it. Only people who can read the project's stacks and add services see it.
- **Add repo**, in **Settings → Repositories**, attaches a repository without deploying it.
- **Import from this machine**, on the [Runners](/docs/guide/runners/) page next to a machine, adopts what's already running there as unmanaged stacks. Press **Attach repository** on one to give it a repository and make it deployable.

A repository belongs to one project. Attaching one that's already in another project is refused straight away, whatever the case of its name: `Acme/App` is `acme/app`. From GitHub you can attach only a repository your own account lists; attaching it is what lets the workspace's deploys, webhooks and pull request reads use its account through the App, and the account then shows as **Used by** this workspace under **Settings → Connectors → GitHub App**. When you detach a repository and a project of another workspace attaches it, the stacks that still name it stop building from it.

### Renaming or moving a repository on GitHub

Nexul knows an attached repository by its GitHub id as well as its name. When you rename it or transfer it to another account, the next delivery from GitHub (the rename itself, or the next push) moves its attachment, its services' build source, ticket links, issue sync, secret scans and docs mirror to the new name, so deploys and pull requests carry on. A repository renamed before Nexul knew its id catches up when the server next starts, as long as the GitHub App can still read it. If you also attached the new name on its own, both stay attached and the old one stops matching: remove the one you don't want.

## A tests repository

If the project's tests live in a repository of their own, choose **A separate one** under **Tests live in** at the repository step and pick it. It's attached for agents to read and run, and never deployed: Nexul refuses to build a stack from it. It shows in **Settings → Repositories** with a `tests` marker, and the interview starts from it when it asks about testing. It has to be a different repository from the one the project deploys, so the tests search leaves that one out.

## Sync GitHub issues to tickets

Each GitHub repository in **Settings → Repositories** has an **Issues** switch, for whoever can change the project. Turned on, every open issue labelled `nexul` becomes a ticket in the project's first backlog column, and so does any issue that gets the label later. The ticket follows the issue from then on:

- **Title, body and labels** change when they change on GitHub, and an open editor reloads. The `nexul` label itself stays on GitHub.
- **The developer** becomes the first assignee whose GitHub account a project member signs in with; other assignees are ignored.
- **Closing** the issue moves the ticket to the first done column, with a note on its thread saying why GitHub closed it. **Reopening** moves it back to backlog, but a ticket already done stays done: its thread says so, and a follow-up is a new bug.
- **Comments** on the issue appear on the ticket's thread under the commenter's GitHub name and picture, and their edits and deletions follow.
- **Removing the label** pauses the issue: nothing more changes until the label is back. A **deleted or transferred** issue stops syncing, and its ticket stays.

Turning the switch on brings the matching open issues in at once, and that first batch starts no [auto play](/docs/guide/auto-plays/#turn-one-on) on **Ticket created**, so a repository with hundreds of issues doesn't queue hundreds of runs. An issue that arrives later starts them as any new ticket does. The ticket's reporter shows the issue's author on GitHub. Changes the GitHub App makes itself are skipped, and Nexul catches anything a lost webhook missed within 15 minutes. When both sides change the same field, GitHub's change wins.

Changes made in Nexul go back to the issue, written by the GitHub App:

- **Title, body, labels and the developer** follow about ten seconds after the last edit, so a burst of typing is one change on GitHub. Links to tickets, docs and attachments point at your Nexul address, and a mention of someone who signs in with GitHub becomes their `@handle`; anyone else shows by name. The developer becomes the issue's one assignee only when they sign in with GitHub. Tester, due date and category stay in Nexul.
- **Moving the ticket to done** closes the issue as completed.
- **Merging the ticket** into another as a [duplicate](/docs/guide/docs-tickets-and-board/#duplicates) closes the issue as a duplicate, with a comment. Un-merging opens it again.
- **Messages** people write on the ticket's thread appear on the issue as comments, headed with the writer's name, and their edits and deletions follow. Agent replies and notes stay in Nexul.
- **Adding the `nexul` label** to a ticket with no issue creates one in the synced repository and links it.
- **Deleting the ticket** stops the sync and leaves the issue as it is. An issue deleted on GitHub stops syncing, and the ticket's thread says so. When the GitHub App loses its access to the repository, or the repository's issues are switched off, nothing is unlinked. The thread says that changes don't reach the issue. The next edit made once it can be reached brings the title, body and labels up to date; messages written, changed or deleted meanwhile are not sent later.

A paused issue gets nothing from Nexul until its label is back. Images in a mirrored body or comment load only for people signed in to Nexul. Detaching the repository from the project stops the sync both ways. If another project attaches it, the tickets linked before stay out of that project's sync, and their issues don't sync until the first project has the repository again.

If the App's installation on the repository's account hasn't accepted the Issues permission, the switch stays off and the list says **Issues permission missing**. See [GitHub App](/docs/guide/github-app/).

Agents turn it on with `project_update` and `github_issue_sync`, naming the `repository` as `owner/name` with `enabled` set to `true`. `mode` set to `all` syncs every issue instead of the labelled ones, and `label` picks another label. `project_get` shows each repository's sync.

## Scan pushes for secrets

Each GitHub repository in **Settings → Repositories** also has a **Secrets** switch, which only an Owner can turn on. From then on, every push to the repository's default branch is read for keys that should not be there: private keys, tokens and access keys in well-known shapes, passwords in URLs and secret-named variables, and any value this instance holds itself, such as a connector credential or a secret in a stack's environment.

Nexul reads only what the push added, in one call to GitHub and never a clone. History from before the switch was turned on is never read, and the first push to an empty repository is skipped, since there is nothing to compare it with. Other git hosts are not scanned yet. It skips vendored, built and generated files, and a very large push is read up to 100 files and 1 MiB; whatever it skipped, and why, shows under the findings. Pushes wait in a queue of 16 while one is read; past that they are dropped and counted, and a server restart loses the waiting ones without counting them. Example values (with `example`, `dummy` or `xxxx` in them) and expressions such as `os.Getenv("DB_PASSWORD")` are not findings.

Each finding names its kind, file, line and commit, and shows the value masked with at most 20 characters of the line either side. A value this instance holds is marked **Certain**; anything else is **Possible**. Open a repository's findings from its count, or its **⋯** menu → **Secret findings**. Removing the line does not take a key out of git history: revoke it where it was issued, then **Dismiss** the finding with a reason. A dismissed finding stays dismissed for that commit and line, and **Show dismissed** lists it with who dismissed it and why, to **Restore** it.

Findings name files and lines of code someone may not be able to read on GitHub, so seeing them takes **See and dismiss secret findings**, which only an Owner holds until they give it to a role; everyone else sees only the switch. A push that adds findings tells the project's managers who can see them, in their inbox only: it is never mailed, even with missed-items mail set to everything. One that adds a value this instance holds also files one ticket, naming the repository and commit but not the file. Nothing is posted to the pull request or sent outside Nexul. Turning the switch off keeps the findings.

On the [phone app](/docs/guide/phone-app/), **Repositories**, in the board's **…** under **Project settings**, lists them with the same counts, and a repository's findings open from there or from the inbox notice, with **Dismiss**, **Show dismissed** and **Restore**. Turning the switch on stays on the web.

Agents turn it on with `project_update` and `secret_scan`, naming the `repository` as `owner/name` with `enabled` set to `true`, and dismiss with `dismiss`, a list of finding ids, and one `reason`, or bring back with `restore`. `project_get` shows each repository's scan, and `secret_findings` set to `owner/name` adds its newest 100 findings. An agent asks you first before it turns a scan on or dismisses a finding.

## Docs in git

A project's docs can be written as markdown files into one of its repositories, so agents read specs straight from their checkout and a team reviews them in a pull request. It's off until an Owner turns it on.

In **Settings → Repositories → Docs in git**, pick the repository and a folder (`docs/nexul` by default), then turn on **Mirror docs**. Nexul pushes a branch named `nexul/docs`: one commit on top of the repository's default branch that replaces that folder with the docs. Open a pull request from it to bring them into the default branch; Nexul never writes the default branch itself.

- **One file per doc**, named from its title and the end of its id, with front matter holding `nexul_doc_id`, `title` and `version`. Images and attachments stay links to Nexul, which need a sign-in.
- **Kept current.** Saving a doc, moving it or changing who can read it pushes again; a change that leaves the files as they were pushes nothing. **Push now** pushes even when nothing changed.
- **Read-only in git.** Edits made to these files in git are replaced by the next push. Edit the doc in Nexul.
- **Only docs everyone may read.** A doc goes out only when every member who reads docs in the project can open it. A doc in a folder someone is denied, a trashed or archived doc, and an agent's proposed edit stay out.
- **Who.** Setting it up, **Push now** and **Remove** take the **Publish** permission (`docs:publish`), which only an Owner holds until a role is given it, and must be done signed in as yourself: setting it up and **Remove** in the web app, **Push now** in the web app or the phone app. Agents see where docs go and the last push in `project_get` under `docs_mirror`, but can't change it.

Everyone who can read the repository reads these docs, and the public does if it is public. A doc that later stops qualifying (moved, restricted, trashed) leaves the branch on the next push, but stays in any merged pull request, clone or old commit on the git host.

The folder can't be the repository root or start with a dot (such as `.github`), and Nexul refuses a repository whose default branch is `nexul/docs`, or whose `nexul/docs` branch holds a commit Nexul didn't push, a commit someone added on top of its own included: delete or rename it first.

The card shows the last push or why it failed; a failed push is tried again when a doc changes or on **Push now**. The first failure after a push landed, or after the mirror was set up, also tells whoever set it up in their inbox, once until a push lands again, since a doc restricted since stays on the branch until then. On GitHub, the App needs **Contents: Read and write**: turning the mirror on checks it, and asks you to give the App that permission and approve it on the installation if it can't push. The GitHub path hasn't been tried against a real repository yet. **Remove** stops the mirror and leaves the files already pushed in the repository. Detaching the repository from the project stops the pushes too, since it may be another project's next: the card says it is no longer attached until you attach it again and press **Push now**, or pick another repository.

In the phone app, **…** at the top of the **Board** opens **Project settings**. Its **Docs in git** section shows the repository, folder, branch, whether the mirror is on, and the last push or why it failed, for anyone who reads the project's docs. A failed push shows there without a reload. **Push now** works from the phone too, signed in as yourself, with the **Publish** permission. Setting it up and **Remove** stay in the web app.

## Remove a project

**Remove project**, in the project's **Settings → Danger zone**, deletes it for good and takes `projects:delete`. Only an empty project can be removed: while it still holds tickets, repositories, services or docs, archived docs included, the button stays off and **Still holds** under it counts each. Move its tickets to another project or delete them, detach its repositories, delete its services and docs, and the button turns on. Agents use `project_delete`, and `project_get` shows the same counts under `delete_impact`.

## Rename a workspace

A workspace has a name and a URL slug, as in `/acme/board`. Change both in **Configuration → General**, with `workspaces:write`.

A new name changes nothing else. A new slug moves every link: old links stop working and aren't redirected, and the page warns you before you save. A slug is lower-case letters and digits joined by dashes, up to 48 characters, and not already taken. Everyone with the workspace open moves to the new address without a reload.

## Archive a workspace

An Owner can archive a workspace in **Configuration → Danger zone**, with `workspaces:delete`, which Owner holds and the Administrator template role does not. The confirmation says how many people lose the workspace and how many projects go with it. Nothing is deleted: the workspace leaves every list, search, inbox and live update for everyone in it, its address stops resolving, and anyone with it open moves to the next workspace they can open. What strangers could reach closes with it: its public pages, the booking pages of its members and the mail addresses of its projects. A call going on in one of its channels or threads ends, and its notes with it.

The instance Owner brings it back from **Settings → Instance → Archived workspaces** with **Restore**, which takes `instance:write`. Its projects, tickets, docs, people and roles return exactly as they were. There is no permanent delete yet. The instance's own workspace, the one whose Owner is the instance Owner, can't be archived.

Nothing automatic runs in an archived workspace. Its automations stop receiving events and lose their connections and secrets, its auto plays queue nothing and start nothing, its [scheduled jobs](/docs/guide/stack-jobs/) skip their times, its [checks](/docs/guide/stack-health/) watch nothing, and a push to one of its repositories deploys nothing and is not scanned for secrets. Its GitHub issue sync, its docs mirror and the comparison with its [stacks file](/docs/guide/stacks-file/) wait. Restoring resumes all of it from then on: what happened while the workspace was archived is skipped, not replayed, and runs that were already waiting in a queue carry on. A push that was waiting for a deploy to end is not deployed, since its commit may have been taken back in the meantime: it shows in the stack's deploys as one that failed, saying so, and **Retry** deploys it. The three that wait catch up: issues changed meanwhile reach their tickets, and the mirror and the stacks file are looked at again.

Agents archive with `workspace_update` and `archived` set to `true`, restore with `archived` set to `false`, and list what is archived with `workspace_list` and `archived` set to `true`; a member's `workspace_list` never shows an archived workspace.

## Who can see a project

Projects are opt-in. Someone sees a project only once it lists them, or a role they hold; everything in a project they aren't in, its name included, is hidden from them. Inside a project they're in, their roles decide what they can do there. Workspace Owners see every project.

Creating a project takes **Create projects**. The new project lists you and each of your roles, so it opens for you and for whoever holds those roles, and you can manage who else is in it: the wizard's **Who's in it** step, then **People in this project** in the project's **Settings → Access**. See [People in this project](/docs/guide/people-and-access/#people-in-this-project).

Projects made before the **Who's in it** step existed count it as done.
