# A repository with no Dockerfile is built by Railpack, which plans and builds inside Docker

Builds on ADR 0035, ADR 0161, ADR 0421, ADR 0424 and ADR 0575.

A repository with neither a Dockerfile nor a compose file could not become a stack. Somebody wrote a Dockerfile first, a
different one each time.

Decision: such a repository is built by Railpack (MIT), one pinned version for each release of Nexul. A stack keeps only what a
person changed of its plan: language, build and start command, port, and which variables the build may read. The rest is found
again on each build.

- **Nothing of it runs on the machine itself.** Railpack downloads a second program to plan with, checked against nothing, into
  a fixed folder under `/tmp`, and runs it on the repository. A runner is often root, so whoever can write to `/tmp` or answer
  for that download would have had the machine. Both steps are Docker builds instead: planning is a build step that is given a
  copy of the commit and hands back a few files, and the build itself is BuildKit's.
- **What it may reach.** The commit's own files, copied out of the checkout: no `.git`, no `.env` a compose deploy left there, no
  other file of the machine and no Docker socket. It has the network a `docker build` has, which is the internet and whatever the
  machine's own network lets a container reach. What it hands back is a tar the runner reads in memory, plain files
  only: exported as files, a device or a pipe in it would be made on the machine by a root runner, which would then open it.
- **What it says is cut to fit.** The words come from a stranger's repository, and the server hangs up on a runner that sends a
  frame it finds too long, which ends every other deploy it has. The plan's texts have a limit, the log goes out in pieces, and a frame
  over 64 KiB is shortened before it is sent. Only an answer that is a list, such as a machine's containers, may be longer, up to
  the 1 MiB the server takes; past that the runner answers that it is too long.
- **How it is fetched and checked.** The runner that builds pulls Railpack's image by the checksum in the code, the first time it
  needs it, and Docker refuses other content. That image is both halves, the planner and the part BuildKit runs. A machine that
  never builds this way gets nothing.
- **What the checksum does not cover.** The base images are named by tag inside the plan, and the planner's own download is
  checked by its connection alone. The same commit built next month can get newer base images, and a language version the
  repository does not pin.
- **A secret is a mount, and only by name.** The build gets no variable of the stack unless the stack names it, or a
  `railpack.json` in the repository does, as `ARG` does in a Dockerfile. A named one reaches the build's commands, the install of
  packages included, as a BuildKit secret: it is in no layer, argument, file or attestation, and a line of the log that shows its
  value shows `***`. BuildKit is told that a value changed by a mark made with a key that never leaves the runner. A
  build that writes the value into its own output, as a browser bundle does, still ships it. So does one that prints it encoded.
- **A Dockerfile always wins.** Each commit decides for itself, so one that gains a Dockerfile is built with it, and a rollback to
  one from before is built by Railpack again. The deploy records which, and the stack's page says so on the first that switched.
- **A compose file ends the deploy, in words.** It wins too, but it cannot take over by itself: its containers have other names
  and volumes, so hostnames would point at nothing. The deploy fails before anything that runs is touched. A compose file in a
  folder is left alone, since many repositories keep one for development.
- **It never guesses.** A repository Railpack does not know, and one with no start command, fail with what it looked for.
- **The plan is made by the machine that will run it.** `repository_scan` and the wizard ask that machine's runner, so what is
  shown is what the build does. It clones the repository there, which takes Deploy to on the machine.
- **Docker 23 with buildx, or a refusal.** Railpack merges layers, which only a Docker with the containerd image store can do:
  the default for a fresh install since version 29, and not for one that was upgraded. The plan is given an input that copies
  nothing, which makes Railpack copy instead, for the same files. Tried on 23, 24, 27 and 29 with the older store. Ubuntu's own
  Docker comes without buildx, so that refusal names the package.
- **No internet, no build.** The image is fetched once, but planning and building download each time. The deploy fails and says
  so, and what runs stays up.
- **The caches a build writes to are the stack's own,** so that one project cannot hand another a changed package. Any build on the
  machine can use a cache whose name it knows, so the name is the stack's id hashed with a key only the runner has.
- **Its image gets the stack's label in a second, empty build.** BuildKit's side of Railpack ignores labels, and without one another
  instance on the same Docker could remove the image as its own old one (ADR 0575).
- **An older runner is refused by its version,** on either machine of a build on another one.

Rejected: Railpack's binary on the machine, for the first point; a BuildKit container of our own, which merges layers anywhere but
runs with every right on the machine and stays there; Nixpacks, which its makers replaced with Railpack; and writing Dockerfiles
ourselves, a language at a time.

Known limits: the image runs as root and has no healthcheck, so a deploy restarts it in place. The stacks file (ADR 0450) has no
key for these settings, and an apply leaves them as they are. PHP picks its extensions from the values of some variables, which
planning does not get.

The text for agents was paid for in part by shortening the repository tools' and the stack tools' own; the other 479
characters raise the budget of `tools/list`.

Decided 2026-12-23.
