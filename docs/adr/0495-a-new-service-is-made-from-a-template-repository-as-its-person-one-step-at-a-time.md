# A new service is made from a template repository as its person, one step at a time

Builds on ADRs 0039, 0147, 0299, 0370 and 0450.

Starting a service from a team's starter took four pages, and a step that failed left the rest to be finished by hand.
GitHub makes a repository from a template only for an App that holds "Administration: write", which also lets it delete
repositories, change their settings and add people to them.

Decision: one form (`internal/newservice`) makes the repository, attaches it to the project, makes a stack that builds from
it, starts its first deploy and routes its hostname. The GitHub App may ask for Administration, and uses it for that one call.

## The permission

- **One call.** `Client.CreateFromTemplate` is the only use. `TestAdministration_IsUsedForOneCall` lists every call the code
  makes to GitHub and fails on a new one, so nothing else that permission allows can be reached without someone reading this.
- **As the person.** The call takes the GitHub sign-in of whoever fills in the form, never the App's own token or the
  connector's. GitHub refuses them what it would refuse them on its own pages.
- **The App's own tokens never carry it.** GitHub puts every granted permission in an installation token unless asked for
  fewer. One that comes back with Administration is thrown away and minted again without. A runner's clone token names its
  one permission already.
- **A person's sign-in does carry it**, within what they may do on GitHub, since GitHub gives a user token whatever the App
  holds. That token stays on the server, sealed (ADR 0147), and the test above is what keeps its other uses to reading.
- **No machine is given it.** Without the App's private key, machines clone with the connected account's sign-in. Before
  each clone Nexul asks GitHub what that sign-in carries. If any account it reaches has given the App Administration, it is
  traded for a token that reads the one repository ("Create a scoped access token"). When GitHub refuses the trade, or
  won't say, the clone is refused and asks for the key. A sign-in that carries none goes out as it always did.
- **The form takes the key too**, so nobody is led to accept the permission before it is set.
- **Apps created from setup ask for it**, since they come with their key. The list for registering one by hand leaves it
  out, as that App has no key yet. An App that exists is changed by its owner on GitHub, and each account then accepts.
  Nexul can do neither: the form says which of the two is missing, links to the page, and looks again when it is back in
  front.
- **Never accepting it breaks nothing.** It is not among the permissions Nexul reports as missing, and only this form reads it.

## Who may, and where

- It takes every right its steps take, asked before the first: `projects:create` in the workspace, as listing repositories
  to pick from does, `projects:write`, `stacks:write` and `deploys:write` in the project, Deploy to on the machine, and
  `dns:write` for a hostname. No new permission, and no stored role gains one.
- The account must be one the workspace uses already, by a repository of it attached to a project there, and one the
  person's own sign-in sees. So nobody opens a workspace to a new account through this form.
- An automation, an integration and someone viewing as another member are refused: none of them is that person's sign-in.
  A person's agent may, and a token with any ask-first tool asks before it.
- Private unless the person picks public.

## A run

- **Kept.** The answers and each step are a row (`new_services`). Only its person sees it: an automation or an integration
  acting under their id is refused that as well. An unfinished one stays until they dismiss it, a finished one until they
  start another in the project. Each step runs through the use-case a click takes, as them.
- **It stops at the first step that fails**, with the reason on the step, and carrying on does the rest with the same
  answers. Each step first looks for what an interrupted try made: the stack by its name, machine and repository, any
  deploy of it, the hostname on that service.
- **A lost answer makes no second repository.** The time GitHub is asked is stored before the call. A repository at that name
  is taken for ours only when it came from the same template within the hour after. Any other is refused, never taken over. The first
  time asked is kept through later tries, so one that comes before GitHub shows the repository doesn't disown it.
- **Nothing is deleted.** A repository without its stack stays, and the run says so. Dismissing a run forgets the row.
- The files GitHub copies after it answers are waited for, up to twenty seconds, then the step says to carry on.
- A template that names variables in `.env.example` is not deployed: the person sets them first, as in the project wizard.
- A DNS provider that can't be read is a note on the plan, not a refusal, since that step can be tried again.

Rejected: making repositories with the App's own token, which would let anyone with the form's rights make one where GitHub
would refuse them; and a background job for the steps, when a request that finishes on its own and a row are enough.

GitHub's reference now lists a narrower permission that this call accepts, "Repository creation". Its API's list of an
App's permissions doesn't name it yet, so the form could not tell whether it was granted. Look again once it does.

Left for later: a ticket and a doc as steps, choice and secret prompts, and templates shared in the instance.
