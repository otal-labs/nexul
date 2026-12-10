----------------------------- MODULE MergeLock -----------------------------
(* One merge at a time across two machines: the lock is a flock on a file on a lock host, taken by a remote shell at
   the far end of an ssh session and held for as long as that shell lives. The merger's script waits for the word
   "locked", then rebases, runs its gates and merges, and its exit closes the session. Modelled: two mergers, a
   script killed, a session cut that both ends notice, and a merger's machine vanishing without a word to the lock
   host. Fixes names the decisions switched on (see README.md). *)
EXTENDS Naturals, FiniteSets

CONSTANTS Fixes, MaxFaults

Mergers == {"a", "b"}
Fixed(f) == f \in Fixes

VARIABLES
  script,    \* each merger's script: idle, waiting, gates (lock in hand, rebasing and testing), merging, done, dead
  shell,     \* the remote shell of each merger's session on the lock host: none, waiting, holding
  based,     \* the master revision each merger rebased onto
  master,    \* how many merges have landed
  stale,     \* ghost: a merge landed on a revision other than the one it was rebased and tested on
  faults

vars == <<script, shell, based, master, stale, faults>>

Init ==
  /\ script = [m \in Mergers |-> "idle"] /\ shell = [m \in Mergers |-> "none"]
  /\ based = [m \in Mergers |-> 0] /\ master = 0 /\ stale = FALSE /\ faults = 0

LockFree == \A m \in Mergers : shell[m] # "holding"

\* The script opens its session; the remote shell queues on the flock.
Open(m) ==
  /\ script[m] = "idle"
  /\ script' = [script EXCEPT ![m] = "waiting"] /\ shell' = [shell EXCEPT ![m] = "waiting"]
  /\ UNCHANGED <<based, master, stale, faults>>

\* The flock goes to a waiting shell, which says "locked"; its script fetches and rebases onto master as it is now.
Grant(m) ==
  /\ shell[m] = "waiting" /\ LockFree
  /\ shell' = [shell EXCEPT ![m] = "holding"]
  /\ IF script[m] = "waiting"
       THEN script' = [script EXCEPT ![m] = "gates"] /\ based' = [based EXCEPT ![m] = master]
       ELSE UNCHANGED <<script, based>>
  /\ UNCHANGED <<master, stale, faults>>

\* The gates passed. "fence": the script goes on to merge only if its session still holds the lock and master has not
\* moved; that narrows the gap to the moment between this look and the merge, and does not close it.
Gates(m) ==
  /\ script[m] = "gates"
  /\ script' = [script EXCEPT ![m] = IF Fixed("fence") /\ (shell[m] # "holding" \/ master # based[m]) THEN "done" ELSE "merging"]
  /\ UNCHANGED <<shell, based, master, stale, faults>>

\* The merge lands, the script exits, the session closes, the remote shell ends and lets the flock go. "strict": the
\* git host itself refuses a merge whose branch is behind master, which is the only check that is one step with the merge.
Merge(m) ==
  /\ script[m] = "merging"
  /\ IF Fixed("strict") /\ master # based[m]
       THEN UNCHANGED <<master, stale>>
       ELSE master' = master + 1 /\ stale' = (stale \/ master # based[m])
  /\ script' = [script EXCEPT ![m] = "done"] /\ shell' = [shell EXCEPT ![m] = "none"]
  /\ UNCHANGED <<based, faults>>

\* A script that gave up at the fence exits the same way.
Leave(m) ==
  /\ script[m] = "done" /\ shell[m] # "none"
  /\ shell' = [shell EXCEPT ![m] = "none"]
  /\ UNCHANGED <<script, based, master, stale, faults>>

\* The script is killed: its end of the session closes, and the remote shell ends with it.
Kill(m) ==
  /\ script[m] \in {"waiting", "gates", "merging"} /\ faults < MaxFaults /\ faults' = faults + 1
  /\ script' = [script EXCEPT ![m] = "dead"] /\ shell' = [shell EXCEPT ![m] = "none"]
  /\ UNCHANGED <<based, master, stale>>

\* The session is cut and both ends notice: the remote shell ends and frees the flock. A script still waiting for
\* "locked" stops; one already past it never looks at its session again and carries on.
Cut(m) ==
  /\ shell[m] # "none" /\ script[m] \in {"waiting", "gates", "merging"} /\ faults < MaxFaults /\ faults' = faults + 1
  /\ shell' = [shell EXCEPT ![m] = "none"]
  /\ script' = [script EXCEPT ![m] = IF script[m] = "waiting" THEN "dead" ELSE script[m]]
  /\ UNCHANGED <<based, master, stale>>

\* The merger's machine vanishes (power, a partition): nothing tells the lock host, so the remote shell lives on.
Vanish(m) ==
  /\ script[m] \in {"waiting", "gates", "merging"} /\ faults < MaxFaults /\ faults' = faults + 1
  /\ script' = [script EXCEPT ![m] = "dead"]
  /\ UNCHANGED <<shell, based, master, stale>>

\* "reap": the lock host ends a session whose far end stopped answering (a server-side keepalive of seconds).
Reap(m) ==
  /\ Fixed("reap") /\ script[m] = "dead" /\ shell[m] # "none"
  /\ shell' = [shell EXCEPT ![m] = "none"]
  /\ UNCHANGED <<script, based, master, stale, faults>>

Next == \E m \in Mergers : Open(m) \/ Grant(m) \/ Gates(m) \/ Merge(m) \/ Leave(m) \/ Kill(m) \/ Cut(m) \/ Vanish(m) \/ Reap(m)

Spec == Init /\ [][Next]_vars /\ \A m \in Mergers : WF_vars(Grant(m) \/ Gates(m) \/ Merge(m) \/ Leave(m) \/ Reap(m))

----------------------------------------------------------------------------
\* The flock itself never has two holders.
OneHolder == Cardinality({m \in Mergers : shell[m] = "holding"}) <= 1
\* Never two merges at once: no script is past its rebase while another is.
OneMergeAtATime == Cardinality({m \in Mergers : script[m] \in {"gates", "merging"}}) <= 1
\* What the lock is for: every merge lands on the revision it was rebased and tested on.
MergesWhatItTested == ~stale
\* Never a lock held by nobody alive, for good: a holder whose script is dead lets go.
NoGhostHolder == \A m \in Mergers : (shell[m] = "holding" /\ script[m] = "dead") ~> (shell[m] # "holding")
\* A waiting merger that stays alive gets its turn.
EveryoneGetsATurn == \A m \in Mergers : (script[m] = "waiting") ~> (script[m] # "waiting")
=============================================================================
