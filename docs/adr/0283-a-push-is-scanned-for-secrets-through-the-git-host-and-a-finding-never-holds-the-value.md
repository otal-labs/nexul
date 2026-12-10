# A push is scanned for secrets through the git host, and a finding never holds the value

A key pasted into a repository is leaked once it is pushed, and teams hear of it days later from the provider. Nexul
already receives every push and already knows the shapes of well-known keys and the values it holds itself (ADR 0267).

Decision: an Owner turns a secret scan on per repository. Each later push to that repository's default branch is read
through the git host, scanned with the trail mask's own shapes and learned values, and every secret in it is recorded
as a finding that names its kind, file, line and commit, never its value.

- **Read through the host, within a budget.** The `git.push` consumer only queues the push (16 at most; past that it is
  dropped and counted on the repository, as is a new branch's first push, which has nothing to compare with). One
  worker reads each with a single comparison call (GitHub's compare API, as the workspace's App installation), never a
  clone, with 30 seconds to answer. It scans only added lines, at most 100 files, 256 KiB of patch per file and 1 MiB
  per push. A file past the budget, a binary, or a file the host gives no patch for is counted, never fetched alone.
  Vendored, built and generated paths (`vendor/`, `node_modules/`, `dist/`, lock files, `*.min.js`, `*_gen.go`) are
  skipped.
- **One set of patterns.** `redact.Find` reports what `redact.Secrets` would mask, with each shape's kind; a value the
  instance holds is matched by value and marked held. Code is noisier than a trail, so the scan adds rules on what
  it found, not new patterns: a value with an example word (`example`, `dummy`, `xxxx`, …) or fewer than six distinct
  characters is spared; a value that only its name or frame marks (an env line, a JSON field, a bearer header, a URL
  password, a `?token=`) must hold a letter and a digit and not be an expression, which only brackets, a backtick, `${`
  or `$(` mark (`os.Getenv(`, `${VAR}`): `+ / = , ; &` and a bare `$` are a key's own alphabet, and nearly half of
  40-character base64 keys hold a `+`; and a key header needs a body line under it. A held value is never spared.
- **Linear on hostile text.** Pushed content is written by whoever can push. The shapes' search was quadratic on a
  line of literals it spares: 64 KiB of `sk-` took 17 seconds, of `BYPASS=` 7.5, and a run of key headers 3.5. A shape
  now checks what it can before the pattern runs (a word start, a secret's whole name) and moves past a spared match
  whole, which is safe because no later match inside one can pass; a key body line may not start with a dash, so the
  search for an END line stops at the next header. A test fails when eight times the text costs more than about eight
  times the time. Trails get the same fix.
- **What a finding is.** One row per repository, commit, file, line and kind, so reading a push again adds nothing and
  a dismissed finding stays dismissed for that commit and line. Its path is kept to 512 bytes. Its excerpt is the masked
  match and at most 20 bytes either side: the match runs on to the next space or quote, so a value a shape stopped at
  a backslash leaves no tail; each side is masked, its runs of 12 or more key characters holding a digit (or any 24 or
  more) are blanked, so a second secret beside a known shape (an AWS secret key next to its access key id) is not kept,
  and the cut is masked again. If the value still shows, the excerpt is the placeholder alone. Its commit is the
  push's head.
- **Who sees it.** Two new permissions stay with the Owner until a role is given them, like publishing:
  `repositories:findings` (See and dismiss secret findings) and `repositories:scan` (Turn secret scanning on and off).
  A finding names a file and line, with code around it, from a repository the person may not be able to read on the
  git host, and a right granted by an upgrade could not be told apart from one an Owner granted, so no role gets it on
  upgrade. A repository's switch shows to whoever reads its repositories. An agent asks first before turning a scan on
  or dismissing a finding, since a dismissal hides a pushed key, even one the agent pushed itself.
- **What it tells.** A push with new findings raises one notice to the project's managers who may see findings. A push
  with a value the instance holds also files one quiet ticket (no auto play starts on it) naming the repository,
  commit and count, never a file or a line, since every reader of the project sees tickets; it says how to rotate.
  Nothing is posted to the pull request or the repository (it may be public, and "secret at file:line" points at it),
  mailed (the missed-items mail leaves the kind out, even at level all), or sent to a notification destination: the
  alert kind is not routable. The notice follows its project's access, so it leaves the inbox of someone who loses the
  project. A ticket that cannot be filed is counted on the repository with its reason, since reading the push again
  finds nothing fresh to file it for.
- **The way back.** A finding is dismissed with a reason, recorded with who, and restored. Turning the scan off keeps
  its findings.
- **MCP.** `project_get` lists each repository's scan, and with `secret_findings` one repository's newest 100 findings,
  unpaged, its `has_more` saying when there are older ones;
  `project_update`'s `secret_scan` turns it on, dismisses a list of ids with one reason, and restores. The new fields
  cost 755 characters of `tools/list` after cutting our own text to the shortest that still reads (master measured
  219,858), so `advertisedBudget` goes from 219,881 to 220,614.

Rejected: a scanner binary (gitleaks, trufflehog) on a runner, which is a new dependency, needs a runner per project
and a clone; checking a found key against its provider, which sends the secret out of the instance; scanning history
on attach, which is unbounded on a big repository; a comment or check on the pull request, which tells the public
where the key is; reading each changed file whole, which re-reports a key every push that touches its file and costs a
call per file; and revoking anything automatically.

Not done in this version: pull requests before merge, blocking with a check, rotating through a connector, and other
git hosts (a host without a comparison call fails the scan with its reason). The first push to an empty repository has
nothing to compare with and is skipped, counted; history from before the switch is never read; and the queue lives in
memory, so a restart loses up to 16 waiting pushes without counting them.

Decided 2026-12-10.
