# A rollback of a built stack builds its last healthy commit again

Builds on ADR 0035 and ADR 0421.

A rollback redeployed the image recorded on the last healthy deploy. A deploy that builds records its commit and no image, so every
stack with a repository was refused one, also when a failed deploy had already taken its container down.

Decision: such a rollback is an ordinary build deploy of the commit the last healthy deploy recorded, and the button, the log and
the tool say that it builds.

- **Which commit.** The newest healthy deploy's. While the last deploy to end is itself a healthy build, the newest from before that
  version was first deployed, so a rollback never builds what is up, and a second one does not return to what was just left.
- **Only a commit.** A deploy that recorded only a branch is refused: the branch has moved on. A push's deploy has the commit as its ref.
- **The settings are today's**, as for a retry. The code goes back, not the stack's environment or a database.
- **An image deploy goes back to its image**, as before, and to the newest healthy one also while that is up.

It costs a build at a bad moment, less what Docker's cache saves, and it needs the repository.

Rejected: starting the old image again. A Dockerfile's image keeps a tag of its own, but a compose file's services are tagged over by
every build, so each runner would have to tag, keep and later remove images on machines that are often short of disk. An image may
also be gone after a prune or a move to another machine, and then the rollback fails when it is needed, or has to build anyway. It can
be added on top, as a faster way to the same commit.

Decided 2026-12-22.
