---------------------------- MODULE MemoryReview ----------------------------
(* A memory's published copy under a project's review switch (ADR 0294): an agent and a person who may publish both
   save, the person also saves only a flag (the body stays what it was), restores an old version, discards a draft
   and publishes the version they reviewed, while the Owner flips the switch. Every save is two steps as the code has
   them: the use-case decides, then the store writes. Fixes names the decisions switched on (see README.md). *)
EXTENDS Naturals, FiniteSets

CONSTANTS Fixes, MaxVersion, MaxFlips

Writers == {"agent", "person"}       \* a token or an agent's sign-in; a person holding memories:publish in their browser
Kinds   == {"text", "flag", "restore", "discard"}
Fixed(f) == f \in Fixes

VARIABLES
  review,        \* the project's switch
  version,       \* the working copy's version
  text,          \* text[v]: which text version v holds, named by the version that first wrote it
  wroteBy,       \* wroteBy[t]: who wrote text t
  published,     \* the text agents read, 0 before the first publish
  save,          \* each writer's save in flight: its kind and what the use-case read
  reviewed,      \* the version the person has open in the History dialog, 0 for none
  approved,      \* ghost: the texts a person wrote, chose or published, or that went out while review was off
  flips

vars == <<review, version, text, wroteBy, published, save, reviewed, approved, flips>>

Idle == [kind |-> "none", reviewRead |-> FALSE, from |-> 0]

Init ==
  /\ review = TRUE /\ version = 1 /\ text = [v \in 1..MaxVersion |-> IF v = 1 THEN 1 ELSE 0]
  /\ wroteBy = [t \in 1..MaxVersion |-> "person"] /\ published = 1
  /\ save = [w \in Writers |-> Idle] /\ reviewed = 0 /\ approved = {1} /\ flips = 0

Unpublished == published = 0 \/ text[version] # published

\* The use-case: it reads the memory and, as first built, the switch; an agent only ever saves new text.
Begin(w, k) ==
  /\ save[w].kind = "none" /\ version + Cardinality({x \in Writers : save[x].kind # "none"}) < MaxVersion
  /\ k # "text" => w = "person"
  /\ k = "discard" => published # 0 /\ Unpublished
  /\ \E v \in 1..version :
       /\ k = "restore" \/ v = version
       /\ save' = [save EXCEPT ![w] = [kind |-> k, reviewRead |-> review, from |-> v]]
  /\ UNCHANGED <<review, version, text, wroteBy, published, reviewed, approved, flips>>

\* The store's write. "inWrite": the switch is read here, in the write, and the use-case's reading is not used.
Commit(w) ==
  LET s == save[w]
      on == IF Fixed("inWrite") THEN review ELSE s.reviewRead
      new == version + 1
      t == CASE s.kind = "text" -> new
             [] s.kind = "flag" -> text[version]
             [] s.kind = "restore" -> text[s.from]
             [] s.kind = "discard" -> published
      goesOut == (~on \/ w = "person") /\ ~(on /\ Unpublished)
  IN
  /\ s.kind # "none"
  /\ version' = new /\ text' = [text EXCEPT ![new] = t]
  /\ wroteBy' = IF s.kind = "text" THEN [wroteBy EXCEPT ![new] = w] ELSE wroteBy
  /\ published' = IF goesOut THEN t ELSE published
  \* What counts as a person's: text they wrote, a version they chose to restore, and anything sent out with review off.
  /\ approved' = approved \cup (IF w = "person" /\ s.kind \in {"text", "restore", "discard"} THEN {t} ELSE {})
                          \cup (IF goesOut /\ ~review THEN {t} ELSE {})
  /\ save' = [save EXCEPT ![w] = Idle]
  /\ UNCHANGED <<review, reviewed, flips>>

\* The person opens the newest version to compare it, then presses Publish with the version they saw.
Open == reviewed' = version /\ UNCHANGED <<review, version, text, wroteBy, published, save, approved, flips>>
Publish ==
  /\ reviewed # 0
  /\ IF reviewed = version
       THEN published' = text[version] /\ approved' = approved \cup {text[version]}
       ELSE UNCHANGED <<published, approved>>
  /\ reviewed' = 0
  /\ UNCHANGED <<review, version, text, wroteBy, save, flips>>

Flip ==
  /\ flips < MaxFlips /\ flips' = flips + 1 /\ review' = ~review
  /\ UNCHANGED <<version, text, wroteBy, published, save, reviewed, approved>>

Next == (\E w \in Writers, k \in Kinds : Begin(w, k)) \/ (\E w \in Writers : Commit(w)) \/ Open \/ Publish \/ Flip

Spec == Init /\ [][Next]_vars

----------------------------------------------------------------------------
\* What agents read is always a text a person wrote, chose or published, or one that went out while review was off.
AgentsReadWhatAPersonPublished == published \in approved
\* While review is on, an agent's own text is never what agents read unless a person published it.
=============================================================================
