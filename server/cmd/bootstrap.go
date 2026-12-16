package main

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"path/filepath"

	"github.com/otal-labs/nexul/internal/backups"
	"github.com/otal-labs/nexul/internal/platform/config"
	"github.com/otal-labs/nexul/internal/platform/crypto"
	"github.com/otal-labs/nexul/internal/platform/eventbus/inprocess"
	"github.com/otal-labs/nexul/internal/platform/logging"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/version"
	"github.com/otal-labs/nexul/internal/runner"
)

// mustLoadConfig loads the server config from the environment, exiting on failure.
func mustLoadConfig() *config.Config {
	cfg, err := config.Load()
	if err != nil {
		fail(err)
	}
	return cfg
}

// bootstrapStore swaps in a staged restore, opens the SQLite database, runs migrations, and derives the at-rest
// encryption key. restored is how the swap went, nil when none was staged.
func bootstrapStore(cfg *config.Config, logger *slog.Logger, gate *startGate) (store *storage.Store, encKey []byte, restored *backups.RestoreOutcome) {
	backupDir := filepath.Join(filepath.Dir(cfg.DBPath), "backups")
	// Before the database is opened, so no connection holds the file a restore replaces (ADR 0229).
	restored, err := storage.ApplyPendingRestore(context.Background(), cfg.DBPath, backupDir)
	if err != nil {
		fail(fmt.Errorf("apply the staged restore: %w", err))
	}
	db, err := storage.OpenDB(cfg.DBPath)
	if err != nil {
		fail(fmt.Errorf("open db: %w", err))
	}
	applied, err := storage.MigrateWithBackup(db, backupDir, version.Version, gate.migrating)
	if err != nil {
		fail(fmt.Errorf("migrate db: %w", err))
	}
	if applied > 0 {
		gate.say("Compacting the database")
		compactAfterUpgrade(db, logger)
	}
	encKey = crypto.DeriveKey(cfg.AuthSecret)
	store = storage.New(db, encKey)
	if err := store.Stacks.SealStackSecrets(context.Background()); err != nil {
		fail(fmt.Errorf("seal stack secrets: %w", err))
	}
	return store, encKey, restored
}

// compactAfterUpgrade gives back the space the upgrade's migrations freed. A failure costs only disk, so the server
// still starts.
func compactAfterUpgrade(db *sql.DB, logger *slog.Logger) {
	freed, err := storage.Compact(context.Background(), db)
	if err != nil {
		logger.Warn("compact the database after the upgrade failed", "error", err)
		return
	}
	if freed > 0 {
		logger.Info("compacted the database after the upgrade", "freed_bytes", freed)
	}
}

// recordRestore tells the instance how the swap at start went, once the database it left is open.
func recordRestore(ctx context.Context, svc *backups.Service, restored *backups.RestoreOutcome, logger *slog.Logger) {
	if restored == nil {
		return
	}
	logger.Warn("restore staged before this start", "name", restored.Name, "kept_as", restored.KeptAs, "refused", restored.Error)
	if err := svc.RecordRestore(ctx, *restored); err != nil {
		logger.Warn("record the restore failed", "error", err)
	}
}

// bootstrapBus constructs the in-process event bus wired to the store's dedupe and dead-letter tables.
func bootstrapBus(logger *slog.Logger, store *storage.Store) *inprocess.Bus {
	return inprocess.New(inprocess.Options{
		Logger:          logger,
		DedupeStore:     store.ProcessedEvents,
		DeadLetterStore: store.DeadLetters,
	})
}

// resolvePendingUpgrade applies the boot-time instance-upgrade resolution: called from
// startBackgroundWorkers once runnerSvc exists, after bootstrapStore already ran the migrations this depends on.
// There is no runner callback confirming a stack survived its own restart, so the booted version is the only
// signal — a matching pending/started record completes, anything else unresolved past 15 minutes fails.
func resolvePendingUpgrade(ctx context.Context, runnerSvc *runner.Service, logger *slog.Logger) {
	if err := runnerSvc.ResolvePendingUpgrade(ctx); err != nil {
		logger.Warn("resolve pending instance upgrade failed", "error", err)
	}
}

// logStore is where the server's logs and its play traces go: the instance's bundled OpenObserve, when it has one.
func logStore(cfg *config.Config) logging.OTLP {
	return logging.OTLP{Endpoint: cfg.OTLPEndpoint, User: cfg.OTLPUser, Token: cfg.OTLPToken, Stream: "nexul", Service: "nexul-server"}
}
