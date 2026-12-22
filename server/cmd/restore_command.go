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
	"github.com/otal-labs/nexul/internal/platform/osfile"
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
	src, err := openAsWhoever(fs.Arg(0), filepath.Dir(*dbPath))
	if err != nil {
		return err
	}
	cp, err := storage.PrepareRestore(context.Background(), *dbPath, src)
	if err := errors.Join(err, src.Close()); err != nil {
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

// openAsWhoever opens the backup at path and leaves the process running as the owner of dataDir. Root may restore a file
// only root can read. One in the server's own data folder is opened as the server's user, who could have left a link
// to any other file there, and would find it copied to where it can read it.
func openAsWhoever(path, dataDir string) (*storage.BackupFile, error) {
	inside, err := leadsInto(path, dataDir)
	if err != nil {
		return nil, err
	}
	if inside {
		if err := osfile.ActAsOwner(dataDir); err != nil {
			return nil, err
		}
		return storage.OpenBackup(path)
	}
	src, err := storage.OpenBackup(path)
	if err != nil {
		return nil, err
	}
	if err := osfile.ActAsOwner(dataDir); err != nil {
		return nil, errors.Join(err, src.Close())
	}
	return src, nil
}

// leadsInto reports whether path, or a link it goes through, is in dir.
func leadsInto(path, dir string) (bool, error) {
	real, err := filepath.EvalSymlinks(dir)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil // a folder yet to be made holds nothing
	}
	if err != nil {
		return false, fmt.Errorf("find %s: %w", dir, err)
	}
	next, err := filepath.Abs(path)
	if err != nil {
		return false, err
	}
	dir, err = filepath.Abs(dir)
	if err != nil {
		return false, err
	}
	for range 40 { // as many links as the kernel follows
		for p := next; p != filepath.Dir(p); p = filepath.Dir(p) {
			if p == dir || p == real {
				return true, nil
			}
		}
		link := throughFirstLink(next)
		if link == "" {
			return false, nil
		}
		next = link
	}
	return false, fmt.Errorf("%s goes through too many links", path)
}

// throughFirstLink is path with the first link on it replaced by what that points at, "" when there is none.
func throughFirstLink(path string) string {
	parts := strings.Split(path, string(filepath.Separator))
	for i := range parts {
		upTo := strings.Join(parts[:i+1], string(filepath.Separator))
		target, err := os.Readlink(upTo)
		if err != nil {
			continue
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(filepath.Dir(upTo), target)
		}
		return filepath.Join(append([]string{target}, parts[i+1:]...)...)
	}
	return ""
}

func confirmRestore(in io.Reader, out io.Writer) error {
	_, _ = fmt.Fprint(out, "Type restore to go on: ") //nolint:errcheck // best-effort: an unseen prompt reads as a refusal below
	answer, _ := bufio.NewReader(in).ReadString('\n') //nolint:errcheck // a closed input reads as an empty answer, which is a refusal
	if strings.TrimSpace(answer) != "restore" {
		return errors.New("restore cancelled; nothing was changed")
	}
	return nil
}
