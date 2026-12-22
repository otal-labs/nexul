package storage

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
)

// backupPrefix names every snapshot Backup writes, so PruneBackups and the downgrade guard can find them.
const backupPrefix = "nexul-"

// snapshotName is the name Backup gives a snapshot. A backup downloaded from the bucket has the instance's id before its
// version, and putting one in the same folder does not make it a snapshot of this database.
var snapshotName = regexp.MustCompile(`^nexul-(v[^/]*|dev)-\d{8}T\d{6}\.db$`)

// snapshotNames lists the snapshots Backup wrote to dir, oldest first.
func snapshotNames(dir string) ([]string, error) {
	names, err := databaseNames(dir, backupPrefix)
	return slices.DeleteFunc(names, func(name string) bool { return !snapshotName.MatchString(name) }), err
}

// Backup snapshots db to <dir>/nexul-<version>-<UTC yyyymmddTHHMMSS>.db via VACUUM INTO, written to a
// ".tmp" path and renamed into place on success so a crash mid-snapshot never leaves a partial file at the final
// name. Returns the final path.
func Backup(db *sql.DB, dir, version string) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("create backup dir: %w", err)
	}
	name := fmt.Sprintf("%s%s-%s.db", backupPrefix, version, time.Now().UTC().Format("20060102T150405"))
	final := filepath.Join(dir, name)
	tmp := final + ".tmp"
	if err := os.RemoveAll(tmp); err != nil {
		return "", fmt.Errorf("clear stale backup tmp: %w", err)
	}
	// VACUUM INTO cannot run inside a transaction and refuses to write to a path that already exists.
	if _, err := db.Exec("VACUUM INTO ?", tmp); err != nil {
		return "", fmt.Errorf("vacuum into %s: %w", tmp, err)
	}
	if err := os.Rename(tmp, final); err != nil {
		return "", fmt.Errorf("finalize backup %s: %w", final, err)
	}
	return final, nil
}

// PruneBackups deletes every backup in dir except the newest keep, by the time each was taken. latest is the one just
// taken: it counts as the newest even when the clock has been set back since the others.
func PruneBackups(dir string, keep int, latest string) error {
	names, err := snapshotNames(dir)
	if err != nil {
		return err
	}
	if i := slices.Index(names, latest); i >= 0 {
		names = append(slices.Delete(names, i, i+1), latest)
	}
	if len(names) <= keep {
		return nil
	}
	for _, n := range names[:len(names)-keep] {
		if err := os.Remove(filepath.Join(dir, n)); err != nil {
			return fmt.Errorf("remove old backup %s: %w", n, err)
		}
	}
	return nil
}

// newestBackupPath returns the newest backup's full path, or "" when dir has none.
func newestBackupPath(dir string) string {
	names, err := snapshotNames(dir)
	if err != nil || len(names) == 0 {
		return ""
	}
	return filepath.Join(dir, names[len(names)-1])
}

// databaseNames lists the databases in dir named with one of prefixes, oldest first. Age is the time in the name, never
// the name itself: a version sorts as text, so "v0.3.110" comes before "v0.3.99".
func databaseNames(dir string, prefixes ...string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read backup dir: %w", err)
	}
	taken := map[string]time.Time{}
	var names []string
	for _, e := range entries {
		named := func(prefix string) bool { return strings.HasPrefix(e.Name(), prefix) }
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".db") || !slices.ContainsFunc(prefixes, named) {
			continue
		}
		names = append(names, e.Name())
		taken[e.Name()] = snapshotTime(e)
	}
	sort.Slice(names, func(i, j int) bool {
		a, b := taken[names[i]], taken[names[j]]
		if a.Equal(b) {
			return names[i] < names[j]
		}
		return a.Before(b)
	})
	return names, nil
}

// freeName is a name for a database set aside in dir now. The time in it moves on past names already taken, so setting
// one database aside never overwrites another.
func freeName(dir, prefix string) string {
	for at := time.Now().UTC(); ; at = at.Add(time.Second) {
		if name := prefix + at.Format("20060102T150405") + ".db"; !exists(filepath.Join(dir, name)) {
			return name
		}
	}
}

// stampOf is the UTC stamp that ends a database's name, zero for a name that carries none.
func stampOf(name string) time.Time {
	stem := strings.TrimSuffix(name, ".db")
	at, err := time.Parse("20060102T150405", stem[strings.LastIndex(stem, "-")+1:])
	if err != nil {
		return time.Time{}
	}
	return at
}

// snapshotTime is when a snapshot was taken: the UTC stamp that ends its name, or the file's modification time for
// a name that carries none.
func snapshotTime(e os.DirEntry) time.Time {
	if at := stampOf(e.Name()); !at.IsZero() {
		return at
	}
	info, err := e.Info()
	if err != nil {
		return time.Time{}
	}
	return info.ModTime()
}
