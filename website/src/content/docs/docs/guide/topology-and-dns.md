---
title: Topology and DNS
description: See how your services connect, and give them hostnames through a Cloudflare tunnel or a reverse proxy.
sidebar:
  order: 7
---

## The topology canvas

Open **Topology** in the sidebar to see your workspace's services. It shows the services of the stacks you can read: one in a project you're not in, or whose **Read** a rule denies you, isn't drawn. The canvas reads left to right in columns: the hostnames, the gateways that route traffic in, your containers inside their Docker networks (a network whose containers all run on one machine names it once at the top of its box), then anything you drew yourself. Each container shows what the runner last saw: healthy, running, stopped or failed. A failed or stopped container colours its whole path back to the hostname that reaches it, and the bar at the top counts them; click a count to bring the next one into view. Hover any card to light up the routes it is on and dim the rest. Click a service to open its stack.

The canvas follows what is deployed, so you can't edit services, networks or routes on it. You can add your own nodes with **External**, such as an outside API a service calls, move cards around, and draw edges to note a relation: dashed with an arrow for "depends on", dotted for "connects to", solid for "mounts". Drawing an edge wires nothing. Each workspace keeps its own arrangement and drawings; **Arrange in lanes** puts every card back in its column. The canvas opens at a zoom you can read and shows as many whole columns as fit; when more sit to the right, the edge fades and **More** moves over, and **Back** returns.

## Gateways

A gateway is a Cloudflare tunnel or a reverse proxy that Nexul deploys to give one Docker network a way in from the internet. On the canvas it is a hub: hostnames wire in on the left, one row per route shows where traffic lands (`service:port`, plus the container's address once known), and wires go out to the services on the right.

You rarely create one yourself: exposing a container or running **Set up DNS** creates the gateway it needs. To see or delete gateways, open **Settings → DNS**; each lists the hostnames it routes. A gateway belongs to the instance rather than a project, and shows on the topology of every workspace it routes a hostname into. Creating one, or running **Set up DNS**, takes DNS write and **Deploy to** on the machine it deploys to; a gateway's stack is found only by someone who sees that machine and can read DNS.

## Tunnels

**Settings → DNS** also lists the Cloudflare tunnels Nexul manages, each with the hostname routed into it. To delete one, click its bin icon. The confirm names what goes: the tunnel at Cloudflare, and its hostname route with the DNS record pointing at the tunnel.

A tunnel can't be deleted while anything uses it. The delete is refused, and the message names what is in the way: a gateway running through the tunnel, a hostname exposed on it, the instance's own address when the tunnel serves it, or the cloudflared stack that runs it. For example `tunnel "edge" is still used by app.example.com, gateway on network web, cloudflared stack cloudflared-edge`. Remove the gateways, exposures and stack first (a stack from its own page), and move the instance to another address if the tunnel carries it, then delete the tunnel. Giving the tunnel another hostname leaves the DNS record of the address you open Nexul at, so you can still get in to set the new one; delete the old record afterwards. Deleting a tunnel also disconnects any connector still attached to it, so a cloudflared container that was still running doesn't block the delete. Other DNS records you pointed at the tunnel by hand stay where they are, the one for its own hostname too when it was there before you routed that hostname: Nexul uses it but doesn't own it. If you had pointed that record elsewhere and Nexul brought it back to the tunnel, it goes back to what you had. The confirm says which of the two happens. The same goes when the tunnel gets another hostname, and the message after the change names the record that stayed. Deleting needs the Delete DNS permission, and the bin icon is hidden without it. The `dns_tunnel_delete` tool gives the same refusal.

## Exposures

An exposure routes one hostname to one container.

1. Open the stack and go to **Settings → Exposures**.
2. Click **Expose**, pick the **Container**, type the **Hostname** and **Container port**, and pick the **Zone**.
3. Click **Expose**.

Nexul picks or deploys the gateway, adds the DNS record, and the hostname shows on the canvas. **Unexpose** removes it: the route, and the DNS record if Nexul made it. What somebody has changed at Cloudflare since is theirs: a hostname the tunnel sends to something else now keeps its route and its record, a changed record stays too, and the message says what was left. A deploy that gives the container a new name leaves such a route alone as well, and says so in its log. A record that was there before, by hand or with a tunnel you imported, stays, and the hostname's row, the confirm that deletes the stack and the `exposure_list` tool (`record_adopted`) say so. Exposing the hostname again through another gateway points that record there while it leads nowhere, which is when it still names a tunnel here that is set up at Cloudflare, has no rule for the hostname and answers anything else with a plain status, and it goes back to what it was once you unexpose. If it leads anywhere else, somebody's site may be behind it: the exposure is refused, naming the record, until you delete it yourself. After the upgrade that brought this, hostnames from before count as Nexul's own unless they were imported or a change on trial noted the record. Exposing needs the Cloudflare connector. The address of this instance is refused: led to a container, it would no longer open Nexul.

A hostname given to a compose stack before its first deploy goes to the service that deploy starts, when it is the only one. When there are several, Nexul can't tell which one you meant: the hostname's row says that nothing serves it, so unexpose it and pick a service.

On a reverse proxy gateway, Nexul also writes the route into the running Traefik, so the hostname answers within seconds and neither the gateway nor your stack is redeployed. Routes follow the exposures: one added or removed, or a container that comes back under a new name, rewrites them, and a redeployed gateway gets them back as soon as it is healthy. A machine whose runner was offline gets them as soon as the runner reconnects.

## Changes on trial

A wrong gateway or exposure can cut everyone off from Nexul, and the way back in is the change itself. **Changes on trial** puts new gateways and exposures on probation. It is off until an Owner turns it on in **Settings → DNS**, from their own browser. The same card sets how long people have to keep a change, from 30 seconds to 15 minutes (1 minute by default). Give agents' changes longer if nobody watches the instance all day.

While it is on, every gateway and exposure created in the web app, through the API, or by an agent with `gateway_create` or `exposure_create` starts on trial. Every page shows a banner with its name and a countdown. Click **Keep change** to keep it. If nobody does in time, Nexul removes what the change created: the exposure, its tunnel route, its DNS record and a gateway it deployed. What was there before stays: a DNS record or a stack the change reused, and a tunnel route the hostname already had, which is put back as it was. A gateway that another hostname now routes through stays too. The audit log records each removal from the system, with who made the change and what was removed or kept.

Deleting an exposure or a gateway while it is on trial undoes the change at once, the same way the countdown would: what was there before is put back. While a gateway is on trial, no other exposure can be created on it; keep it first. If the provider keeps refusing the removal, Nexul retries for an hour, then stops and records in the audit log what it removed, what is still there and why. The banner keeps the change, marked as failed, with what is still in place. **Retry revert** (DNS delete) tries the removal once more; **Keep what's left** (DNS write, from your own browser or the phone app, as for **Keep change**) keeps it, and its gateway takes new exposures again. Until you pick one, the gateway takes no new exposures. If you delete what is left yourself, the change leaves the banner.

The server keeps the countdown, not the page, so a change is removed even if your browser lost the connection. A restart does not pause it: if Nexul is down or being upgraded past a deadline, it removes the change as soon as it starts again, so keep a change before you upgrade.

Keeping a change takes DNS write and your own signed-in browser or the Nexul phone app. An agent or a personal access token can't keep a change, because only a working session of your own shows the change left Nexul reachable. Ask a person to click **Keep change** when an agent creates one. While trials are on, only a person in the web app sets the instance's own domain; an agent or a token can't. Setting it on a gateway that is still on trial keeps that gateway.

The phone app shows the same banner above the bar at the bottom, on every screen that has the bar, to anyone with DNS read: the countdown, **Keep change**, and for a failed removal **Retry revert** and **Keep what's left**. It follows changes as they happen, so a change kept or removed elsewhere leaves it at once.

Turning trials off keeps every change still on trial, as if you had clicked **Keep change** on each, and the audit log says so.

Nexul's own tests cover the removal, but it hasn't been run against a live Cloudflare zone or a running gateway yet. Try it once on a hostname you can spare before you rely on it.

## Setting up DNS

The instance gets its domain in the [setup wizard](/docs/guide/setup-wizard/). To change how it is reached later, open **Settings → DNS** and click **Set up DNS**. Connect Cloudflare under **Settings → Connectors** first.

1. **How should traffic reach this instance?** Pick one; **Reverse proxy** is picked when the step opens:
   - **Bare public address**: an A or AAAA record pointing straight at the server.
   - **Cloudflare tunnel**: no open ports. cloudflared runs on a machine of yours and Cloudflare issues the certificate.
   - **Reverse proxy**: Traefik on ports 80 and 443 of a machine, with Let's Encrypt certificates. Both ports must be open to the internet.
2. **Deploy the tunnel** (tunnel only): name it and pick the machine and Docker network. The picker lists only machines you may deploy to. If your token reaches several Cloudflare accounts, pick the one that owns the domain; a tunnel only serves its own account's zones.
3. **Point your hostname**: pick the zone and subdomain (or, for a bare address, the record type and target). For a tunnel, leave the local service empty to send the hostname to this instance. Three checks then confirm the route, the proxied DNS record, and that the hostname answers over HTTPS. A new record can take a minute.
4. **Go live** confirms the instance answers at its new address. If the record is wrong, **Delete this record** removes the A, AAAA or CNAME record that step created, after a confirm that names it and what it pointed at. Deleting can't be undone, and the step goes back to **Point your hostname** so you can create it again. It needs the Delete DNS permission, and the button is hidden without it. A tunnel's hostname record is removed with the tunnel instead (see [Tunnels](#tunnels)).

The steps sit in a list on the left (**Path**, **Tunnel**, **Hostname**, **Go live**), one on screen at a time. A step opens once the one before it is done; opening a finished one shows what it set up, and only the path's **Change** starts over, since the tunnel and the hostname hang off it.

Nexul deploys the tunnel or proxy itself, like any other stack. There is nothing to install by hand.

### Cloudflare API token permissions

Create the token in the Cloudflare dashboard with:

| Permission | What Nexul uses it for |
| --- | --- |
| Zone → Zone: Read | Listing your zones and the account each belongs to |
| Zone → DNS: Edit | Creating the records that point hostnames at Nexul |
| Account → Cloudflare Tunnel: Edit | Creating tunnels |
| Zone → Analytics: Read | Optional. Counting the requests a tunnel hostname serves, for the stack page's [Requests](/docs/guide/stack-health/#requests) card |

When you connect the token, Nexul checks each permission and names any that are missing. It also lists the domains the token can edit; make sure yours is among them. Analytics: Read is advisory: a token without it connects and works, and only the request counts of tunnel hostnames are missing. The dialog may also list two Account → Access permissions. They only served computers paired through a tunnel in the past, so you can leave them off.
