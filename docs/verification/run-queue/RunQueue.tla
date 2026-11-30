---- MODULE RunQueue ----
\* The play run queue and the starts that land runs on computers.
\* Actors: the one dispatcher goroutine, two people pressing Run, a Continue on an ended run, the
\* handler that moves queued runs when an auto play's person changes, cancels, runs ending, and one crash.
\* Every SQLite transaction is one atomic step; every read the Go code acts on later is its own step.
\* Fixed = FALSE is the code as it was; Fixed = TRUE is the code after the fixes.
EXTENDS Naturals, FiniteSets, Sequences

CONSTANT Fixed

Items == {"i1", "i2"}
PressOn == [p \in {"A", "B"} |-> IF p = "A" THEN "T1" ELSE "T3"]  \* A presses the queued run's ticket; B another ticket on the shared computer
Tickets == {"T1", "T2", "T3"}
TargetOf == [i \in Items |-> IF i = "i1" THEN "T1" ELSE "T2"]
People == {"A", "B"}
Cap == 1          \* runs at once of the one computer, A's, shared with B
MaxTries == 2     \* dispatch attempts per item the model explores

VARIABLES
    status,   \* play_queue.status per item
    person,   \* play_queue.person_id per item
    tid,      \* play_queue.trail_id per item, as the attempt number it was minted on (0 = none)
    tries,    \* attempts minted per item
    trails,   \* play_trails: every trail on the computer
    runAs,    \* the auto play's person (both items come from one run-as-person auto play)
    dpc, ditem, dperson, \* the dispatcher: where it is, the item and the person it read
    ppc,      \* each person's pressed run
    cpc,      \* a Continue of the ended earlier run on T1
    slocks,   \* starterLocks: per person, who holds it
    tlocks,   \* per target start locks (Fixed only)
    hpc, hlist, \* the person-changed handler and the queued items it listed
    changed, down, crashes,
    overRoom  \* history: a queued run was inserted while its computer was already full

vars == <<status, person, tid, tries, trails, runAs, dpc, ditem, dperson, ppc, cpc,
          slocks, tlocks, hpc, hlist, changed, down, crashes, overRoom>>

Earlier == [item |-> "earlier", try |-> 0, target |-> "T1", starter |-> "B", active |-> FALSE]

Init ==
    /\ status = [i \in Items |-> "queued"]
    /\ person = [i \in Items |-> "A"]
    /\ tid = [i \in Items |-> 0]
    /\ tries = [i \in Items |-> 0]
    /\ trails = {Earlier}
    /\ runAs = "A"
    /\ dpc = "idle" /\ ditem = "i1" /\ dperson = "A"
    /\ ppc = [p \in People |-> "none"]
    /\ cpc = "none"
    /\ slocks = [p \in People |-> "free"]
    /\ tlocks = [t \in Tickets |-> "free"]
    /\ hpc = "idle" /\ hlist = {}
    /\ changed = FALSE /\ down = FALSE /\ crashes = 0
    /\ overRoom = FALSE

Running == {t \in trails : t.active}
Busy(tg) == \E t \in Running : t.target = tg
HasRoom == Cardinality(Running) < Cap
ItsTrail(i) == {t \in trails : t.item = i /\ t.try = tid[i]}
\* PlayQueueLockHeld: another item of the lock dispatching, or started with its trail still going.
LockHeld(i) == \E j \in Items \ {i} :
    status[j] = "dispatching" \/ (status[j] = "started" /\ \E t \in ItsTrail(j) : t.active)

\* Fixed: a start holds its target's lock from refuseIfActive to the insert, as a Continue does from its check to its save.
TakeTarget(tg, who) == IF Fixed THEN tlocks[tg] = "free" /\ tlocks' = [tlocks EXCEPT ![tg] = who] ELSE UNCHANGED tlocks
FreeTarget(tg) == IF Fixed THEN tlocks' = [tlocks EXCEPT ![tg] = "free"] ELSE UNCHANGED tlocks
\* A refusal takes and frees the locks in one step, so it only needs them free.
TargetFree(tg) == ~Fixed \/ tlocks[tg] = "free"

Up == ~down

----
\* The dispatcher, one goroutine (RunQueue).

DispatcherReadsItem ==
    /\ Up /\ dpc = "idle"
    /\ \E i \in Items : status[i] = "queued" /\ ditem' = i /\ dperson' = person[i]
    /\ dpc' = "busy"
    /\ UNCHANGED <<status, person, tid, tries, trails, runAs, ppc, cpc, slocks, tlocks, hpc, hlist, changed, down, crashes, overRoom>>

DispatcherSeesTicketBusy ==
    /\ Up /\ dpc = "busy" /\ Busy(TargetOf[ditem])
    /\ dpc' = "idle"
    /\ UNCHANGED <<status, person, tid, tries, trails, runAs, ditem, dperson, ppc, cpc, slocks, tlocks, hpc, hlist, changed, down, crashes, overRoom>>

DispatcherSeesTicketFree ==
    /\ Up /\ dpc = "busy" /\ ~Busy(TargetOf[ditem])
    /\ dpc' = "lock"
    /\ UNCHANGED <<status, person, tid, tries, trails, runAs, ditem, dperson, ppc, cpc, slocks, tlocks, hpc, hlist, changed, down, crashes, overRoom>>

DispatcherChecksLock ==
    /\ Up /\ dpc = "lock"
    /\ dpc' = IF LockHeld(ditem) THEN "idle" ELSE "recheck"
    /\ UNCHANGED <<status, person, tid, tries, trails, runAs, ditem, dperson, ppc, cpc, slocks, tlocks, hpc, hlist, changed, down, crashes, overRoom>>

DispatcherRechecksPerson ==
    /\ Up /\ dpc = "recheck" /\ runAs = dperson
    /\ dpc' = "mark"
    /\ UNCHANGED <<status, person, tid, tries, trails, runAs, ditem, dperson, ppc, cpc, slocks, tlocks, hpc, hlist, changed, down, crashes, overRoom>>

\* stillMatches: "it runs as someone else now". Before the fix it skips the run; after it, the run moves to the new person.
DispatcherFindsPersonChanged ==
    /\ Up /\ dpc = "recheck" /\ runAs # dperson
    /\ IF Fixed
         THEN /\ person' = IF status[ditem] = "queued" THEN [person EXCEPT ![ditem] = runAs] ELSE person
              /\ UNCHANGED status
         ELSE /\ status' = IF status[ditem] = "queued" THEN [status EXCEPT ![ditem] = "skipped"] ELSE status
              /\ UNCHANGED person
    /\ dpc' = "idle"
    /\ UNCHANGED <<tid, tries, trails, runAs, ditem, dperson, ppc, cpc, slocks, tlocks, hpc, hlist, changed, down, crashes, overRoom>>

\* UpdatePlayQueueItem queued -> dispatching with a fresh trail id; the fix also requires the person it read.
DispatcherMarksDispatching ==
    /\ Up /\ dpc = "mark"
    /\ IF status[ditem] = "queued" /\ tries[ditem] < MaxTries /\ (~Fixed \/ person[ditem] = dperson)
         THEN /\ status' = [status EXCEPT ![ditem] = "dispatching"]
              /\ tries' = [tries EXCEPT ![ditem] = tries[ditem] + 1]
              /\ tid' = [tid EXCEPT ![ditem] = tries[ditem] + 1]
              /\ dpc' = "acquire"
         ELSE /\ dpc' = "idle" /\ UNCHANGED <<status, tries, tid>>
    /\ UNCHANGED <<person, trails, runAs, ditem, dperson, ppc, cpc, slocks, tlocks, hpc, hlist, changed, down, crashes, overRoom>>

DispatcherTakesStarterLock ==
    /\ Up /\ dpc = "acquire" /\ slocks[dperson] = "free"
    /\ slocks' = [slocks EXCEPT ![dperson] = "dispatcher"]
    /\ dpc' = "place"
    /\ UNCHANGED <<status, person, tid, tries, trails, runAs, ditem, dperson, ppc, cpc, tlocks, hpc, hlist, changed, down, crashes, overRoom>>

Requeue ==
    /\ status' = [status EXCEPT ![ditem] = "queued"]
    /\ tid' = [tid EXCEPT ![ditem] = 0]
    /\ slocks' = [slocks EXCEPT ![dperson] = "free"]
    /\ dpc' = "idle"

\* Placement (RoomRequired): a full computer puts the run back to wait.
DispatcherFindsComputerFull ==
    /\ Up /\ dpc = "place" /\ ~HasRoom
    /\ Requeue
    /\ UNCHANGED <<person, tries, trails, runAs, ditem, dperson, ppc, cpc, tlocks, hpc, hlist, changed, down, crashes, overRoom>>

DispatcherFindsRoom ==
    /\ Up /\ dpc = "place" /\ HasRoom
    /\ dpc' = "refuse"
    /\ UNCHANGED <<status, person, tid, tries, trails, runAs, ditem, dperson, ppc, cpc, slocks, tlocks, hpc, hlist, changed, down, crashes, overRoom>>

\* refuseIfActive; once fixed, under the target's lock.
DispatcherRefusedBusy ==
    /\ Up /\ dpc = "refuse"
    /\ TargetFree(TargetOf[ditem]) /\ Busy(TargetOf[ditem])
    /\ Requeue
    /\ UNCHANGED <<person, tries, trails, runAs, ditem, dperson, ppc, cpc, tlocks, hpc, hlist, changed, down, crashes, overRoom>>

DispatcherPassesRefuse ==
    /\ Up /\ dpc = "refuse"
    /\ TakeTarget(TargetOf[ditem], "dispatcher") /\ ~Busy(TargetOf[ditem])
    /\ dpc' = "create"
    /\ UNCHANGED <<status, person, tid, tries, trails, runAs, ditem, dperson, ppc, cpc, slocks, hpc, hlist, changed, down, crashes, overRoom>>

\* CreatePlayTrail. Once fixed, the insert itself counts the computer's runs and writes nothing when it is full.
DispatcherCreatesTrail ==
    /\ Up /\ dpc = "create" /\ (~Fixed \/ HasRoom)
    /\ trails' = trails \cup {[item |-> ditem, try |-> tid[ditem], target |-> TargetOf[ditem], starter |-> dperson, active |-> TRUE]}
    /\ overRoom' = (overRoom \/ ~HasRoom)
    /\ slocks' = [slocks EXCEPT ![dperson] = "free"]
    /\ FreeTarget(TargetOf[ditem])
    /\ dpc' = "started"
    /\ UNCHANGED <<status, person, tid, tries, runAs, ditem, dperson, ppc, cpc, hpc, hlist, changed, down, crashes>>

DispatcherInsertFindsFull ==
    /\ Up /\ dpc = "create" /\ Fixed /\ ~HasRoom
    /\ Requeue
    /\ FreeTarget(TargetOf[ditem])
    /\ UNCHANGED <<person, tries, trails, runAs, ditem, dperson, ppc, cpc, hpc, hlist, changed, down, crashes, overRoom>>

DispatcherMarksStarted ==
    /\ Up /\ dpc = "started"
    /\ status' = IF status[ditem] = "dispatching" THEN [status EXCEPT ![ditem] = "started"] ELSE status
    /\ dpc' = "idle"
    /\ UNCHANGED <<person, tid, tries, trails, runAs, ditem, dperson, ppc, cpc, slocks, tlocks, hpc, hlist, changed, down, crashes, overRoom>>

----
\* A person pressing Run (RoomPreferred: with the computer full the run still starts, as an overflow).

PressRun(p) ==
    /\ Up /\ ppc[p] = "none"
    /\ ppc' = [ppc EXCEPT ![p] = "acquire"]
    /\ UNCHANGED <<status, person, tid, tries, trails, runAs, dpc, ditem, dperson, cpc, slocks, tlocks, hpc, hlist, changed, down, crashes, overRoom>>

PressTakesStarterLock(p) ==
    /\ Up /\ ppc[p] = "acquire" /\ slocks[p] = "free"
    /\ slocks' = [slocks EXCEPT ![p] = "press"]
    /\ ppc' = [ppc EXCEPT ![p] = "refuse"]
    /\ UNCHANGED <<status, person, tid, tries, trails, runAs, dpc, ditem, dperson, cpc, tlocks, hpc, hlist, changed, down, crashes, overRoom>>

PressRefusedBusy(p) ==
    /\ Up /\ ppc[p] = "refuse"
    /\ TargetFree(PressOn[p]) /\ Busy(PressOn[p])
    /\ slocks' = [slocks EXCEPT ![p] = "free"]
    /\ ppc' = [ppc EXCEPT ![p] = "done"]
    /\ UNCHANGED <<status, person, tid, tries, trails, runAs, dpc, ditem, dperson, cpc, tlocks, hpc, hlist, changed, down, crashes, overRoom>>

PressPassesRefuse(p) ==
    /\ Up /\ ppc[p] = "refuse"
    /\ TakeTarget(PressOn[p], p) /\ ~Busy(PressOn[p])
    /\ ppc' = [ppc EXCEPT ![p] = "create"]
    /\ UNCHANGED <<status, person, tid, tries, trails, runAs, dpc, ditem, dperson, cpc, slocks, hpc, hlist, changed, down, crashes, overRoom>>

PressCreatesTrail(p) ==
    /\ Up /\ ppc[p] = "create"
    /\ trails' = trails \cup {[item |-> "press " \o p, try |-> 0, target |-> PressOn[p], starter |-> p, active |-> TRUE]}
    /\ slocks' = [slocks EXCEPT ![p] = "free"]
    /\ FreeTarget(PressOn[p])
    /\ ppc' = [ppc EXCEPT ![p] = "done"]
    /\ UNCHANGED <<status, person, tid, tries, runAs, dpc, ditem, dperson, cpc, hpc, hlist, changed, down, crashes, overRoom>>

----
\* Continue (or an Agent mention) on the ended earlier run of T1: mayContinue, then the trail goes running again.
\* It resumes on its own computer whatever its room, so it counts as an overflow.

ContinueRun ==
    /\ Up /\ cpc = "none"
    /\ cpc' = "check"
    /\ UNCHANGED <<status, person, tid, tries, trails, runAs, dpc, ditem, dperson, ppc, slocks, tlocks, hpc, hlist, changed, down, crashes, overRoom>>

ContinueRefused ==
    /\ Up /\ cpc = "check"
    /\ TargetFree("T1") /\ Busy("T1")
    /\ cpc' = "done"
    /\ UNCHANGED <<status, person, tid, tries, trails, runAs, dpc, ditem, dperson, ppc, slocks, tlocks, hpc, hlist, changed, down, crashes, overRoom>>

ContinuePasses ==
    /\ Up /\ cpc = "check"
    /\ TakeTarget("T1", "continue") /\ ~Busy("T1")
    /\ cpc' = "save"
    /\ UNCHANGED <<status, person, tid, tries, trails, runAs, dpc, ditem, dperson, ppc, slocks, hpc, hlist, changed, down, crashes, overRoom>>

ContinueSaves ==
    /\ Up /\ cpc = "save"
    /\ \E t \in trails : t.item = "earlier" /\ trails' = (trails \ {t}) \cup {[t EXCEPT !.active = TRUE]}
    /\ FreeTarget("T1")
    /\ cpc' = "done"
    /\ UNCHANGED <<status, person, tid, tries, runAs, dpc, ditem, dperson, ppc, slocks, hpc, hlist, changed, down, crashes, overRoom>>

----
\* Everything else that touches the queue.

RunEnds ==
    /\ Up
    /\ \E t \in Running : trails' = (trails \ {t}) \cup {[t EXCEPT !.active = FALSE]}
    /\ UNCHANGED <<status, person, tid, tries, runAs, dpc, ditem, dperson, ppc, cpc, slocks, tlocks, hpc, hlist, changed, down, crashes, overRoom>>

CancelQueued ==
    /\ Up
    /\ \E i \in Items : status[i] = "queued" /\ status' = [status EXCEPT ![i] = "cancelled"]
    /\ UNCHANGED <<person, tid, tries, trails, runAs, dpc, ditem, dperson, ppc, cpc, slocks, tlocks, hpc, hlist, changed, down, crashes, overRoom>>

ChangeAutoPlayPerson ==
    /\ Up /\ ~changed
    /\ runAs' = "B" /\ changed' = TRUE /\ hpc' = "list"
    /\ UNCHANGED <<status, person, tid, tries, trails, dpc, ditem, dperson, ppc, cpc, slocks, tlocks, hlist, down, crashes, overRoom>>

\* HandleAutoPlayPersonChanged: one read of the queued runs, then one RepointQueueItem each.
HandlerListsQueued ==
    /\ Up /\ hpc = "list"
    /\ hlist' = {i \in Items : status[i] = "queued" /\ person[i] # runAs}
    /\ hpc' = "move"
    /\ UNCHANGED <<status, person, tid, tries, trails, runAs, dpc, ditem, dperson, ppc, cpc, slocks, tlocks, changed, down, crashes, overRoom>>

HandlerMovesOne ==
    /\ Up /\ hpc = "move"
    /\ \E i \in hlist :
        /\ person' = IF status[i] = "queued" THEN [person EXCEPT ![i] = runAs] ELSE person
        /\ hlist' = hlist \ {i}
    /\ UNCHANGED <<status, tid, tries, trails, runAs, dpc, ditem, dperson, ppc, cpc, slocks, tlocks, hpc, changed, down, crashes, overRoom>>

HandlerDone ==
    /\ Up /\ hpc = "move" /\ hlist = {}
    /\ hpc' = "idle"
    /\ UNCHANGED <<status, person, tid, tries, trails, runAs, dpc, ditem, dperson, ppc, cpc, slocks, tlocks, hlist, changed, down, crashes, overRoom>>

\* The server dies: in-memory work and locks are gone; the outbox delivers the person change again.
ServerCrashes ==
    /\ Up /\ crashes = 0
    /\ down' = TRUE /\ crashes' = 1
    /\ dpc' = "idle"
    /\ ppc' = [p \in People |-> IF ppc[p] = "none" THEN "none" ELSE "done"]
    /\ cpc' = IF cpc = "none" THEN "none" ELSE "done"
    /\ slocks' = [p \in People |-> "free"]
    /\ tlocks' = [t \in Tickets |-> "free"]
    /\ hpc' = IF hpc = "idle" THEN "idle" ELSE "list"
    /\ hlist' = {}
    /\ UNCHANGED <<status, person, tid, tries, trails, runAs, ditem, dperson, changed, overRoom>>

\* RecoverDispatchingPlayQueue at boot.
ServerBoots ==
    /\ down
    /\ down' = FALSE
    /\ status' = [i \in Items |-> IF status[i] # "dispatching" THEN status[i]
                                  ELSE IF ItsTrail(i) # {} THEN "started" ELSE "queued"]
    /\ tid' = [i \in Items |-> IF status[i] = "dispatching" /\ ItsTrail(i) = {} THEN 0 ELSE tid[i]]
    /\ UNCHANGED <<person, tries, trails, runAs, dpc, ditem, dperson, ppc, cpc, slocks, tlocks, hpc, hlist, changed, crashes, overRoom>>

Settled ==
    /\ Up /\ dpc = "idle" /\ hpc = "idle" /\ changed /\ cpc = "done"
    /\ \A p \in People : ppc[p] = "done"
    /\ \A i \in Items : status[i] \notin {"queued", "dispatching"}
    /\ Running = {}
    /\ UNCHANGED vars

Next ==
    \/ DispatcherReadsItem \/ DispatcherSeesTicketBusy \/ DispatcherSeesTicketFree \/ DispatcherChecksLock
    \/ DispatcherRechecksPerson \/ DispatcherFindsPersonChanged \/ DispatcherMarksDispatching
    \/ DispatcherTakesStarterLock \/ DispatcherFindsComputerFull \/ DispatcherFindsRoom
    \/ DispatcherRefusedBusy \/ DispatcherPassesRefuse \/ DispatcherCreatesTrail \/ DispatcherInsertFindsFull \/ DispatcherMarksStarted
    \/ \E p \in People : PressRun(p) \/ PressTakesStarterLock(p) \/ PressRefusedBusy(p)
                         \/ PressPassesRefuse(p) \/ PressCreatesTrail(p)
    \/ ContinueRun \/ ContinueRefused \/ ContinuePasses \/ ContinueSaves
    \/ RunEnds \/ CancelQueued \/ ChangeAutoPlayPerson \/ HandlerListsQueued \/ HandlerMovesOne \/ HandlerDone
    \/ ServerCrashes \/ ServerBoots \/ Settled

Spec == Init /\ [][Next]_vars

----
\* The rules.

\* One run at a time on a ticket.
OneRunPerTicket == \A tg \in Tickets : Cardinality({t \in Running : t.target = tg}) <= 1

\* A queued run waits for room: it never lands on a computer already at its runs at once.
\* (A press may land on a full computer, and a Continue resumes where its thread is, so neither is held to this.)
QueuedRunWaitsForRoom == ~overRoom

\* A queued item starts at most one run.
OneRunPerItem == \A i \in Items : Cardinality({t \in trails : t.item = i}) <= 1

\* A cancelled or skipped run never starts.
DecidedNeverRuns == \A i \in Items : status[i] \in {"cancelled", "skipped"} => ~\E t \in trails : t.item = i

\* A started item points at its own trail.
StartedHasItsTrail == \A i \in Items : status[i] = "started" => ItsTrail(i) # {}

\* No run exists for an item that went back to waiting.
NoOrphanRun == \A t \in trails : t.item \in Items => (status[t.item] \in {"dispatching", "started"} /\ t.try = tid[t.item])

\* A started run runs as the person on its queue row.
RunsAsItsPerson == \A i \in Items : status[i] = "started" => \A t \in ItsTrail(i) : t.starter = person[i]

\* One-at-a-time auto play: never two of its runs going at once.
OneAtATime == Cardinality({t \in Running : t.item \in Items}) <= 1

\* Changing an auto play's person moves its waiting runs; none is dropped for it.
PersonChangeDropsNoRun == \A i \in Items : status[i] # "skipped"

\* A dispatching item is the one the dispatcher is starting, or the server is down and boot will settle it.
NoStuckDispatching == \A i \in Items : status[i] = "dispatching" =>
    (down \/ (ditem = i /\ dpc \in {"acquire", "place", "refuse", "create", "started"}))

Bounds == \A i \in Items : tries[i] <= MaxTries
====
