# An @Agent mention naming a ticket play assigns it

Builds on ADR 0128 (a mention continues an ended run), ADR 0281 (assigning a ticket to an agent) and ADR 0242 (caps
and the loop breaker).

Work starts in conversation, but a play starts from a button. A team talking a bug through in a ticket's thread had to
stop, open the play menu and press the play, and what they had just said stayed behind in the thread.

Decision: in a ticket's thread, `@Agent <play name>` assigns that ticket play to the ticket as the person who wrote the
message, through the same use-case as the board's picker, and hands the run the message.

- **One agent, plays as its commands.** A play is not a mention target of its own: the words right after `@Agent` are
  matched, ignoring case, against the labels of the workspace's enabled ticket plays the poster can see. The longest
  label that matches wins, and it must end at a word break, so `Fix` never shadows `Fix with AI` and never matches
  `Fixture`. No match leaves the mention exactly as before: an ended run's next turn, else a chat reply. A play the
  poster cannot see is never matched, so its name stays plain text and the reply leaks nothing.
- **The play queue, not a new start path.** The continuer the agent pipeline already offers every human mention to
  (`plays.Runner.ContinueThread`) tries the named play first and calls `assign`, the body of `AssignPlay`, with
  `via` `mention`. Everything ADR 0281 holds holds here: `plays:run` on the play, one agent per ticket (refused with
  the play, its person and the way out while another run goes or waits there, so a second person's mention never
  reaches the first person's run), a claim refuses it, the poster's own waiting assignment is replaced, and the queue's
  dispatcher applies the monthly cap and the loop breaker, counting it as automatic. The thread gets one system line:
  queued, or `didn't start` with the reason.
- **Who can start one.** Only a mention the pipeline would already answer: a member's own message. Chat drops `@Agent`
  from an automation's or a narrowed token's post and refuses it from a project-held token, and bots, mail and
  imports carry no mentions, so none of them reaches this path. The run is a person's choice made in a browser most of
  the time, but the bus event carries no session, so a mention on a ticket a stranger wrote is refused like a token's
  `play_run` there (ADR 0262): run it from the ticket instead.
- **Context is the message.** The run is handed the mention's whole message, with its author, beside the play's own
  instructions, through the queue row's existing `wake` column, which a pull request moment already uses. The rest of
  the thread is not pasted in: the play already reads the ticket, and its tools read the thread.
- **The source is recorded.** `via` gains `mention` on the queue item, the trail and the run events (`make
  event-schemas`), so an audit can tell a run a mention started from one a button did.
- **Web.** In a ticket's thread the message box lists the ticket plays the person may run after `@Agent `, from the
  same any-stage list the picker uses; picking one inserts its name.

Left for later: starting from a channel with a ticket link, mentions from Slack or Discord, picking a computer in the
mention, the phone's autocomplete, and linking the trail in the reply once the run starts.
