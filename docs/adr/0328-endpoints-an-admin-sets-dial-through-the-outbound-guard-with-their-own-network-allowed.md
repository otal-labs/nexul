# Endpoints an admin sets dial through the outbound guard, with their own network allowed

Builds on ADR 0306.

ADR 0306 put every outbound post a person aims behind `netguard.OutboundDialer`, with a private network reachable only
while the Owner allows it. Three more clients reach a URL a person types: the audit stream (`ee/auditlog`), and single
sign-on's OIDC discovery and SAML metadata (`ee/sso`). They used Go's default transport: proxy variables applied, SSO
followed redirects, and no address was checked after DNS, so whoever holds instance:write could make the server send
audit rows to, or read an answer from, the cloud metadata service.

Decision:

- **The same dial, a fixed rule.** Both dial through `netguard.Client(timeout, netguard.SetByAdmin)`: the check runs at
  the address each connection is made to, a redirect's included. A proxy the server's environment names (`HTTPS_PROXY`)
  is kept: whoever runs the server chose it, and dropping it would cut sign-in on upgrade for an instance that reaches
  its provider only through one. Through a proxy, the check sees the proxy's address, and the proxy decides the rest. `SetByAdmin` refuses link-local
  (where the metadata service answers; its other addresses are refused by name, ADR 0306) and anything not routable, and
  allows public addresses, a private network and this host.
- **Why not the Owner's switch.** An identity provider or a log collector on the instance's own network is the usual
  self-hosted setup, and the switch is off on any instance that had no integration webhook (migration 0269). Reading it
  here would stop sign-in and the audit stream on upgrade with nothing to say why. Only an instance:write holder sets
  these URLs, where 0306's switch guards URLs any integration installer types.
- **Mail too.** The SMTP server's host is set by whoever may change the email connector, so its dial takes `SetByAdmin`
  as well: a relay on the instance's own network keeps working. A host typed as `0.0.0.0`, which some systems take for
  this host, is refused as unspecified. `internal/platform/boundaries` lists every raw dialer made outside netguard
  beside the HTTP clients, each with the one host it reaches.
- **The backup bucket too.** Its endpoint is set by whoever may change the instance's settings, and storage on the same
  host or the same network is a usual setup, so the S3 client is given a transport that dials with `SetByAdmin`.
- **A refusal is final and names the rule, not the address.** A refused audit delivery is dead at once, and a
  call to the bucket ends without the S3 client's ten tries; SSO's check and the bucket's say which rule refused.
- **What stays outside.** The log store and the OTLP endpoint play traces go to come from the server's environment
  (`NEXUL_LOGS_URL`, `NEXUL_OTLP_ENDPOINT`), set by whoever runs the server and never in the app, so they keep the
  default client. A computer's T3 Code is reached only through its runner (ADR 0146), whose client dials nothing else.

Consequences: an admin can still point these at a host on the instance's network, as they could before; moving them
under the Owner's switch needs an upgrade path like migration 0269's and is a separate decision.

Decided: 2026-12-16
