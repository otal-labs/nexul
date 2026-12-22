# A run's question reminds once, then stops, and only a person answers

Builds on ADR 0236 and ADR 0241.

A play run that stops on a question already had one way to wait: its trail goes to `waiting`, its starter gets an Inbox
item (which pushes their phone, reaches every notification destination that takes "play waiting", and counts in the
missed-items mail), the ticket sorts into Needs you, and the answer resumes the same run, live or parked. Three things
were missing. Nobody heard of the question a second time. A question nobody answered kept its run waiting forever,
since a question pauses the 15-minute silence limit. And any caller with run rights could answer, a personal access
token included, so a run holding its starter's token could answer its own question.

Decision: the waiting state stays the one mechanism; on top of it,

- **One reminder, an hour in.** One hour after the question was asked, its starter (for an auto run, the person it runs
  as) gets `play.run_waiting` again with `reminder: true`, so it travels every channel the question took, worded "still
  needs your answer". `play_trails.question_reminded_at` records it with one conditional write, in the same transaction
  as the event, so a restart or a second pass never reminds twice. A reminder counts only when it is newer than the
  question, so a later question in the same run gets its own.
- **A day, then the run stops.** 24 hours after the question was asked, the run ends `interrupted` with "stopped after a
  day with no answer to its question" on its trail, through the same path as Stop: a live turn is interrupted in the
  harness, a parked one has its record closed. Its starter gets the usual stopped notice, the ticket leaves Needs you,
  and **Continue this run** carries it on later. The limit is fixed: a day covers a night's sleep, and a per-play
  setting can come when someone needs one.
- **No polling.** One loop reads the waiting runs through a partial index, acts on what is due, and sleeps until the
  next reminder or limit. A new question wakes it in process; nothing else can bring a deadline forward. Its passes
  scale with questions asked, not with time.
- **Only a person answers, signed in to a device as themselves.** A token (a personal one or a run's own), a sign-in
  grant, an automation, or someone viewing Nexul as the starter is refused on both answer routes, the play run's and the
  chat card's, in the use-case. As with an approval (ADR 0236), answering is therefore not an MCP action: `trail_update`
  drops `answer`. `trail_list` still shows the question, so an agent can tell its person what waits. An agent that orchestrates other runs can therefore no longer answer their questions over MCP or with a token: such a question now waits for a person, reminds once, and stops its run after a day.
- **An answer is to one question.** The page sends the id of the question it shows, a kept answer goes by the question
  it was given to, and a run that asks something else by then refuses it, so a "Yes" never agrees to what the agent asks
  next. An app from before this sends no id and answers whatever the run asks, as it did.
- **At upgrade**, runs already waiting count as reminded, so no burst of reminders goes out; those waiting longer than a
  day stop at the first pass, which is the point of the limit.

The approval gate's hold (ADR 0236) is a different thing: it holds one MCP call for 45 seconds and lets the agent call
again. A run's question parks a harness turn for as long as the person takes. Neither borrows the other's state.

Not in this change, all phone work: a push that opens straight onto the question card, and the question's options as
buttons on the push. Later: escalating to a second person, answering by mail, and a configurable reminder.

Rejected: a timer per question in memory, which a restart loses; reading the deadlines from every trail in Go, when
only the waiting ones matter; a new `play.run_reminded` topic, which every destination, the missed-items mail and the
Inbox would each have to learn; and letting a token answer when its owner signed it, which is exactly how a run
answers itself.

Decided 2026-12-10.
