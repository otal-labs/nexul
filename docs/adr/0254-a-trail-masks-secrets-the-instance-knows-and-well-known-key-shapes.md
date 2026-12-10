# A trail masks secrets the instance knows and well-known key shapes before it is saved

A play's trail records what the agent saw and ran, and a trail is readable by everyone who can see its play. When an
agent reads an env file, calls `stack_get`, or prints a webhook URL, the value landed in the trail. Nexul hid only its
own `dep_` and `ses_` tokens there.

Decision: the one function every saved and pushed run text already passes, `redact` (trail saves and their run events,
live frames, a run's thread posts, an agent's replies, Nexul's own log lines and a runner's), masks two more kinds of
secret, with `[masked secret]`. A token Nexul minted keeps `[redacted token]`.

- **Values the instance knows, by value.** `redact.Learn` is called the moment the server has a secret in hand:
  `crypto.Decrypt`, which opens every secret at rest (connector credentials, bot webhook tokens, notification
  destinations, a computer's pairing token, automation secrets, backup and sign-in secrets), the secret reference cache
  when a manager answers, and a stack read for each environment value whose name ends in `SECRET`, `TOKEN`,
  `PASSWORD`, `PASSWD`, `API_KEY`, `APIKEY`, `PRIVATE_KEY` or `ACCESS_KEY`. A value shorter than 8 bytes, or holding
  whitespace, a quote, a backslash or a non-ASCII byte, is not learned: short values mask ordinary words, and the rest
  could cut a JSON escape in half. A JSON blob or a key block fails that test and is left to the shapes below.
- **Nothing is kept for matching.** A learned value is held in memory only, as its length and an HMAC-SHA-256 under a
  key drawn at start, plus 32 bits of a keyed rolling hash of its first 8 bytes that pick candidates. The scan rolls
  that hash across the text, one multiply per byte, and computes the HMAC only where those 32 bits match. A restart
  forgets every value until the server opens it again; the connectors' and sign-in providers' boot warm reopens
  theirs, and a stack's are learned on its first read, which `stack_get` does before an agent sees them.
- **Shapes, kept short.** Private key blocks (to the end of the text when cut off), the credential after `Bearer`,
  the password in `scheme://user:password@`, a `NAME=value` line whose name ends in one of the words above, JWTs, and
  the prefixes of GitHub, GitLab, AWS access keys, Slack, Stripe, `sk-` keys and Google API keys. Each needs a prefix
  or a frame ordinary prose and code lack; `sk-` and the Stripe prefixes must start a word. Where a line could be
  either, the pattern masks: a false positive hides a line in a trail someone can rerun, a false negative leaks to
  everyone who can read the play. Not masked: a secret with no known shape that the server never opened, an encoded
  form of one (base64, URL-encoded), and `KEY: value` YAML.
- **Cost.** Every shape starts with a literal, so Go's regexp jumps between its occurrences with `strings.Index`
  instead of running the engine at every byte. A 1 MB tool result with 200 learned values scans in about 5 ms with no
  allocation, against about 46 ms for the two token patterns it replaces. A test fails when the scan allocates or a
  shape loses its literal prefix.
- **The count.** A trail's `masked` is how many placeholders its saved steps hold, counted on read. Nothing is stored:
  a run re-saves its whole trail on every step, so a counter kept at save would count one secret many times.
- **Always on, never revealed.** It spends nothing and sends nothing out, and only the server could undo it, so there
  is no switch and no reveal. Trails saved before it keep what they hold; rewriting stored history is the owner's call
  (NEXUL-310).

Rejected: masking in each reader (the web trail, `trail_list`, the incident page), which misses the next reader;
matching learned values with `strings.Replacer` as the container log mask does (ADR 0091), which needs every value in
plain text for the life of the process; a stored mask counter, for the double count above; and a per-instance pattern
list, which is the feature's later part and needs instance settings.

Decided 2026-12-10.
