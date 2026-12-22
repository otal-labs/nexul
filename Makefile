# Nexul build targets (ws-11).
# Binaries are static (CGO_ENABLED=0) — server and runner have no cgo deps
# (modernc.org/sqlite is pure Go, per ws-01).

BIN_DIR := dist
VERSION ?= dev
# The binary serves the web app itself, so the API is on the page's own origin; without this the app calls localhost:8080.
VITE_API_URL ?= /
GO_LDFLAGS := -ldflags="-s -w -X github.com/otal-labs/nexul/internal/platform/version.Version=$(VERSION)"
# Version is pinned in go.mod's tool directive; local and CI both resolve it from there.
SQLC ?= go tool sqlc
# golangci-lint type-checks the stdlib of whatever Go runs it; a newer local Go than the one it was built with panics, so lint uses go.mod's toolchain.
LINT_TOOLCHAIN := $(shell awk '/^toolchain /{print $$2}' go.mod)

.PHONY: build build-cli build-server build-runner build-web build-single test vet lint vuln coverage ci upgrade-check sqlc sqlc-check live-topics event-schemas permission-catalog migrations-ledger clean

build: build-cli build-server build-runner build-web

build-cli:
	CGO_ENABLED=0 go build $(GO_LDFLAGS) -o $(BIN_DIR)/nexul ./cmd/nexul

build-server:
	CGO_ENABLED=0 go build $(GO_LDFLAGS) -o $(BIN_DIR)/nexul-server ./server/cmd

build-runner:
	CGO_ENABLED=0 go build $(GO_LDFLAGS) -o $(BIN_DIR)/nexul-runner ./runner/cmd

build-web:
	VITE_API_URL="$(VITE_API_URL)" bun run --cwd web build

# The nexul-server binary as released: embeds web/dist via go:embed (server/webui). The SPA
# is served by the binary itself; no nginx, no node at runtime.
build-single: build-web
	@rm -rf server/webui/dist
	@mkdir -p server/webui/dist
	@cp -r web/dist/. server/webui/dist/
	CGO_ENABLED=0 go build -tags embed $(GO_LDFLAGS) -o $(BIN_DIR)/nexul-server ./server/cmd

test:
	go test ./...

vet:
	go vet ./...

lint:
	GOTOOLCHAIN=$(LINT_TOOLCHAIN) golangci-lint run ./...

vuln:
	go tool govulncheck ./...

# The Go tests, one process per package (several for the biggest), and the 80% gate; scripts/ci.sh says how.
coverage:
	scripts/ci.sh coverage

# What CI runs for the paths changed against origin/master (CI_BASE= to compare with another base), jobs side by side.
ci:
	scripts/ci.sh

# Upgrades a copy of a database a released server wrote and fails on a lost row, a broken reference or a slow migration: make upgrade-check UPGRADE_DB=/path/to/nexul.db
upgrade-check:
	NEXUL_UPGRADE_DB=$(UPGRADE_DB) go test ./internal/platform/storage -run TestUpgrade_ReleasedDatabase -count=1 -timeout 30m -v

# Regenerates internal/platform/storage/sqlcgen from internal/platform/storage/queries/*.sql against the migrations.
sqlc:
	$(SQLC) generate

# Fails when the committed generated code is stale or a query no longer matches the schema.
sqlc-check:
	$(SQLC) vet
	$(SQLC) diff

# Rewrites the browser's copy of the topics the live socket pushes, from the server's audience rules.
live-topics:
	go test ./server/cmd -run TestLiveTopicsFile_MatchesTheRules -update-live-topics

# Rewrites the published event contract and the SDK's event types from the payload types; refuses a breaking change.
event-schemas:
	go test ./internal/eventcatalog -run TestSchemas_MatchThePublishedContract -update-event-schemas
	bun run --cwd sdk generate:events

# Rewrites the clients' typed copy of the permission catalog, the route permissions they check their writes against, and the GET routes they check their reads against.
permission-catalog:
	go test ./internal/platform/permissions -run TestPermissionActionsFile_MatchesTheCatalog -update-permission-catalog
	go test ./server/cmd -run 'TestRoutePermissionsFile_MatchesTheRoutes|TestReadRoutesFile_MatchesTheRouter' -update-permission-catalog

# Appends new migrations to the ledger of shipped ones; a shipped migration's line is never rewritten.
migrations-ledger:
	go test ./internal/platform/storage -run TestMigrationsLedger -count=1 -update-migrations-ledger

# Adds a row for every new API route to the MCP parity ledger as unclassified, for its builder to choose.
.PHONY: mcp-parity
mcp-parity:
	go test ./server/cmd -run TestMCPParity -update-mcp-parity

# Adds a row for every new writing route to the live-writes ledger as unclassified, for its builder to choose.
.PHONY: live-writes
live-writes:
	go test ./server/cmd -run TestLiveWrites -update-live-writes

clean:
	rm -rf $(BIN_DIR) server/webui/dist
