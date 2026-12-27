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

Decision, in two parts.

**How a request came in is a fact on its actor, written in one place.** The gateway that read the credential sets
`Actor.Session` for a device session, and the MCP endpoint's wrapper sets `Actor.MCP` on every call it serves. An MCP
call is an agent's whatever credential carries it, a session's bearer included, so `OnOwnDevice()` answers false for
it. Every hand-written combination of the fields is gone; `OnOwnDevice()` is the one spelling of the question.

**A use-case whose act means a person decided cannot be called without that person.** `identity.OwnDevice` is the
request of a person signed in to a device as themselves. It wraps that request's context and only
`identity.OwnDeviceFrom(ctx)` makes one. Such a use-case takes it as its first parameter, where every other use-case
takes a `context.Context`, and reads the context back with `own.Context()`. A caller with no such request has nothing
to pass, so the forgotten check is a compile error at the caller instead of a finding in review.

- **The HTTP adapter proves it.** The handler calls `httpx.OwnDevice(w, r, refusal)`, which writes the act's own
  refusal for anything but a device session, and passes the proof on. The refusal's words stay one error value beside
  the use-case, which the MCP adapter answers with as well, so both adapters say the same thing.
- **The zero value does nothing.** Go lets any package write `identity.OwnDevice{}`. It holds no context, and
  `Context()` panics on it, so a use-case handed one stops before it reads or writes. A proof that carried only a
  user id beside a separate context would have let a handler that dropped the `ok` call the use-case anyway.
- **One request, one proof.** Because the proof is the context, a use-case cannot be handed one person's proof with
  another request's context.
- **A proof is never built, kept, queued, returned or sent to a goroutine.** Outside `identity`, `httpx` and
  `identitytest` the type is written only as a parameter's type. Work that outlives the request does not carry the
  proof: it records the fact and replays it. The one case is an import a person started in their own session, which
  stores `imports.Import.FromSession` and whose runner sets `Actor.Session` from it when the import runs later.
- **A test gets it the way a request does.** `identitytest.OwnDevice(ctx)` makes it from a context whose actor has a
  session and panics for any other, so a use-case test cannot state a token's refusal any more: that test moves to the
  handler, where the refusal now happens.

## The guard

`internal/platform/boundaries` reads every non-test Go file under `internal`, `ee`, `server`, `cmd` and `runner` (a
test fails when another top-level directory holds Go) and fails on any of these outside its short lists:

- `identity`, `httpx` or `identitytest` imported under another name, or dot-imported. Every check below reads those
  packages by their own names, so a renamed import would void all of them.
- `OwnDeviceFrom` named anywhere but `identity`, `httpx` and `identitytest`. A helper that makes the proof for an MCP
  tool, or an adapter outside `internal`, is refused like the tool itself.
- `httpx.OwnDevice` outside a handler file (a file whose name holds `handler`), or in a file or package whose path
  names MCP.
- `Actor.Session` or `Actor.MCP` set, in a literal (a list or map of actors included), an actor literal without field
  names, or an assignment, anywhere but the gateway (`server/cmd/main.go`) and the import runner.
- `identity.WithActor` given anything but an `identity.Actor{...}` literal written in the call. The proof rests on every
  field `OnOwnDevice()` reads and on `ID`, not on `Session` alone: a copy of alice's actor with `ID` changed to bob's
  and `Viewer` cleared, re-attached, would prove bob. A literal names no field it was not given there, and the
  `Session` rule above covers the one that matters. Chat's `asPerson`, which only clears a token's projects, is the one
  call allowed to re-attach a copy.
- `identity.OwnDevice` written where it is not a parameter's type: a literal, a variable, a struct field, a channel, a
  result.
- A function or method that takes the proof beside a `context.Context` (it would act on that context while carrying
  someone else's proof), takes it anywhere but first, names it `_`, or never calls `own.Context()` in its body (a zero
  proof stops only a use-case that reads it). Interface methods are held to the first two.
- `_` for `httpx.OwnDevice`'s second result.
- `identitytest` imported outside a test. It has no build tag, so this is its only fence.

The guard has a table test of its own that runs it over each of these as source text, and over what it must let
through; each check was disabled in turn and a case failed. The fields stay exported: unexporting them behind a
constructor would rewrite several hundred test literals in every package, and the constructor would be an exported
function any package could call, so it would need this same list.

## What each credential yields

| The request | `OnOwnDevice()` | Proof |
| --- | --- | --- |
| A web or phone session on the API | yes | yes |
| The same session's bearer sent to `/mcp` | no (`MCP`) | no |
| A personal access token, one held to projects, a run's own token, a paired computer's token | no (no session) | no |
| A sign-in grant (ADR 0204) | no (no session; `Grant`) | no |
| A session viewing as someone (ADR 0160) | no (`Viewer`) | no |
| An automation's token: its own gateway attaches the actor with `Automation` and never a session | no | no |
| An integration's token: `integrations.RequireIntegration` attaches its installer with the token's scopes and never a session, and never passes the session gateway | no | no |
| The setup pass: no actor is attached | no | no |
| The server's own work: no actor | no | no |
| An import running later that a person started in their own session | yes, replayed | no: the runner holds no request |

## The use-cases that take the proof

Each refuses at its handler with the words it had.

- docs: `Purge`, `CreateShareLink`, `SetFolderReview`, `AcceptChange`, `DeclineChange`, `SaveMirror`, `SyncMirror`,
  `DeleteMirror`.
- memories: `Publish`, `Discard`, `SetReviewRequired`, `AcceptProposal`, and `Delete` since 2026-12-22: it is for good,
  memories have no trash, and with review on it was the one way left for an agent to change what runs read unseen. The
  `memory_delete` tool stays and answers the refusal, so an agent learns who can.
- tickets: `SaveIntakeForm`, `SaveFeedbackBoard`, `PromoteFeedbackRequest`, `ArchiveFeedbackRequest`, `Unmerge`.
- deploy: `SaveStatusPage`, `SaveIncidentSummary`, `AcknowledgeEpisode`, `UnacknowledgeEpisode`.
- exports: `Download`.
- plays and agent: `Runner.Answer`, `AnswerFromChat`.
- chat: `DecideAsk`.
- pairing: `AddComputer`, `EnrollComputer`, and `MintMCPToken` (ADR 0567), whose rule `setupToken` asks as a question.
- sso: `Update`, `Remove`, `UpdateSAML`, `RemoveSAML`, `RotateSAMLCertificate`, `RetireSAMLCertificate`,
  `MoveSignIn`, `LinkMatched`, `ExpectSignIn`, `RemoveExpected`. The provider decides who may sign in as whom, and a moved
  or expected sign-in opens the account it lands on.
- calendar: `Feed`, `MakeFeed`, `DeleteFeed`. Their gate also refused a credential held to projects. Only a token is
  ever held to projects and it has no session, but `OwnDeviceFrom` refuses one all the same, and a session that names
  nobody, so no gate that tested either lost a test.
- auth: `SetAskTools`, `SetProjects`, `DecideApproval`, `DenyWaitingApprovals`. These read auth's own session from the
  context and did not test a grant; a grant is a token and carries no session, so the proof refuses the same callers.
  `SetProviderOAuth`, Google's and Discord's sign-in, asked nothing.

## The places that still ask the question

These serve both callers and branch on what they have read, so they call `Actor.OnOwnDevice()`:

- docs: `ReviewRequired`, `requireReviewed`, `requireCreateReviewed` (a save in a folder that requires review becomes a
  change request unless a person makes it), and whether a reader may decide a change request.
- memories: `List` (drafts are hidden from anything but a person), and whether a save publishes.
- tickets: `Merge` (a person merges, anything else leaves a proposal), `SetCIReports` (the token is minted only when
  reports are switched on), and whether a test label was set by a person.
- deploy: `CreateCheck` and `UpdateCheck` (only a heartbeat's ping URL is held back), and the memory proposal line of an
  episode. The ping URL check lets a context with no actor through, so the server's own callers may still create a
  heartbeat; under the proof they would be refused, which is why it stays a question.
- plays: starting or assigning a play on a stranger-written ticket, steering another person's run, and letting
  teammates steer.
- connectors: every use-case that changes a connector on a person's request, or checks its credentials, asked in the
  permission checks they share. They read a context, not the proof, since first-run setup saves the Cloudflare token
  with a setup pass, before there is a person; it attaches no actor, and auth holds it to its own few routes.
- voice: `Join` (only a huddle takes the person).
- imports: `Start` (records whether a person started it).

Three of the hand-written tests (`exports.Download`, `memories.AcceptProposal`, deploy's ping URL check) did not test
`Automation`. That was harmless: the automations gateway never sets `Session`. They test it now like every other.

Splitting a branching use-case into a person's use-case and a token's is a change to its adapters, taken one at a
time; `Merge` and `SetCIReports` are the first candidates.

## What the type does not do

It cannot make the author of a new use-case declare the parameter. It removes the ways the rule was got wrong once
someone knew it applied: a weaker hand-written test, a test in one adapter and not the other, a second caller (an MCP
tool, a composite tool, an event consumer, another use-case) reaching a guarded use-case around its guard. Whether a
new act is a person's decision is still a reviewer's question, and it is now answered by reading one signature.

The guard reads syntax, not what a program does at run time, so these stay out of its reach:

- **A kept proof.** A proof captured by a closure or handed to a goroutine the handler starts is a parameter as far as
  the guard can see. Its context ends with the request, and the use-cases take it at the top of the handler, but
  nothing stops a later edit from carrying one past the response.
- **Reflection and `unsafe`.** `reflect` can set `Session` on a copy and `reflect.Zero` can make a zero proof;
  `unsafe` can rewrite the value inside a context. Re-attaching a reflected copy still needs `identity.WithActor` and
  is refused there, and a zero proof panics in the use-case that reads it, but reflection that calls a use-case with a
  forged proof is not something a syntax check sees.
- **The import runner's replayed session.** An import a person started in their own session later runs with
  `Session` set from what it stored, so its writes count as that person's own. The guard allows that one writer; the
  stored fact is only as good as the row it was read from.

## Considered Options

- **A proof value beside the context** (`Publish(ctx, own, id)`). Rejected: nothing in the use-case has to read the
  proof, so a zero one passes, and the proof and the context can come from different requests.
- **Keep the boolean and lint for it.** Rejected: a linter cannot know which use-cases are a person's decision, which
  is the same knowledge the missing check lacked.
- **Refuse at the route table**, marking each route and MCP tool as a person's or anyone's. Rejected for now: it
  guards the adapters and leaves the use-case open to its next caller, and the rule belongs to the use-case.
- **Check inside the use-case and pass the proof to an inner function.** Rejected: that is today's check under
  another name.
- **Leave `Session` unset over MCP instead of marking the call.** Rejected: `Session` would then mean two things, the
  credential and the road it came in by, and "over MCP" is a fact other checks can read.

## Consequences

- A session's bearer sent to `/mcp` is an agent's call everywhere: it is refused what a person's own device is handed,
  where five checks without an MCP test of their own used to let it through.
- A consent use-case's first parameter is `own identity.OwnDevice`; interfaces and fakes that name it change with it.
- A caller that is not on its own device is refused before the use-case runs. Where the use-case used to validate its
  input or load its target first, such a caller now reads the refusal where it read `invalid` or `not found`. A person
  on their own device sees no difference.
- A panic from a zero proof reaches `net/http`, which drops the connection; the guard keeps that shape out of the
  tree, and whether the server should recover from handler panics at all is its own question.
- The change is made by a syntax-tree rewrite kept outside the repository, one pull request per group of packages.

Decided 2026-12-10.

Amended 2026-12-22: changing the single sign-on provider joins the list. Whoever sets it decides who signs in as whom, so
a token holding `instance:write` could have opened any account by naming a provider of its own.
Moving a sign-in to another account, or expecting one there, joins it for the same reason: a token holding
`sign_ins:move` could have put a sign-in of its own choosing on someone else's account. Reading who is still on the other
protocol stays open to a token.

Amended 2026-12-23: so does turning Google or Discord sign-in on or off, or changing its app, which a token holding
`instance:write` could still do, and with it lock out everyone who signs in that way.

Amended 2026-12-27: `backups.Check`, the four checks of a bucket's form, joins the list. It saves nothing, but it calls
the address it is given with a signature made from the saved secret key, so a token holding `instance:write` could aim it
at a server of its choice.

Amended 2026-12-27: approving and dismissing proposed backup settings join the list (ADR 0607). An agent leaves the
proposal; saving it is the person's.
