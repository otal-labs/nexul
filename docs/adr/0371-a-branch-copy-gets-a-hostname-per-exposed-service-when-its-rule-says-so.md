# A branch copy gets a hostname per exposed service when its rule says so

A branch deploy rule (ADR 0036) has one hostname template and one port. A copy of a compose stack starts every service,
but was created without knowing them: its hostname sat on a placeholder container that never runs once there are two
services, and the next push to the branch failed on it. An app with an API of its own hostname had no address for it.

Decision: a copy is created with its base's services, and the rule's hostname goes to the service its port belongs to,
read from the base's own hostnames, else from the ports the services list. With `expose_all` on a rule, each other
service and port the base has a hostname for gets one on the copy, named after the copy's first label and the service:
`x.example.com` and `x-api.example.com`.

- **Off by default.** It puts more of a branch on the internet than its rule did when it was saved.
- **One hostname per service, not paths under one.** The base already routes by hostname, and an app built for `/` breaks
  under `/api`.
- **The name stays one label deep**, so the certificate and DNS that cover `x.example.com` cover its siblings. A branch
  named `x-api` can want the same name; the first keeps it and the other's push is refused by name.
- **A copy's address is offered to a tester only while the copy holds it.** The rule names a hostname, but the main stack or
  another copy may have it, and a tester, an agent above all, must never be sent there. The ticket then has no address and
  says why.
- **Two services that come down to one hostname** leave it to the first, on every push, and the push names the clash.
- **A port nobody claims is refused once**, not retried, since a retry would deploy the copy again each time, unless a
  person has already given the copy the hostname.
- **A person's own hostname on a copy is left alone**, and a copy made earlier has its dead hostname mended by its next
  push.

A pull request from a fork gets no copy, since only pushes to the stack's own repository are read. Approving one is a
later feature.

Rejected: a port and a template per service on the rule, which says again what the stack's hostnames already say.
