# A stack can be built on one machine and run on another, its image sent through the server

Builds on ADR 0031, ADR 0035, ADR 0146, ADR 0151 and ADR 0206.

A stack was built where it runs, so a small host needed a build's memory for the minutes of each deploy.

Decision: a stack with a repository can name a build machine. Its deploy goes to the machine it runs on as before, and only
the build step happens elsewhere: that runner checks the repository out, asks the server for the images of that commit, loads
them and goes on.

- **The deploy stays with the machine that runs it.** Queueing, one job at a time, cancelling, a lost connection and a restart
  already hang on the runner that has the job. A deploy handed from one runner to another would need each of them twice.
- **The image goes through the server, as it is made.** `docker save` on one machine is a stream to `docker load` on the other,
  over the byte streams runners already open (ADR 0146). The server keeps none of it, no registry is needed, and neither machine
  has to reach the other. It costs the server the image's size in traffic, both ways, on every deploy: layers the other machine
  has already are sent again.
- **Whole or not at all.** The stream is gzip, closed only when all of it went out, so a cut one is an error and starts nothing.
  Until the image is in, nothing of the running version has been touched. A stream with nothing to send says so every 30
  seconds, so that no proxy takes it for dead, and one that says nothing for three minutes, or whose `docker save` gives
  nothing for ten, ends.
- **The same rights on both machines.** A build runs the repository's commands and is sent the stack's environment, so naming a
  build machine takes Deploy to on it, and so does each deploy a person starts that builds there. Someone else's choice can be
  kept without it, but not deployed.
- **The build machine is trusted with what runs.** It can put any image, under any name, on a machine it builds for. The other way
  round, the machine that runs the stack can have it build the deploy's own ref or a commit of its repository, and nothing else.
- **Nothing of the build is the build machine's.** It builds in a folder of its own, and every image under a name for that one
  build, given to compose by a second file: a service's own `image:` and `tags` may be those of a stack that runs there. The
  names go again however the build or the send ends, and so does the `.env` a compose build read. A runner that is killed in
  between does it as it starts again, from a note it kept beside its credential; it leaves a `.env` alone while another runner
  builds in that folder. The checkout stays. An image
  gets the name the stack starts it by only on the machine that runs it, which ups with `--no-build`, so that a `pull_policy` of
  `build` does not build it there after all.
- **It fails rather than building in the wrong place.** With the build machine away, too old, unable to read the stack's secrets
  or on another processor, the deploy ends and says so: whoever chose it did so because the other machine cannot build. The one
  exception is a runner on the machine that runs the stack that predates this. It never reads the build machine's name, so it builds
  where it always did, and the log says so.
- **One build at a time for others,** beside the build machine's own deploys, whose runner takes no second deploy either.

Rejected: a registry run by the instance, which needs storage, a certificate and garbage collection for what a stream does;
runners that connect to each other, which needs an open port; an HTTP upload, which proxies cut at a size; and falling back to a
local build, which is the outage the setting avoids.

Deferred: moving a stack with its volumes, sending only the layers that are missing, and a build cache shared between machines.

Decided 2026-12-22.
