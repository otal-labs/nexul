---
title: Deploy and roll back
description: Ship a stack, cancel or retry a deploy, go back to the last good version, deploy without downtime, and build on another machine.
sidebar:
  order: 6
---

A deploy builds or pulls a [stack](/docs/guide/stacks-and-deploys/)'s images on a machine and starts its containers. A stack runs one deploy at a time. Deploying takes `deploys:write` on the stack and **Deploy to** on its machine.

## Deploying

**Deploy**, at the top right of the stack page, opens the one way to ship that fits the stack:

- **A stack with a repository**: type a branch, tag or commit in **Build & deploy ref** and click **Build & deploy**. The runner builds it on the stack's machine, or on [another one](#build-on-another-machine), and deploys the result.
- **A single container with no repository**: **Redeploy** pulls the same image again and restarts the container. An image that was built on the machine and that no registry has starts from the copy there; one from a registry that can't be pulled fails, so an old copy never starts by itself.
- **A stack made from a template**: it deploys at once, with its own compose file and the environment as it is now.
- **Any other compose stack with no repository**: attach a repository first. **Deploy** shows as unavailable and says why when you hover it.

A deploy also starts on every push to a branch that matches one of the stack's [branch deploy rules](/docs/guide/branch-deploys/).

### Roll back

**Rollback**, under the same button, goes back to the last version that came up healthy, which it names. While that version is the one running, it goes to the one before it, and pressing it again goes back one more.

- **A stack that builds from a Dockerfile** starts that version's image at once when the machine still has it ([what is kept](#old-images)) and no setting of the stack has changed since it was built. Otherwise it builds the version's commit again, on the machine it always builds on. That takes as long as a build does, though Docker reuses the steps that have not changed, and the repository must be reachable. Either way the container gets the stack's settings as they are now, and the deploy's log says which of the two it did, with the commit and the deploy it came from.
- **A compose stack that builds from a repository** always builds that version's commit again.
- **A single container with no repository** starts the image of its last healthy deploy again.

A deploy that failed while the old version was still up changes nothing here: the old version is still the one running, so Rollback goes to the one before it. Rollback can still name the running version after a deploy whose runner was lost halfway, or has not updated itself yet, since nobody then said which version is up.

If the stack has been pointed at another repository since, Rollback is refused and says so: the version before is a commit of the old one. A deploy from before Nexul kept its repository is tried in the one the stack has now; when the commit isn't there, the build fails and what runs is left alone.

Rollback shows only when there is something to go back to. A stack made from a template has none. To pick another version, **Build & deploy** its commit. The version is only the code: a database keeps the changes a newer version made to it.

A failed deploy starts no rollback by itself. A service that is [swapped](#deploys-without-downtime) keeps its old container when the new one fails; one that restarts in place is down until you deploy again or roll back.

### Old images

Each build from a Dockerfile leaves an image on the machine that runs the stack. Once a deploy of such a stack is up, Nexul removes the stack's older images there and keeps:

- the last three the stack deployed;
- the one Rollback would go back to, whatever its age;
- any that a container uses, a stopped one too, and any that you gave a name of your own or pushed to a registry.

The deploy's log has a line for each image it removed, and for one it could not remove and why. That never fails the deploy. Nexul removes nothing else: not a pulled image, not what a compose file's services were built into, not another stack's image or a deleted stack's, and not Docker's build cache. The disk space an image shares with the build cache comes back only when Docker clears that cache.

### Cancel

**Cancel deploy** stops a deploy while the old version is still up, and the deploy ends as failed, cancelled. Until then a deploy has no time limit, so one that hangs ends only when you cancel it.

Once the old version has gone down for the new one, a cancel comes too late: the deploy finishes and shows whether the new version came up. Cancel a second time to end it anyway, for example when Docker hangs. The deploy then ends as failed, and which version serves is unknown until the machine's next report. A Docker command that gives no answer for three hours at that point ends the same way.

## Retrying a failed deploy

A failed deploy's page has **Retry**. It starts a new deploy of the same commit, with the stack's settings as they are now. Change what made it fail, such as a missing environment variable, and click it.

A deploy that failed before the checkout finished has no commit yet, so **Retry** builds the ref it was asked for. The failed deploy stays in **Deploys**, and the new one is a separate entry.

**Diagnose**, beside it, has an agent read the log and write the cause on a ticket: see [Investigate a crash](/docs/guide/built-in-plays/#investigate-a-crash). A stack [auto play](/docs/guide/auto-plays/) can also wait for **Deploy fails**.

Agents deploy and retry with `stack_deploy`, with `retry` set to the failed deploy's id, and read each deploy's `ref` and `commit` with `deploy_list`.

## A container already has the stack's name

A deploy replaces only containers that are the stack's own: ones Nexul made for it, and ones you [imported](/docs/guide/runners/#importing-whats-already-running). When somebody else's container has the stack's name, or somebody's compose project does, the deploy fails before anything is touched, and its error names what is in the way. Then do one of these on the machine, and deploy again:

- Rename the container, `docker rename api api-old-site`, or remove it if nobody needs it, `docker rm -f api`.
- Take the compose project down with `docker compose -p shop down`, which keeps its volumes, or start it again under another project name.
- Or delete the stack and make it under another name. Deleting it leaves what isn't the stack's running.

A runner from before this replaces such a container as it always did, until it [updates itself](/docs/guide/runners/#updates).

## Deploys without downtime

A service a hostname routes to through a gateway is swapped, not restarted. The runner starts the new container next to the old one, waits for its healthcheck to pass, gives it the old container's name, and then stops the old one. The deploy's log names each step: `start new`, `wait healthy`, `swap` and `stop old`. During the rename itself, a few tens of milliseconds, a new connection can fail once.

If the new container turns unhealthy, stops, or is not healthy within five minutes, the runner removes it and the deploy fails with the healthcheck's last output, while the old container goes on serving.

**To get this**, give the service a hostname and a healthcheck, from the compose file's `healthcheck:` or the image's `HEALTHCHECK`. A service restarts in place instead when it:

- has no hostname, or no healthcheck;
- publishes a port on the host, since two copies cannot hold one port;
- is not running yet, sets `container_name`, or runs more than one container;
- would need a name another container on the machine has, `api-next` or `api-old` for a stack `api`. The deploy's log names that container. It may be left from a swap whose runner was stopped: check that it is not yours, then remove it with `docker rm -f`.

When the runner itself is stopped during a swap, two versions of a service can be left running. The runner removes the extra one some seven minutes after it is back, and that of a compose stack at once.

Under the services on **Overview**, one line names the ones a deploy swaps and the ones it restarts and why; the deploy's log has the final word. A service whose container already runs its current config and image is left alone.

A service restarted in place is checked once it starts: its deploy fails if the container keeps restarting, stops with an error, or its healthcheck does not pass within five minutes. A container without a healthcheck that exits with code 0 is a job that finished, and passes.

Do not route a hostname to a database or another service that keeps state in a volume: for a moment two copies run on it.

## Build on another machine

Building an image can need far more memory than running it. A stack with a repository can be built on one machine and run on another. It is off until you pick one.

**Turn it on:** under **Settings → Environment**, pick a **Build machine**. The next deploy builds there, the finished image comes over through Nexul, and the machine the stack runs on only starts it. No registry or open port between the two is needed. The stack's page says where it is built. **Turn it off** by picking the machine it runs on again.

**Who may:** whoever can change the stack and holds **Deploy to** on the build machine, and each deploy that builds there needs that too, since a build runs the repository's own commands. The build machine is sent the stack's variables and can put any image on the machine it builds for, so it needs the same trust as that machine.

- It works for a Dockerfile, for a build [without one](/docs/guide/creating-stacks/#without-a-dockerfile) and for a compose file, whose services with a build of their own all come over.
- Both machines need a connected runner and the same processor type. When one is missing, the build fails or the image does not arrive whole, the deploy ends with the reason and the version that was running stays up.
- The build machine builds for one other machine at a time, beside its own deploys. Cancelling the deploy stops the build there.
- A [branch copy](/docs/guide/branch-deploys/) is built where its stack is.
- A runner that hasn't updated itself yet keeps building where the stack runs.

Agents set `build_machine` with `stack_update`; an empty string turns it off.
