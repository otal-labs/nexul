# Changes on trial

A TLA+ model of ADR 0299: a gateway or exposure created on trial is removed at its deadline unless a person keeps
it (`internal/dns/trial.go`, `exposure_usecase.go`, `gateway_usecase.go`, and the trial writes in
`internal/platform/storage/dns_repo.go`).

## What is modelled

- Two creates through one gateway slot. Each is a gateway create, an exposure create, or a deploy's exposure create
  that is never on trial. The second may use the first's hostname or another one.
- A create step by step: the early look for the hostname, provisioning a gateway (which reuses a stack of the same
  name), the tunnel route (an upsert), the DNS record (an existing one is adopted), then the save. The request may die
  at any step and leave what it did.
- What existed before: a DNS record or a tunnel route for a hostname, a stack with the gateway's name, the gateway.
- The revert loop, one trial at a time: the claim, the tunnel route, the DNS record, the exposure row, the check for
  other exposures on the gateway, the stack, the gateway row, the settle with its audit row. Each provider call may
  fail, or fail every time (a provider that keeps refusing).
- A crash between any two steps of the revert: what the pass remembered is gone, the rows are not.
- A person keeping a change, a person deleting the exposure in the app during its trial, the Owner switching trials
  off, and each trial's deadline passing.

## Rules

| Rule | Breaks without |
|---|---|
| `ConfirmedStays`: a confirmed change is never removed | `gate` (16 steps) |
| `OthersStay`: an exposure someone else made, never on trial, keeps its route, record, gateway and stack | `leftover` (14 steps), `gate` (15 steps) |
| `BeforeStays`: a revert never removes a record, route, stack or gateway that existed before | `route` (8 steps), `stack` (5 steps), `deleteReverts` (6 steps) |
| `OnlyItsOwn`: a revert removes only what its own create made | holds with all |
| `OneEnd`, `EndIsFinal`: every trial ends once, in one final state, with one audit row | `confirmaudit` (2 steps) |
| `AuditTrue`: the revert's audit row names what the revert removed | `progress` (15 steps) |
| `NothingHalf`: nothing a reverted or failed trial named is still there without the audit row saying so | holds with all |
| `OffMeansNonePending`: with trials switched off nothing is pending | `intx` (6 steps) |
| `OnTrialFromTheStart`: a gateway saved while trials were on has its trial from that same write | `atomic` (2 steps) |
| `Ends`: nothing retries forever, every trial reaches a final state | `bound` |

With every fix the safety rules hold over 8,072,896 distinct states, depth 42 (2 crashes, 2 provider failures). `Ends`
and `EndIsFinal` were checked at 1 crash and 1 failure: 3,110,496 states, depth 38.

## The bugs and their fixes

Review found the first three kinds before the model existed (a confirm and a revert both winning, an adopted DNS
record deleted, an exposure landing on a gateway being torn down); those fixes are part of the model's base. The
checker found these, each with a test in `internal/dns/trial_model_test.go` unless another file is named:

- **A gateway without its trial** (`atomic`). The gateway and its trial were two writes, and a gateway an exposure
  create provisioned had no trial until the exposure was saved. A create that died in between left a gateway nothing
  would remove. Fix: a gateway is saved with its trial in one transaction, and the exposure joins that trial.
- **A trial started after the switch went off** (`intx`). The create read the switch, the Owner switched trials off
  (which keeps everything pending), and the create then saved a pending trial that reverted later. Fix: the write
  reads the switch.
- **A tunnel route that was there before** (`route`). The create's upsert replaced it and the revert removed it. Fix:
  the trial remembers the route and the revert puts it back.
- **A stack that was there before** (`stack`). Provisioning reuses a stack of the same name, and the revert deleted
  it. Fix: the trial notes the reuse and the revert leaves the stack.
- **A keep without its audit row** (`confirmaudit`). The row came from the request middleware, after the commit. Fix:
  the keep and its audit row are one write.
- **An audit row that forgot** (`progress`). A revert removed the exposure, crashed, and the pass after the restart
  wrote an audit row naming only what it removed itself. Fix: each delete is noted on the trial in its own
  transaction and the audit row is built from the row.
- **A revert retried forever** (`bound`). Fix: an hour past the deadline the trial ends as `failed`, with what was
  removed, what is left and the provider's last answer.
- **A gateway left without its stack** (`leftover`). Found in the fix above: a revert that gave up after its stack
  was gone left a gateway row another person's exposure could then be saved on. Fix: a gateway a failed revert left
  stays closed to new exposures.
- **A revert and a create on one hostname** (`gate`). A deploy's create adopts the DNS record an on-trial create
  just made; the revert deletes the record and the route; the deploy's exposure is saved pointing at nothing. A
  hostname's route and record have no owner until its row is saved. Fix: one exposure create, re-route or removal
  is at the provider at a time, and a re-route reads its row again. Tests in
  `internal/dns/exposure_usecase_test.go`.

Found in review, after the model above held:

- **A delete during the trial** (`deleteReverts`, added to the model then). Deleting the exposure in the app was a
  plain delete: it removed the tunnel route the trial meant to put back, and the revert at the deadline found the row
  gone and wrote "kept: the tunnel route ... had before it" over an empty route. Fix: deleting an exposure or a
  gateway a pending trial made runs that trial's revert at once (`revertNow`), which puts back what existed before and
  writes the audit row; one whose revert is under way refuses the delete. Tests:
  `TestReview_DeleteDuringTrialAuditMatchesTheRoute`, `TestTrial_DeletingAGatewayDuringItsTrialLeavesAStackThatExistedBefore`.
- **The instance's domain on a gateway on trial** (outside the model, which has no instance proxy). Setting the
  instance's domain from the web app reused the machine's proxy gateway even while it was on trial, redeployed it
  with the instance's own domain, and the revert then removed it. Fix: only a person in their own browser session
  sets the domain while trials are on (the HTTP route now refuses a token, as `gateway_create` did), and reusing a
  gateway on trial keeps that trial in the same act, with its audit row; a gateway being reverted or left by a failed
  revert is refused. Tests: `TestReview_InstanceProxyOnATrialGatewayIsNotRemoved`,
  `TestTrial_WithTrialsOnOnlyAPersonInTheWebAppSetsTheInstancesDomain`.

`host` (a second exposure on a hostname is refused inside the write) is the store's own guard for the same race:
with `gate` on the rules hold without it, and it stays because a write should not rest on a lock in another layer.

## Left out

- A person deleting the gateway or exposure during its trial, and the proxy routes pushed to a runner.
- The instance's own domain: only a person sets it while trials are on, and setting it keeps the trial (above).
- More than two creates and more than one gateway slot. An exposure never picks a gateway on trial for itself; what
  it does instead (provision another) is outside the model.
- Clock skew between the confirm and the claim. The claim compares the stored deadline in its conditional write; the
  confirm checks the deadline in Go and then writes on the state alone, so a confirm that read the time a moment
  before the deadline still wins against a claim that has not yet committed. The model's `Confirm` has the same
  shape: it is enabled while the deadline has not passed and writes from `pending`.
- A real DNS zone or tunnel: the provider is three calls that succeed, fail, or find nothing.

## Rerun

```sh
docs/verification/check.sh dns-trial property=none        # safety, about five minutes on 16 workers
docs/verification/check.sh dns-trial set=MaxCrash=1 set=MaxFail=1   # with the two temporal rules
docs/verification/check.sh dns-trial without=gate property=none
docs/verification/check.sh dns-trial cfg=current
```
