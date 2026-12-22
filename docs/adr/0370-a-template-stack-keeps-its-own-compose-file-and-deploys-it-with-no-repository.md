# A template stack keeps its own compose file and deploys it with no repository

A compose stack could deploy only from a repository, so a team that wanted Postgres beside its app had to write a
compose file, commit it and attach it. Service templates need a compose stack with nothing behind it.

Decision: ten reviewed templates are compose files embedded in the server (`internal/deploy/servicetemplates/`), each
carrying its form in an `x-nexul` block. Creating a stack from one copies the file's text onto the stack
(`stacks.compose_file`, migration 0330), and each deploy sends that text to the runner, which writes it under
`<stack root>/stacks/<slug>/template/` and ups it as it would a checkout's file.

- **The copy is the stack's, not a pointer to the template.** A newer Nexul may ship a newer Postgres; a stack that
  followed the template would jump a major version on its next deploy and fail on its own data.
- **Values live in the stack's environment.** A secret left out is generated there, sealed at rest and named, never
  shown, to agents and events, like every variable. Nothing is shown once, because the environment page shows it to
  whoever may change the stack.
- **The network to join and the host port are variables too.** The lines that need one are marked `# if NAME` and left
  out of a deploy while it is empty, so both can be set later. Nothing is published on the host until someone asks.
- **A template's services are never swapped.** A swap runs two containers on one volume for a while, which a database
  or an SQLite file does not survive.
- **A volume that is already there is never taken over.** Docker names a volume after the slug and a delete keeps it, so
  a second `gitea` would open with a deleted stack's data, another project's perhaps. Until a stack has come up on its
  machine, the server names the volumes it will make, and the runner refuses the deploy when one exists that its folder
  does not say this stack made. A person picks another name or removes the volume; nothing does it for them.
- **Attaching a repository is the way out.** It clears the template and its file, and the project keeps its slug, so a
  compose file with the same volume names finds the same data.
- **A runner too old to know the field is refused by its version.** It would drop the job without an answer.
- **No image needs a licence or an account.** Valkey stands in for Redis.

Rejected: a catalogue fetched from a repository (an outbound request, and someone else's file run with the machine's
Docker), a run stack per image (Umami needs two containers), and letting people edit the stored file (a repository
already does that, with history).
