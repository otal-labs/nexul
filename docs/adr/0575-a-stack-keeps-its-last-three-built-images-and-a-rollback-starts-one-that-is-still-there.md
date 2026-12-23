# A stack keeps its last three built images, and a rollback starts one that is still there

Builds on ADR 0035, ADR 0421 and ADR 0424.

Every build from a Dockerfile left an image on the machine under a tag of its own, `<slug>:<deploy id>`, for good. Small disks filled up.

Decision: once a deploy of such a stack is up, its runner removes the stack's older images, all but the newest three, the ones a
rollback would use and any in use. A rollback to a deploy whose image is still there starts that image; else it builds the commit.

- **The server says what a rollback would use**, since the machine can't tell which version came up healthy: four failed deploys in a
  row would push the last good image out of the newest three. It sends the deploys with the job (`keep_images`). Without any, from
  an older server or before a first healthy version, the runner removes nothing.
- **Three versions, not three tags.** Deploys of one commit often share an image, and a rollback gives an old image a new tag.
- **Whose an image is, is on it.** A build is labelled with the stack's id, `io.nexul.built-for`, because two instances may have
  runners on one machine. An image from before the label counts when its tag is a deploy id later than the stack's own: ids start
  with their time, so an earlier stack of the same name keeps its images.
- **Never by force.** An image that a container uses, or that has any name or registry digest besides ours, is passed over. Docker
  itself drops a name of an image in use while the image has another, so the containers are asked first.
- **It cannot fail a deploy.** It runs after the new version is up, before the result goes out so that its lines are in the log, for
  30 seconds at most; what is left goes with the next deploy.
- **The image is started only when no setting changed since.** Build arguments come from the stack's environment, and ADR 0424
  promises today's settings.

It costs a new deploy id's tag and up to three images per stack. A machine a stack has moved away from, and a deleted stack, keep their
images, because only a deploy cleans up.

Rejected: `docker image prune`, which takes other people's images and knows nothing of rollbacks; a schedule, which could run between
a build and its start; a number to set, which nobody asked for; removing a compose service's untagged leftovers, which nothing tells
from those of a compose build a person ran in the same project; and clearing the build cache, which belongs to the whole machine.

Decided 2026-12-22.

Extended 2026-12-23. A rollback asks its git host for nothing while the image is there: the server sends it out also when the host
is down or was disconnected, and says why there is no clone, which the runner answers with once the image turns out to be gone.
