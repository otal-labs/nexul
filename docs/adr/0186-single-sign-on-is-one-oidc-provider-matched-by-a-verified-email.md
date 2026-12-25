# Single sign-on is one OIDC provider, matched by a verified email

Single sign-on is an enterprise feature (ADR 0184): the instance Owner sets one OpenID Connect provider for the whole
instance, with its issuer URL, client id, client secret (a secret reference is allowed) and the name its button shows.
Without a key that unlocks `sso` the settings say so, the button is off, and the saved settings stay for a renewed key.
Provisioning people from the provider and several providers at once are out; SAML, left out here, came later beside OIDC
(ADR 0189).

- **The provider is checked, not trusted.** The issuer's discovery document gives the endpoints; the authorization code
  flow runs with PKCE and a nonce, both derived from the state under the server's secret so only the state cookie crosses the
  redirect. The ID token's signature, issuer, audience, expiry and nonce are checked by `github.com/coreos/go-oidc/v3`,
  the one dependency this adds: verifying a signed token against a key set is cryptography the codebase must not write
  itself (`practices/go.md`, section 15).
- **Who signs in.** The provider's subject, scoped by its issuer, is the sign-in identity (provider `oidc`). A first
  sign-in whose `email_verified` is true and whose email is the login of an existing Google or Discord sign-in
  identity, which are verified emails already, links to that account. Otherwise it makes an account, which joins the
  default workspace with the role the Owner chose, as an invitation's redemption would, with the same events. A
  provider that sends no verified email is refused. A GitHub-only account has no email on record, so it is never matched. The instance Owner joins the second account such a sign-in makes onto the person's own: the
  sign-in moves over, and the second account is disabled with what it made kept (in the web app alone, ADR 0309). ADR 0189's
  amendment adds an expected sign-in that a first sign-in matches before the email, and moves this join to its own
  permission, `sign_ins:move`.
- **SSO-only.** The switch hides every other method on the sign-in page and refuses them on the server too: the GitHub,
  Google and Discord callbacks, and passkeys other than an instance Owner's. It can be turned on only while an instance
  Owner holds a passkey, so a provider that breaks never locks the instance out. While the switch or the key
  can't be read, only that passkey gets in; a provider sealed with another server's key counts as off. While it is on, no change takes the
  last one that works on the instance's domain: not deleting it, closing its account or moving that sign-in, nor moving
  the instance to another domain; and each write that stores the switch as on asks for one again, in its transaction.
  The stored switch counts while a lapsed license has it off, since a renewed one puts it back, so turning it off, and
  nothing else, is saved without a license. Invitations keep the provider the person
  picks to create their account; their later sign-ins go through the provider, matched by email. Turning it on ends,
  in the same transaction, every session not started through single sign-on except the instance Owners'; a session
  records how it started, and a phone's inherits the mark from the session that issued its connect code. Personal
  access tokens stay, since deactivating the account is what ends them.
- **Removed at the provider.** A sign-in that returns a refresh token (`offline_access` is asked for only when the provider's discovery lists it) stores it sealed, and an hourly pass trades each one at the provider's token endpoint: a refused grant (`invalid_grant` only; a bare 401 can be a broken client) ends that person's single sign-on sessions in one transaction, while a provider that is down or rejects our client changes nothing and stops the pass, so an outage never signs anyone out. A provider that issues no refresh token is never re-checked.
- **Settings over MCP.** `instance_update` gains an `sso` object, refused since ADR 0309's amendment of 2026-12-22, and
  `instance_get` reads it back (ADR 0185). The tool
  moves from `ee/license` to `internal/mcp/composite`, which exists for a tool that composes two domains, so the license
  package does not import SSO. It reaches the provider, so it is no longer marked local. The advertised size budget
  rises by 1,000 characters for the new fields.

Why not a standing invitation for new accounts: an invitation is single-use and names its grants; a setting that names
one role is what an instance with an identity provider means by "everyone in the company".

Decided: 2026-11-11.
