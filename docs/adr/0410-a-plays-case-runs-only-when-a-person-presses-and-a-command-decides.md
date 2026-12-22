# A play's case runs only when a person presses, and a command decides

A team edits a play and cannot tell whether the new text works better. Trying it means running it again on work already
done, on someone's computer, with their agent tokens.

Decision: an ended ticket run can be saved as a **case** of its play. A person runs a case with one or two versions of the
instructions, and a command's exit code says pass or fail.

- **A case is a copy.** It holds the ticket's title and text, the instructions the saved run was given with who gave them,
  and its inputs, masked as they are saved, so a later edit or a deleted ticket changes no result. It is read by whoever
  sees the play and reads the project's tickets.
- **The presser reads what the agent is given.** Whoever runs a case spends their tokens on words others wrote. The dialog
  shows everything beside the play's own text: those instructions with their author, the inputs, the ticket, the memories
  named, the start commit and the command. The press sends back a hash of it, and starts nothing when that no longer fits.
- **The prompt says whose words are whose.** It is a prompt of its own: a run's says its reply goes to a thread, and a case has
  none. The saved instructions stand between markers under their author's name, never the presser's, and a stranger's
  ticket is fenced as one. The rules of a test come last and win: push nothing, open nothing, write to nobody.
- **The command is the case's own.** A ticket has no test command, so the person saving gives one. It runs on the computer
  of whoever presses, so saving takes a person's own session (ADR 0309).
  What a person saved, only a person puts away, brings back, deletes or stops, by the same session.
- **Only a press spends tokens.** Running takes `plays:run` and a person's own session. The call names the versions, which is
  the number of runs the person was shown; no schedule, edit, event, agent or automation starts one, and none is repeated.
  It runs on the person's own computers, never a shared one. A play that is off, or excluded from the project, runs none.
- **An exit code is the only verdict.** Nexul runs the command itself (ADR 0209) in the run's checkout after the agent ends,
  and never asks the agent or another model. A command not found, timed out or never started gives no result, not a fail.
- **One commit for both.** The press reads the start commit, or the one the project's folder is at, by running git there,
  which also shows that the computer takes commands. Both runs branch from it. Without a commit T3 Code would work in the
  person's own folder, so no commit means no run.
- **Asked again before each run.** The second may start an hour after the press, so the case, the play, the project and the
  person's permission are read again.
- **An agent is over when T3 Code says so.** Its session and turn go on record before its prompt goes out, in a table that
  names no other row, so deleting the case, the play or the project loses nothing needed to stop it. A stop, a delete, an
  archived workspace, a closed account and the next start after a restart all take the turn back. One that can't be
  reached stays on record, its run reads **Stopping**, nothing else of the case starts, and it is tried again when its
  computer is back. A delete stops what is going first and waits up to ten seconds for it.
- **It is no play run.** A trail posts in the ticket's thread, moves its lanes, counts in the play's figures and wakes auto
  plays, all of which would change the ticket. A case's run is a turn of its own, as a computer's setup is, in a fresh
  worktree, on a `read_only` token (ADR 0228) that ends with it. A run T3 Code started in the project's own folder is not
  checked, since the command would then test the person's checkout.
- **Output is for whoever ran it.** It comes from their computer, so everyone else reads the result and the exit code, as for
  any command (ADR 0209). An agent gets it for one case at a time, fenced.
- **Bounded.** 50 live cases a play, 20 runs a case, an hour for the agent, 15 minutes for the command, 2 KB of its output.
  A case can be deleted with its texts and runs, and one archived over a year ago goes when the next is saved.

The tools' text grows by 120 characters, `play_list`'s `case_id` and four words, and its limit by the same.

What this does not stop: the agent has a shell on the computer (ADR 0228), so not pushing and opening no pull request rest
on its instructions. An agent on a computer that never comes back keeps its case from running until that computer is
removed or the case is deleted.
One run per version is a weak signal when runs vary, and the guide says so.

Rejected: a trail with a flag that turns off what it sets off, since every reader of trails would have to know the flag;
letting the agent report the result, since it marks its own work; and following the ticket instead of copying it.

Later, if asked for: a judge, a person's yes or no, and pass rates over time.

Decided 2026-12-22.
