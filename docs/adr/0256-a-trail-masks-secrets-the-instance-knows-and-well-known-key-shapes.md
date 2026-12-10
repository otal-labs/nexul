# A trail masks secrets the instance knows and well-known key shapes before it is saved

A play's trail records what the agent saw and ran, and a trail is readable by everyone who can see its play. When an
agent read an env file, called `stack_get`, or printed a webhook URL, the value landed in the trail. Nexul hid only its
own `dep_` and `ses_` tokens there.

Decision: the one function every saved and pushed run text already passes, `redact` (trail saves and their run events,
live frames, a run's thread posts and interview rounds, an agent's replies, Nexul's own log lines and a runner's),
masks two more kinds of secret, with `[masked secret]`. A token Nexul minted keeps `[redacted token]`.

- **JSON is masked decoded.** `redact.JSON` decodes what it is given, masks each string, and encodes it again, so no
  pattern or learned value ever sees an escape (`\"`, `\n`, `&`) and the result is valid JSON by construction. A
  string that is itself a JSON object or array, such as a tool step's detail, is masked the same way, and the string
  value of a field named as a secret (`password`, `token`, `client_secret`, or a name ending in one of the words
  below) is masked whole.
- **Values the instance knows, by value.** `redact.Learn` is called the moment the server has a secret in hand:
  `crypto.Encrypt` and `crypto.Decrypt`, which seal and open every secret at rest (connector credentials, bot webhook
  tokens, notification destinations, a computer's pairing token, automation secrets, backup and sign-in secrets);
  each manual connector field; each value the secret reference cache resolves; each stack environment value whose
  name ends in `SECRET`, `SECRET_KEY`, `TOKEN`, `PASSWORD`, `PASSWD`, `PASS`, `API_KEY`, `APIKEY`, `PRIVATE_KEY` or
  `ACCESS_KEY`; and every unprefixed secret at the moment it is minted (an invitation's credential, a check's ping
  token, an integration's webhook secret, a stream or signing secret, an OAuth code, the instance's own secret). A
  test lists every function that draws from `crypto/rand` and fails on one that neither learns what it makes nor
  carries a prefix a shape masks, unless it says why it is no secret.
- **Plain words are not learned.** A value is learned when it is 16 bytes or longer, or 8 or longer with at least
  three of lower case, upper case, digit and symbol; never when it holds whitespace or non-ASCII, starts like JSON, or
  is longer than 512 bytes (a key block or a blob, which a shape or nothing catches). A learned value is masked only
  where it stands as its own word. So a secret like `postgres` or `password` is not masked by value, and cannot
  blank that word from everyone's trails; the `NAME=value` shape still catches it on an env line. For a URL, only
  what follows the host is learned: the scheme and host are public and shared.
- **Nothing is kept for matching.** A learned value is held in memory only, as its length, an HMAC-SHA-256 under a key
  drawn at start, and 32 bits each of a keyed rolling hash of its first and last 8 bytes. The scan rolls the hash
  across the text, one multiply per byte; a 64 Kbit filter limits head lookups to windows that may share a learned
  head, the tail's 32 bits drop near misses, and the HMAC runs only on what is left. A restart forgets every value
  until the server opens it again. The set holds at most 20,000 values and forgets the oldest to learn a newer one,
  so a member who fills it with stack variables pushes the oldest values out of masking until they are opened again.
- **Shapes, kept short.** Private key blocks up to their END line, or without one only the base64 lines right under the
  header; the credential after `Bearer`; the password in `scheme://user:password@`; a `NAME=value` line whose name
  ends in one of the words above, and `password=`; a JSON `"password": "…"` style field in printed text; JWTs; and the
  prefixes of GitHub, GitLab, AWS access keys, Slack, Stripe, `sk-` keys and Google API keys. `sk-` and the Stripe
  prefixes must start a word, and an `sk-` match needs a run of 16 or more with a digit, so a branch named
  `sk-fix-login-redirect` stays. `undefined`, `null`, `none` and `changeme` are no values. Where a line could be
  either, the pattern masks: a false positive hides a line in a trail someone can rerun, a false negative leaks to
  everyone who can read the play.
- **What is not caught.** A secret with no known shape that the server has not opened since it started, a short or
  plain-word secret off an env line, an encoded form of one (base64, URL-encoded), and YAML `key: value`.
- **An oracle, bounded.** Anyone who can start a run or answer an agent can learn, for any string of 8 or more
  printable bytes, whether it equals in full a secret the server has opened since it started: type it, and see whether
  it comes back masked. A partial guess confirms nothing, so it works against a guessable password, not a random token,
  and the plain-word rule narrows it further. At about 60,000 guesses per megabyte of text it is no faster than trying
  the password where it is used.
- **Cost.** Every shape starts with a literal, so Go's regexp jumps between its occurrences with `strings.Index`. A
  1 MB tool result scans in about 7 ms with no allocation. A 1 MB trail through `redact.JSON`, decoded, walked and
  encoded again, takes about 15 ms and 4,300 allocations; the two token patterns this replaces cost about 46 ms on the
  same megabyte. A test fails when the scan allocates, when head lookups or HMACs grow beyond the windows that share a
  learned value's head, or when a shape loses its literal prefix.
- **The count.** A trail's `masked` is how many placeholders its saved steps hold, counted on read: per occurrence, and
  including a placeholder a person typed. Nothing is stored: a run re-saves its whole trail on every step, so a counter
  kept at save would count one secret many times.
- **Always on, never revealed.** It spends nothing and sends nothing out, and only the server could undo it, so there
  is no switch and no reveal, though the feature doc's surfaces asked for an off switch: turning it off would expose
  what the next run prints to everyone who can read the play. Trails saved before it keep what they hold; rewriting
  stored history is the owner's call (NEXUL-310).

Rejected: masking in each reader (the web trail, `trail_list`, the incident page), which misses the next reader;
masking the encoded JSON text, which broke an escape when a match started on its letter and missed every quoted or
`&`-holding env value; matching learned values with `strings.Replacer` as the container log mask does (ADR 0091), which
needs every value in plain text for the life of the process; learning any 8-byte value, which blanked words like
`postgres` for everyone; a stored mask counter, for the double count above; and a per-instance pattern list, which is
the feature's later part and needs instance settings.

Decided 2026-12-10.
