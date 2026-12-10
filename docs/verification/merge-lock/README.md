# One merge at a time across two machines

A TLA+ model of a merge lock used by scripts outside this repository, kept here with the other models because the
pattern is common: a `flock` on a file on a lock host, taken by a remote shell at the far end of an ssh session
(`ssh host 'exec 9>merge.lock; flock 9; echo locked; cat >/dev/null'`) and held for as long as that shell lives. The
merger's script waits for the word `locked`, then fetches, rebases, runs its gates and merges; its exit closes the
session, the remote shell ends and the lock is free.

## What is modelled

- Two mergers, each with its script and the remote shell of its session.
- The flock going to a waiting shell, the script's gates, the merge, and the master revision each merger rebased on.
- A script killed (its end of the session closes, the remote shell ends).
- A session cut that both ends notice: the remote shell ends and frees the lock. A script still waiting stops; one
  already past `locked` never looks at its session again.
- A merger's machine vanishing (power, a partition): nothing tells the lock host, so its remote shell lives on.

## Rules

| Rule | The lock as written | With `strict` and `reap` |
|---|---|---|
| `OneHolder`: the flock never has two holders | holds | holds |
| `MergesWhatItTested`: every merge lands on the revision it was rebased and tested on | broken (9 steps) | holds |
| `NoGhostHolder`: a holder whose script is dead lets go | broken (5 steps) | holds |
| `EveryoneGetsATurn`: a waiting merger that stays alive gets its turn | broken | holds |
| `OneMergeAtATime`: no script is past its rebase while another is | broken (5 steps) | broken |

144 distinct states, depth 11 (2 faults).

## What the checker found

- **Two merges at once.** A session is cut while its script runs its gates. The lock host frees the flock and grants
  it to the next merger, which rebases onto the same master. The first script carries on and merges; the second
  merges a branch that was never tested on top of the first. A look at the session before merging (`fence`) narrows
  the gap to the moment between the look and the merge and does not close it. What closes it is a check that is one
  step with the merge: the git host refusing a merge whose branch is behind master (`strict`). With that, the lock is
  an optimisation that saves wasted gate runs, and losing it is harmless, which is why `OneMergeAtATime` is left
  broken.
- **The deadlock.** A merger's machine vanishes. Its remote shell is still queued on the flock, or already holds it;
  either way it is granted or keeps the lock with no script behind it, and every other merger waits. The shell goes
  only when the lock host's TCP keepalive gives up on the connection, two hours by default on Linux. A machine that
  vanishes while it is only waiting is enough: the lock is granted to its ghost later. Fix: the lock host ends a
  session whose far end stopped answering within seconds (`reap`: sshd's `ClientAliveInterval`, or a heartbeat line
  the remote command reads with a timeout), and waiters use `flock -w` so a stuck queue is reported.

## Left out

- More than two mergers, and the order waiters are served in.
- The gates failing, and conflicts at the rebase.
- A lock host that restarts (the lock file's state is in the kernel, so every holder is gone and every session ends).

## Rerun

```sh
docs/verification/check.sh merge-lock
docs/verification/check.sh merge-lock without=strict
docs/verification/check.sh merge-lock without=reap
docs/verification/check.sh merge-lock invariant=OneMergeAtATime
```
