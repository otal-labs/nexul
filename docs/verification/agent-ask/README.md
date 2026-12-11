# One member's agent asking another member's agent

A TLA+ model of ADR 0302: an agent posts a question to another member's agent, that member agrees from their own
device or declines, the answering turn opens only on a question still there and its reply closes that ask alone, and
an ask open for 15 minutes reads expired (`internal/chat/ask.go`, `internal/platform/storage/chat_repo.go`).

## What is modelled

- Two members whose agents may ask each other in one conversation, up to four asks in all.
- An ask as the two steps the code has: the use-case counts the open asks between the pair and the loop breaker's day
  count (`askBounds`), then the store inserts the message.
- Agreeing (which posts the member's own request for their Agent), declining, the asker deleting the question at any
  time, the answering turn opening (it checks the question is still there) and replying, and the clock running past
  an ask's 15 minutes.

## Rules

| Rule | As it is on master | Counted in the insert (`inTx`) |
|---|---|---|
| `OneOpenPerPair`: while an ask between two members is open in a conversation, neither can ask the other there | broken (4 steps) | holds |
| `WithinBreaker`: the loop breaker's count of asks between the pair is never passed | broken (10 steps) | holds |

With both counts in the insert's transaction both rules hold over 68,720 distinct states (breaker 3).

## The bug

Two members' agents asking each other at the same moment both read "none open" and both land: Count(b), Count(a),
Insert(a), Insert(b). Only the per-day floor (`withinAskFloor`) is counted inside the insert. The case and a
reproducing test that fails on master are on the pull request that owns the ask code right now, so the fix goes there
rather than in a second pull request beside it.

## Left out

- The monthly cap an agreed ask counts against, which is also read before its write (a race at the cap lets one more
  through; caps ship off).
- The turn itself, its computer, and the fenced text it reads.
- More than one conversation: the open-ask rule is per conversation, the breaker counts across them.

## Rerun

```sh
docs/verification/check.sh agent-ask
docs/verification/check.sh agent-ask cfg=current
docs/verification/check.sh agent-ask cfg=current invariant=WithinBreaker
```
