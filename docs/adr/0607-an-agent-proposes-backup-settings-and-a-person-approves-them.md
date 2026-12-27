# An agent proposes backup settings, and a person approves them on their own device

Builds on ADR 0229, ADR 0294, ADR 0309 and ADR 0328.

Where backups go is a person's own act (ADR 0309), because it sends the whole database out of the instance. So an agent
that had just made the bucket could only tell its person which seven values to type.

Decision: `instance_update` with `backups` leaves a proposal. It changes nothing until a person approves it on the
Backups card.

- **A copy beside the settings, not a held call.** Two patterns were at hand. An approval (ADR 0236) holds one call of
  one token until that token's owner answers, for half an hour, and then the agent's call runs. Here any holder of
  `instance:write` may decide, days later, and what runs has to be the person's own save. A memory's draft (ADR 0294)
  fits: a second copy waits beside the live one and a person publishes it, naming the version they read. The proposal is
  one row, `backup_proposal`, holding only the fields proposed. A newer one replaces it and a decision deletes it.
- **Nothing happens before the approval.** Proposing checks the shape of the values and stores them. It dials no
  address, reads no secret reference and starts no backup. Switching backups off or keeping fewer is a proposal too.
  `run_now` beside other fields is refused, since it would copy to the bucket saved now. `run_now` and `remove` alone
  work as before.
- **A reference, never the key.** The secret access key is a secret reference (ADR 0181). A plain one is refused before
  anything else is looked at, with an error that does not repeat it, and is stored nowhere.
- **What the card shows is what is saved.** Every value is shown in full beside the one saved now. Every field
  takes printable ASCII only, at most 500 characters, and the endpoint no `%`: a list of characters to refuse always
  misses one that is blank or looks like another. A 1Password item with other letters in its name is referenced by its
  ID. A value left alone is shown as it is, an empty one as a dash, and each
  space in a changed one as `␣`. An approval that would save anything but the values
  shown is refused. The card names the proposal and
  the revision of the settings it was read beside, and an approval that no longer matches either is refused. The revision
  leaves the secret key out, as anyone who reads the settings could test a guess against it; saving a key moves the
  settings' time, to the second. The card also withholds Approve when a value changes or a proposal arrives while it is
  open, until the person says they have read it.
- **An approval is the person's save.** It takes the proof of their own device, and goes through the same validation,
  outbound guard and listing. It also runs the write, read and delete checks the form runs before it lets a person
  confirm. The settings then name the approver, and the event names who proposed it, with which token and when.
- **Who.** Proposing, approving and dismissing need `instance:write`, as saving does. A token with ask-first tools is
  still refused `backups` (ADR 0236): an ask would store the call's arguments, a mistaken plain key among them.
- **No longer than its proposer's access.** A proposal whose token was revoked, or whose person has a closed account or no
  longer holds `instance:write`, can't be approved; the card says why, and it can still be dismissed. A play run's own
  token is the exception: it is revoked whenever its run ends (ADR 0228), which takes nothing away, so there only the
  person is checked.
- **Not across a restore.** A restored database drops the proposal it carried, as it drops its source's id: it was made
  for the settings of another day, perhaps of another machine.
- **Told.** `instance.backup_proposal_changed` tells the instance Owners, and the person whose token it was, in their
  inbox. The phone says that a change waits; it is read and approved on the web.

Rejected: a proposal tool of its own, when the one that changes instance settings already takes these fields; and a
history of decided proposals, which the events hold.

Decided: 2026-12-27. User guide: `website/src/content/docs/docs/guide/backups.md`.
