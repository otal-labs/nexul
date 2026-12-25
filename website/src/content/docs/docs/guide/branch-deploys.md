---
title: Branch deploys and previews
description: Deploy on every push, give each branch its own copy with its own address, let idle copies sleep, and know when a copy goes away.
sidebar:
  order: 6
---

A branch deploy rule says which pushes deploy a [stack](/docs/guide/stacks-and-deploys/) and where. With one, a push to your default branch ships it, and every other branch can get a copy of its own to look at before it merges.

## Add a rule

Open the stack's **Settings → Branch deploys**, press **Add rule**, fill in **Branch pattern** and **Docker network**, and press **Save rule**. The pattern is an exact name like `main`, or a name ending in one wildcard like `feature/*`. What a rule does depends on it:

- **An exact name with no name suffix** redeploys the stack itself. The rule for your default branch works this way.
- **A wildcard** deploys a separate copy for each matching branch, a preview, and tears it down when the branch is deleted.
- **An exact name with a name suffix**, like `staging`, deploys one separate copy.

A push that comes while the stack or the copy is still deploying waits for that deploy to end. Of several, only the newest is then deployed, and one whose commit is taken back meanwhile, by a force-push to the commit that is deploying, is not. A push also waits when no runner that can read the stack's [secrets](/docs/guide/external-secrets/) is connected. A restart of the server does not lose it. When someone deploys the stack by hand in the meantime and that goes well, theirs stays. It is also forgotten once no rule deploys its branch to that stack any more, or its branch is deleted.

While a push waits, the stack's page says which commit and what it waits for, and so does `stack_get` for an agent, both for whoever may read the stack's deploys.

Optionally, set:

- **Hostname template**: `{branch}` becomes the branch as a hostname label. For a wildcard, only the part the wildcard matched counts, so `feature/dot.test` under `feature/*` with `{branch}.example.com` is served at `dot-test.example.com`. Dots, slashes and capitals become dashes and lower case, cut to 63 characters. A template needs a **Port**. On a stack the rule deploys in place, the hostname joins the ones you gave it, and one made from an earlier template stays until you unexpose it.
- **Overrides**: `KEY=value` lines that replace the stack's environment values for this branch only, such as a `DATABASE_URL` pointing at a test database. Remove one and the next deploy of that branch goes back to the stack's value. A rule that redeploys the stack itself has nothing to override, so the field shows only for a pattern that makes a copy.

Rules take `stacks:write` on the stack. Agents set them with `stack_update`, and read each copy's hostnames with `stack_get`.

**Live branch deployments** lists the copies running now, each with links to its hostnames. A copy has no rules of its own, its permissions are its stack's, and its page lists its variables by name only.

## What a copy starts

A copy starts every service of the compose file, on a network of its own named after the copy, such as `shop-feature-x_default`. Inside it the services reach each other by the same names as in the stack.

- **Its named volumes are its own**, so a database that is a service of the compose file starts empty in a branch's first copy.
- **They stay on the machine when the copy goes away.** When the branch comes back, or another branch whose name comes down to the same one, its copy opens with the data left there. Remove the volume on the machine to start empty.
- **A database outside it is shared** with the stack, one a variable such as `DATABASE_URL` points at, unless the rule overrides that variable.
- **A copy on the same network as the default branch, with no overrides, shares production's services**, its database included. Nexul never offers one as a place to test a ticket.

### Its hostname

The hostname from the template reaches one service, the one listening on the rule's **Port**. Nexul reads which one from the stack's own hostnames, else from the ports its services publish. When neither says, the copy still deploys but has no hostname: give that service a hostname on the stack, then push again.

**A hostname for every exposed service** is a switch on a saved rule, for an app that needs more than one address, such as a web page and an API. Each other service the stack has a hostname for then gets one on the copy: with `{branch}.example.com`, `feature/x` is served at `x.example.com` and its `api` at `x-api.example.com`. A second port of the same service is named by its number, such as `x-9090.example.com`. It is off by default, since it puts more of a copy on the internet, and takes effect on each copy's next push.

- When two services, or two copies, come down to one hostname, the one that came first keeps it.
- The app still has to know its addresses: a page that calls `api.example.com` calls the stack's API, not the copy's, unless an override says otherwise.

### Who can open it

A copy's hostname is open to anyone who has it. **Require a Nexul sign-in**, a switch on a saved rule that deploys copies to a hostname, lets only people through who can read the stack in Nexul. It is off by default, needs a proxy gateway, and covers the copies already running as well. A copy that has a hostname on a tunnel is refused by name: remove that hostname first, and the next push gives the copy its own one behind the proxy. If a tunnel still serves a closed copy, for instance because Cloudflare refused to drop a hostname, saving the stack names that hostname each time until it is gone.

Someone who is not signed in gets a page with a **Sign in** link instead of the app, and lands on the page they asked for once they have. The link works in the browser that opened the preview, so passing it on lets nobody in. The app never sees Nexul's session, nor the cookie of the preview's own sign-in, which works on that one hostname. It ends after 12 hours, when the person signs out of Nexul, when their account is disabled, or when they can no longer read the stack.

- While Nexul cannot be reached, the preview stays closed.
- The machine's runner tells the gateway. When it is not connected as you switch this on, the copies stay open until it is back.
- **An app that calls its own API on another hostname** gets a `401` there: a browser signs in to each hostname by itself, and the request it sends ahead of such a call never carries a sign-in. Serve the API under the page's own hostname, or leave the switch off.
- A webhook, a script or a payment provider that calls the preview gets a `401` too: it cannot sign in.
- **A connection that is already open stays open**: a WebSocket or a stream outlives a sign-out, and the switch itself, until it closes. Redeploy the copy to end it.
- It covers the hostnames Nexul routes. A port the copy publishes on its machine stays open to whoever can reach the machine, and so does a router the app adds itself with `traefik.enable` labels in its compose file or image. A tunnel's own hostname can't be pointed at a closed copy by its container's name, but Nexul does not recognise one that reaches it by an address, a published port or another alias.
- **Whoever may deploy on that machine can get past it**, by running a container there that forwards to the copy. The sign-in keeps strangers out, not people you let deploy.
- [Uptime checks](/docs/guide/stack-health/#checks) still reach the app, and only someone who is let in wakes a sleeping copy.

**Switching it off opens the copies this rule closed**, and only a person signed in to Nexul as themselves can. Anything else leaves a closed copy closed: removing the rule, renaming it, or putting another rule before it. To open such a copy, delete it and push its branch again under a rule that asks for no sign-in.

Agents switch it on with `require_login` on a rule in `stack_update`, and `stack_get` shows it on each copy. An agent or a token can't switch it off, nor open a copy that is closed. It can, like anyone who may change the stack, remove the rule and add another for the same branches that asks for no sign-in: the copies made from then on are open.

## Test a ticket on its copy

A ticket whose linked branch has a copy shows a **Preview** link under **Development** once a deploy of the copy is healthy and its hostname leads to it. When another deployment has the hostname, or it could not be made, the ticket says so and offers no address.

The ticket is tested on that copy, at the commit of its newest healthy deploy, and a test result records that deploy and commit. To compare how pages look, see [Visual checks](/docs/guide/visual-checks/).

A pull request from a fork gets no copy: only pushes to the stack's own repository are read.

## Let idle copies sleep

Copies nobody opens still use the server's memory. **Sleep when idle**, a switch on a saved rule that deploys copies to a hostname, stops a copy once its hostnames have had no request for the time you pick, 4 hours unless you change it. It is off by default. Containers are stopped, not removed, so the copy's data stays.

**The next request starts it.** Whoever opened it sees a page saying the preview is starting, which turns into the app by itself, usually within a minute. A form sent to a sleeping copy is not delivered, and the page says so. An API call gets a `503` with `Retry-After`, so a script or an agent that tests a copy should wait for the first answer that is not a `503`.

A sleeping copy says **Asleep** on its own page and under **Live branch deployments**. **Wake** on its page starts it by hand, for whoever may change the stack. A push to its branch deploys it and leaves it awake. To undo it, turn the switch off: no copy of the rule goes to sleep again, and one that is asleep wakes on its next request.

While a copy sleeps its [checks](/docs/guide/stack-health/#checks) record nothing, and its [jobs](/docs/guide/stack-jobs/) skip their times. Neither keeps it awake. Four things to know:

- Only a copy behind a proxy gateway sleeps, since a tunnel cannot send its visitors to the page that wakes it. A copy that publishes a port on the machine, or has no hostname, never sleeps either, and your instance needs its own [address](/docs/guide/setup-wizard/#2-give-nexul-a-domain). Its page says what keeps it awake.
- An open connection alone, such as a WebSocket, does not count as use until it closes.
- A copy that works without web traffic, such as one that only takes jobs from a queue, looks idle and is stopped. Leave the switch off for a rule whose copies do.
- Search engines and scanners wake a copy like anyone else.

A stack itself never sleeps. Agents set `sleep_after_minutes` on a rule with `stack_update`, from 15 minutes to a week and 0 for never, wake a copy with `wake`, and read `sleep` with `stack_get`.

## When a copy goes away

A wildcard rule's copy is removed, with its containers and hostnames, when its branch is deleted on GitHub, or when someone presses **Tear down** or deletes the stack it is a copy of. The next push to the branch makes it again. Finishing the ticket does not remove it, and its volumes stay on the machine.

Copies whose stack was deleted before deleting took them along can still run. The project's **Settings → Services** lists them under **Copies without a stack**, with **Tear down** for each. Nexul deletes none by itself. Agents find them with `stack_list` and `orphaned`, and remove one with `stack_delete`.

Removing a rule, or switching a rule's hostnames off, leaves the copies already running as they are.
