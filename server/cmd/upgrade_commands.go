package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"time"

	"github.com/otal-labs/nexul/internal/platform/config"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/version"
)

const (
	rehearseUsage = "usage: nexul-server rehearse [--db <path>]"
	rollbackUsage = "usage: nexul-server rollback [--db <path>]"
)

// rehearseCommand migrates a copy of the database as this release would at its start. nexul upgrade runs it with the
// new release before it stops the one in service, so a migration that fails leaves the instance running.
func rehearseCommand(args []string, out io.Writer) error {
	dbPath, err := dbFlag("rehearse", rehearseUsage, args, out)
	if err != nil {
		return err
	}
	r, err := storage.Rehearse(context.Background(), dbPath, version.Version)
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintf(out, "%d migrations ran on a copy in %s\n", r.Applied, r.Took.Round(100*time.Millisecond)) // best-effort: the exit code says it worked
	for _, v := range r.Violations {
		_, _ = fmt.Fprintf(out, "warning: %s\n", v) // a rule broken before the upgrade must not stop the one that may repair it
	}
	return nil
}

// rollbackCommand puts back the database from before an upgrade whose new release never came up. nexul upgrade runs
// it with that release's binary once the server is stopped, then starts the release from before.
func rollbackCommand(args []string, out io.Writer) error {
	dbPath, err := dbFlag("rollback", rollbackUsage, args, out)
	if err != nil {
		return err
	}
	keptAs, err := storage.RollBackUpgrade(dbPath)
	if err != nil {
		return err
	}
	if keptAs == "" {
		_, _ = fmt.Fprintln(out, "the upgrade changed nothing in the database") // best-effort: the exit code says it worked
		return nil
	}
	_, _ = fmt.Fprintf(out, "put back the database from before the upgrade; the one it replaced is kept as %s\n", // best-effort: the exit code says it worked
		filepath.Join(filepath.Dir(dbPath), "backups", keptAs))
	return nil
}

// dbFlag reads a command's only flag, --db, which falls back to NEXUL_DB_PATH.
func dbFlag(name, usage string, args []string, out io.Writer) (string, error) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(out)
	dbPath := fs.String("db", "", "the database; NEXUL_DB_PATH when left out")
	if err := fs.Parse(args); err != nil {
		return "", err
	}
	if fs.NArg() != 0 {
		return "", errors.New(usage)
	}
	if *dbPath != "" {
		return *dbPath, nil
	}
	cfg, err := config.Load()
	if err != nil {
		return "", err
	}
	return cfg.DBPath, nil
}
