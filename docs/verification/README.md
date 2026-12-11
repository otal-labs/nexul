# Checked models

Each folder here is a small TLA+ model of one protocol in Nexul, checked exhaustively by TLC at small bounds: two
actors, one or two crashes, a handful of steps each. A model is worth writing when reviews keep finding new orders of
the same steps that break a rule: the checker tries every order, where a review tries the ones someone thought of.

| Folder | What it models | Code |
|---|---|---|
| `deploy/` | a deploy from pending to its end, with cancels, a refused build and a restart | `internal/deploy` |
| `outbox/` | an event from its outbox row to its handlers, dead letters and replay | `internal/platform/eventbus` |
| `run-queue/` | a queued play run, the ticket it works on and the computer it lands on | `internal/plays` |
| `claims/` | a ticket's claim, assignments, auto plays and a stranger's text reaching the ticket | `internal/tickets`, `internal/plays` |
| `durable-steps/` | an automation's stored steps across redelivery, two hosts and a restart | `internal/automations`, `sdk/` |
| `memory-review/` | a memory's published copy while the review switch flips under a save | `internal/memories` |
| `dns-trial/` | a gateway or exposure on trial, its revert step by step, and other creates beside it | `internal/dns` |
| `ticket-merge/` | merging a duplicate ticket and un-merging it, two people at once | `internal/tickets` |
| `agent-ask/` | one member's agent asking another's, agreeing, replying, expiry and the loop bounds | `internal/chat` |
| `merge-lock/` | one merge at a time across two machines through a lock held by an ssh session | not in this repository |

Every folder has the model (`<Name>.tla`), `fixed.cfg` (the code as it is, every rule holds), `current.cfg` (the code
before the fixes, where TLC stops at the first broken rule) and a README: what is modelled, the rules, the bug paths
the checker found with their fixes and tests, and what was left out.

## Run one

TLC is one jar and needs Java 11 or later. Download `tla2tools.jar` from the TLA+ releases page and keep it outside
the repository; `check.sh` looks for it at `~/tools/tla/tla2tools.jar`, or wherever `TLA_JAR` points.

```sh
docs/verification/check.sh dns-trial                      # the code as it is: no error, 8 million states, a few minutes
docs/verification/check.sh dns-trial without=gate         # leave one fix out: TLC prints the path that fix closes
docs/verification/check.sh claims cfg=current             # the code before the fixes
docs/verification/check.sh claims invariant=NoRunOverClaim   # one rule alone, also one the config leaves out
docs/verification/check.sh durable-steps set=SilentDrops=TRUE
TLC_WORKERS=16 docs/verification/check.sh dns-trial property=none   # safety only, on more cores
```

Plain TLC does the same from inside a folder: `java -cp tla2tools.jar tlc2.TLC -config fixed.cfg Trial.tla`.

A broken rule ends the run with the shortest path to it, one state per step, each named after the action that took it
(`-difftrace` prints only what changed). `No error has been found` with `0 states left on queue` means every
reachable state was visited.

## How the models are written

- One atomic step is one SQLite transaction, one provider call, or one read the Go code acts on later. If the code
  reads and then writes in two steps, so does the model: that gap is where every bug here was found.
- Faults are actions like any other: a crash, a call that fails, a session that is cut, a switch flipped. A counter
  bounds how many happen, which keeps the state space finite.
- A fix is a named switch. The three older models have one flag (`Fixed`); the newer ones have a set (`Fixes`), so
  `without=<name>` shows which rule needs which decision. A fix the rules hold without is called out in its README.
- Ghost variables record what happened (what a revert removed, whether a stored step ran again) so a rule can be
  stated about history as a plain invariant.
- Each bug path becomes one Go test that replays it, at the boundary that owns the rule, and fails when the fix is
  taken out. The model stays in the repository so the next change to the protocol can be checked the same way.

A model says nothing about what it leaves out. Each README lists that, and what the checker found that was decided
rather than fixed.
