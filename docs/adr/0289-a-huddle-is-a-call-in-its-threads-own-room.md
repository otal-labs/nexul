# A huddle is a call in its thread's own room

Status: accepted.

Builds on ADR 0030 (voice channels on LiveKit) and 0175 (the lobby listener). A quick talk about a ticket or a
channel's topic should not mean leaving the conversation for a voice channel.

Neither a hidden voice channel nor a new call object. A voice channel's call is the LiveKit room named by its
conversation id, and every other conversation already has an id that names no room. So a huddle is that room for a
channel, direct message, or thread: `POST /api/voice/{conversationID}/token`, `/listen` and `/leave` take any
conversation, occupancy and its `voice.occupancy.changed` frames carry it unchanged, and the thread's readers get the
frames through the chat read rule that already scopes them. `/listen` stays a voice channel's alone: its hidden
listener hears a call without showing in it, and a huddle's people are exactly those its row and closing line name.
A hidden channel would have needed creating, hiding from
every list and search, its access copied from the thread and kept in step, and cleaning up; a call table would have
needed a migration for state LiveKit already holds. Nothing is stored. Whether a huddle runs is read from occupancy,
which LiveKit's webhooks and the 30-second poll keep true: any room that is no voice channel and has occupants is a
huddle, so one LiveKit reports after a restart is one again (with a new start), and removal and closing act on it. A
token just minted counts as an occupant for 45 seconds before LiveKit lists it, so a poll during a connect neither
empties the room nor posts the closing line. Only the start time and the people for the closing line live in memory.

Who joins. A voice channel keeps its read rule. A huddle takes the posting rule, chat's `Posts` (reading the
conversation, and `channels:post` in a channel), so a private channel's or DM's huddle reaches its members alone and
a muted member cannot start one. No invite list: whoever may post may join, which is what the thread already trusts
them with. Losing a private channel's read takes you out of its huddle (`RemoveFromCall`), and deleting the
conversation closes the room: a channel's delete publishes `chat.conversation.deleted`, while a ticket's or doc's
thread goes by cascade, so `ticket.deleted` and `doc.deleted` close every occupied room whose conversation is gone.
Being in a huddle is a person present, so its token is minted only for their own web or phone session
(`OnOwnDevice`): a personal or scoped token, a bot and an automation are refused. A voice channel's token keeps its
rule as before; making it match is a separate decision.

Started and ended. The first join publishes `voice.huddle.started`, and the occupancy change that empties the room
publishes `voice.huddle.ended` with its length and everyone who was in it; a voice channel's call publishes neither.
Neither is a live frame: the browser follows occupancy and the closing message.
Both carry `members_only` like occupancy, so a private conversation's huddle stays off integrations and automations.
A subscriber posts the closing line ("Huddle ended · 12 min · Alice, Bob") as a system notice keyed by the start
time, so a redelivery posts it once. Its names are people's own display names, so it parses no mention, as a mailed
post does: a name holding `@bob` pages nobody and starts no turn.

Size. A huddle is a LiveKit room like any voice channel's, so it has the same limits; no separate media server.

The phone joins too, with LiveKit's React Native SDK: audio only and one huddle at a time, so joining another thread's
hangs up the first. The thread's row is the phone's only call bar, so leaving the thread leaves its huddle; so does
sending the app to the background, where its microphone goes silent; and five minutes alone ends it as on the web. The SDK loads on the first join, so a build without its native module says to
update rather than failing when the app starts.

Left for later: recording and call notes, an agent that listens, phone push, and an MCP tool (an agent has no
microphone).
