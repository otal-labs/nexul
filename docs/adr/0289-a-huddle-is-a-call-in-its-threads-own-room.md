# A huddle is a call in its thread's own room

Status: accepted.

Builds on ADR 0030 (voice channels on LiveKit) and 0175 (the lobby listener). A quick talk about a ticket or a
channel's topic should not mean leaving the conversation for a voice channel.

Neither a hidden voice channel nor a new call object. A voice channel's call is the LiveKit room named by its
conversation id, and every other conversation already has an id that names no room. So a huddle is that room for a
channel, direct message, or thread: `POST /api/voice/{conversationID}/token`, `/listen` and `/leave` take any
conversation, occupancy and its `voice.occupancy.changed` frames carry it unchanged, and the thread's readers get the
frames through the chat read rule that already scopes them. A hidden channel would have needed creating, hiding from
every list and search, its access copied from the thread and kept in step, and cleaning up; a call table would have
needed a migration for state LiveKit already holds. Nothing is stored: like occupancy, a running huddle lives in
memory, so a restart mid-call loses its closing line, and the reconciliation poll picks the room back up as a plain
call.

Who joins. A voice channel keeps its read rule. A huddle takes the posting rule, chat's `Posts` (reading the
conversation, and `channels:post` in a channel), so a private channel's or DM's huddle reaches its members alone and
a muted member cannot start one. No invite list: whoever may post may join, which is what the thread already trusts
them with. Losing a private channel's read takes you out of its huddle (`RemoveFromCall`), and deleting the
conversation closes the room. Joining is not a decision on anyone's behalf, so a token may join like a session.

Started and ended. The first join publishes `voice.huddle.started`, and the occupancy change that empties the room
publishes `voice.huddle.ended` with its length and everyone who was in it; a voice channel's call publishes neither.
Both carry `members_only` like occupancy, so a private conversation's huddle stays off integrations and automations.
A subscriber posts the closing line ("Huddle ended · 12 min · Alice, Bob") as a system notice keyed by the start
time, so a redelivery posts it once.

Size. A huddle is a LiveKit room like any voice channel's, so it has the same limits; no separate media server.

Left for later: recording and call notes, an agent that listens, phone push and the phone app's button, and an MCP
tool (an agent has no microphone).
