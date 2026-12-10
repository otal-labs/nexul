# A use-case that means a person decided takes the proof of their own device in place of a context

Builds on ADR 0160, ADR 0204, ADR 0248, ADR 0256 and ADR 0294.

Publishing, sharing, accepting, approving, answering a run's question, minting a link or a token and deleting for good
mean a person decided, so they take that person's own web or phone session and never a token, a sign-in grant, an
automation or a view-as. Until now each use-case had to remember to ask, with `identity.Actor.OnOwnDevice()`, and the
rule had drifted into six spellings: that method, three hand-written combinations of the actor's fields that tested
different ones, a package's own `ownSession(ctx)`, and the auth package reading its session from the context. Most also
needed a second, separate test that the call was not over MCP, which serves a session's bearer like any other. A
use-case that forgot either test compiled, passed its own tests and gave an agent a person's decision; reviews found
that about twenty times in one day.

Decision: `identity.OwnDevice` is the request of a person signed in to a device as themselves. It wraps that
request's context and only `identity.OwnDeviceFrom(ctx)` makes one. A use-case whose act means a person decided takes
it as its first parameter, where every other use-case takes a `context.Context`, and reads the context back with
`own.Context()`. A caller with no such request has nothing to pass, so the forgotten check is a compile error at the
caller instead of a finding in review.

- **The adapter proves it.** The HTTP handler calls `httpx.OwnDevice(w, r, refusal)`, which writes the act's own
  refusal for anything but a device session, and passes the proof on. The refusal's words stay one error value beside
  the use-case, which the MCP adapter answers with as well, so both adapters say the same thing.
- **MCP never holds one.** An MCP call is an agent's whatever credential carries it, so no MCP adapter may make the
  proof. A test in `internal/platform/boundaries` fails when a file under `internal/mcp`, or one named `mcp`, asks for
  it. This replaces the per-package "not over MCP" flags the consent checks carried.
- **The zero value does nothing.** Go lets any package write `identity.OwnDevice{}`. It holds no context, and
  `Context()` panics on it, so a use-case handed one stops before it reads or writes. A proof that carried only a
  user id beside a separate context would have let a handler that dropped the `ok` call the use-case anyway.
- **One request, one proof.** Because the proof is the context, a use-case cannot be handed one person's proof with
  another request's context.
- **A test gets it the way a request does.** `identitytest.OwnDevice(ctx)` makes it from a context whose actor has a
  session and panics for any other, so a use-case test cannot state a token's refusal any more: that test moves to the
  handler, where the refusal now happens. The same boundaries test keeps the helper out of production files.
- **What stays a question.** Some use-cases serve both callers and only branch: a list hides drafts from a token, a
  label records that a person set it, a merge by a token becomes a proposal, a save in a reviewed folder becomes a
  change request, a CI report token is minted only when reports are switched on. Those still ask
  `Actor.OnOwnDevice()`, now the one spelling, because the answer depends on what the use-case has read. Splitting
  each into a person's use-case and a token's is a change to its adapters, taken one at a time.
- **A replayed decision.** An import a person started in their own session runs later with that fact stored on it
  (`imports.Import.FromSession`); its runner is the one place outside the HTTP gateway that sets `Actor.Session`.

## What the type does not do

It cannot make the author of a new use-case declare the parameter. It removes the ways the rule was got wrong once
someone knew it applied: a weaker hand-written test, a test in one adapter and not the other, a second caller (an MCP
tool, a composite tool, an event consumer, another use-case) reaching a guarded use-case around its guard. Whether a
new act is a person's decision is still a reviewer's question, and it is now answered by reading one signature.

## Text no member wrote

The second commonest finding was a stranger's text reaching a prompt unfenced. A `fence.Untrusted` string that only
the fence turns into prompt text was weighed and not built, because it is not the same mechanical change:

- The text has no type at its source. A ticket's title and body, a message's body and a comment are plain strings in
  the same columns whether a member or a stranger wrote them; which it is is a fact about the row (`fence.StrangerMessage`
  for messages, the one stranger-written predicate for tickets), read when the prompt is built. Typing the fields would
  type every member's text too and touch every reader of a title or a body.
- A prompt has no type at its sink. Prompts are assembled as strings with `fmt.Sprintf` and `strings.Builder` in the
  agent pipeline and in each play's prompt builder, and the harness takes strings. "Only the fence makes prompt text"
  needs a prompt type at that seam and every builder rewritten onto it, which is a design of its own.
- What is mechanical is smaller: five prompt builders call `fence.Markers` and lay the begin line, the text and the end
  line out by hand, where the nine named fences do it in one place. One function that takes the kind and the text would
  remove the hand-laid ones. It is left as its own change.

## Considered Options

- **A proof value beside the context** (`Publish(ctx, own, id)`). Rejected: nothing in the use-case has to read the
  proof, so a zero one passes, and the proof and the context can come from different requests.
- **Keep the boolean and lint for it.** Rejected: a linter cannot know which use-cases are a person's decision, which
  is the same knowledge the missing check lacked.
- **Refuse at the route table**, marking each route and MCP tool as a person's or anyone's. Rejected for now: it
  guards the adapters and leaves the use-case open to its next caller, and the rule belongs to the use-case.
- **Check inside the use-case and pass the proof to an inner function.** Rejected: that is today's check under
  another name.

## Consequences

- A consent use-case's first parameter is `own identity.OwnDevice`; interfaces and fakes that name it change with it.
- A caller that is not on its own device is refused before the use-case runs. Where the use-case used to validate its
  input or load its target first, such a caller now reads the refusal where it read `invalid` or `not found`. A person
  on their own device sees no difference.
- The change is made by a syntax-tree rewrite kept outside the repository, one pull request per group of packages.

Decided 2026-12-10.
