------------------------------- MODULE Trial -------------------------------
(* Changes on trial (ADR 0299): two creates race through one gateway slot while the revert loop, a person, an Owner
   switching trials off, failing provider calls and crashes interleave. Fixes names the design decisions that are
   switched on; removing one from fixed.cfg reproduces the bug path that decision closes (see README.md). *)
EXTENDS Naturals, FiniteSets

CONSTANTS Fixes, MaxCrash, MaxFail, MaxTries

Changes == {"c1", "c2"}
Hosts   == {"h1", "h2"}
Final   == {"confirmed", "reverted", "failed"}
Open    == {"pending", "reverting"}
Fixed(f) == f \in Fixes

VARIABLES
  kind, host, broken,          \* the scenario, chosen once
  rec0, route0, stack0, gw0,   \* what existed before either create
  setting,                     \* the Owner switch
  rec, route, stack,           \* provider records, tunnel routes, the gateway's backing stack: who made each
  gw, expRow, expRec,          \* rows: the gateway (who made it), each create's exposure and the record it names
  trial, late,                 \* the trial row of each create, and whether its deadline passed
  cpc, cl,                     \* each create request: where it is, what it remembers
  rpc, rcur, rl,               \* the revert loop: step, trial in hand, what this pass remembers
  audit,                       \* the audit rows written for each trial
  took,                        \* ghost: <<what, made by>> for everything the revert of a trial removed
  gwSavedOn,                   \* ghost: the setting when a create's gateway row was committed
  gate,                        \* who is at the provider for exposure work: "free", a create, or "revert"
  crashes, fails

vars == <<kind, host, broken, rec0, route0, stack0, gw0, setting, rec, route, stack, gw, expRow, expRec, trial, late,
          cpc, cl, rpc, rcur, rl, audit, took, gwSavedOn, gate, crashes, fails>>
scenario == <<kind, host, broken, rec0, route0, stack0, gw0>>

NoTrial == [st |-> "none", namesGw |-> FALSE, namesExp |-> FALSE, keepRec |-> FALSE, keepStack |-> FALSE, prevRoute |-> "none",
            removed |-> {}, tries |-> 0]
NoLocal == [asked |-> FALSE, prov |-> FALSE, reused |-> FALSE, stackReused |-> FALSE, prevRoute |-> "none", recId |-> "none"]
NoPass  == [removed |-> {}, kept |-> {}]
NoAudit == [n |-> 0, removed |-> {}, kept |-> {}, left |-> {}]

Init ==
  /\ kind \in [Changes -> {"gateway", "exposure", "deploy"}]
  /\ host \in {[c1 |-> "h1", c2 |-> h] : h \in Hosts}
  /\ broken \in BOOLEAN
  /\ rec0 \in [Hosts -> {"none", "pre"}] /\ route0 \in [Hosts -> {"none", "pre"}]
  /\ \E p \in {<<"none", "none">>, <<"none", "pre">>, <<"pre", "pre">>} : gw0 = p[1] /\ stack0 = p[2]
  /\ setting = TRUE
  /\ rec = rec0 /\ route = route0 /\ stack = stack0 /\ gw = gw0
  /\ expRow = [c \in Changes |-> FALSE] /\ expRec = [c \in Changes |-> "none"]
  /\ trial = [c \in Changes |-> NoTrial] /\ late = [c \in Changes |-> FALSE]
  /\ cpc = [c \in Changes |-> "start"] /\ cl = [c \in Changes |-> NoLocal]
  /\ rpc = "idle" /\ rcur = "c1" /\ rl = NoPass
  /\ audit = [c \in Changes |-> NoAudit] /\ took = [c \in Changes |-> {}]
  /\ gwSavedOn = [c \in Changes |-> FALSE] /\ gate = "free"
  /\ crashes = 0 /\ fails = 0

Asks(c) == kind[c] # "deploy" /\ setting
\* "gate": one exposure create or removal is at the provider at a time, so a revert and a create never interleave there.
GateFree == Fixed("gate") => gate = "free"
Take(who) == gate' = IF Fixed("gate") THEN who ELSE gate
Give(who) == gate' = IF gate = who THEN "free" ELSE gate
\* The first thing a create reads: the hostname already has an exposure (it returns that one, or a conflict).
HostnameTaken(c) == \E d \in Changes \ {c} : expRow[d] /\ host[d] = host[c]
\* The gateway is one a trial of another create may still remove, or ("leftover") one a failed revert left half-removed.
Blocking == IF Fixed("leftover") THEN Open \cup {"failed"} ELSE Open
GatewayOnOthersTrial(c) == \E d \in Changes \ {c} : gw = d /\ trial[d].namesGw /\ trial[d].st \in Blocking

----------------------------------------------------------------------------
(* A create. Provisioning reuses a stack of the same name; the route is an upsert; an existing record is adopted. *)

Provision(c, next) ==
  /\ stack' = IF stack = "none" THEN c ELSE stack
  /\ gw' = c
  /\ gwSavedOn' = [gwSavedOn EXCEPT ![c] = Asks(c)]
  /\ cl' = [cl EXCEPT ![c].prov = TRUE, ![c].stackReused = (stack # "none")]
  /\ trial' = IF Fixed("atomic") /\ Asks(c)
                THEN [trial EXCEPT ![c] = [NoTrial EXCEPT !.st = "pending", !.namesGw = TRUE,
                                                        !.keepStack = Fixed("stack") /\ stack # "none"]]
                ELSE trial
  /\ cpc' = [cpc EXCEPT ![c] = next]

GatewayCreate(c) ==
  /\ kind[c] = "gateway" /\ cpc[c] = "start"
  /\ IF gw # "none"
       THEN cpc' = [cpc EXCEPT ![c] = "done"] /\ UNCHANGED <<stack, gw, gwSavedOn, cl, trial>>
       ELSE Provision(c, IF Fixed("atomic") THEN "done" ELSE "decide")
  /\ UNCHANGED <<scenario, setting, rec, route, expRow, expRec, late, rpc, rcur, rl, audit, took, crashes, fails, gate>>

Resolve(c) ==
  /\ kind[c] # "gateway" /\ cpc[c] = "start" /\ GateFree
  /\ \/ HostnameTaken(c) /\ cpc' = [cpc EXCEPT ![c] = "done"] /\ UNCHANGED <<stack, gw, gwSavedOn, cl, trial, gate>>
     \/ ~HostnameTaken(c) /\ gw = "none" /\ Provision(c, "route") /\ Take(c)
     \/ ~HostnameTaken(c) /\ gw # "none" /\ cpc' = [cpc EXCEPT ![c] = "route"] /\ Take(c)
        /\ UNCHANGED <<stack, gw, gwSavedOn, cl, trial>>
     \/ ~HostnameTaken(c) /\ gw # "none" /\ GatewayOnOthersTrial(c) /\ cpc' = [cpc EXCEPT ![c] = "done"]
        /\ UNCHANGED <<stack, gw, gwSavedOn, cl, trial, gate>>
  /\ UNCHANGED <<scenario, setting, rec, route, expRow, expRec, late, rpc, rcur, rl, audit, took, crashes, fails>>

Route(c) ==
  /\ cpc[c] = "route"
  /\ cl' = [cl EXCEPT ![c].prevRoute = route[host[c]]]
  /\ route' = [route EXCEPT ![host[c]] = c]
  /\ cpc' = [cpc EXCEPT ![c] = "rec"]
  /\ UNCHANGED <<scenario, setting, rec, stack, gw, expRow, expRec, trial, late, rpc, rcur, rl, audit, took, gwSavedOn, crashes, fails, gate>>

Record(c) ==
  /\ cpc[c] = "rec"
  /\ IF rec[host[c]] = "none"
       THEN rec' = [rec EXCEPT ![host[c]] = c] /\ cl' = [cl EXCEPT ![c].recId = c]
       ELSE rec' = rec /\ cl' = [cl EXCEPT ![c].reused = TRUE, ![c].recId = rec[host[c]]]
  /\ cpc' = [cpc EXCEPT ![c] = "decide"]
  /\ UNCHANGED <<scenario, setting, route, stack, gw, expRow, expRec, trial, late, rpc, rcur, rl, audit, took, gwSavedOn, crashes, fails, gate>>

\* As first built the setting is read before the write; with "intx" the write decides.
Decide(c) ==
  /\ cpc[c] = "decide"
  /\ cl' = [cl EXCEPT ![c].asked = Asks(c)]
  /\ cpc' = [cpc EXCEPT ![c] = "save"]
  /\ UNCHANGED <<scenario, setting, rec, route, stack, gw, expRow, expRec, trial, late, rpc, rcur, rl, audit, took, gwSavedOn, crashes, fails, gate>>

Wants(c) == IF Fixed("intx") THEN cl[c].asked /\ Asks(c) ELSE cl[c].asked

GatewaySaveTrial(c) ==
  /\ kind[c] = "gateway" /\ cpc[c] = "save"
  /\ trial' = IF Wants(c) THEN [trial EXCEPT ![c] = [NoTrial EXCEPT !.st = "pending", !.namesGw = TRUE,
                                                                    !.keepStack = Fixed("stack") /\ cl[c].stackReused]]
                          ELSE trial
  /\ cpc' = [cpc EXCEPT ![c] = "done"]
  /\ UNCHANGED <<scenario, setting, rec, route, stack, gw, expRow, expRec, late, cl, rpc, rcur, rl, audit, took, gwSavedOn, crashes, fails, gate>>

FreshTrial(c) == [NoTrial EXCEPT !.st = "pending", !.namesExp = TRUE, !.namesGw = cl[c].prov, !.keepRec = cl[c].reused,
                                 !.keepStack = Fixed("stack") /\ cl[c].stackReused,
                                 !.prevRoute = IF Fixed("route") THEN cl[c].prevRoute ELSE "none"]

SaveRefused(c) ==
  \/ gw = "none"                                                    \* the foreign key
  \/ GatewayOnOthersTrial(c)
  \/ Fixed("host") /\ HostnameTaken(c)
  \/ Fixed("atomic") /\ cl[c].prov /\ trial[c].st \in {"reverting", "reverted", "failed"}

SaveExposure(c) ==
  /\ kind[c] # "gateway" /\ cpc[c] = "save"
  /\ IF SaveRefused(c)
       THEN cpc' = [cpc EXCEPT ![c] = "dead"] /\ UNCHANGED <<expRow, expRec, trial, late>>
       ELSE /\ expRow' = [expRow EXCEPT ![c] = TRUE]
            /\ expRec' = [expRec EXCEPT ![c] = cl[c].recId]
            /\ cpc' = [cpc EXCEPT ![c] = "done"]
            /\ IF Fixed("atomic") /\ cl[c].prov /\ trial[c].st = "pending"
                 THEN /\ trial' = [trial EXCEPT ![c].namesExp = TRUE, ![c].keepRec = cl[c].reused,
                                               ![c].prevRoute = IF Fixed("route") THEN cl[c].prevRoute ELSE "none"]
                      /\ late' = late
                 ELSE IF Wants(c) /\ trial[c].st = "none"
                        THEN trial' = [trial EXCEPT ![c] = FreshTrial(c)] /\ late' = late
                        ELSE UNCHANGED <<trial, late>>
  /\ Give(c)
  /\ UNCHANGED <<scenario, setting, rec, route, stack, gw, cl, rpc, rcur, rl, audit, took, gwSavedOn, crashes, fails>>

\* The request dies part-way: a crash, a timeout, a provider error.
Die(c) ==
  /\ cpc[c] \notin {"start", "done", "dead"} /\ crashes < MaxCrash
  /\ cpc' = [cpc EXCEPT ![c] = "dead"] /\ crashes' = crashes + 1 /\ Give(c)
  /\ UNCHANGED <<scenario, setting, rec, route, stack, gw, expRow, expRec, trial, late, cl, rpc, rcur, rl, audit, took, gwSavedOn, fails>>

----------------------------------------------------------------------------
(* The revert loop: one trial at a time, the claim first, then provider calls that may fail, then the rows. *)

Settle(c, st, kept, left) ==
  /\ trial' = [trial EXCEPT ![c].st = st]
  /\ audit' = [audit EXCEPT ![c] = [n |-> audit[c].n + 1, kept |-> kept, left |-> left,
                                    removed |-> IF Fixed("progress") THEN trial[c].removed ELSE rl.removed]]
  /\ rpc' = "idle"

Start(c) ==
  /\ rpc = "idle"
  /\ trial[c].st = "reverting" \/ (trial[c].st = "pending" /\ late[c])
  /\ trial' = [trial EXCEPT ![c].st = "reverting",
                            ![c].tries = IF Fixed("bound") /\ @ < MaxTries THEN @ + 1 ELSE @]
  /\ rcur' = c /\ rl' = NoPass
  /\ rpc' = IF trial[c].namesExp THEN "exp_route" ELSE "gw_check"
  /\ UNCHANGED <<scenario, setting, rec, route, stack, gw, expRow, expRec, late, cpc, cl, audit, took, gwSavedOn, crashes, fails, gate>>

ExpRoute ==
  LET c == rcur h == host[rcur] IN
  /\ rpc = "exp_route" /\ (expRow[c] => ~broken) /\ GateFree
  /\ IF ~expRow[c]
       THEN rpc' = "gw_check" /\ UNCHANGED <<route, took, gate>>
       ELSE \* The route is the hostname's, whoever wrote it last: it goes back to what the create found.
            /\ route' = [route EXCEPT ![h] = trial[c].prevRoute]
            /\ took' = took
            /\ rpc' = "exp_rec" /\ Take("revert")
  /\ UNCHANGED <<scenario, setting, rec, stack, gw, expRow, expRec, trial, late, cpc, cl, rcur, rl, audit, gwSavedOn, crashes, fails>>

ExpRecord ==
  LET c == rcur h == host[rcur] IN
  /\ rpc = "exp_rec" /\ (~trial[c].keepRec => ~broken)
  /\ IF trial[c].keepRec
       THEN rl' = [rl EXCEPT !.kept = @ \cup {"record"}] /\ UNCHANGED <<rec, took>>
       ELSE /\ rl' = rl
            /\ IF rec[h] = expRec[c]
                 THEN rec' = [rec EXCEPT ![h] = "none"] /\ took' = [took EXCEPT ![c] = @ \cup {<<"record", rec[h]>>}]
                 ELSE UNCHANGED <<rec, took>>                       \* not found at the provider: the step is done
  /\ rpc' = "exp_row"
  /\ UNCHANGED <<scenario, setting, route, stack, gw, expRow, expRec, trial, late, cpc, cl, rcur, audit, gwSavedOn, crashes, fails, gate>>

\* "progress" writes what went into the trial row in the same transaction as the row's delete.
Removed(c, what) ==
  /\ rl' = [rl EXCEPT !.removed = @ \cup {what}]
  /\ trial' = IF Fixed("progress") THEN [trial EXCEPT ![c].removed = @ \cup {what}] ELSE trial
  /\ took' = [took EXCEPT ![c] = @ \cup {<<what, c>>}]

ExpRow ==
  /\ rpc = "exp_row"
  /\ expRow' = [expRow EXCEPT ![rcur] = FALSE]
  /\ Removed(rcur, "exposure")
  /\ rpc' = "gw_check" /\ Give("revert")
  /\ UNCHANGED <<scenario, setting, rec, route, stack, gw, expRec, late, cpc, cl, rcur, audit, gwSavedOn, crashes, fails>>

GwCheck ==
  LET c == rcur IN
  /\ rpc = "gw_check"
  /\ IF ~trial[c].namesGw THEN rpc' = "settle" /\ rl' = rl
     ELSE IF gw # c
       THEN rpc' = "settle" /\ rl' = IF Fixed("progress") THEN rl ELSE [rl EXCEPT !.removed = @ \cup {"gateway"}]
     ELSE IF \E d \in Changes \ {c} : expRow[d]
       THEN rpc' = "settle" /\ rl' = [rl EXCEPT !.kept = @ \cup {"gateway"}]
     ELSE rpc' = "gw_stack" /\ rl' = rl
  /\ UNCHANGED <<scenario, setting, rec, route, stack, gw, expRow, expRec, trial, late, cpc, cl, rcur, audit, took, gwSavedOn, crashes, fails, gate>>

GwStack ==
  LET c == rcur IN
  /\ rpc = "gw_stack" /\ (~trial[c].keepStack => ~broken)
  /\ IF trial[c].keepStack
       THEN rl' = [rl EXCEPT !.kept = @ \cup {"stack"}] /\ UNCHANGED <<stack, took>>
       ELSE /\ rl' = rl /\ stack' = "none"
            /\ took' = [took EXCEPT ![c] = @ \cup IF stack # "none" THEN {<<"stack", stack>>} ELSE {}]
  /\ rpc' = "gw_row"
  /\ UNCHANGED <<scenario, setting, rec, route, gw, expRow, expRec, trial, late, cpc, cl, rcur, audit, gwSavedOn, crashes, fails, gate>>

GwRow ==
  /\ rpc = "gw_row"
  /\ gw' = "none"
  /\ Removed(rcur, "gateway")
  /\ rpc' = "settle"
  /\ UNCHANGED <<scenario, setting, rec, route, stack, expRow, expRec, late, cpc, cl, rcur, audit, gwSavedOn, crashes, fails, gate>>

Reverted ==
  /\ rpc = "settle"
  /\ Settle(rcur, "reverted", rl.kept, {})
  /\ UNCHANGED <<scenario, setting, rec, route, stack, gw, expRow, expRec, late, cpc, cl, rcur, rl, took, gwSavedOn, crashes, fails, gate>>

Left(c) == {w \in {"exposure"} : trial[c].namesExp /\ expRow[c]} \cup {w \in {"gateway"} : trial[c].namesGw /\ gw = c}

\* A provider call fails. With "bound" the pass after the last allowed try ends the trial as failed, saying what is left.
Fail ==
  LET c == rcur IN
  /\ \/ rpc = "exp_route" /\ expRow[c]
     \/ rpc = "exp_rec" /\ ~trial[c].keepRec
     \/ rpc = "gw_stack" /\ ~trial[c].keepStack
  /\ broken \/ fails < MaxFail
  /\ fails' = IF broken THEN fails ELSE fails + 1
  /\ IF Fixed("bound") /\ trial[c].tries >= MaxTries
       THEN Settle(c, "failed", rl.kept, Left(c))
       ELSE rpc' = "idle" /\ UNCHANGED <<trial, audit>>
  /\ Give("revert")
  /\ UNCHANGED <<scenario, setting, rec, route, stack, gw, expRow, expRec, late, cpc, cl, rcur, rl, took, gwSavedOn, crashes>>

\* The server dies mid-pass and starts again: the pass's memory is gone, the rows are not.
Crash ==
  /\ rpc # "idle" /\ crashes < MaxCrash
  /\ rpc' = "idle" /\ rl' = NoPass /\ crashes' = crashes + 1 /\ Give("revert")
  /\ UNCHANGED <<scenario, setting, rec, route, stack, gw, expRow, expRec, trial, late, cpc, cl, rcur, audit, took, gwSavedOn, fails>>

----------------------------------------------------------------------------
(* People and time. *)

Tick(c) ==
  /\ trial[c].st = "pending" /\ ~late[c]
  /\ late' = [late EXCEPT ![c] = TRUE]
  /\ UNCHANGED <<scenario, setting, rec, route, stack, gw, expRow, expRec, trial, cpc, cl, rpc, rcur, rl, audit, took, gwSavedOn, crashes, fails, gate>>

\* Keep change from a session. As first built the audit row came from the request middleware, after the commit.
Confirm(c) ==
  /\ trial[c].st = "pending" /\ ~late[c]
  /\ trial' = [trial EXCEPT ![c].st = "confirmed"]
  /\ \/ audit' = [audit EXCEPT ![c].n = @ + 1]
     \/ ~Fixed("confirmaudit") /\ crashes < MaxCrash /\ audit' = audit
  /\ UNCHANGED <<scenario, setting, rec, route, stack, gw, expRow, expRec, late, cpc, cl, rpc, rcur, rl, took, gwSavedOn, crashes, fails, gate>>

SwitchOff ==
  /\ setting /\ setting' = FALSE
  /\ trial' = [c \in Changes |-> IF trial[c].st = "pending" THEN [trial[c] EXCEPT !.st = "confirmed"] ELSE trial[c]]
  /\ audit' = [c \in Changes |-> IF trial[c].st = "pending" THEN [audit[c] EXCEPT !.n = @ + 1] ELSE audit[c]]
  /\ UNCHANGED <<scenario, rec, route, stack, gw, expRow, expRec, late, cpc, cl, rpc, rcur, rl, took, gwSavedOn, crashes, fails, gate>>

\* A person deletes the exposure in the app during its trial. As first built that was a plain delete: the route goes,
\* the record goes if it is the one the exposure names, and the trial is left to its deadline. "deleteReverts": the
\* delete claims the trial and its revert runs at once, putting back what existed before.
DeleteExp(c) ==
  LET h == host[c] IN
  /\ trial[c].st = "pending" /\ trial[c].namesExp /\ expRow[c] /\ cpc[c] \in {"done", "dead"} /\ GateFree
  /\ IF Fixed("deleteReverts")
       THEN /\ trial' = [trial EXCEPT ![c].st = "reverting"] /\ late' = [late EXCEPT ![c] = TRUE]
            /\ UNCHANGED <<rec, route, expRow>>
       ELSE /\ route' = [route EXCEPT ![h] = "none"]
            /\ rec' = IF rec[h] = expRec[c] THEN [rec EXCEPT ![h] = "none"] ELSE rec
            /\ expRow' = [expRow EXCEPT ![c] = FALSE]
            /\ UNCHANGED <<trial, late>>
  /\ UNCHANGED <<scenario, setting, stack, gw, expRec, cpc, cl, rpc, rcur, rl, audit, took, gwSavedOn, gate, crashes, fails>>

Loop == (\E c \in Changes : Start(c)) \/ ExpRoute \/ ExpRecord \/ ExpRow \/ GwCheck \/ GwStack \/ GwRow \/ Reverted \/ Fail

Next ==
  \/ \E c \in Changes : DeleteExp(c)
  \/ \E c \in Changes : GatewayCreate(c) \/ Resolve(c) \/ Route(c) \/ Record(c) \/ Decide(c) \/ GatewaySaveTrial(c)
                        \/ SaveExposure(c) \/ Die(c) \/ Tick(c) \/ Confirm(c)
  \/ Loop \/ Crash \/ SwitchOff

Request(c) == Resolve(c) \/ Route(c) \/ Record(c) \/ Decide(c) \/ SaveExposure(c)
Spec == Init /\ [][Next]_vars /\ WF_vars(Loop) /\ \A c \in Changes : WF_vars(Tick(c)) /\ WF_vars(Request(c))

----------------------------------------------------------------------------
(* Properties. *)

\* What a saved create needs to keep working.
Works(c) ==
  /\ gw # "none" /\ stack # "none"
  /\ expRow[c] => route[host[c]] # "none" /\ rec[host[c]] # "none"

\* A confirmed change is never removed.
ConfirmedStays == \A c \in Changes : trial[c].st = "confirmed" => (trial[c].namesExp => expRow[c]) /\ Works(c)

\* A thing someone else made, never on trial, is never removed.
OthersStay == \A c \in Changes : cpc[c] = "done" /\ expRow[c] /\ trial[c].st = "none" => Works(c)

\* A revert never removes a record, route, stack or gateway that existed before.
BeforeStays ==
  /\ \A h \in Hosts : (rec0[h] = "pre" => rec[h] # "none") /\ (route0[h] = "pre" => route[h] # "none")
  /\ stack0 = "pre" => stack # "none"
  /\ gw0 = "pre" => gw = "pre"

\* A revert removes only what its own create made.
OnlyItsOwn == \A c \in Changes : \A t \in took[c] : t[2] = c

\* Every trial ends once, with one audit row.
OneEnd == \A c \in Changes : audit[c].n = IF trial[c].st \in Final THEN 1 ELSE 0
EndIsFinal == [][\A c \in Changes : trial[c].st \in Final => trial'[c].st = trial[c].st]_vars

\* The revert's audit row says what the revert removed.
AuditTrue ==
  \A c \in Changes : trial[c].st \in {"reverted", "failed"} =>
    audit[c].removed = {w \in {"exposure", "gateway"} : <<w, c>> \in took[c]}

\* Nothing a reverted or failed trial named is still there without the audit row saying so.
NothingHalf ==
  \A c \in Changes : trial[c].st \in {"reverted", "failed"} =>
    /\ (trial[c].namesExp /\ expRow[c]) => "exposure" \in audit[c].left
    /\ (trial[c].namesGw /\ gw = c) => "gateway" \in audit[c].kept \cup audit[c].left

\* Switched off, nothing is pending: the switch kept it all and no later write starts a trial.
OffMeansNonePending == ~setting => \A c \in Changes : trial[c].st # "pending"

\* A gateway committed while trials were on has its trial from that same commit.
OnTrialFromTheStart == \A c \in Changes : gw = c /\ gwSavedOn[c] /\ cpc[c] \in {"done", "dead"} => trial[c].st # "none"

Safe == ConfirmedStays /\ OthersStay /\ BeforeStays /\ OnlyItsOwn /\ OneEnd /\ AuditTrue /\ NothingHalf
        /\ OffMeansNonePending /\ OnTrialFromTheStart

\* Nothing retries forever: every trial reaches a final state.
Ends == <>[](\A c \in Changes : trial[c].st \notin Open)
=============================================================================
