# The note taker is a hidden seat on LiveKit's Go SDK

Builds on ADR 0030 and 0175. Until now Nexul spoke to LiveKit over its REST API alone, with a client of our own. Hearing a
call takes a WebRTC participant.

Decision:

- **LiveKit's `server-sdk-go`, in one package.** `internal/livekit/notetaker` is the only importer, so the runner and the
  CLI don't carry it. It is pure Go, so the binaries stay static. It links about 54 more modules (pion's WebRTC stack,
  LiveKit's protocol and what those use) and adds 16 MB to the server, from 77 to 93 MB. Its room client can't be had
  without them: the smaller choice was to write LiveKit's signalling ourselves over pion, which is most of that weight
  with the protocol left for us to follow.
- **Hidden, and a listener by name.** Its identity is `listen:notes`, so occupancy, the closing line and the "alone in the
  call" rule never count it (ADR 0175), and its token is marked a recorder, which LiveKit tells the room.
- **It subscribes to nothing by itself,** and only ever to microphones, never a screen's sound.
- **No decoding.** Opus packets are cut into stretches at pauses, 30 seconds at most, and wrapped as Ogg. A stretch lives
  in memory until its text comes back or its one retry fails, and is never written to disk or a log.
- **The SDK dials through netguard.** It signals over gorilla's package-wide default dialer, which the package replaces
  with netguard's; nothing else in Nexul uses that library. The server asks LiveKit's REST API who is in the room first,
  through netguard too, so an address the guard refuses never reaches the SDK, whose own check after a failed connect uses
  Go's default client. The media path is UDP to whatever address the LiveKit server the Owner connected names, which
  netguard does not see.

- **A lost seat is not an ended call.** While the SDK connects again it lists nobody in the room, so that list is not read
  until it is back, and someone cut off while speaking counts as missing. The SDK keeps the first room id it was given, so
  after a reconnect the seat asks LiveKit's REST API which room this is, every two seconds until it knows, and says nothing
  of who is there before that. A seat lost for good ends the notes with a reason of its own, as does another room (ADR 0555).
- **An empty or closed room is the call's end only when the seat saw it empty itself.** A LiveKit that keeps its rooms in
  Redis brings one back under its old id, empty, and closes it before anyone is back when it is old enough. So after a
  reconnect, a room that is empty, or closes before somebody was seen in it, ends the notes as a lost connection. A
  LiveKit that stops can also send people out before the note taker, so a call is over once it was empty for five seconds
  with the connection still up.

Consequences: notes that were on when the server stopped end there; the next start closes their transcript, and someone in
the call switches them on again.

Decided: 2026-12-22
