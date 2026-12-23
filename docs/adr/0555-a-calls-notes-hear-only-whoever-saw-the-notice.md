# A call's notes hear only whoever saw the notice

Builds on ADR 0232 (shared notes, and nothing captures the call yet), 0289 (huddles) and 0309 (own device). Settles the
capture part of NEXUL-230.

Someone in a call may switch notes on, and what people say becomes a text transcript. Everyone in the call is included
unless they opt out, so consent rests on each person having seen that notes are on. A browser saying "I am muted for
notes" would leave that to a page the server can't see, an old one or the phone app included.

Decision:

- **The server decides, by not listening.** The note taker (ADR 0556) subscribes to a microphone only once its person is
  included, so before that no sound of theirs reaches Nexul at all, and packets still under way after an opt-out are
  dropped before they are kept.
- **Included means the page showed the notice 15 seconds ago.** It says so once, so covering the notice after that doesn't
  stop the seconds. The page reports the notice (`seen`) with the LiveKit connection
  it is in the call on, from the person's own signed-in session, and only while the notice is what the screen shows where it
  stands: a page in the background, a dialog over it or a notice out of sight reports nothing. A shared screen in full
  screen is all a browser draws, so there the notice is drawn inside it. Another window lying over the browser is beyond
  what a page can know. The server checks that the connection is theirs and starts 15 seconds. A reload, another device or a full reconnect is another connection and
  starts over. Whoever never reports, such as an old page or the phone app, is left out for the whole call.
- **Opting out is one click and takes everything back.** What is held in memory is dropped, a request under way is
  cancelled, lines already written of that person in this call are deleted, and a late answer is refused by the insert
  itself. It is stored first and then reaches every session of the call, one that ended and still sends included, so a
  click that crosses the end of the notes counts, for ten minutes after it. It is stored by the LiveKit room's own id, so
  it holds through a server restart and through notes switched off and on again, until the room ends. There is no way back in during the call.
- **A LiveKit server that restarts gives the same call another room.** What the old room held follows it in one write:
  opt-outs hold in the new one, and one made there reaches the transcripts from before. That happens when the note taker
  finds itself in the new room, and otherwise when notes are switched on within ten minutes of notes that ended before the
  call was over; the opt-outs of a deleted transcript keep when its notes ended. A new call that starts so soon after keeps the opt-outs too, since the two can't be told apart and
  leaving someone out is the safe side. A LiveKit restart more than ten minutes after notes went off is not noticed, and
  whoever opted out before it opts out again.
- **The transcript counts who is left out, and names nobody.** `left_out` is how many people were in the call without
  being included.
- **The notice stays.** It sits above every page of whoever is in the call for as long as notes are on, can't be
  dismissed, and names where the sound goes and who will read the text.
- **Anyone in the call stops the notes**, as does whoever switched them on. Two people switching them on at once share one
  transcript.
- **Readers follow the call.** In a voice channel where whoever switches notes on has a meeting under way (15 minutes
  early to 30 minutes after its end), the transcript is the meeting's: its organiser and invitees read it, nobody else,
  as with its call notes. An occurrence of a series is split off first, so a later change to the series lets nobody new
  in; a single meeting made to repeat afterwards leaves its transcripts to its organiser and whoever switched notes on.
  Every other call's transcript is read by whoever reads its conversation, who could have joined the call.
- **Kept 90 days or until deleted,** by whoever switched notes on, the meeting's organiser or the Owner, each only when
  they read it, from a browser session. Its events say nothing of what was said and are never sent to integrations or
  automations.

Consequences: someone on the phone can't be written down until the phone shows the notice. A backup holds the transcripts
it was taken with, for as long as the backup is kept.

Decided: 2026-12-22
