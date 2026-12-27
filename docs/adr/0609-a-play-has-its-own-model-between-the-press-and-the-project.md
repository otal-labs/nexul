# A play has its own model, between the press and the project

Builds on ADRs 0165, 0197 and 0293.

A run took its model from the press, then the starter's project link, then their defaults, then the computer. A run
nobody presses (an auto play, an assignment, a pipeline step, an automation's `runPlay`) names none, so every play in a
project shared one model. A review that reads a diff and a build that writes one want different models and effort.

Decision: a play may keep a model with its provider and options, and the order becomes the press, the play, the
project, the person's defaults, the computer.

- **One place.** The play's model is filled in where every run launches, before the computer is chosen, so each way in
  gets it, a dry run and a test case too; the summary of a call, which starts no run, reads it as well. Placement sees a run that names its model, and a computer that doesn't offer
  it is passed over as with a project's; when none does, the reason names the model. A run started again where
  it ran, after its thread was lost, keeps what it had even if the play changed since.
- **A press that names a provider or a model is left alone.** Filling the other half from the play could join one
  provider with another's model, which no computer offers.
- **One value, never half.** Provider, model and options are saved, replaced and cleared together, in one JSON column.
  An effort only means something for the model it was picked with, and two people saving at once must not mix two picks.
  A provider without a model, or the reverse, is refused, because the next level down would complete it with another
  provider's.
- **It is the workspace's choice, on each person's computer.** A project's model is each person's own; a play's is set
  by whoever may change the play, and spends the usage of whoever the run is for. A person who wants another presses
  with another. Nexul does not check the model against a computer when the play is saved: which ones offer it differs
  per person and changes.
- **Budget.** `model` on `play_create` and `play_update`, and `provider` and `model` on `computer_list`'s placement
  answers, raise `advertisedBudget` by 1,377 characters.
- **Existing plays keep working.** Migration 0610 adds `plays.model`, NULL for no model.

Left out: a model per `runPlay` call and per auto play.
