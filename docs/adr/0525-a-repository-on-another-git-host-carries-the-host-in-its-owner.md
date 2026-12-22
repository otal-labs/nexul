# A repository on another git host carries the host in its owner

Builds on ADRs 0039, 0306, 0309 and 0330. Amends ADR 0147, whose rule stays GitHub's. Ticket NEXUL-571.

Repositories could live on github.com alone. Gitea and Forgejo, which share one API, are the first other hosts. Two of
them, or one and GitHub, may each have an `acme/widgets`, and about twenty tables, every webhook consumer, automation
payload and lookup know a repository by its owner and name. `project_repos` has that pair as its primary key, and three
tables hold a foreign key to it, so a host column beside it would mean rebuilding tables full of people's rows.

Decision:

- **The owner names the host.** `acme` is acme on GitHub, `acme@git.example.com` is acme on the connected host keyed
  `git.example.com`. No host allows an `@` in an account's name, so the two never meet, every key and lookup by owner and
  name tells them apart with no change, and a stored row means GitHub as it did. The key is the address's hostname, its
  port when that is not https's own, and its path with each `/` as `~`. A path that could spell another key is refused, so
  no two addresses share one. `internal/platform/repohost` is the one place that reads or builds such an owner. GitHub's own client
  refuses an owner with an `@`, so a host's repository can't be asked of GitHub by mistake.
- **A host belongs to the workspace that connected it.** A row in `git_hosts` holds the address and a bot account's
  token. Everything resolves it by the repository's project's workspace and the key, each time, so another workspace's
  projects never read through it; that workspace connects the same address with a token of its own. Disconnecting
  forgets the tokens and keeps the attachments, which work again once the address is connected again.
- **The bot account's list, to the people who could attach from it.** ADR 0147 shows each person their own GitHub view.
  A token of one account can't do that, so its repositories are shown to whoever holds `projects:create` in the
  workspace and to nobody else, and the form says so. Attaching takes the same, and the account must administer the
  repository, or its webhook could not be added and a push would silently deploy nothing.
- **Connecting is an Owner's act on their own device.** `git_hosts:write` is new and stays with the Owner. No token,
  agent or viewer-as adds, changes or removes a host, since that has the server call an address and keep a credential
  for it.
- **The address is a person's, so the outbound rule holds.** Each connection dials through `netguard.Outbound`: public
  addresses always, a private network only while the Owner allows it, the metadata service never. No proxy, no kept
  connection, and a redirect is followed within the same scheme, host and port only, so the token goes nowhere else. The
  host's own error text is never repeated, since on a private network it could be any service's.
- **A webhook per attachment, with a secret of its own.** The address is `/hooks/git/{workspace}/{host}/{id}/{version}`
  and the secret is derived from it and the instance's. The version is made anew by each attach, so removing a
  repository and adding it again ends the old secret, for when somebody who could read it on the host left. The delivery
  id is not signed, so the receipt that stops a replay is the hash of the body.
- **A delivery is believed about its own repository only, and not about its name.** Whoever administers a repository can
  read its webhook's secret on the host. So the events go out under the name the attachment is stored by. When a delivery
  says another, the host is asked what the repository with that id is called now, and only its answer is a rename.
- **The host has its answer before it is asked anything.** The receiver checks the signature, records the delivery as
  `git.provider_event` and answers. A push, a deleted branch and a comment say all there is to say, so a consumer sends
  them on at once under the stored name.
- **Each host has a queue of its own for what it must be asked about.** `git_host_deliveries` keeps it through a restart.
  A host is asked about one delivery at a time and all hosts beside each other, so one that stalls holds up nothing of
  another workspace's. A repository's deliveries keep their order. One that fails is tried ten times over some 50 minutes,
  longer than a host takes to restart, and then waits among the failed events; what the host says is gone, three times.
  A push that calls the repository by another name waits here too: under the old name a runner could not clone it.
  Until it is through, so does every later push and deleted branch, or the older commit would be deployed last.
  An event's pull request is linked to its tickets as open without asking, since GitHub's wait in that consumer as well.
- **Its deliveries become GitHub's events.** A pull request's keys link it to tickets, a review and a comment go out as
  GitHub's do, and a commit status is a check run on the open pull requests it heads. What GitHub's payload says about
  trust the host is asked for: a fork's keys count, and a review that asks for changes starts a play, only when the
  author may push to the repository.
- **A pull request's checks are its head's, asked for whole.** These hosts number statuses anew on every commit, and
  Gitea's webhook by yet another count, so an id can't say which commit is newer, as GitHub's does. A delivery only says
  when to ask: the host names the head and every status on it, and that answer replaces what the review record kept,
  unless one asked for later is there already. A push whose head has no status yet leaves none of the last commit's.
  Forgejo sends no word of a status, only of its own workflows ending, so its statuses are read then, when a pull request
  opens or takes a push, and at each review.
- **Builds clone with what the host can narrow.** These hosts mint no token for one repository through their API, so the
  connection takes a second, read-only token for builds, and falls back to its own. The runner keeps it in a file of its
  own user, not on the command line, sends it to that repository's URL alone, and follows no redirect. A runner older
  than this would clone the owner from github.com and hand it the token, so it is given neither and the deploy says why.
- **A person's computer clones with its own git sign-in.** ADR 0167's clone hands over a token for one repository, which
  these hosts can't mint, so T3 Code clones instead and is told the address alone. A checkout is matched by T3 Code's own
  name for a remote, which leaves out the port.
- **What stays on GitHub.** The docs mirror pushes with the git command on the server, which dials by itself, past the
  outbound rule, so it takes no address a person typed. A secret scan needs a push's diff, which these hosts' API does not
  give. Issue sync, issue import and signing in are out of the ticket's scope. Each says so, and none is offered.

Consequences: people and automations see `acme@git.example.com/widgets` where a repository is named. Moving a host to
another address is a new host, with its repositories attached again. A Nexul older than this refuses such an owner
everywhere, so going back a version stops these repositories and touches no other.

Rejected: a host column on every table, which rewrites stored rows and leaves each new lookup to remember it; a
registered OAuth application per host for each person's own view, which is worth adding once a workspace has people who
may not see each other's repositories; an SSH deploy key per repository, which needs the host's SSH port reachable from
each machine.

Decided: 2026-12-22
