---
title: Local development
description: Prerequisites, make targets, the debug stack, and running tests.
sidebar:
  order: 3
---

## Prerequisites

- **Go** — `go.mod` pins the Go language version and exact toolchain. Use
  those values rather than a separately maintained version list.
- **Bun** — CI pins the version in `.github/workflows/ci.yml`. Use that same
  version in every TypeScript folder.
- **golangci-lint**, only for `make lint` and `make ci`. CI pins its version
  in the same file.

## Make targets

The root `Makefile` covers the Go binaries, the web build and the generated
files:

```sh
make build          # build-cli + build-server + build-runner + build-web
make build-cli      # ./dist/nexul, the install and upgrade command
make build-server   # ./dist/nexul-server, without the web UI
make build-runner   # ./dist/nexul-runner
make build-web      # web/dist, calling the API on its own origin; VITE_API_URL=<url> names another
make build-single   # ./dist/nexul-server as released, web UI embedded via go:embed
make test           # go test ./...
make vet            # go vet ./...
make lint           # golangci-lint
make vuln           # govulncheck
make coverage       # the Go tests with the 80% gate
make ci             # every job CI would run for the paths you changed
make sqlc           # regenerate sqlcgen from internal/platform/storage/queries/*.sql
make sqlc-check     # sqlc vet + sqlc diff — fails if generated code is stale
make live-topics    # rewrite the web's copy of the topics the live socket pushes
make event-schemas  # regenerate the event contract and the SDK's event types
make permission-catalog  # rewrite the clients' copy of the permission catalog and of each route's permission
make migrations-ledger   # add a new migration to the ledger of shipped ones
make mcp-parity     # add each new API route to the MCP parity ledger, for you to classify
make live-writes    # add each new writing route to the live-writes ledger, for you to classify
make upgrade-check UPGRADE_DB=<file>  # run the migrations on a copy of a released server's database
make clean          # remove the built binaries
```

The automations host binaries come from Bun, not the Makefile:
`bun run --cwd automations build:binaries` writes
`automations/dist/nexul-automations-<os>-<arch>[.exe]` for every release
target.

## Running the server and the web dev server

Outside the debug stack, run the server directly with Go. `NEXUL_DEV_LOGIN`
adds a sign-in that needs no GitHub App; never set it on a real install:

```sh
NEXUL_DEV_LOGIN=true go run ./server/cmd
```

The server generates its auth secret and reads its config from environment
variables (see `.env.example` — nothing is required for a local run; every
variable there is an override). It listens on `:8080` unless
`NEXUL_HTTP_ADDR` says otherwise.

The web app has its own dev server on `:5173`, which passes API calls on to
the server on `:8080`:

```sh
bun install --cwd web
VITE_API_URL=/ bun run --cwd web dev
```

Open `http://localhost:5173/auth/dev-login` to sign in as the made-up Dev
User. The first sign-in lands in the owner's setup wizard, as on a new
install.

## Trying the installer

`nexul install` downloads every binary from a release, checked against its
`checksums.txt`. To try it against binaries you built, serve a directory laid
out like a release (`<tag>/<binary>-<os>-<arch>` plus `<tag>/checksums.txt`)
and point the installer at it with `NEXUL_RELEASE_URL`, passing the tag with
`--version`. Use a tag no newer than `v0.3.124-beta`, such as `v0.0.1-local`:
later ones must be signed. A runner only updates itself to a signed release, so
to try that, build with a key pair of your own (see
[CI and releases](/docs/contributing/ci-and-releases/)). Do this on a disposable machine or VM: the install creates
services and a system user.


## The debug compose stack

The debug stack is for developing Nexul only; releases ship no images, and a
real install runs every component as a native service.
`docker-compose.debug.yml` runs the server, web (Vite, not nginx), runner,
automations host, and an OpenObserve instance for logs together, with Delve
attached to the Go binaries (`:2345` server, `:2346` runner):

```sh
docker compose -f docker-compose.debug.yml up
```

Web (`:5173`), the server (`:8080`: the API, MCP at `/mcp`, and the runner WebSocket at `/ws/runner`), and
OpenObserve (`:5080`) are all reachable on the host. The stack turns
`NEXUL_DEV_LOGIN` on, so sign in at `http://localhost:5173/auth/dev-login`.

**Named `node_modules` volumes.** `web-node-modules` and
`automations-node-modules` are named Docker volumes, not bind mounts —
they exist so the container's installed dependencies don't get shadowed by
whatever (or nothing) is in your host checkout's `node_modules`. That means
a host-side `bun install` doesn't reach the container: after changing
`package.json` in `web/` or `automations/`, install inside the running
container instead:

```sh
docker compose -f docker-compose.debug.yml exec web bun install
docker compose -f docker-compose.debug.yml exec automations bun install
```

Never run `docker compose -f docker-compose.debug.yml down -v` to pick up a
dependency change — that also wipes the debug database and OpenObserve
volumes. `exec ... bun install` is the fix; `down -v` is not.

## Pairing a computer locally

A computer pairs through its personal runner, so a local or end-to-end check
runs one by hand against the debug stack or a local server, reaching a
throwaway T3 Code so your own stays untouched. Keep the scratch files in a
git-excluded folder such as `.verify/`.

1. Start a throwaway T3 Code in a base directory of its own, on a port of
   its own, and give it a project:

   ```sh
   t3 serve --base-dir "$PWD/.verify/t3home" --port 47190 --host 127.0.0.1 --no-browser
   t3 project add --base-dir "$PWD/.verify/t3home" <a git folder>
   ```

   Any T3 Code build works: a release's AppImage, extracted with
   `--appimage-extract`, runs as
   `ELECTRON_RUN_AS_NODE=1 squashfs-root/t3code squashfs-root/resources/app.asar/apps/server/dist/bin.mjs`.
   Put a small `t3` script that runs that command first on `PATH`, because
   the runner mints its pairing token with the first `t3` it finds.
2. Finish the setup wizard first: Nexul refuses to add a computer until the
   instance has its URL. Then add one as yourself: press **Add a computer** in Your settings →
   Computers and keep the dialog open to watch its checks (the token is the
   command's last word), or `POST /api/pairing/computers/enrollments` with
   `{}` and the dev login's session token (`ses_…`) as the bearer, which
   returns the computer and its `token`. A personal access token is refused
   there: only a browser session makes a computer's command.
3. Trade the token for the runner's credential and save it to a file:

   ```sh
   curl -s -X POST http://127.0.0.1:8080/api/runners/enroll \
     -H 'Content-Type: application/json' \
     -d '{"token":"<token>","machine":"'"$(hostname)"'","os":"linux","arch":"amd64"}'
   ```

   The answer holds `name` and `credential`; the credential is shown once.
4. Run the runner in personal mode, pointed at the throwaway's base
   directory:

   ```sh
   NEXUL_SERVER_URL=http://127.0.0.1:8080 NEXUL_CREDENTIAL_FILE=.verify/credential \
   NEXUL_RUNNER_MODE=personal NEXUL_RUNNER_NAME=<name> T3CODE_HOME="$PWD/.verify/t3home" \
   go run ./runner/cmd
   ```

   A runner with a custom `T3CODE_HOME` reads the throwaway's port from its
   runtime file and never falls back to 3773, so once the throwaway stops,
   its dials are refused instead of reaching your own T3 Code.

Within seconds the runner reports T3 Code answering and the computer pairs
on its own: `GET /api/pairing/computers` shows a `token_expires_at`, or
`pair_error` saying why it could not. `POST /api/pairing/computers/{id}/pair`
with no body pairs it again now. Stop each process by the PID you started it
with.

## Running tests

```sh
go test ./...                       # Go, all packages
bun run --cwd web test              # web and client-core, Vitest
bun run --cwd native test           # phone app, Jest
bun run --cwd desktop test          # desktop, Vitest
bun run --cwd sdk test              # sdk, bun test
bun run --cwd automations test      # automations, bun test
bun run --cwd website test          # this site, bun test
```

## The coverage gate

`make coverage` is the enforced gate, not a suggestion:

```sh
make coverage
```

It runs `scripts/ci.sh coverage`: every package's tests under `-race` with a
coverage profile, split into one process per 20 tests. The exception is
`internal/platform/storage`, whose tests run without `-race` because the
detector makes the pure-Go SQLite engine about 25 times slower; the
`server/cmd` integration tests still drive storage under `-race`. Paths
containing `/cmd/`, `/testutil/`, `/sqlcgen/`, `/t3rpctest/`, `/harnesstest/` or `/outboundtest/` don't count.
The gate fails below 80% of the remaining statements, each package counted by
its own tests, and when a single test process takes over 240 seconds. It
writes `coverage.filtered.out` and `coverage.html`, the same artifacts CI
uploads. See [Coding standards](/docs/contributing/coding-standards/) for what the gate
expects beyond the number.
