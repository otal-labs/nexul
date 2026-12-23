# A teammate's typed answer is fenced and takes the steer switch, a picked option neither

Amends ADR 0256 and ADR 0273.

A waiting run's question is answered by its starter or by anyone holding `plays:write`. What the second person typed
reached the starter's run as is, on the starter's computer and under the starter's access, not named as another
person's, while the same person's steer of the same run is fenced, named, and needs the starter's **Teammates can
steer**. So the question was a way around the switch.

Decision: what a teammate types in answer is their steer, and treated as one. What they pick is the agent's own words.

- **Typed needs the switch.** `Runner.Answer` refuses a teammate's typed text while `teammates_steer` is off, and says
  to pick an option or have the starter turn it on. It is at most as long as a steer. The switch is asked when the
  answer is given: one that is kept for a busy machine goes on even if the switch goes off meanwhile, since the question
  is answered and nobody would be asked again. Stop is the way back.
- **Typed is fenced and named**, where it reaches the agent (`Runner.forAgent`) and nowhere else: the live turn, a fresh
  turn on a parked run, and a kept answer sent later. The trail, the thread and an interview's rounds keep it as typed.
  `TrailQuestion.answerer_id` remembers whose words it is until then.
- **A pick needs neither**, but it has to be one: a teammate's answer naming an option or a question the agent did not
  ask is refused, and a pick sent beside typed text is dropped, so no text passes as a pick.
- **The switch works on a waiting run**, also on one whose turn closed under its question. Its starter would otherwise
  have to answer first in order to let a teammate answer.
- The starter's own answer, and the Interview page's **Skip**, go in as they did.

An answer a teammate typed before the upgrade and that still waits for its machine carries no name and goes in as before.

Decided 2026-12-22.
