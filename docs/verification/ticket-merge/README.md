# Merging a duplicate ticket and un-merging it

A TLA+ model of ADR 0265: a person folds a duplicate into the ticket to keep, everything hanging off the duplicate
moves to the survivor with a record of what moved, and un-merging moves the recorded items back by id
(`internal/tickets/merge.go`, `internal/platform/storage/ticket_merges_repo.go`).

## What is modelled

- Three tickets, each with one item of its own (its thread stands for everything that moves), and two people merging
  and un-merging at once.
- Each act as the two steps the code has: the use-case reads the merge records, then the store writes in one
  transaction. The merge's write checks both tickets again (`notMerged`).
- Chains: a survivor that holds merged duplicates may itself be merged into another ticket, carrying their items.

## Rules

| Rule | As it was | Now |
|---|---|---|
| `NoCycle`: no ticket is merged into itself through a chain | holds | holds |
| `WorkFollowsTheChain`: every ticket's own work sits on itself, or on the open ticket at the end of its chain | holds | holds |
| `RecordsMatch`: what a merge recorded as moved is on its survivor's chain, so its un-merge puts back the right things | broken (6 steps) | holds |

With the fix every rule holds: 2,165 distinct states (5 acts).

## The bug and its fix

- **An un-merge while its survivor is merged on** (`survivorFree`). B is merged into A. A person starts un-merging B
  (A is not merged, so the use-case lets it through); another person merges A into C, which moves A's items, B's
  included, to C and records them on A's merge; the un-merge then writes and moves B's items back. A's record still
  lists them, so un-merging A later takes B's thread back onto A. Fix: the un-merge's write checks, in its own
  transaction, that the survivor is not merged since, as the merge's write already did for both its tickets. Test:
  `TestUnmerge_ASurvivorMergedIntoAnotherDuringTheUnmerge_IsRefusedInTheWrite`.

## Left out

- Proposals and their dismissal, which move nothing.
- Links, pull requests, labels and fields: they move and come back with the thread, by the same record.
- The stranger mark a merged ticket gives its survivor, which `claims/` follows into the play queue.

## Rerun

```sh
docs/verification/check.sh ticket-merge
docs/verification/check.sh ticket-merge cfg=current
```
