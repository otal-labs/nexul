package install

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/otal-labs/nexul/internal/platform/osfile"
)

// The kinds of unit a machine runs.
const (
	kindServer      = "server"
	kindLogs        = "logs"
	kindRunner      = "runner"
	kindAutomations = "automations"
)

// serviceUser is the Linux system user the server, OpenObserve and automations hosts run as.
const serviceUser = "nexul"

var hostNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)

// Unit is one Nexul service on this machine. Its record, unit.json in the unit's own directory, is how status,
// upgrade, uninstall and the Windows service host find it again.
type Unit struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
	// Host is a runner's or automations host's name; empty for the server and OpenObserve.
	Host    string            `json:"host,omitempty"`
	Version string            `json:"version"`
	Dir     string            `json:"dir"`
	Exec    string            `json:"exec"`
	WorkDir string            `json:"work_dir,omitempty"`
	Env     map[string]string `json:"env"`
	// User is the Linux account the unit runs as; empty is root.
	User string `json:"user,omitempty"`
	// Foreground marks a computer's runner that `nexul run computer` runs, with no service manager (ADR 0163).
	Foreground bool `json:"foreground,omitempty"`
	// T3 is the command line the supervisor runs T3 Code with; empty when T3 Code is left to its person.
	T3 []string `json:"t3,omitempty"`
	// Pending says the record is ahead of the service, which has not restarted on it yet.
	Pending bool `json:"pending,omitempty"`
	// Installing says the install that made this host never got to the end, so nothing has run on its settings yet.
	Installing bool `json:"installing,omitempty"`
}

// unitName is the service name for a kind: nexul-server, nexul-openobserve, nexul-runner-<host>.
func unitName(kind, host string) string {
	if kind == kindServer {
		return "nexul-server"
	}
	if kind == kindLogs {
		return "nexul-openobserve"
	}
	return "nexul-" + kind + "-" + host
}

// unitDir is the unit's own directory: <root>/server, <root>/openobserve, <root>/runner-<host>.
func (h *Host) unitDir(name string) string {
	return filepath.Join(h.Paths.UnitRoot, strings.TrimPrefix(name, "nexul-"))
}

// binaryFor is the release binary a kind runs, which is also its file name in the unit directory.
func binaryFor(kind string) string {
	if kind == kindLogs {
		return "openobserve"
	}
	return "nexul-" + kind
}

func (h *Host) exeName(binary string) string {
	if h.GOOS == "windows" {
		return binary + ".exe"
	}
	return binary
}

// newUnit lays out a unit in its own directory, running its kind's binary from there.
func (h *Host) newUnit(kind, host, version string) Unit {
	name := unitName(kind, host)
	dir := h.unitDir(name)
	return Unit{Name: name, Kind: kind, Host: host, Version: version, Dir: dir, WorkDir: dir,
		Exec: filepath.Join(dir, h.exeName(binaryFor(kind))), Env: map[string]string{}}
}

func (u Unit) envFile() string { return filepath.Join(u.Dir, "env") }

// describe is the unit's human name, used as the service's description.
func (u Unit) describe() string {
	if u.Kind == kindServer {
		return "Nexul server"
	}
	if u.Kind == kindLogs {
		return "Nexul logs (OpenObserve)"
	}
	if u.Kind == kindRunner {
		return "Nexul runner " + u.Host
	}
	if u.Kind == kindComputer {
		return "Nexul computer runner"
	}
	return "Nexul automations host " + u.Host
}

// onlyOne takes this machine's services for one nexul command, named as to whoever is refused meanwhile. The system
// lets go of them with the process, so a command that was killed never keeps the next one out.
func (h *Host) onlyOne(ctx context.Context, as string) (release func(), err error) {
	if err := os.MkdirAll(h.Paths.UnitRoot, 0o755); err != nil {
		return nil, fmt.Errorf("create %s: %w", h.Paths.UnitRoot, err)
	}
	ctx, cancel := context.WithTimeout(ctx, onlyOneWait)
	defer cancel()
	lock, err := osfile.Acquire(ctx, h.lockPath(), as)
	if held := (*osfile.HeldError)(nil); errors.As(err, &held) {
		return nil, fmt.Errorf("%s is changing this machine's services; run this again when it is done", held.By)
	}
	if err != nil {
		return nil, err
	}
	return sync.OnceFunc(func() {
		_ = lock.Release() //nolint:errcheck // closing a file; the process ending lets go of it anyway
	}), nil
}

func (h *Host) lockPath() string { return filepath.Join(h.Paths.UnitRoot, "nexul.lock") }

// onlyOneWait covers the moment a command that starts itself again outside its service still holds the services.
const onlyOneWait = 5 * time.Second

// saveUnit writes the unit's env file and record, both 0600 because the env holds its secrets.
func (h *Host) saveUnit(u Unit) error {
	if err := os.MkdirAll(u.Dir, 0o755); err != nil {
		return fmt.Errorf("create %s: %w", u.Dir, err)
	}
	if err := writeEnvFile(u.envFile(), u.Env); err != nil {
		return err
	}
	data, err := json.MarshalIndent(u, "", "  ")
	if err != nil {
		return fmt.Errorf("encode %s: %w", u.Name, err)
	}
	if err := osfile.WriteFile(filepath.Join(u.Dir, "unit.json"), data, 0o600); err != nil {
		return fmt.Errorf("write %s record: %w", u.Name, err)
	}
	return nil
}

// apply saves the unit and restarts its service on it. The record is pending until then, so a command cut short in
// between is finished by the next one instead of being taken for done. It does all that a half-made host still lacks, so
// whichever command comes first finishes the install.
func (h *Host) apply(ctx context.Context, u Unit) error {
	u.Pending = true
	if err := h.saveUnit(u); err != nil {
		return err
	}
	if u.Installing {
		if err := h.handOver(ctx, u); err != nil {
			return err
		}
	}
	if err := h.services().install(ctx, u); err != nil {
		return err
	}
	u.Pending, u.Installing = false, false
	return h.saveUnit(u)
}

// unitRuns reports whether the service manager has the unit's service up.
func (h *Host) unitRuns(ctx context.Context, u Unit) bool {
	state := h.services().state(ctx, u)
	return state == "active" || state == "running"
}

// loadUnit reads one unit's record; nil, nil when no unit by that name is installed.
func (h *Host) loadUnit(name string) (*Unit, error) {
	data, err := os.ReadFile(filepath.Join(h.unitDir(name), "unit.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s record: %w", name, err)
	}
	var u Unit
	if err := json.Unmarshal(data, &u); err != nil {
		return nil, fmt.Errorf("read %s record: %w", name, err)
	}
	return &u, nil
}

// loadUnits is every unit the server's commands look after: the server, OpenObserve, then runners and automations hosts by
// name. On a Mac a computer's runner lies in the same folder (ADR 0163); it updates itself, and is its person's to remove.
func (h *Host) loadUnits() ([]Unit, error) { return h.unitsBut(h.unitDir(computerUnit)) }

// everyUnit is loadUnits with a computer's runner that lies beside them, last.
func (h *Host) everyUnit() ([]Unit, error) { return h.unitsBut("") }

// unitsBut is every unit but the one in skipped, whose record is not even read: a broken one is no reason to stop.
func (h *Host) unitsBut(skipped string) ([]Unit, error) {
	records, err := filepath.Glob(filepath.Join(h.Paths.UnitRoot, "*", "unit.json"))
	if err != nil {
		return nil, fmt.Errorf("list units: %w", err)
	}
	records = slices.DeleteFunc(records, func(rec string) bool { return filepath.Dir(rec) == skipped })
	units := make([]Unit, 0, len(records))
	for _, rec := range records {
		u, err := h.loadUnit("nexul-" + filepath.Base(filepath.Dir(rec)))
		if err != nil {
			return nil, err
		}
		units = append(units, *u)
	}
	order := map[string]int{kindServer: 0, kindLogs: 1, kindRunner: 2, kindAutomations: 3, kindComputer: 4}
	slices.SortFunc(units, func(a, b Unit) int {
		if d := order[a.Kind] - order[b.Kind]; d != 0 {
			return d
		}
		return strings.Compare(a.Name, b.Name)
	})
	return units, nil
}
