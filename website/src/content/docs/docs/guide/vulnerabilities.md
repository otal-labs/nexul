---
title: Vulnerabilities
description: See the known vulnerabilities in the images a stack runs, what fixes them, and set aside the ones you can live with.
sidebar:
  order: 6
---

Nexul can look the images your [stacks](/docs/guide/stacks-and-deploys/) run up in the public list of known vulnerabilities, once a day and after each deploy. What it finds never stops a deploy.

## Turn it on

It is off until someone who manages the instance turns it on in **Settings → Instance → Image scans**. Each machine that runs a stack then does its own scans, with the open-source scanner [Grype](https://github.com/anchore/grype) in a container:

- **Disk:** 4 GB for the list of known vulnerabilities, and 10 GB free to refresh it. A scan also unpacks a copy of the image, which can take several times the size Docker shows. It starts with at least twice that size and 2 GB free, and is ended as soon as less than 2 GB is left; the copy goes with it. Images over 10 GB are not scanned.
- **Download:** the scanner once, from Docker Hub, and about 250 MB of list at most once a day, from Anchore, who make it.
- **Memory:** a scan may use 1 GB and one core, and does not start with less than 1 GB of memory free.

One image is scanned at a time on a machine. A deploy comes first: it ends a scan, which is tried again ten minutes later. No image leaves its machine, and the scanner has no network, no access to Docker and none of the stack's variables. The machine needs Docker 25 or newer, and its [runner](/docs/guide/runners/) updates itself before the first scan. Machines with ARM processors work the same. Docker Desktop is not supported, because its free disk can't be read.

Turning scans off removes the scanner and its list from every machine that is connected.

## Read what was found

The stack's **Vulnerabilities** tab lists each package with a known vulnerability: how bad it is, the version you have, the version that fixes it, and which image it is in. What can be fixed comes first. Above the list you see when the stack was scanned and how old the list was. Whoever can read the stack can read it.

To find what is affected by one vulnerability, type its id, such as `CVE-2026-0001`, in the search box: every stack you can read that has it is listed.

**Scan now** scans without waiting for the next day. It takes `stacks:write`. While the machine is still scanning another stack, the tab says **Waiting to scan**, and the scan starts by itself after that. The first scan on a machine takes a few minutes, since it downloads the list.

When a scan fails, the tab says why and keeps what the last good one found. A machine without internet goes on using the list it has and says so; one that never had a list says it couldn't be downloaded. An image that couldn't be scanned is named, and keeps what was found in it before. A scan stops after 30 minutes; the images it didn't get to are named, and the next scan starts with them.

[Branch copies](/docs/guide/branch-deploys/) are not scanned; their stack is. A stack you moved to another machine is scanned again once it has deployed there.

## Fix them

**Fix** starts the [Fix vulnerabilities](/docs/guide/built-in-plays/) play. It raises the base image or the package in the stack's repository, on a branch, runs the project's checks, and opens a pull request for you to review. It never merges or deploys. Once you deploy the new version, the next scan shows a shorter list.

## Accept one you can live with

Choose **Accept…** in a row's menu and say why, such as "only reachable from our own network". It leaves the list and stays accepted through later scans and deploys. **Show accepted** lists them with who accepted each and why, and **Take back** returns one to the list.

Accepting takes `stacks:write` and your own browser: an agent can't do it for you.

## Who hears about it

Everyone who [watches the stack](/docs/guide/outages/#watching-a-stack) gets one notice when a scan finds a critical vulnerability that has a fix, and never a second one for the same vulnerability. Several found together share one notice. The rest wait on the tab.

Agents read `vulnerabilities` on `stack_get` (`findings_offset` pages it), start a scan with `scan` on `stack_update`, and switch scans with `image_scans` on `instance_update`. With a token that has [ask-first tools](/docs/guide/mcp-server/), that switch waits for your approval. Each scan that ends publishes `stack.scan_completed`, which an [automation](/docs/guide/automations/) can act on.
