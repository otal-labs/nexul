# A model the Owner points Nexul at is one kind of setting

Builds on ADR 0306, ADR 0328 and ADR 0329.

Search by meaning (ADR 0550) needs an address, a model and a key, and the call notes' speech service (NEXUL-230) needs
the same three with the same care. `internal/platform/modelservice` holds what they share, and `ModelServiceDialog` is
the one form.

Decision:

- **The address reaches the instance's own network.** Only the Owner sets it, so it dials by `netguard.SetByAdmin`
  (ADR 0329): this host and the private network yes, the cloud metadata service never.
- **Plain http stays inside.** An `http://` address is refused at the dial when it resolves to a public one, since the
  text and the key would cross the internet readable. That client uses no proxy, whatever the server's environment names:
  the dial would see the proxy's address and check that one. An `https://` address still goes through it.
- **No redirect is followed.** It would carry the text to an address nobody typed.
- **A key belongs to the address it was typed for.** Saving another address without a key drops the saved one, so a key is
  never sent to a new host. The key is sealed, or a secret reference, and never returned.
- **A failure is told in Nexul's words.** The status, what it means, and at most the service's error code when that is one
  plain word. Its message may quote the text it was sent, so it is neither shown, stored nor logged; nor is the address a
  name resolved to.
- **A save is a test that passed.** The feature sends one real request first, so an address that does not answer is never
  saved.

What the feature keeps for itself: its table, its routes, what it sends, and the sentence that says so.

Decided: 2026-12-23
