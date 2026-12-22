# A branch preview can ask for a Nexul sign-in, at its gateway

Builds on ADR 0036, ADR 0148, ADR 0157 and ADR 0420.

A branch copy shows unfinished work, sometimes with customer data, on a public hostname. Teams left it open or ran an auth proxy
in front of each one.

Decision: a branch rule that makes copies can ask for a sign-in. The copy's proxy gateway then asks the instance about every
request (Traefik's forward-auth), and lets through only the browser of a signed-in person who may read the stack.

- **Nexul's own session never gets near the app.** It lives in the web app's storage on Nexul's origin. The preview gets a
  sign-in of its own: Nexul's page asks the server for a pass, which only a person on their own device gets, for one hostname of a
  stack they may read; the browser takes it to that hostname, once, within a minute, for a cookie that hostname alone holds
  (`__Host-`, HTTP only). The instance's answer replaces the request's `Cookie` header, so the app does not see that one either.
- **The pass is for the browser that asked.** The page that turns a visitor away gives their browser a nonce, and the way to Nexul
  and back carries its digest. A link someone passes on, in either direction, lets nobody in.
- **Asked again on every request.** The cookie counts while the Nexul session it came from runs, the account is active, the stack is
  still readable and twelve hours have not passed. Nothing is cached, so signing out or losing a role closes the preview to the
  next request; a connection already open is the gateway's, which nobody can tell to end it (see the limits). Every file of a
  page asks. Strangers share a budget by address, often the gateway's own, so whoever is let in, or brings a good pass, is not held
  to it, and a cookie the instance did not sign is turned away without a read.
- **The gateway says which copy, not a header.** The container and the hostname are in the address the gateway asks at. A proxy in
  front of the instance, often the same Traefik, drops the headers forward-auth would name them with. The path a visitor asked for is
  lost the same way, so the page itself adds it to its link, and `/.nexul/enter` on the preview is a route of its own.
- **Closed when in doubt.** With the instance down, or a runner that predates middlewares, Traefik answers itself; with no instance
  address there is no route. That address decides where every gateway asks, so changing it takes a person's own device, and then every
  gateway is told. A tunnel gateway cannot ask, so a rule on one is
  refused, so is a tunnel hostname added by hand, a tunnel's own hostname that names the copy's container, and the switch while a copy
  still has either. A hostname and the switch each look again after their write, so of the two at the same moment one gives way. Where the
  provider would not take a hostname back, every save of the stack says so and names it. A hostname whose container
  nobody knows asks too, unless an open stack on that machine explains its name, and so does one that names a closed copy's container
  through another stack's row. An import takes no such container, and adopts no tunnel that serves one. The gateway is told as the server, since who
  switches it need not be able to see the gateway's own stack, of every closed copy at each save, and also when the save fails or
  its author has gone: a copy closed in the database alone is open.
- **The copy holds the switch.** The rule sets it on each copy, those that run too, before it is saved when it closes them and after
  when it opens them. A push reads the rules again once it has made or refreshed a copy, and a save looks for copies made
  meanwhile, so neither misses the other.
- **Only the rule that decides a copy opens it, by being switched off itself.** Rules have no id, so that is the first rule that matches
  the copy's branch, before the save and after it, with the same pattern, which no other rule has. Removing it, renaming it, or
  putting another first leaves the copy closed, until it is deleted or a rule that decides it is switched on and off.
- **Who may read the stack may open it.** No new permission. Switching it on takes what changing the stack takes; switching it off takes
  a person's own device as well (ADR 0309) and asks first. A save that leaves the switch out keeps it, so a tab that is behind opens
  nothing. A rule without the switch is anyone's to add who may change the stack, a token included, so removing a rule and adding
  it back open leaves the closed copies closed and the next ones open.
- **Uptime checks prove who they are.** Their User-Agent is anyone's to send, so each carries a proof for its hostname and minute, which the
  instance takes off again. A sleeping copy is woken only past the sign-in: its waiting page answers its gateway alone.

Known limits: a webhook or script that calls a preview gets a 401, and so does a page that calls its own API on another of the copy's
hostnames, since a browser holds one sign-in per hostname and a preflight carries none. A WebSocket or a stream that is open outlives
a sign-out and the switch, until it closes: Traefik asks once per request and has no way to end one. A port the copy publishes on its
machine is not covered, nor a container someone who may deploy there runs to forward to it, nor a tunnel's own hostname that reaches it by an address or another alias, nor a router its compose file or image adds with Traefik labels: the gateway reads labels from every
container, and which copies are closed changes while it runs. Requests that were turned away still count as use, so a crawler
keeps an awake copy awake.

Rejected: Nexul's session as a cookie on a parent domain, which every app under it would be sent; the app's visitors in a header,
which an app would have to know to trust; and basic auth, one password for everyone.

Deferred: a login on a stack's own hostnames, links for guests, a token for scripts, and telling the app who the visitor is.

Decided 2026-12-22.
