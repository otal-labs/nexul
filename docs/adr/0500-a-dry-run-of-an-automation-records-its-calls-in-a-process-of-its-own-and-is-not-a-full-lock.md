# A dry run of an automation records its calls in a process of its own, and is not a full lock

Replaces the paragraph of ADR 0252 that left automations out until their host had a worker with no network. Builds on
ADR 0046, ADR 0047, ADR 0095, ADR 0236 and ADR 0332.

An automation's author can't see what a version would do with a real event before switching it on or merging it. ADR 0252
waited for a wall no handler could get past. That needs a container on every automations host, for code the team wrote
itself. The owner decided to record the calls and say plainly where that stops.

Decision: **Dry run** runs one version, merged or not, on one past event or a topic's sample, on the automation's own
host, and answers with what it did.

- **What the code meets.** A `GET` of the instance's API is real. Every other API call is listed and answered with a
  made-up answer: a `POST` with what it sent and an id `dry-run-1`, a `PATCH` or `PUT` with the real record and the
  change over it, a `DELETE` with an empty one. A later read of what it made up finds it. A list, or a record changed
  under another address, reads as it really is. A web request is listed and answered `{}`. A socket, a server, a program
  and a thread are listed and throw, since no answer could stand in for them. Durable steps start from nothing and their
  sleeps end at once.
- **The token is the floor.** A dry run reads with a token of its own, made for it, held in memory by its hash and gone
  with the answer. It acts as the automation: its scopes, its creator. The gateway refuses it everything but `GET` and
  `HEAD`, the dial-in refuses it, and the store refuses its requests every write (`identity.ReadOnly`), so a read route
  that writes on the way writes nothing. Code that gets past the recorder was given nothing that can change the instance.
- **Secrets stay on the server.** The host is handed their names; `ctx.secrets.NAME` reads `[secret NAME]`. What comes
  back is masked like a run's logs.
- **A process of its own.** The host starts itself again for each dry run, with none of its environment, so the code
  shares no memory with the other automations and a loop or a leak can be killed, which a thread in Bun cannot. It ends
  itself too when the host is gone, and runs at the lowest CPU priority, so live automations go first. The host rebuilds
  every message the code's process sends from what a dry run's message holds; any other fails that run alone. Inside,
  the code runs in a thread whose modules nobody loaded before it: Bun keeps what a built-in module exported when a file
  first imported it, so replacing the names works only there. `Bun.fetch` can't be replaced; a proxy setting that leads
  nowhere, with the instance as its one exception, stops it.
- **Bounded.** The handler gets 30 seconds, the process three more and 512 MB. A host has two at once; a third is refused.
- **How it reaches the host.** On the poll the host already makes, so it starts within about 10 seconds, and the request
  waits. The host says it runs dry runs; one that doesn't is named as too old rather than waited for.
- **Who.** `automations:write`, as merging a version takes, since both run that version's code on the host. For the same
  reason a token with ask-first tools asks before `dry_run`, unlike `play_update`'s, which runs no code. The event must be
  one the automation hears and the caller is shown the very same of, since the code can print what it is handed. A
  version that isn't active is named by its id, never assumed (ADR 0332). An archived workspace, a creator whose account is closed, a revoked
  token and a host that holds another workspace's secrets manager token are refused as they are for a real run; the host checks that last one again itself, since the server learns of a
  new token only from the host's report; being
  switched off is not.
- **What a real run would not get.** An API call the automation's scopes refuse is marked, because the made-up answer
  hides the 403.
- **What it leaves.** Nothing is stored but the audit row of whoever pressed, which names the version and the code's hash,
  since the next push deletes a pending version.
- `tools/list` keeps its budget: the new fields are paid for by sentences the automations tools said twice.

**What is not stopped.** It is the team's own code under a recorder, not a sandbox. Files it writes outside its own
folder are written, a DNS lookup goes out, native code can open what it likes, and the process runs as the host's
system user, so it can read what that user can (ADR 0182), the host's own credential file included, and code that went
looking for it could act with it. Merged code there can do the same. The dialog, every answer and the guide say it is not a full
lock and that code can use the automations' own sign-in on that computer.

Rejected: a container or a network namespace, which would ask for Docker or root on every host; a thread inside the
host, which can't be ended and shares memory with every other automation; a real write rolled back afterwards, which
events and other people would already have seen; and a table of past dry runs, which nobody asked to read again.

Decided 2026-12-22.
