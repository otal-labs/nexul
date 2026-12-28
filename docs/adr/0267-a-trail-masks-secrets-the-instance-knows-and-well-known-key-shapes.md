# A trail masks secrets the instance knows and well-known key shapes before it is saved

A play's trail records what the agent saw and ran, and a trail is readable by everyone who can see its play. When an
agent read an env file, called `stack_get`, or printed a webhook URL, the value landed in the trail. Nexul hid only its
own `dep_` and `ses_` tokens there.

Decision: the one function every saved and pushed run text already passes, `redact` (trail saves and their run events,
live frames, a run's thread posts and interview rounds, an agent's replies, Nexul's own log lines and a runner's),
masks two more kinds of secret, with `[masked secret]`. A token Nexul minted keeps `[redacted token]`.

- **Masked before any cut.** A tool step's detail and a row's summary are masked before they are cut to their caps
  (`harness.CapDetail`, `harness.Preview`), and a log line before it is cut to 2,000 characters: a cut JSON detail is
  no longer JSON, and a cut token no longer has its shape.
- **JSON is masked decoded.** `redact.JSON` decodes what it is given, masks each string, and encodes it again, so no
  pattern or learned value ever sees an escape (`\"`, `\n`, `&`) and the result is valid JSON by construction. A
  string that is itself a JSON object or array, such as a tool step's detail, is masked the same way, and the string
  value of a field named as a secret is masked whole. A name is a secret's when its last word is `secret`,
  `password`, `passwd`, `pass`, `apikey` or `token`, or `key` after `secret`, `api`, `private` or `access`, split at
  `_`, `-`, `.` and camel case: `BYPASS`, `SSH_ASKPASS` and a paging token (`next_page_token`, `pageToken`,
  `continuation_token`) are not. An object that names a key twice is encoded again from what was decoded, which keeps
  only the last, as every reader does; the first value is dropped rather than scanned.
- **Values the instance knows, by value.** `redact.Learn` is called the moment the server has a secret in hand:
  `crypto.Encrypt` and `crypto.Decrypt`, which seal and open every secret at rest (connector credentials, bot webhook
  tokens, notification destinations, a computer's pairing token, automation secrets, backup and sign-in secrets);
  each manual connector field the connector marks secret (a host or user name stays readable); each value the secret reference cache resolves; each stack environment value whose
  name ends in `SECRET`, `SECRET_KEY`, `TOKEN`, `PASSWORD`, `PASSWD`, `PASS`, `API_KEY`, `APIKEY`, `PRIVATE_KEY` or
  `ACCESS_KEY`; and every unprefixed secret at the moment it is minted (an invitation's credential, a check's ping
  token, an integration's webhook secret, a stream or signing secret, an OAuth code, an invitation or doc share link, a calendar feed address, a reply-by-email address, the instance's own secret). A
  test lists every function that draws randomness (`crypto/rand`'s `Read`, `Text` and `Reader`, a random UUID),
  package-level function values included, and fails on one that neither learns what it makes nor
  carries a prefix a shape masks, unless it says why it is no secret.
- **Plain words are not learned.** A value is learned when it is 16 bytes or longer, or 8 or longer with at least
  three of lower case, upper case, digit and symbol; never when it holds whitespace or non-ASCII, starts like JSON, or
  is longer than 512 bytes (a key block or a blob, which a shape or nothing catches). A learned value under 20 bytes is
  masked only where it stands as its own word; a longer one, which no ordinary word can be, wherever it appears
  (after a colour code, inside `id_…`, after an escape in text that is not one JSON value). So a secret like `postgres` or `password` is not masked by value, and cannot
  blank that word from everyone's trails; the `NAME=value` shape still catches it on an env line. For a URL, only
  what follows the host is learned: the scheme and host are public and shared.
- **Nothing is kept for matching.** A learned value is held in memory only, as its length, an HMAC-SHA-256 under a key
  drawn at start, and 32 bits each of a keyed rolling hash of its first and last 8 bytes. The scan rolls the hash
  across the text, one multiply per byte; a 64 Kbit filter limits head lookups to windows that may share a learned
  head, the tail's 32 bits drop near misses, and the HMAC runs only on what is left. A restart forgets every value
  until the server opens it again. The set holds at most 20,000 values and forgets the oldest to learn a newer one,
  so a member who fills it with stack variables pushes the oldest values out of masking until they are opened again.
  A head holds at most 32 values and drops its oldest, so values sharing their first 8 bytes cannot make each scan
  confirm thousands of them. A secret kept only as a hash (a ping token, an invitation link) is learned when it is
  minted and is gone after a restart or once pushed out.
- **Shapes, kept short.** Private key blocks up to their END line, or without one only the base64 lines right under the
  header; the credential after `Bearer`; the password in `scheme://user:password@`; a `NAME=value` line whose name
  ends in one of the words above, and `password=`; a JSON `"password": "…"` style field in printed text; JWTs; and the
  prefixes of GitHub, GitLab, AWS access keys, Slack, Stripe, `sk-` keys and Google API keys. A `NAME=value`
  value runs to its closing quote, or unquoted to the next space or quote, `$` included; `$NAME` alone is a
  reference, and a name is checked whole, so `SSH_ASKPASS=` is not a password line. `sk-` and the Stripe
  prefixes must start a word, and an `sk-` match needs a run of 16 or more with a digit, so a branch named
  `sk-fix-login-redirect` stays. `undefined`, `null`, `none` and `changeme` are no values. Where a line could be
  either, the pattern masks: a false positive hides a line in a trail someone can rerun, a false negative leaks to
  everyone who can read the play.
- **A config file's line, only when its value looks generated.** `password: value` in YAML, `password = value` in INI and
  `DB_PASSWORD = "value"` in TOML or Python are how prose and code read too, so there the name alone marks nothing.
  Such a line is masked when it is one setting and no more (a secret's name first, a comment at most after the value)
  and the value is 12 characters or longer, has digits in two places or more, and mixes small letters, capitals or
  symbols, or is 24 or longer as hex is. Masking any value of 8 characters there would have changed 1,060 more lines of
  this repository; this changes none, in its files or in the text and diffs of its history, and in 2.9 GB of other
  projects' code and docs it found about a hundred different lines, all but a handful of them keys or passwords.
- **What is not caught.** A secret with no known shape that the server has not opened since it started, a short or
  plain-word secret off an env line, and an encoded form of one (base64, URL-encoded).
- **An oracle, bounded.** Anyone who can start a run or answer an agent can learn, for any string of 8 or more
  printable bytes, whether it equals in full a secret the server has opened since it started: type it, and see whether
  it comes back masked. A partial guess confirms nothing, so it works against a guessable password, not a random token,
  and the plain-word rule narrows it further. At about 60,000 guesses per megabyte of text it is no faster than trying
  the password where it is used.
- **Cost.** Every shape starts with a literal, so Go's regexp jumps between its occurrences with `strings.Index`. A
  1 MB tool result scans in about 8 ms with no allocation. A 1 MB trail through `redact.JSON`, decoded, checked for
  duplicate keys, walked and encoded again, takes about 19 ms and 7,900 allocations. A run saves its whole trail on
  every step, so each step is masked once and kept masked while the run goes on, and all of them are masked again when
  the instance learns another secret: a save at the cap of 300 steps of 8 KiB masks in about 0.1 ms where it took 42 ms
  and 36 MB of garbage. The two token patterns this replaces cost about 46 ms on the
  same megabyte. A test fails when the scan allocates, when head lookups or HMACs grow beyond the windows that share a
  learned value's head, or when a shape loses its literal prefix.
- **The count.** A trail's `masked` is how many placeholders its saved steps hold, counted on read: per occurrence, and
  including a placeholder a person typed. Nothing is stored: a run re-saves its whole trail on every step, so a counter
  kept at save would count one secret many times.
- **Always on, never revealed.** It spends nothing and sends nothing out, and only the server could undo it, so there
  is no switch and no reveal, though the feature doc's surfaces asked for an off switch: turning it off would expose
  what the next run prints to everyone who can read the play. Trails saved before it were masked
  once, later (ADR 0573).

Rejected: masking in each reader (the web trail, `trail_list`, the incident page), which misses the next reader;
masking the encoded JSON text, which broke an escape when a match started on its letter and missed every quoted or
`&`-holding env value; matching learned values with `strings.Replacer` as the container log mask does (ADR 0091), which
needs every value in plain text for the life of the process; learning any 8-byte value, which blanked words like
`postgres` for everyone; a stored mask counter, for the double count above; and a per-instance pattern list, which is
the feature's later part and needs instance settings.

Decided 2026-12-10.
