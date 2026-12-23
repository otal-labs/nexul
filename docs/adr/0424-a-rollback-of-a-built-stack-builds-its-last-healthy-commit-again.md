# A rollback of a built stack builds its last healthy commit again

Builds on ADR 0035 and ADR 0421. ADR 0575 starts the version's image instead when a Dockerfile's stack still has it.

A rollback redeployed the image recorded on the last healthy deploy. A deploy that builds records its commit and no image, so every
stack with a repository was refused one, also when a failed deploy had already taken its container down.

Decision: such a rollback is an ordinary build deploy of the commit the last healthy deploy recorded, and the button, the log and
the tool say that it builds.

- **Which version.** The newest healthy deploy's. While that version is up, the newest from before it was first deployed, so a
  rollback never goes to what runs, and a second one does not return to what was just left.
- **What is up** came with the last deploy that took the version before it down. A failed one says whether it did: its runner knows
  the moment (ADR 0206), and a deploy no runner was given did not. A runner that predates this, or one that is lost, says nothing;
  then the newest healthy version is named, which may be the one that runs.
- **Only a commit.** A deploy that recorded only a branch is refused: the branch has moved on. A push's deploy has the commit as its ref.
- **Only from its own repository.** A deploy keeps the repository it built (`deploys.repository`), which follows a rename. Once the stack
  builds from another one, going back or retrying that commit is refused and says so. A deploy from before the column is let through:
  another repository doesn't have the commit, so its build fails at the checkout and nothing is taken down, while refusing it would leave
  every existing stack without a rollback until its second new deploy.
- **The settings are today's**, as for a retry. The code goes back, not the stack's environment or a database.
- **An image deploy goes back to its image.** The same tag deployed twice is one version, whatever it points at by now.

It costs a build at a bad moment, less what Docker's cache saves, and it needs the repository.

Rejected: starting the old image again. A Dockerfile's image keeps a tag of its own, but a compose file's services are tagged over by
every build, so each runner would have to tag, keep and later remove images on machines that are often short of disk. An image may
also be gone after a prune or a move to another machine, and then the rollback fails when it is needed, or has to build anyway. It can
be added on top, as a faster way to the same commit.

Decided 2026-12-22.
