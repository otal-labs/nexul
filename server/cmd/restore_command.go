package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/backups"
	"github.com/otal-labs/nexul/internal/platform/config"
	"github.com/otal-labs/nexul/internal/platform/storage"
)

const restoreUsage = "usage: nexul-server restore [--yes] [--db <path>] <backup file>"

// restoreCommand checks the backup file and stages it to replace the database at the next start (ADR 0229). It
// changes nothing live itself, so it is safe beside a running server: `nexul server restore` then restarts it.
func restoreCommand(args []string, in io.Reader, out io.Writer) error {
	fs := flag.NewFlagSet("restore", flag.ContinueOnError)
	fs.SetOutput(out)
	yes := fs.Bool("yes", false, "stage the copy without asking")
	dbPath := fs.String("db", "", "the database the copy replaces; NEXUL_DB_PATH when left out")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New(restoreUsage)
	}
	if *dbPath == "" {
		cfg, err := config.Load()
		if err != nil {
			return err
		}
		*dbPath = cfg.DBPath
	}
	cp, err := storage.PrepareRestore(context.Background(), *dbPath, fs.Arg(0))
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintf(out, "%s passed its checks: %d bytes, schema %s.\n"+ //nolint:errcheck // terminal writes have nowhere to report failure
		"Restoring it replaces everything in %s at the server's next start.\n"+
		"The database it replaces is moved into %s, not deleted.\n",
		fs.Arg(0), cp.Size, cp.SchemaVersion, *dbPath, filepath.Join(filepath.Dir(*dbPath), "backups")) // best-effort: the prompt below still decides
	if !*yes {
		if err := confirmRestore(in, out); err != nil {
			_ = os.Remove(cp.Path) //nolint:errcheck // best-effort: the next restore overwrites a leftover copy
			return err
		}
	}
	req := backups.RestoreRequest{Name: filepath.Base(fs.Arg(0)), SHA256: cp.SHA256, RequestedAt: time.Now().UTC()}
	if err := storage.StageRestore(context.Background(), *dbPath, cp.Path, req); err != nil {
		return err
	}
	_, _ = fmt.Fprintln(out, "Staged. The server swaps it in the next time it starts.") //nolint:errcheck // best-effort: the exit code says it worked
	return nil
}

func confirmRestore(in io.Reader, out io.Writer) error {
	_, _ = fmt.Fprint(out, "Type restore to go on: ") //nolint:errcheck // best-effort: an unseen prompt reads as a refusal below
	answer, _ := bufio.NewReader(in).ReadString('\n') //nolint:errcheck // a closed input reads as an empty answer, which is a refusal
	if strings.TrimSpace(answer) != "restore" {
		return errors.New("restore cancelled; nothing was changed")
	}
	return nil
}
