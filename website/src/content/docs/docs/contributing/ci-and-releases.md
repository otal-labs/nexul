---
title: CI and releases
description: What runs on every push, how releases are cut and versioned, and the merge policy.
sidebar:
  order: 6
---

## Continuous integration — `.github/workflows/ci.yml`

CI runs on pull requests against `master`, again in the merge queue on top of
what is ahead of them, and on pushes to `master`. It only runs the jobs a
change touches. `scripts/ci.sh` holds both the mapping from paths to jobs
and every job's steps, and the workflow only calls it. So `make ci` on your
machine runs the same checks for the paths you changed against
`origin/master`, and `scripts/ci.sh go web` runs the jobs you name. Each step
prints PASS or FAIL and logs to `.ci/<step>.log`.

| Job | Runs when these change |
|---|---|
| `repo-check` | anything |
| `go-test` | `server/`, `runner/`, `internal/`, `cmd/`, `ee/`, root `*.go`, `go.mod`, `go.sum`, `sqlc.yaml`, `.goreleaser.yaml`, `scripts/deadcode-allow.txt`, the guide's MCP server page (a Go test reads its tool table) |
| `web-test` | `web/`, `client-core/`, `knip.jsonc`, root `package.json` |
| `desktop-test` | `desktop/` |
| `website-build` | `website/` |
| `sdk-test` | `sdk/`, `internal/eventcatalog/schemas.json` |
| `automations-test` | `automations/` |
| `native-test` | `native/`, `client-core/`, `sdk/src/events.generated.ts`, `knip.jsonc`, root `package.json` |
| `crawl` | `web/src/`, `client-core/`, `web/e2e/crawl*`, `web/package.json`, `web/bun.lock`, `web/index.html` |

A change to `scripts/ci.sh`, the `Makefile` or `ci.yml` itself runs every job.
A new push to a pull request cancels the run of the commit it replaces.

- **`repo-check`** runs `scripts/public-text.sh` over the commit messages, the
  pull request's title and body, and the added lines. It fails on what a
  public repository can't take back: a real home folder, a price, or a tool
  credited as an author. It also fails on a tracked `node_modules` file.
- **`go-test`** checks `.goreleaser.yaml` with `goreleaser check`, then runs
  these side by side: `sqlc vet` and `sqlc diff` (the committed `sqlcgen` is
  current), build and vet, `golangci-lint`, `govulncheck`, a dead-code check
  (`scripts/deadcode-allow.txt` lists the functions only tests may reach), the
  coverage gate (`make coverage`), the tests a `-race` build leaves out, and
  the flake gate. The workflow splits them: `go-static` runs the checks,
  `go-repeat` the tests a `-race` build leaves out and the flake gate, and six
  `go-tests` jobs a share of the tests each. `go-test` passes when all of them
  do and the coverage of the six together holds. Uploads
  `coverage.filtered.out` and `coverage.html` as `go-coverage`.
- **`web-test`** type-checks, lints, builds, and runs `knip`, which fails on a
  file, export or dependency nothing uses. Then it runs the tests with
  coverage and the flake gate. `client-core/` is linted, tested and counted
  toward the coverage gate here. The workflow splits it: `web-static` runs all but
  the tests, two `web-tests` jobs run half the test files each, and `web-test`
  passes when all three do and the merged coverage holds. Uploads
  `web/coverage/lcov.info` as `web-coverage`.
- **`desktop-test`** type-checks, builds, and runs the tests with coverage.
  `ELECTRON_SKIP_BINARY_DOWNLOAD=1` keeps CI from downloading Electron, which
  the unit tests never launch.
- **`website-build`** runs `bun run build` and `bun run test`, so a broken
  page or frontmatter fails the check. The build reads the GitHub releases for
  `/changelog/`, so it needs network access to the GitHub API.
- **`sdk-test`** and **`automations-test`** type-check, then run `bun test`.
- **`native-test`** type-checks, lints and runs `knip`, then the phone app's
  Jest suite. It builds no app.
- **`crawl`** builds the server with the web app embedded, starts it on a
  fresh database with the e2e seed, and crawls the app as an owner and a
  member: by mouse at 768, 1024 and 1440px, by touch at 768 and 1024, and in
  light mode at 768 and 1440 (`web/e2e/crawl.ts`). It fails on a touch target,
  sideways scroll, covered or cut control, contrast, missing name or focus
  ring, or off-token colour that `web/e2e/crawl-baseline.txt` doesn't list,
  and on a listed line the crawled pages no longer show, so the baseline only
  shrinks. Timing findings (slow paint, layout shift, repeated requests) are
  reported, not gated. A change that only some pages import crawls those
  pages' routes; anything in the app shell crawls everything. The workflow
  splits the crawl over three `crawl-part` jobs, each uploading its report as
  `crawl-report-<part>`, and `crawl` passes when all three do.

Every install uses the frozen lockfile.

The flake gate runs the tests your change adds or touches many times: Go
tests eight times under `-race` (`server/cmd` five times and storage eight
times, both without it), web and `client-core` test files five times. A new
flaky test fails its own pull request. `scripts/ci.sh stress` runs it alone.

A run started by hand (`workflow_dispatch`) takes a `base` commit and checks
everything merged since it.

### Nightly

`nightly.yml` runs what is too slow for a pull request, every night at 03:37
UTC or by hand. `scripts/ci.sh nightly <part>` runs one part locally.

- `invariants`: the Go suite with every test database checked against the
  stored-data rules.
- `fuzz`: every Go fuzz target for a minute; a new failing input is uploaded.
- `gremlins`: mutation testing of the Go guard packages.
- `web`: `client-core`'s property tests at 1,000 runs, then mutation testing
  of `client-core`.
- `phone`: the iPhone app, built by `native-release.yml` and kept as an
  artifact. It has no `scripts/ci.sh` part, since it needs a Mac.

Mutation scores are reported, not gated. When a scheduled run fails, it opens
a GitHub issue, or comments on the one still open.

## Releases — `.github/workflows/release.yml`

Nexul has one version for the whole product, and git tags are that version
(ADR 0070). There is no version file in the repository.

- **Beta** runs once a day at 00:07 UTC (ADR 0071). When `master` has moved
  since its last release, it tags the head `v<line>.<n>-beta` (ADR 0084):
  `<line>` is `0.3` until a stable release starts a newer one, and `<n>` is
  one past the highest patch already tagged on that line, beta or stable
  (`v0.3.0-beta`, `v0.3.1-beta`, ...). When `master` hasn't moved, the run
  stops before building anything. A beta's release notes list
  every pull request merged since the previous beta. To cut one now, run the
  workflow by hand with `channel: beta`.
- **Stable** is a manual run (`channel: stable`) with a `bump` input.
  `patch` releases the newest beta under its own number (`v0.3.12-beta`
  becomes `v0.3.12`); `minor` or `major` start a new line (`v0.4.0`), and
  betas continue at `v0.4.1-beta`. It builds the commit of the newest beta, so
  stable only ever ships a commit a beta has already carried, and it refuses
  when that commit already has a stable release. Pushing a bare `vX.Y.Z` tag by hand builds that tag as stable.
- **How a release is built:** a first job builds the web UI into
  `server/webui/dist`, compiles the automations host for every target with
  `bun build --compile` (`bun run --cwd automations build:binaries`). A second
  job tags the commit and runs GoReleaser (`.goreleaser.yaml`), which builds the
  Go binaries, signs `checksums.txt` and publishes everything to the GitHub
  release.
- **The signature:** only the second job is in the `release` environment, whose
  secret `RELEASE_SIGNING_KEY` is the private Ed25519 key as PKCS8 PEM.
  `cmd/releasesign` writes `checksums.txt.sig` and checks it with the public key
  in the code before anything is published, so a release that can't be signed
  fails (ADR 0560). A commit from before signing is refused: cut a beta first.
  The actions of that job are pinned to commits and GoReleaser to one version.
- **Where a release can start:** the environment allows `master` and `v*` tags
  only. A run started from a `release/*` branch builds, is refused at the second
  job and publishes nothing.
- **Who can sign:** whoever may push to `master` or push a `v*` tag, since they
  can change the workflow that reads the key. The list of people with write
  access is the real guard; keep it short.
- **The key's copy:** GitHub never shows a secret again, and changing the key
  needs the old one, so a copy is kept in the owner's vault.
- **Changing the key:** add the new public key to
  `internal/platform/release/signature.go`, `install.sh` and `install.ps1`, and
  put both private keys in the secret, one after the other. Releases then carry
  both signatures. Remove the old one after a few months, and say in the release
  notes which release an older instance must go through.
- **A fork's releases:** put your own public key in those three files, and the
  private one in a `release` environment of your repository. To make a pair:
  `openssl genpkey -algorithm ed25519 -out key.pem`, then
  `openssl pkey -in key.pem -pubout -outform DER | tail -c 32 | base64`.
- **What a release carries:** four binaries per platform (linux/amd64,
  linux/arm64, darwin/amd64, darwin/arm64, windows/amd64), named
  `<binary>-<os>-<arch>[.exe]`: `nexul`, the install and management command;
  `nexul-server`, the server with the web UI embedded; `nexul-runner`; and
  `nexul-automations`, the automations host. A `checksums.txt` covers every
  binary and `version.txt`, which holds the tag. No container images are released. The binary names are a
  contract: `install.sh`, `nexul install`, `nexul upgrade`, the runner
  download proxy and runner self-update fetch these exact names.
- **Changelog rebuild:** a `website` job runs after each release and calls
  the Cloudflare Pages deploy hook in the `CLOUDFLARE_PAGES_DEPLOY_HOOK`
  secret, so nexul.io/changelog lists the new release. Without the secret the
  job skips, and the changelog catches up on the next site build.
- The Go binaries are stamped with the release tag via
  `-ldflags -X .../internal/platform/version.Version=...`; `nexul version`
  prints it.

## The phone app — `native-release.yml` and `native-update.yml`

The phone app has its own version, `version` in `native/app.config.ts`,
and its own tags, `phone-v<version>-beta`, next to the server's `v…` tags.
Both workflows release only by hand (`workflow_dispatch`); nothing about the
app ships on push or on a schedule. The nightly run builds the iPhone app and
releases nothing.

- **`native-release.yml`** builds a signed Android APK (`expo prebuild`,
  then `gradlew assembleRelease` with the keystore from the repository
  secrets) and an unsigned iOS IPA on a macOS runner (`expo prebuild`,
  `pod install`, then `xcodebuild archive` with signing off), and creates one
  pre-release, `phone-v<version>-beta`, with `nexul-android-<version>.apk`
  and `nexul-ios-<version>.ipa` attached. The run asks for the version and
  refuses when it differs from `app.config.ts` or when the tag already
  exists. Untick `release` to build both files as artifacts without a tag or a
  release. There is no Apple Developer account: SideStore signs the IPA on the
  iPhone with a free Apple ID at install time. The release is never marked
  latest, and the server's release client, `install.sh` and this site's
  changelog ignore every tag that does not start with `v` (the older
  `android-v…` releases too), so a phone release cannot become the server's
  latest. A pull request that changes the app's config, dependencies,
  plugins, assets, certificate or this workflow generates both native
  projects and compiles neither.
- **`native-update.yml`** publishes the JavaScript and assets of the
  current commit, for Android and iOS, to the self-hosted update server's `production` branch as
  an over-the-air update. Phones running the same app version pick it up on
  their next launch. The run stops with an error before installing anything
  when the update server's token or variables are missing.
- **Which one to run:** a change to a native dependency or to
  `app.config.ts` bumps `version` and needs a new phone release, because the runtime
  version follows the app version and an update never crosses versions. A
  JavaScript-only change ships as an update within the current version.
- **Secrets:** `ANDROID_KEYSTORE_BASE64` (the PKCS12 release keystore,
  base64), `ANDROID_KEYSTORE_PASSWORD`, `ANDROID_KEY_ALIAS`,
  `ANDROID_KEY_PASSWORD`, and `EOO_TOKEN` (a publish token from the update
  server's dashboard). They live in the `phone-release` environment, which
  only `master` may use. The keystore never changes: an APK signed with another
  key cannot install over the old one.
- **Variables:** `NEXUL_UPDATES_URL`, the update server's manifest URL
  (`https://<update server>/manifest`), and `NEXUL_UPDATES_APP_ID`, the app's
  id in the update server's dashboard. Both are baked into every build and
  read by the publish step, so a build without them never receives updates.
- **Code signing of updates:** the update server's certificate is committed as
  `native/certs/certificate.pem`, and the app config adds it to every build,
  so a phone only takes updates the server signed. Replacing it needs a new
  app version.

## Merge policy

Merges to `master` are squash-only — a pull request lands as one commit,
whatever its branch history looked like.

They go through GitHub's merge queue. Merging a pull request whose checks are
green puts it in the queue, which runs CI again with the change on top of
`master` and of whatever is ahead of it, and merges it when that passes. So a
branch that is only behind `master` needs no update; one with a conflict
does. If the queue's run fails, the pull request leaves the queue and stays
open: fix it and merge again. Its title and body become the commit message.
