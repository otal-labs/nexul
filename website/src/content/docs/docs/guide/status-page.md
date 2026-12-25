---
title: Status page
description: A public page that tells your users whether your services are up, built from your stacks' checks, crashes and error rate.
sidebar:
  order: 10
---

A project can have a **status page**: a public page on your instance that anyone with its address can read without an account. It lists the services you choose under names you give them, whether each is up, and its recent incidents. Nexul keeps it current from what it already watches: your stacks' [checks](/docs/guide/stack-health/#checks), crashes and error rate.

Nothing is public until an Owner sets the page up and switches it on.

## What strangers see

- The page's title and a line saying whether everything is operational.
- Each service you listed, under the name you typed, as **Operational**, **Degraded** or **Down**.
- Ongoing incidents, and incidents of the last 30 days, each with when it started, how long it lasted and a one-line summary.

That is all. The page never shows a stack's own name, a hostname, a service, an error message, a status code, a deploy, a ticket or a person.

A service is **Down** while one of its switched-on checks is failing, and **Degraded** while one of its containers is crashing or [runs unhealthy](/docs/guide/stack-health/#unhealthy-containers), or its error rate is over its rule. Trouble that overlaps on one service is one incident. Acknowledging an episode in Nexul doesn't change the page. If no service is listed, the page says so instead of claiming everything works.

## Who can change it

Setting up the page and writing summaries take the **Publish the project's status page** permission (`stacks:publish`). Only an Owner holds it until you give it to a role on **Access → Roles and people**. A rule on a service that denies it keeps that service off the page. Only a person signed in as themselves changes the page: API tokens, agents, automations and viewing as someone can't.

Anyone who can read the project's services (`stacks:read`) sees the page's settings and its address, since the page is meant to be linked.

## Set it up

1. If your instance sits behind a reverse proxy or a tunnel, set `NEXUL_TRUSTED_PROXIES` to its address first, so each reader gets their own rate limit (see [Public docs](/docs/guide/public-docs/)).
2. Open **Project settings → Status page**.
3. Give the page a title, such as your product's name.
4. Tick each service to list and type the name your users know it by.
5. Turn **Public** on and save.

The card then shows the page's address, `https://nexul.example.com/pub/status/<address>`. Link to it from your own site.

## On the phone

In the phone app, the gear beside the project's name on the **Board** opens **Project settings**. Its **Status page** section shows whether the page is public, its address with **Open** and **Copy**, the title and listed services, and each incident with its times and summary. It follows changes as they are made. Changing the page stays in the web app.

## Write an incident's summary

Each incident starts with a summary that only says its state: **Outage** or **Degraded performance**. Under **Incidents**, type a line of your own, such as "Logins fail for some users; a fix is rolling out", and save. It shows on the page at once. Rewrite it as you learn more; clear it to put the default back.

## Switch it off

Turn **Public** off and save. The address stops working on the next request. Turning it on again gives the page a new address, so an old link never comes back. Archiving the workspace takes the page down too, until it is restored.

Removing a check that is failing ends its incident at that moment; the incident and its summary stay in the page's history. Deleting a listed service takes it off the page at once.

## Limits

- At most 20 listed services, 80 characters of title, 60 of a display name and 200 of a summary.
- What the page shows is refreshed at most every 30 seconds, and at once after you change it.
- Each reader may load public pages (status pages and public docs together) about 5 times a second, and status pages and public docs share one limit on how many strangers' requests run at once.
- A check's past outages are kept for the page's history with no time limit for now.
