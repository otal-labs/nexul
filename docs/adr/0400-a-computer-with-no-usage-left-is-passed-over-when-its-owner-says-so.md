# A computer with no usage left is passed over when its owner says so

Coding subscriptions have usage windows. A computer whose account had used one up took the next run and failed it, and its
person found out when a ticket stalled. T3 Code already answers `server.getConfig` with each provider's windows: how much
is used and when it resets.

Decision:

- **Shown to its owner alone.** The windows are part of the computer's facts (ADR 0146), so they reach the owner's page and
  `computer_list`, and no one the computer is shared with. The page asks the computer again while it is online.
- **`skip_when_spent`** is an owner's switch on the computer, beside `plays_off` and `auto_plays_off`, off for every
  computer. It decides for whoever runs there, and is per computer rather than per project because the account is the
  computer's. On, a run passes the computer over with the reason `spent` and the next in the run order takes it, by the
  same rules as when a computer is offline: a run gains no computer it could not have landed on before.
- **A limit counts for the models it is for.** T3 Code says it only in the label. One named by its kind (Session, Weekly,
  Monthly), or Subscription or Overall, is the whole account's. "Weekly · Sonnet", the kind and then a name, is that one
  model's, matched by whole words, so "Sonnet 5" is not claude-sonnet-5-6. Any other label names a plan ("Go · Weekly") or
  a family ("Gemini · Weekly"), which no run's model can be held to: it is shown and passes nothing over. So is a limit
  with no reset time, since nothing would say when it lifts.
- **The reading may be wrong**, so it never strands a person: with nothing else to land on, a pressed run and a chat start
  on a spent computer anyway. A queued run waits.
- **The computer is asked as a run starts**, by the handshake the setup gate makes already, so a limit that ran out since
  the facts were read is seen. When what is spent changed, the facts are read again, once, which wakes the
  waiting runs; the computer's page asking does the same. A queued run is tried every minute and goes by the facts, so it
  asks a spent computer again only every 15 minutes, in case the limit lifted early.
- **Why a computer was passed over is the run's person's to read.** An auto play's test (ADR 0252) told whoever ran it the
  computer a run would take, and why each other could not; now it tells only the run's person, as the queue does.
- **On a shared computer** the line says only that it has no usage left, not which limit or when it resets.

Two computers signed in to one account each report its windows, so both are passed over; nothing needs to know they share it.

Not here: moving a run that hit its limit after it started, a share of the limit to keep free, and a history of use.

Rejected: a switch per person or project (the phone app writes the person's defaults whole and would clear it), remembering
a limit from a run's failure text (T3 Code updates the windows from the same signal), and reading a provider's usage
endpoint from Nexul (it would need the computer's credentials).

Decided 2026-12-22.
