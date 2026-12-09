# An agent's test result carries a screenshot and a Verified by AI mark

Amends ADR 0195.

Test with AI could pass or fail a ticket with nothing but a line in its thread, and its auto play for the Testing column
was switched off where few people would find it. A tester looking at a ticket an agent passed could not tell what it
had checked or see what it saw.

Decision: a test result recorded through `ticket_test_report` must carry at least one screenshot, attached to the
ticket, and may list what it checked, one line per criterion. Its note in the ticket's thread opens with **Verified by
AI**, then the checklist, any steps, expected and actual results, and the screenshots. The `ticket.test_passed` and
`ticket.test_failed` events carry the result's actor, whose kind ends in `:mcp` for an agent, and the note itself as
`report`. A person's Pass and Fail in the browser are unchanged.

- **The mark is text in the note**, so the web and the phone show it the same way with no new field or client.
- **An agent's pass still moves the card** to done, as a person's does. The hands-off flow of ADR 0195 ends there, and
  the auto play only starts where someone switched it on; the mark and the screenshot say what to look over.
- **The auto play stays off on new workspaces.** It spends someone's agent turns. A project's setup wizard offers it on
  its Finish step, one switch for the whole workspace, for someone who may change auto plays.
- **No test environment means no result**, as before: Test with AI never tests production and says a branch deploy is
  needed.
- Test with AI's instructions ask for the checklist and the screenshot; a copy still on the previous default gets the
  new text, an edited copy keeps its own and learns the rule from the refusal (ADR 0103).

Rejected: holding an agent's pass in Testing until a person confirms it, which stalls every hands-off ticket until a
project switch exists to allow the move; a video, which costs more to record and review than one screenshot per
result; and a structured mark field on messages, which the phone would not read until its next release.

Decided 2026-12-09.
