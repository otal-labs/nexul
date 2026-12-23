# Every release is signed, and an upgrade refuses one that does not check out

Builds on ADR 0069 and ADR 0070.

A download was checked against `checksums.txt` from the same release page, so whoever could change the release could
change both, and every runner would then install the result. The owner decided on one key pair, whose private half only
the release job can use, with releases still automatic. Keyless signing through GitHub was turned down: checking it needs
a large new dependency.

Decision: the release job signs `checksums.txt` with Ed25519, and nothing after `v0.3.124-beta` is installed without it.

- **What is signed.** `checksums.txt.sig` holds the raw 64-byte signature, which `openssl` reads as it is. The checksums
  list `version.txt`, which holds the tag, so an old signed release can't be offered under a new tag.
- **Who can sign.** The key is the secret `RELEASE_SIGNING_KEY` of the GitHub environment `release`, which gives it to
  `master` and `v*` tags, so a release can no longer be cut from a `release/*` branch. Only the publishing job is in that
  environment, with its actions pinned to commits and GoReleaser to one version. The web UI and the automations host build
  in a job before it, because their builds run npm packages' code. What that job hands over is unpacked outside the
  checkout, and only the web UI's files and the five binaries, by name, are copied in: a planted git config would run
  beside the key.
- **The key has a copy outside GitHub**, in the owner's vault. GitHub never shows a secret again, and without the old key a
  new one could not reach the instances that know only the old.
- **Before it is published.** GoReleaser runs `cmd/releasesign` ahead of any upload. It signs, reads the file back and
  checks it with the compiled keys, as an upgrade will; if that fails, so does the release. A commit from before signing
  is refused, so promoting an old beta to stable can't publish an unsigned release.
- **Who checks.** `nexul install` and `nexul upgrade` for every binary they fetch, so the web upgrade does too, and the
  instance before it tells a runner to update. The runner takes no one's word: it fetches both files through the instance
  and checks them itself. There is no switch to skip any of it.
- **Releases from before.** A person may still name one, and is told that it is unsigned. An upgrade that names none never
  goes to an older release, or whoever holds the release page could offer an old one as the newest. A runner can't tell
  that a person chose the old release, so it keeps the one it runs and logs why; it follows again at the next signed one.
- **A runner is told until the release checks out.** All runners connect right after the instance's upgrade. When it can't read its
  release then, it tells a runner that is behind again after a minute, and ever more rarely up to once an hour, instead of only the
  next time that runner connects.
- **Changing the key.** The code holds a list of public keys and the signature file may hold several signatures. Add the
  new public key and put both private keys in the secret: releases then carry both signatures, so an instance that skipped
  releases still finds the one it knows. Drop the old key later; an instance or a runner older than the change must then go
  through a release that carried both.
- **A fork** puts its own public key in `internal/platform/release/signature.go`, `install.sh` and `install.ps1`; a test
  holds the three together.
- **The install scripts** check the signature where an `openssl` can. macOS ships one that may not, and Windows ships none.
  They have it check a signature of its own first, so an old tool never reads as a bad signature, and say when only the
  checksum was checked. An unsigned newest release is refused, except `v0.3.124-beta` itself, the newest until the first
  signed one is out.

**What is not stopped.** Whoever may push to `master` or push a `v*` tag can sign, by changing the workflow that reads
the key, so the list of people with write access is the real guard. The install scripts carry the key themselves, so
whoever changes nexul.io can change it. Versions up to `v0.3.124-beta` check only the checksum, so the step from one of
them to a signed release is as trusted as it was.

Rejected: an Ed25519 check written in PowerShell, since nobody should trust cryptography written for one script; and
having the downloaded `nexul` check itself, which proves nothing.

Decided 2026-12-22.
