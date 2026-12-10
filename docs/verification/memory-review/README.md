# A memory's published copy under review

A TLA+ model of ADR 0294: with a project's review on, agents read a memory's published copy, and only a person
holding `memories:publish` in their own browser session publishes (`internal/memories/usecase.go`,
`internal/platform/storage/memories_repo.go`).

## What is modelled

- One memory with its working copy, its versions and its published copy.
- An agent (any token) saving new text. A person who may publish saving new text, saving only a flag (the body stays
  what the working copy holds), restoring an old version, and discarding a draft.
- The person opening the newest version and pressing Publish with the version they saw.
- The Owner flipping the review switch, twice.
- Every save as the two steps the code has: the use-case reads, then the store writes.

## Rule

`AgentsReadWhatAPersonPublished`: the published text is always one a person wrote, chose to restore, or published
after seeing it, or one that went out while review was off.

| | As it was | Now |
|---|---|---|
| `AgentsReadWhatAPersonPublished` | broken (4 steps) | holds |

With the fix it holds: 50,901 distinct states, depth 18 (5 versions, 2 flips).

## The bug and its fix

- **The switch was read before the write** (`inWrite`). Review is off, an agent's save reads the switch, the Owner
  turns review on, and the save is written as published: every agent in the project reads text no person saw, with
  review on. The same gap let a publisher's own flag save carry an agent's waiting draft out, because the rule that
  holds it back was armed only when the use-case had read the switch as on. Fix: the store reads the switch again
  inside the save's transaction (`holdForReview`) and writes a draft when review is on by then and the saver may not
  publish, or a draft was waiting. Test:
  `TestReview_ASaveThatBeganBeforeReviewWasTurnedOnPublishesNothingUnreviewed`.

## Left out

- What a token reads (`memory_get`, lists, history): a rule on reads, covered by the use-case's own tests.
- The interview memory and the decisions log, which publish on their own guards by decision.
- Proposals, clones and deletes. An accepted proposal and a clone are saves of new text by their saver.
- Stale saves refused by `expected_version` (ADR 0269): the model lets every save through, which is a superset.

## Rerun

```sh
docs/verification/check.sh memory-review
docs/verification/check.sh memory-review without=inWrite
```
