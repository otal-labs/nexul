# Only the people who run an instance may point it at its own network

Builds on ADR 0306 and ADR 0328. Settles NEXUL-232.

A self-hosted Nexul often sits beside the services it talks to: a LiveKit server, a GitHub Enterprise, an identity
provider or a log collector on the same LAN or the same machine. Refusing every private address would break that usual
setup; allowing every one would let anyone who can type a URL make the server reach into the network it runs in. The
line is drawn by who typed the address, not by which feature dials it.

Decision:

- **Owner-set addresses may reach the instance's own network.** An address typed into the instance's or a workspace's
  settings by the instance Owner, or by an admin the Owner gave that settings area, dials through
  `netguard.Client(timeout, netguard.SetByAdmin)`: a public address, a private network (RFC 1918, unique local IPv6,
  carrier-grade NAT) and this host are all allowed. That covers a connector's server URL (LiveKit's, a GitHub
  Enterprise base URL), setup's instance URL, single sign-on and the audit stream (ADR 0328). These people already
  choose what the box runs and what it connects to; a refusal would only send them to a workaround.
- **Link-local and unroutable space stay refused even for them.** The cloud metadata service answers on link-local
  (its other addresses are refused by name, ADR 0306), and no service a team runs for Nexul lives there or in documentation, multicast or reserved space. Closing those
  costs no real setup and keeps a mistyped or pasted URL from reading the host's cloud credentials.
- **Everything anyone else supplies stays where it is.** A URL a member, an integration installer, a webhook, an
  automation or a remote server supplies (a redirect it answers with included) gets no such allowance: it dials under
  netguard's public-only rule, or, for the outbound posts of ADR 0306, under the Owner's private-network switch.
- **Outbound webhooks keep refusing private addresses.** The integration relay and notification destinations are
  aimed by whoever may add an integration or a destination, not only by the people who run the instance, so they stay
  under ADR 0306: refused unless the Owner has turned the switch on, link-local refused always. That is the answer to
  NEXUL-232's first question; its second, one guard for every outbound webhook, was ADR 0306 and 0328.

Consequences: a new outbound client picks its rule by who sets its URL, and the outbound client guard
(`internal/platform/boundaries/outbound_test.go`) fails one built outside netguard until it says why it may be. Giving a
person write on a connector or the instance settings now also means trusting them with the instance's own network.

Decided: 2026-12-17
