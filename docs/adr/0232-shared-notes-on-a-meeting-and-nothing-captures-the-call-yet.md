# Shared notes on a meeting, and nothing captures the call yet

The Call notes plan was a note taker in a call: someone turns on Take notes, everyone in the call sees a notice, the
call is transcribed and a summary doc is written. None of that is built. Nexul has no speech-to-text path, and
choosing one (a model on the server, on a person's computer, or a paid service that audio leaves the instance for) is a
decision for the owner, not a default. Consent (who turns it on, what everyone sees, who may opt out) only makes sense
once something records.

Decision: what ships is shared notes on a meeting, which people and agents write. A meeting holds a markdown body of
at most 10,000 characters and up to 50 links to tickets and docs, with who saved them last and when. The code calls
them call notes. Capturing a call waits on the decision above.

- **On the meeting, not a doc.** A doc follows its project's access, so a summary doc would show what was decided to
  project members who were never invited. The notes are columns on `meetings`, read through the meeting's own rule:
  its organiser and invitees, and nobody else, not even a holder of `calendar:delete`. Search finds a meeting by its
  title or notes starting from the searcher's own meetings (the organiser and invitee indexes), every word matched in
  SQL, so it never reads the notes of meetings they are not in.
- **Nobody loses text.** Anyone invited writes them, without `calendar:write`, so two people typing during a call is the
  normal case. A save names the `call_notes_at` of the notes it was written over, absent when there were none, and the
  write is conditional on it; a save over notes saved since is refused as a conflict carrying the notes as they are now,
  which the web shows beside the kept draft and `meeting_update` puts in its error. Each save's time is later than the
  one it replaces, so two saves in one second still tell apart.
- **One occurrence of a series.** Notes on a repeating meeting go on one occurrence. A save names the series and the
  slot; an occurrence that already stands on its own takes the notes, and otherwise one that has started becomes a
  meeting of its own standing in for its slot, the record a change to one occurrence makes, so moving the series later
  carries it along. Whether the slot is taken is checked inside the write transaction, so two saves at once split it
  once and the second is a conflict. The split changes nothing anyone sees, so it takes no `calendar:write` and sends
  no `meeting.updated`.
- **A series holds none.** Splitting copies a meeting without its notes, and a meeting with notes made to repeat moves
  them onto its first occurrence, so they never show on every occurrence or follow into another one.
- **Their own write.** The meeting upsert leaves the note columns out, so an organiser's edit read before a save never
  wipes the notes.
- **Not in a view.** Someone viewing Nexul as another member (ADR 0160) sees none of the calendar's meetings, their
  notes and the older Notes field included: a meeting shows only to its organiser and invitees, like a DM, and listing
  only the meetings both people are in would need a second person in every paged query. The rule is in the calendar
  use-case, so the search box's meeting hits go too.
- **The event carries no text.** `meeting.call_notes_saved` names the meeting, who saved and everyone it is for, and
  whether the notes were cleared; it reaches no automation, like every meeting event, and refreshes the attendees'
  open calendars.
- **No new tool.** `meeting_update` takes `call_notes`, `call_note_links`, `call_notes_at` and `slot`, alone like
  `reply`, and `meeting_list` returns them. The MCP text budget rises by 780 characters for these fields and the
  search kind.

Since built: the switch, the notice, the opt-out and the transcript, in ADR 0555 to 0557.

Not built then, waiting on the decision: the Take notes switch in a call, the notice everyone in the call sees, a member's
opt-out, transcription and how long transcripts are kept, the written summary, and notes on a call with no meeting.
Audio and video are never stored by this feature.
