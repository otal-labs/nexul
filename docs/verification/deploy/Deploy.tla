---- MODULE Deploy ----
\* One deploy of a stack, from its deploy.requested outbox row to the status it ends in.
\* Actors: the runner handler's deploy.requested subscriber, its dispatchPending, its deploy.cancel_requested
\* subscriber, the deploy.status_changed subscriber, a person pressing Cancel, one runner and its connection, and one
\* server crash. Every SQLite transaction is one atomic step; every read or lock section the Go code acts on later
\* is its own step. The relay is the fixed one: a row stays unpublished until its handler returned.
\* Fixed = FALSE is the code as it was; Fixed = TRUE is the code after the fixes.
EXTENDS Naturals, Sequences

CONSTANT Fixed

Starters == {"req", "disp"}   \* handleRequest, and dispatchPending on a connect
Free == [pc |-> "idle", ep |-> 0]

VARIABLES
    status,     \* deploys.status: pending, healthy, failed
    req,        \* the deploy.requested outbox row: unpub, inflight (handed to its subscriber), pub
    creq,       \* the deploy.cancel_requested row: none, unpub, inflight, pub
    capi,       \* the Cancel use-case: idle, checked, done
    st,         \* each starter: where it is in handleRequest or dispatchPending
    pending,    \* the handler's in-memory queue holds the deploy; Fixed: until a starter claims it
    job,        \* the connection's job is the deploy (setJob)
    tomb,       \* Fixed: a cancel arrived before the handler had the deploy
    ended,      \* Fixed: the handler published the deploy's end
    asked,      \* Fixed: a cancel was sent for the job, and the runner has not answered
    cs,         \* the cancel subscriber: idle, send, publish
    statusQ,    \* status_changed events on the bus, in memory
    conn,       \* the runner is connected
    toRunner,   \* frames written to the runner's websocket, in order
    rjob,       \* the runner's job: none, running, done, aborted (its connection ended), stopped (a cancel frame)
    rframe,     \* the runner's deploy_result in flight: none, healthy, failed
    down,       \* the server is down after a crash
    budget,     \* one crash, one disconnect, one denied build, one cancel
    early,      \* history: a cancel reached the handler before the deploy reached the runner
    ranAfterEarly, stopped, \* history: a cancel frame stopped the running job
    served      \* history: the runner finished with the new version serving

vars == <<status, req, creq, capi, st, pending, job, tomb, ended, asked, cs, statusQ, conn, toRunner, rjob, rframe, down, budget,
          early, ranAfterEarly, stopped, served>>
handler == <<st, pending, job, tomb, ended, asked, cs>>
runner == <<toRunner, rjob, rframe>>
hist == <<early, ranAfterEarly, stopped, served>>

Init ==
    /\ status = "pending" /\ req = "unpub" /\ creq = "none" /\ capi = "idle"
    /\ st = [a \in Starters |-> Free]
    /\ pending = FALSE /\ job = FALSE /\ tomb = FALSE /\ ended = FALSE /\ asked = FALSE /\ cs = "idle"
    /\ statusQ = <<>>
    /\ conn = TRUE /\ toRunner = <<>> /\ rjob = "none" /\ rframe = "none"
    /\ down = FALSE
    /\ budget = [crash |-> 1, drop |-> 1, deny |-> 1, cancel |-> 1]
    /\ early = FALSE /\ ranAfterEarly = FALSE /\ stopped = FALSE /\ served = FALSE

Up == ~down
Spend(k) == budget[k] > 0 /\ budget' = [budget EXCEPT ![k] = 0]
\* The deploy's end goes on the bus. Fixed: once, whether a result, a cancel or a disconnect brings it first.
End(s) == IF Fixed /\ ended THEN UNCHANGED <<statusQ, ended>>
          ELSE statusQ' = Append(statusQ, s) /\ ended' = Fixed
Fail == End("failed")
SetSt(a, pc) == st' = [st EXCEPT ![a].pc = pc]
\* The connection a starter claimed: a reconnect is a new one, and a frame for the old one fails.
Epoch == 1 - budget.drop
SameConn(a) == conn /\ st[a].ep = Epoch
To(a, pc) == st' = [st EXCEPT ![a] = [pc |-> pc, ep |-> Epoch]]
\* A starter is done: handleRequest returning lets the relay mark its row.
Finish(a) == /\ st' = [st EXCEPT ![a] = Free]
             /\ req' = IF a = "req" THEN "pub" ELSE req

----
\* The person presses Cancel: deploy.Cancel reads the deploy, then writes deploy.cancel_requested.

CancelChecks ==
    /\ Up /\ capi = "idle" /\ status = "pending" /\ Spend("cancel")
    /\ capi' = "checked"
    /\ UNCHANGED <<status, req, creq, handler, statusQ, conn, runner, down, hist>>

CancelWrites ==
    /\ Up /\ capi = "checked"
    /\ capi' = "done" /\ creq' = "unpub"
    /\ UNCHANGED <<status, req, handler, statusQ, conn, runner, down, budget, hist>>

----
\* handleRequest (the "req" starter) and dispatchPending (the "disp" starter).

\* Fixed: the deploy joins the queue first, unless a cancel for it came before.
ReqTakes ==
    /\ Up /\ req = "unpub" /\ st["req"].pc = "idle"
    /\ IF Fixed /\ tomb
       THEN tomb' = FALSE /\ req' = "pub" /\ UNCHANGED <<st, pending>>
       ELSE req' = "inflight" /\ SetSt("req", "pick") /\ pending' = (pending \/ Fixed) /\ UNCHANGED tomb
    /\ UNCHANGED <<status, creq, capi, job, ended, asked, cs, statusQ, conn, runner, down, budget, hist>>

\* idleConnected: a connected runner with no job; otherwise the request waits in the queue.
ReqPicksRunner ==
    /\ Up /\ st["req"].pc = "pick" /\ conn /\ ~job
    /\ To("req", "claim")
    /\ UNCHANGED <<status, req, creq, capi, pending, job, tomb, ended, asked, cs, statusQ, conn, runner, down, budget, hist>>

ReqQueues ==
    /\ Up /\ st["req"].pc = "pick" /\ (~conn \/ job)
    /\ Finish("req")
    /\ pending' = (pending \/ ~Fixed)
    /\ UNCHANGED <<status, creq, capi, job, tomb, ended, asked, cs, statusQ, conn, runner, down, budget, hist>>

\* The queued deploy for a runner that connected, went idle or sent a heartbeat. Fixed: it stays in the queue.
DispPops ==
    /\ Up /\ st["disp"].pc = "idle" /\ pending /\ conn /\ ~job
    /\ pending' = Fixed
    /\ To("disp", "claim")
    /\ UNCHANGED <<status, req, creq, capi, job, tomb, ended, asked, cs, statusQ, conn, runner, down, budget, hist>>

\* dispatchOne builds the frame, reading the environment and a clone token over the network: slow, so any step can come
\* between the pick and what follows here. A build whose clone credential is refused, or never came, fails.
StarterDenied(a) ==
    /\ Up /\ st[a].pc = "claim" /\ Spend("deny")
    /\ Finish(a)
    /\ IF Fixed /\ pending
       THEN pending' = FALSE /\ Fail
       ELSE UNCHANGED <<pending, statusQ, ended>>
    /\ UNCHANGED <<status, creq, capi, job, tomb, asked, cs, conn, runner, down, hist>>

\* The read failed for now. Before, the deploy went back to the queue whatever had happened to it meanwhile.
TokenFails(a) ==
    /\ Up /\ st[a].pc = "claim"
    /\ Finish(a)
    /\ pending' = (pending \/ ~Fixed)
    /\ UNCHANGED <<status, creq, capi, job, tomb, ended, asked, cs, statusQ, conn, runner, down, budget, hist>>

\* setJob, before the frame goes out. Fixed: under the handler's lock, out of the queue and onto a runner still free.
StarterClaims(a) ==
    /\ Up /\ st[a].pc = "claim"
    /\ IF Fixed /\ (~pending \/ job \/ ~SameConn(a))
       THEN Finish(a) /\ UNCHANGED <<pending, job>>
       ELSE job' = TRUE /\ pending' = (pending /\ ~Fixed) /\ To(a, "send") /\ UNCHANGED req
    /\ UNCHANGED <<status, creq, capi, tomb, ended, asked, cs, statusQ, conn, runner, down, budget, hist>>

\* The assign frame goes out; with the runner gone the send fails, the job is dropped and the deploy queued again.
\* Fixed: a failed send queues only a job still its own, and a deploy cancelled meanwhile is not sent and fails here.
StarterSends(a) ==
    /\ Up /\ st[a].pc = "send"
    /\ Finish(a)
    /\ IF Fixed /\ job /\ asked
       THEN job' = FALSE /\ asked' = FALSE /\ Fail /\ UNCHANGED <<toRunner, pending>>
       ELSE /\ UNCHANGED <<asked, statusQ, ended>>
            /\ IF SameConn(a)
               THEN /\ toRunner' = IF Fixed /\ ~job THEN toRunner ELSE Append(toRunner, "assign")
                    /\ UNCHANGED <<job, pending>>
               ELSE /\ job' = FALSE
                    /\ pending' = (pending \/ job \/ ~Fixed)
                    /\ UNCHANGED toRunner
    /\ UNCHANGED <<status, creq, capi, tomb, cs, conn, rjob, rframe, down, budget, hist>>

----
\* The deploy.cancel_requested subscriber, Handler.Cancel.

\* One lock section: drop it from the queue, or take it off the runner's connection, or find nothing. Fixed: finding
\* nothing leaves a mark that drops the deploy when it gets here, and still ends it, unless its end was published.
CancelFinds ==
    /\ Up /\ creq = "unpub" /\ cs = "idle"
    /\ early' = (early \/ (~pending /\ ~job /\ rjob \in {"none", "aborted"} /\ "assign" \notin {toRunner[i] : i \in 1..Len(toRunner)}))
    /\ \/ /\ pending
          /\ pending' = FALSE /\ cs' = "publish" /\ UNCHANGED <<job, tomb, asked>>
       \/ /\ ~pending /\ job
          /\ job' = Fixed /\ asked' = Fixed /\ cs' = "send" /\ UNCHANGED <<pending, tomb>>
       \/ /\ ~pending /\ ~job
          /\ tomb' = (tomb \/ (Fixed /\ ~ended)) /\ cs' = (IF Fixed /\ ~ended THEN "publish" ELSE "idle") /\ UNCHANGED <<pending, job, asked>>
    /\ creq' = IF ~pending /\ ~job /\ (~Fixed \/ ended) THEN "pub" ELSE "inflight"
    /\ UNCHANGED <<status, req, capi, st, ended, statusQ, conn, runner, down, budget, ranAfterEarly, stopped, served>>

\* Fixed: the runner's result ends the deploy, since only the runner knows whether the new version has taken over.
CancelSendsFrame ==
    /\ Up /\ cs = "send"
    /\ IF conn THEN toRunner' = Append(toRunner, "cancel") ELSE UNCHANGED toRunner
    /\ IF Fixed THEN cs' = "idle" /\ creq' = "pub" ELSE cs' = "publish" /\ UNCHANGED creq
    /\ UNCHANGED <<status, req, capi, st, pending, job, tomb, ended, asked, statusQ, conn, rjob, rframe, down, budget, hist>>

CancelPublishes ==
    /\ Up /\ cs = "publish"
    /\ Fail
    /\ cs' = "idle" /\ creq' = "pub"
    /\ UNCHANGED <<status, req, capi, st, pending, job, tomb, asked, conn, runner, down, budget, hist>>

----
\* The runner and its connection.

\* Fixed: a cancel that finds the old version already down changes nothing, and the job goes on to its result.
RunnerReadsFrame ==
    /\ conn /\ toRunner /= <<>>
    /\ toRunner' = Tail(toRunner)
    /\ \/ /\ Head(toRunner) = "assign"
          /\ rjob' = IF rjob /= "running" THEN "running" ELSE rjob
          /\ ranAfterEarly' = (ranAfterEarly \/ (early /\ rjob /= "running"))
          /\ UNCHANGED <<rframe, stopped>>
       \/ /\ Head(toRunner) = "cancel" /\ rjob = "running"
          /\ rjob' = "stopped" /\ rframe' = "failed" /\ stopped' = TRUE
          /\ UNCHANGED ranAfterEarly
       \/ /\ Head(toRunner) = "cancel" /\ (Fixed \/ rjob /= "running")
          /\ UNCHANGED <<rjob, rframe, stopped, ranAfterEarly>>
    /\ UNCHANGED <<status, req, creq, capi, handler, statusQ, conn, down, budget, early, served>>

RunnerFinishes ==
    /\ rjob = "running"
    /\ rjob' = "done"
    /\ \E r \in {"healthy", "failed"} : rframe' = r /\ served' = (r = "healthy")
    /\ UNCHANGED <<status, req, creq, capi, handler, statusQ, conn, toRunner, down, budget, early, ranAfterEarly, stopped>>

\* readLoop: deploy_result clears the job and publishes status_changed.
ServerReadsResult ==
    /\ Up /\ conn /\ rframe /= "none"
    /\ job' = FALSE
    /\ End(rframe)
    /\ rframe' = "none"
    /\ UNCHANGED <<status, req, creq, capi, st, pending, tomb, cs, conn, toRunner, rjob, down, budget, hist>>
    /\ asked' = FALSE

\* The connection drops: the runner's job context ends with it, and readLoop fails a job it still owned.
RunnerDisconnects ==
    /\ Up /\ conn /\ Spend("drop")
    /\ conn' = FALSE
    /\ toRunner' = <<>> /\ rframe' = "none"
    /\ rjob' = IF rjob = "running" THEN "aborted" ELSE rjob
    /\ job' = FALSE
    /\ IF job THEN Fail ELSE UNCHANGED <<statusQ, ended>>
    /\ UNCHANGED <<status, req, creq, capi, st, pending, tomb, cs, down, hist>>
    /\ asked' = FALSE

RunnerReconnects ==
    /\ Up /\ ~conn
    /\ conn' = TRUE
    /\ UNCHANGED <<status, req, creq, capi, handler, statusQ, runner, down, budget, hist>>

----
\* The deploy.status_changed subscriber: transition, where a second terminal status is refused.

StatusLands ==
    /\ Up /\ statusQ /= <<>>
    /\ LET to == Head(statusQ) IN
         /\ status' = IF status = "pending" THEN to ELSE status
    /\ statusQ' = Tail(statusQ)
    /\ UNCHANGED <<req, creq, capi, handler, conn, runner, down, budget, hist>>

----

\* The server process dies: its memory goes, unpublished rows stay, and the runner's job dies with its connection.
ServerCrashes ==
    /\ Up /\ Spend("crash")
    /\ down' = TRUE
    /\ st' = [a \in Starters |-> Free]
    /\ pending' = FALSE /\ job' = FALSE /\ tomb' = FALSE /\ ended' = FALSE /\ asked' = FALSE /\ cs' = "idle"
    /\ statusQ' = <<>>
    /\ req' = IF req = "inflight" THEN "unpub" ELSE req
    /\ creq' = IF creq = "inflight" THEN "unpub" ELSE creq
    /\ capi' = IF capi = "checked" THEN "done" ELSE capi
    /\ conn' = FALSE /\ toRunner' = <<>> /\ rframe' = "none"
    /\ rjob' = IF rjob = "running" THEN "aborted" ELSE rjob
    /\ UNCHANGED <<status, hist>>

\* Boot. Fixed: one transaction fails a pending deploy whose request the relay already handed out, since its queue
\* and its runner's job died with the old process, or that someone cancelled, since the cancel's work in memory died
\* too. It marks published the request and cancel rows of every deploy no longer pending, so one still waiting for a deploy that has ended is dropped.
Orphaned == status = "pending" /\ (req = "pub" \/ creq /= "none")
ServerBoots ==
    /\ down
    /\ down' = FALSE
    /\ status' = IF Fixed /\ Orphaned THEN "failed" ELSE status
    /\ req' = IF Fixed /\ (Orphaned \/ status /= "pending") THEN "pub" ELSE req
    /\ creq' = IF Fixed /\ (Orphaned \/ status /= "pending") THEN "pub" ELSE creq
    /\ UNCHANGED <<capi, handler, statusQ, conn, runner, budget, hist>>

\* The deploy ended and nothing is in flight; a stuck pending deploy has no such step, and NoStuckPending names it.
Done == status /= "pending" /\ UNCHANGED vars

Next ==
    \/ CancelChecks \/ CancelWrites
    \/ ReqTakes \/ ReqPicksRunner \/ ReqQueues \/ DispPops
    \/ \E a \in Starters : StarterDenied(a) \/ TokenFails(a) \/ StarterClaims(a) \/ StarterSends(a)
    \/ CancelFinds \/ CancelSendsFrame \/ CancelPublishes
    \/ RunnerReadsFrame \/ RunnerFinishes \/ ServerReadsResult \/ RunnerDisconnects \/ RunnerReconnects
    \/ StatusLands
    \/ ServerCrashes \/ ServerBoots
    \/ Done

Spec == Init /\ [][Next]_vars

----
\* Rules.

\* Something can still settle a pending deploy: its request awaits the handler, a starter holds it, the queue or a
\* runner's job has it, a status or result is on its way, a cancel is under way, or the server is down.
Moving ==
    \/ req \in {"unpub", "inflight"}
    \/ \E a \in Starters : st[a].pc /= "idle"
    \/ pending \/ job
    \/ statusQ /= <<>> \/ rframe /= "none"
    \/ cs /= "idle"
    \/ down

\* A deploy never stays pending with nothing left to finish it.
NoStuckPending == status = "pending" => Moving

\* A cancel that reaches the handler before the deploy reaches its runner keeps the deploy from ever running.
CancelledBeforeStartNeverRuns == ~ranAfterEarly

\* A deploy already reported failed is never left running: a cancel is on the wire.
FailedNeverLeftRunning ==
    status = "failed" /\ rjob = "running" => "cancel" \in {toRunner[i] : i \in 1..Len(toRunner)}

\* A deploy the runner brought up is never recorded as failed, unless a lost connection or a crash took its result.
LiveNeverFailed == served /\ status = "failed" => budget.drop = 0 \/ budget.crash = 0

\* A deploy that has ended no longer waits for a runner.
EndedNeverQueued == status /= "pending" => ~pending

\* Whoever listens to the bus hears one end: nothing follows the one that landed.
OneEnd == status /= "pending" => statusQ = <<>>

\* A deploy its runner stopped on a cancel never ends healthy.
StoppedNeverHealthy == stopped => status /= "healthy"

\* A terminal status never changes, checked on each step.
TerminalStays == [][status /= "pending" => status' = status]_vars

====
