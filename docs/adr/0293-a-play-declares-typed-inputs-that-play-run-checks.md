# A play declares typed inputs that play_run checks

Builds on ADRs 0055, 0132, 0171 and 0228.

A play took free text only (`custom_instructions`). A play that needs a branch, an environment or a count could not
say so, so an agent calling `play_run` guessed, and a person typed the same thing into a box with no shape.

Decision: a play declares up to 20 inputs, each a name, a type (text, number, choice or boolean), a required flag, an
optional default and, for a choice, its options. The run dialog asks for them, and `play_run` and
`POST /api/plays/{id}/run` take `inputs`, values by name, which the run's start checks against the play.

- **One use-case, every way in.** The values are checked in `launch`, which a press, `play_run`, the HTTP route, a run
  started again and a queued run all go through, after every check they already had: the target, the caller's
  `plays:run`, a stranger's ticket (ADR 0281), an automation's refusal, the caps and approvals on queued runs. A value
  refused there starts nothing. An unknown name, a missing required value, a number that isn't one, a choice outside
  its options or text over 2,000 characters is refused with what was wrong.
- **No tool per play.** The tool list stays one `play_run`; a play's inputs are data that `play_list` returns with
  each play, so only the caller who lists the plays pays for them, once, and `tools/list` grows by the fixed text of
  the `inputs` fields on `play_create`, `play_update` and `play_run` whatever the number of plays: 975 characters,
  which raises `advertisedBudget` by exactly that. A tool per play would grow every session's list with every play a
  workspace adds, and would be a second way to start a run that each refusal above has to be kept in step with.
- **Named, not spliced.** The run's prompt carries one block, "Inputs for this run", listing each value quoted on its
  own line, so a value with a line break cannot pass as the prompt's own text. The play's instructions refer to an
  input by its name; nothing is substituted into them, so the instructions an agent reads stay the ones the play's
  history keeps.
- **Kept on the trail.** The values, as text with defaults filled in, are saved on the trail (`inputs`), returned by
  `trail_list` and the run's HTTP reads, carried on `play.run_started`, and given back when a gone thread's run starts
  again. Trails already mask secret-shaped text before they are saved (ADR 0267), and the values go through the same
  mask; there is no secret input type, and the guide says not to pass keys as inputs.
- **Auto and queued runs take the defaults.** Nobody is there to ask, so a run an auto play, an assignment or an
  automation queued gets each input's default, and one whose play has a required input without a default fails as it
  starts, with the reason on its trail. Since that would fail every automatic run, a play with an auto play switched
  on refuses a required input without a default, and an auto play is refused its switch while its play has one; the
  message says to give the input a default first. Inputs on auto plays themselves are later work.
- **Bounded.** At most 20 inputs, a choice at most 20 options of 1 to 100 characters, a text value or default at most
  2,000 characters, and a refused choice names only its first five options, so neither `play_list` nor an error
  grows with what a play's author typed.
- **Existing plays keep working.** Migration 0256 adds `plays.inputs` (default `[]`) and `play_trails.inputs` (default
  `{}`); a play without inputs runs exactly as before, and a run that passes `inputs` to it is refused by name.

Left for later: file and doc inputs, output schemas, and inputs set per auto play.
