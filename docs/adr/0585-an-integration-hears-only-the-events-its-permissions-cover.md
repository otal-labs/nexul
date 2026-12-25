# An integration hears only the events its permissions cover

An install's scopes limited its token and said nothing about its webhook, which heard every kind of event whoever added
it could read (ADR 0043). Someone who gives a service "read tickets" expects it to hear about tickets.

Decision: an event is sent to an install only when its scopes hold the permission the event's topic takes, on top of
what its installer may read.

- **One table.** `internal/eventcatalog/permissions.go` names one permission per published topic: the one an
  integration's token reads the same thing with over the API, by the gateway's own table and the use-case behind the
  route. Machines and runners have no read scope and are listed with `machines:deploy`, so their events take that;
  sweeps and loop breakers are read with plays, and a project's mail address with `projects:write`. Where no route
  serves a token, it is the permission that shows the same to a person, or the nearest (a paired computer's events take
  `computer_activity:read`). A test fails for a topic that is not in the table, and until it is, no integration can
  subscribe to the topic, and one that did is not sent it.
- **Asked twice**, as the installer's reading is: when the event happens and as its delivery is sent, so a change of
  permissions counts for what was already waiting.
- **Never silent without a word.** Subscriptions are kept as they are. An install lists the topics it is subscribed to
  and not sent, each with the scope it lacks (`unheard`), and its row and events dialog show them. A new subscription it
  could not hear is refused with that scope.
- **The scopes of an install can change** (`PATCH /api/integrations/{id}`); before, that took a new install, with a new
  token and secret. The token acts as whoever added the install, so only they or the Owner may, on their own device.
  `integration.permissions_changed` tells open pages.

Existing installs are held to the rule from the upgrade on. No row is rewritten, and none is widened to keep what it
heard: granting `deploys:read` for its events would also let its token read deploys, which is a person's to decide.

Rejected: a second list of permissions for the webhook alone, which would let it hear what its token may not read; and
`events:read` as a pass for every event, which is what reading the catalog takes.

Notification destinations are not held to this. Automations were not either, until ADR 0599 held each made since then to its
scopes the same way.
