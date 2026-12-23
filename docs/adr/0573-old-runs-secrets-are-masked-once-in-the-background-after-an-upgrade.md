# Old runs' secrets are masked once, in the background, after an upgrade

ADR 0267 masks a run's secrets before they are saved and left what was already saved to the owner. The owner agreed to
mask it too, once, on every instance.

Decision: migration 0538 only adds a one-row table, `old_run_masking`. After the start, a background pass walks the
runs (`play_trails`: `activity`, `last_error`, `custom_instructions`, `question`) and then the agent's replies
(`messages`: `body`, `handoffs`, where the author is the agent and the message is no note), then Nexul's own lines in
threads that repeat why a run or an Agent turn failed, and hides what the masker finds. When all are walked it ends, and never starts again on that database.

- **It replaces and nothing else.** `redact.InPlace` finds what `redact.Secrets` finds, but splices each placeholder over
  its secret in the stored text. `Secrets` encodes JSON anew, which drops spacing and the first of two equal keys: fine
  for a run being saved, not for text nobody can write again. No row is deleted or shortened, a message doesn't read as
  edited, and what was JSON and wouldn't be after is left alone.
- **Not a migration.** Reading every run in one takes the only writer for as long as it lasts, with the instance down.
  The pass reads ten runs or fifty replies, writes each changed row in a transaction of its own, and rests four times as
  long as the batch took.
- **Killed anywhere.** The place is saved in the database after each batch. A row is written together with its count, so
  a row masked twice around a kill has nothing left to find and is counted once. The place is an id, since a compaction
  renumbers rowids.
- **A run still going.** A row is written only over the text that was read; one saved since is read again. What a run
  saves is masked on its way in.
- **What counts as a secret** is a known shape, as for any run (ADR 0267), or a value the instance stores that no ordinary
  text can hold. The pass keeps a set of its own (`redact.Held`) and never uses what the running server learned: that is
  whatever it opened, an address or a password such as `nexul_production` included, and blacking out `/api/v1/mcp` in every
  old text can't be taken back. A value goes in when it holds an unbroken run that only a generator makes: eight
  letters and digits that change between the two three times, or twenty small, capital and digit that change kind at
  every other one. Words, names, dates, paths and versions do neither. Of an
  address only its key parts count, and an automation's secret or a stack's variable needs a secret's name too. A password
  made of words therefore stays readable. No secrets manager is asked.
- **Code is spared.** A value only its name or frame marks (`password=…`, a `"token"` field, `Bearer …`, a URL's password) is
  left when it is an expression or has no digit or no letter, by the rule the secret scan uses (`redact.FramedCode`). Old
  runs are full of `password=password)`; the price is a real password without a digit. The live masker still masks both.
- **A row that can't be written** is passed by after three tries, counted (`rows_skipped`) and named in the log, so the pass
  always ends. Passing by is a write too, so a full disk makes it wait instead.
- **Seen.** Settings → Instance → Instance version and `instance_get` (`old_run_masking`) say how far it is and what it
  hid, and the log says when it starts and ends.

Left as they are, on purpose: messages people and bots wrote, Nexul's other lines, and notes; events already
published, and their deliveries; project exports and backups made before; interview answers, saved play cases, setup
transcripts and ticket evidence. No search index holds a run or a reply, so none had to follow. The database file's free
space can hold the old text until it is written over or compacted.

Rejected: an admin's button, since an instance nobody presses it on keeps its secrets; the guesses `CutTokens` makes at a
secret cut short, which cost ordinary text; and a `run changed` event per row, which would flood what follows runs.

Decided 2026-12-22.

Amended 2026-12-23: the lines were added, as the stage `lines` of migration 0576, which sends an instance that had already
finished back for them once. They are found by how each such line begins, since another line of Nexul's can hold what a
person wrote, such as a call's name. The masker and its limits are the same. A message that was edited is
left in both kinds: the person it was posted for may have written it anew.
