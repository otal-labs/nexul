# Outbound posts reach a private network only while the Owner allows it

Builds on ADR 0043 and ADR 0227. Settles NEXUL-232.

Two features post to a URL a person typed: an integration's webhook relay (ADR 0043) and notification destinations
(ADR 0227). Destinations were built to dial public addresses only, checked at the connect. The relay used Go's default
client, so it followed redirects, honoured proxy variables and dialed any address: whoever could add an integration could
make the server post into its own network or to the cloud metadata service. Instances already use the relay with
receivers on their own network or the same host, so refusing those outright on upgrade would break them silently.

Decision:

- **One rule for every outbound post a person aims.** `netguard.Outbound` decides each address: a public address
  always; link-local, where the cloud metadata service answers, never; this host (loopback), RFC 1918, unique local
  IPv6 and carrier-grade NAT space only while the Owner allows private-network targets; anything else (unspecified,
  multicast, documentation and reserved space, IPv6 forms that embed an IPv4 address) never. The verdict is about the
  address, not how it is written: a zone is dropped first, and an IPv6 address is public only inside 2000::/3. One in
  64:ff9b::/96 is judged as the IPv4 address in it: a host with IPv6 alone reaches every IPv4-only server through NAT64
  there.
- **Metadata addresses outside link-local are refused by name.** AWS, Google Cloud, Scaleway, Oracle
  Cloud and Akamai also answer on a unique local IPv6 address, Alibaba Cloud inside carrier-grade NAT space and Azure on
  a public address, so `netguard` lists them; no setting opens them. A cloud missing from the list is a line to add.
- **The address checked is the address connected to.** `netguard.OutboundDialer` checks in the dial's `Control`, after
  DNS and on every hop, so a name that answers a check with a public address and the dial with a private one is still
  refused. Neither client follows a redirect or uses a proxy, whose address would be the only one checked.
- **One switch, the Owner's, from a browser session.** `PUT /api/instance/private-network-targets` takes the instance
  Owner and `identity.OwnDevice` (ADR 0309); no token or agent changes it. A dial reads it each time, so a change applies
  to the next delivery, and a failed read allows nothing. The setting's card shows a warning while it is on.
- **Off on a fresh install; on where a relay already posts.** Migration 0269 turns it on only for an instance that has a
  live integration with a webhook URL, so nothing that works today stops on upgrade. It records that the upgrade set
  it: until the Owner sets the switch themselves, only the relay may dial a private address, and destinations stay
  public-only as they were, so nothing reaches further than before the upgrade. The upgrade guide and the card say so.
- **Every delivery dials afresh.** Both clients keep no connection between deliveries, so a switch turned off applies
  to the next one instead of riding a connection the old setting opened.
- **A refusal is final and named.** A refused delivery is dead at once, never retried, and keeps the rule that refused
  it in `last_error` on the integration's deliveries; a refused destination send fails at once with the rule. Neither
  records the resolved address, which only the server's own network should know.

Consequences: an Owner whose receiver is on their own network turns the switch on and accepts that anyone who may add
an integration or a destination can then make the server post there. Link-local stays closed whatever they choose.
