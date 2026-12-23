# Speech becomes text at one address the Owner sets

Builds on ADR 0306, 0309 and 0329. Nexul has no speech model of its own, and what people say in a call is about as private
as anything it handles.

Decision:

- **One address, the OpenAI transcription format, off until set.** A Whisper server on the Owner's own network and most paid
  services take it. Without one the Take notes button isn't there.
- **The Owner's, from their own browser session.** No token or agent reads or changes it. The key is sealed and never
  leaves, and it is kept through a change only while the address stays on its host, so nobody can have it sent elsewhere.
- **It dials with `netguard.SetByAdmin`,** the rule ADR 0329 gives an address the Owner types: their own network is
  allowed, link-local and the metadata addresses never are. Plain `http` is taken only on that network, since voices and the key
  would cross the internet readable, and never through a proxy, whose address would be the one checked. No redirect is followed, since the notice names where the sound
  goes. For the same reason a change of the setting stops the notes running anywhere.
- **A dead address is not fed a whole call.** A refusal (401, 403, 404, a redirect, netguard) ends the notes at once, and
  four stretches in a row that fail end them too. A stretch is tried twice. At most three are sent at once per call and
  twenty wait; past that a stretch is dropped. The transcript says how many stretches are missing.
- **Errors never quote the answer,** which could hold what was said, nor what Go's transport quotes of one it can't read.
  The log and the Owner get the status and our own words.
- **The test sends a second of silence,** never anyone's voice.

Decided: 2026-12-22
