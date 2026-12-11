------------------------------- MODULE Steps -------------------------------
(* Durable automation steps (ADR 0291): one event, a handler of three steps (work, sleep, work), two hosts that may
   both dial in with the automation's token, a server that replaces the old connection with the new one, frames in
   flight, host crashes and server restarts. Fixes names the decisions switched on (see README.md). *)
EXTENDS Naturals, Sequences, FiniteSets

CONSTANTS Fixes, SilentDrops, MaxConns, MaxRuns, MaxCrash

Hosts == {"h1", "h2"}
N     == 3          \* steps 1 and 3 have side effects, step 2 is a sleep
Sleep == 2
Conns == 1..MaxConns
RunIds == 1..MaxRuns
None  == <<>>
Fixed(f) == f \in Fixes

VARIABLES
  cursor,            \* 0 until the event's run is settled, then 1: the event is not delivered again
  done,              \* the steps the server has stored as done for the event
  cur,               \* the automation's live connection on the server, 0 when none
  cstate, chost,     \* each connection on the server: unused, open, closing (dropped, its reader still unwinding), gone
  active,            \* the run in flight on each connection, 0 when none
  wire, hand,        \* frames a host sent that the server has not read; the frame its reader is handling
  nconn, nrun,
  ended, outcome,    \* how many run rows each run has, and the outcome recorded
  hconn, hrun,       \* each host: the connection it believes it has, and its handler's progress
  effects, again,    \* ghost: how often each step's side effect ran; whether one ran after the server stored it done
  claim, grant,      \* "goAhead": the run each step's go-ahead is leased to; whether each host holds a go-ahead
  crashes

vars == <<cursor, done, cur, cstate, chost, active, wire, hand, nconn, nrun, ended, outcome, hconn, hrun, effects, again, claim, grant, crashes>>

Idle == [r |-> 0, stored |-> {}, next |-> 1, phase |-> "none"]

Init ==
  /\ cursor = 0 /\ done = {} /\ cur = 0
  /\ cstate = [c \in Conns |-> "unused"] /\ chost = [c \in Conns |-> "h1"]
  /\ active = [c \in Conns |-> 0] /\ wire = [c \in Conns |-> <<>>] /\ hand = [c \in Conns |-> None]
  /\ nconn = 1 /\ nrun = 1
  /\ ended = [r \in RunIds |-> 0] /\ outcome = [r \in RunIds |-> "none"]
  /\ hconn = [h \in Hosts |-> 0] /\ hrun = [h \in Hosts |-> Idle]
  /\ effects = [s \in 1..N |-> 0] /\ again = FALSE /\ crashes = 0
  /\ claim = [s \in 1..N |-> 0] /\ grant = [h \in Hosts |-> FALSE]

----------------------------------------------------------------------------
(* The server. *)

\* A host dials in; the server drops the connection it had for the automation and takes the new one.
Connect(h) ==
  /\ hconn[h] = 0 /\ nconn <= MaxConns
  /\ cstate' = [c \in Conns |-> IF c = nconn THEN "open" ELSE IF c = cur /\ cstate[c] = "open" THEN "closing" ELSE cstate[c]]
  /\ chost' = [chost EXCEPT ![nconn] = h]
  /\ cur' = nconn /\ nconn' = nconn + 1
  /\ hconn' = [hconn EXCEPT ![h] = nconn]
  /\ UNCHANGED <<cursor, done, active, wire, hand, nrun, ended, outcome, hrun, effects, again, crashes, claim, grant>>

\* The event goes out with the steps stored so far. "handoff": not while a dropped connection is still unwinding.
Deliver(c) ==
  LET h == chost[c] IN
  /\ c = cur /\ cstate[c] = "open" /\ active[c] = 0 /\ hand[c] = None /\ cursor = 0 /\ nrun <= MaxRuns
  /\ hconn[h] = c /\ hrun[h].phase = "none"
  /\ Fixed("handoff") => \A d \in Conns : cstate[d] # "closing"
  /\ active' = [active EXCEPT ![c] = nrun]
  /\ hrun' = [hrun EXCEPT ![h] = [r |-> nrun, stored |-> done, next |-> 1, phase |-> "ready"]]
  /\ nrun' = nrun + 1
  /\ UNCHANGED <<cursor, done, cur, cstate, chost, wire, hand, nconn, ended, outcome, hconn, effects, again, crashes, claim, grant>>

Read(c) ==
  /\ cstate[c] = "open" /\ hand[c] = None /\ wire[c] # <<>>
  /\ hand' = [hand EXCEPT ![c] = Head(wire[c])] /\ wire' = [wire EXCEPT ![c] = Tail(wire[c])]
  /\ UNCHANGED <<cursor, done, cur, cstate, chost, active, nconn, nrun, ended, outcome, hconn, hrun, effects, again, crashes, claim, grant>>

\* A frame already read is handled to the end, even after the connection was dropped. A finished run is a run row and
\* then the cursor: two writes as first built, one with "atomicEnd".
Handle(c) ==
  LET f == hand[c] IN
  /\ f # None
  /\ \/ /\ f[1] = "step"
        /\ done' = IF active[c] = f[2] THEN done \cup {f[3]} ELSE done
        /\ hand' = [hand EXCEPT ![c] = None]
        /\ UNCHANGED <<cursor, active, ended, outcome, claim, grant>>
     \/ /\ f[1] = "finished"
        /\ IF active[c] # f[2]
             THEN hand' = [hand EXCEPT ![c] = None] /\ UNCHANGED <<cursor, active, ended, outcome, claim, grant>>
             ELSE /\ active' = [active EXCEPT ![c] = 0]
                  /\ ended' = [ended EXCEPT ![f[2]] = @ + 1] /\ outcome' = [outcome EXCEPT ![f[2]] = "success"]
                  /\ IF Fixed("atomicEnd")
                       THEN cursor' = 1 /\ hand' = [hand EXCEPT ![c] = None]
                       ELSE cursor' = cursor /\ hand' = [hand EXCEPT ![c] = <<"cursor">>]
        /\ done' = done
     \/ /\ f[1] = "cursor"
        /\ cursor' = 1 /\ hand' = [hand EXCEPT ![c] = None]
        /\ UNCHANGED <<done, active, ended, outcome, claim, grant>>
  /\ UNCHANGED <<cur, cstate, chost, wire, nconn, nrun, hconn, hrun, effects, again, crashes, claim, grant>>

\* The server sees the connection end: a ping that timed out, a revoked token, the host gone.
Drop(c) ==
  /\ cstate[c] = "open"
  /\ cstate' = [cstate EXCEPT ![c] = "closing"]
  /\ cur' = IF cur = c THEN 0 ELSE cur
  /\ UNCHANGED <<cursor, done, chost, active, wire, hand, nconn, nrun, ended, outcome, hconn, hrun, effects, again, crashes, claim, grant>>

\* The dropped connection's reader unwinds: a run still in flight is recorded as a crash, the cursor stays.
Unwind(c) ==
  /\ cstate[c] = "closing" /\ hand[c] = None
  /\ cstate' = [cstate EXCEPT ![c] = "gone"] /\ wire' = [wire EXCEPT ![c] = <<>>]
  /\ active' = [active EXCEPT ![c] = 0]
  /\ IF active[c] = 0 THEN UNCHANGED <<ended, outcome, claim, grant>>
     ELSE ended' = [ended EXCEPT ![active[c]] = @ + 1] /\ outcome' = [outcome EXCEPT ![active[c]] = "crash"]
  /\ UNCHANGED <<cursor, done, cur, chost, hand, nconn, nrun, hconn, hrun, effects, again, crashes, claim, grant>>

\* The server process dies: connections, the frame in hand and the runs in flight are gone; the rows are not.
Restart ==
  /\ crashes < MaxCrash /\ crashes' = crashes + 1
  /\ cstate' = [c \in Conns |-> IF cstate[c] \in {"open", "closing"} THEN "gone" ELSE cstate[c]]
  /\ active' = [c \in Conns |-> 0] /\ wire' = [c \in Conns |-> <<>>] /\ hand' = [c \in Conns |-> None]
  /\ cur' = 0
  /\ UNCHANGED <<cursor, done, chost, nconn, nrun, ended, outcome, hconn, hrun, effects, again, claim, grant>>

----------------------------------------------------------------------------
(* A host running the handler. Its frames go nowhere once the server dropped the connection. *)

OnWire(h) == cstate[hconn[h]] = "open"
\* With SilentDrops off a host learns its connection ended before it does anything else.
Knows(h) == hconn[h] # 0 /\ (SilentDrops \/ OnWire(h))
Send(h, f) == wire' = IF OnWire(h) THEN [wire EXCEPT ![hconn[h]] = Append(@, f)] ELSE wire

Notices(h) ==
  /\ hconn[h] # 0 /\ ~OnWire(h)
  /\ hconn' = [hconn EXCEPT ![h] = 0] /\ hrun' = [hrun EXCEPT ![h] = Idle] /\ grant' = [grant EXCEPT ![h] = FALSE]
  /\ UNCHANGED <<cursor, done, cur, cstate, chost, active, wire, hand, nconn, nrun, ended, outcome, effects, again, claim, crashes>>

\* A step whose result came with the event is not run.
Skip(h) ==
  LET r == hrun[h] IN
  /\ Knows(h) /\ r.phase = "ready" /\ r.next <= N /\ r.next \in r.stored
  /\ hrun' = [hrun EXCEPT ![h].next = @ + 1, ![h].phase = IF r.next = Sleep THEN "pause" ELSE "ready"]
  /\ UNCHANGED <<cursor, done, cur, cstate, chost, active, wire, hand, nconn, nrun, ended, outcome, hconn, effects, again, crashes, claim, grant>>

Effect(h) ==
  LET r == hrun[h] IN
  /\ Knows(h) /\ r.phase = "ready" /\ r.next <= N /\ r.next \notin r.stored
  /\ Fixed("goAhead") => grant[h]
  /\ effects' = [effects EXCEPT ![r.next] = IF @ < 3 THEN @ + 1 ELSE @]
  /\ again' = (again \/ r.next \in done)
  /\ hrun' = [hrun EXCEPT ![h].phase = "effect"]
  /\ UNCHANGED <<cursor, done, cur, cstate, chost, active, wire, hand, nconn, nrun, ended, outcome, hconn, claim, grant, crashes>>

Report(h) ==
  LET r == hrun[h] IN
  /\ Knows(h) /\ r.phase = "effect"
  /\ Send(h, <<"step", r.r, r.next>>)
  /\ hrun' = [hrun EXCEPT ![h].stored = @ \cup {r.next}, ![h].next = @ + 1,
                          ![h].phase = IF r.next = Sleep THEN "pause" ELSE "ready"]
  /\ grant' = [grant EXCEPT ![h] = FALSE]
  /\ UNCHANGED <<cursor, done, cur, cstate, chost, active, hand, nconn, nrun, ended, outcome, hconn, effects, again, claim, crashes>>

Wake(h) ==
  /\ Knows(h) /\ hrun[h].phase = "pause"
  /\ hrun' = [hrun EXCEPT ![h].phase = "ready"]
  /\ UNCHANGED <<cursor, done, cur, cstate, chost, active, wire, hand, nconn, nrun, ended, outcome, hconn, effects, again, crashes, claim, grant>>

Finish(h) ==
  LET r == hrun[h] IN
  /\ Knows(h) /\ r.phase = "ready" /\ r.next = N + 1
  /\ Send(h, <<"finished", r.r>>)
  /\ hrun' = [hrun EXCEPT ![h] = Idle]
  /\ UNCHANGED <<cursor, done, cur, cstate, chost, active, hand, nconn, nrun, ended, outcome, hconn, effects, again, crashes, claim, grant>>

\* The host process dies; the server sees its connection end.
HostDies(h) ==
  /\ hconn[h] # 0 /\ crashes < MaxCrash /\ crashes' = crashes + 1
  /\ cstate' = [cstate EXCEPT ![hconn[h]] = IF @ = "open" THEN "closing" ELSE @]
  /\ cur' = IF cur = hconn[h] THEN 0 ELSE cur
  /\ hconn' = [hconn EXCEPT ![h] = 0] /\ hrun' = [hrun EXCEPT ![h] = Idle] /\ grant' = [grant EXCEPT ![h] = FALSE]
  /\ UNCHANGED <<cursor, done, chost, active, wire, hand, nconn, nrun, ended, outcome, effects, again, claim>>

\* "goAhead": before a step's side effect the host asks, and the server answers only on the connection it holds open for
\* the run in flight, for a step not stored done and not leased to another run. The go-ahead is a lease.
AskGoAhead(h) ==
  LET r == hrun[h] c == hconn[h] IN
  /\ Fixed("goAhead") /\ Knows(h) /\ OnWire(h) /\ ~grant[h]
  /\ r.phase = "ready" /\ r.next <= N /\ r.next \notin r.stored /\ r.next # Sleep
  /\ active[c] = r.r /\ r.next \notin done /\ claim[r.next] \in {0, r.r}
  /\ claim' = [claim EXCEPT ![r.next] = r.r] /\ grant' = [grant EXCEPT ![h] = TRUE]
  /\ UNCHANGED <<cursor, done, cur, cstate, chost, active, wire, hand, nconn, nrun, ended, outcome, hconn, hrun, effects, again, crashes>>

\* A lease runs out once its run is no longer in flight anywhere: the server may lease the step again, and a host still
\* holding the go-ahead does not start the effect past its deadline (the lease's assumption: bounded clock drift).
LeaseLapses(st) ==
  /\ claim[st] # 0 /\ \A c \in Conns : active[c] # claim[st]
  /\ claim' = [claim EXCEPT ![st] = 0]
  /\ grant' = [h \in Hosts |-> grant[h] /\ hrun[h].r # claim[st]]
  /\ UNCHANGED <<cursor, done, cur, cstate, chost, active, wire, hand, nconn, nrun, ended, outcome, hconn, hrun, effects, again, crashes>>

\* A step whose report was stored releases its lease.
Released(st) ==
  /\ claim[st] # 0 /\ st \in done
  /\ claim' = [claim EXCEPT ![st] = 0]
  /\ UNCHANGED <<cursor, done, cur, cstate, chost, active, wire, hand, nconn, nrun, ended, outcome, hconn, hrun, effects, again, grant, crashes>>

Next ==
  \/ \E h \in Hosts : AskGoAhead(h)
  \/ \E st \in 1..N : LeaseLapses(st) \/ Released(st)
  \/ \E h \in Hosts : Connect(h) \/ Notices(h) \/ Skip(h) \/ Effect(h) \/ Report(h) \/ Wake(h) \/ Finish(h) \/ HostDies(h)
  \/ \E c \in Conns : Deliver(c) \/ Read(c) \/ Handle(c) \/ Drop(c) \/ Unwind(c)
  \/ Restart

Spec == Init /\ [][Next]_vars

----------------------------------------------------------------------------
\* A step the server stored as done never runs its side effect again.
FinishedNeverReruns == ~again
\* A run has at most one run row.
RunEndsOnce == \A r \in RunIds : ended[r] <= 1
\* The event's handler completes at most once: one settled run, after which the event is never delivered again.
EventSettlesOnce == Cardinality({r \in RunIds : outcome[r] = "success"}) <= 1
\* What at-least-once still allows: a side effect repeats only for a step the server never stored.
=============================================================================
