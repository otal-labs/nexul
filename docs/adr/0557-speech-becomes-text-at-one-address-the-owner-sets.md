# Speech becomes text at one address the Owner sets

Builds on ADR 0309 and ADR 0551, whose rules on the address, its key, plain http, redirects and failures hold here. Nexul has no speech model of its own, and what people say in a call is about as private
as anything it handles.

Decision:

- **One address, the OpenAI transcription format, off until set.** A Whisper server on the Owner's own network and most paid
  services take it. Without one the Take notes button isn't there.
- **The Owner's, from their own browser session.** No token or agent reads or changes it.
- **A change of the setting stops the notes running anywhere,** since their notice names where the sound goes.
- **A dead address is not fed a whole call.** A refusal (401, 403, 404, a redirect) ends the notes at once, and four
  stretches in a row that fail end them too. A stretch is tried twice. At most three are sent at once per call and twenty
  wait; past that a stretch is dropped. The transcript says how many stretches are missing.
- **The test sends a second of silence,** never anyone's voice.

Decided: 2026-12-22
