package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/otal-labs/nexul/internal/access"
	"github.com/otal-labs/nexul/internal/harness"
	"github.com/otal-labs/nexul/internal/platform/config"
	"github.com/otal-labs/nexul/internal/platform/crypto"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus/inprocess"
	"github.com/otal-labs/nexul/internal/platform/eventbus/outbox"
	"github.com/otal-labs/nexul/internal/platform/identity"
	"github.com/otal-labs/nexul/internal/platform/storage"
	"github.com/otal-labs/nexul/internal/platform/storage/testutil/migrated"
)

// The simulation (ADR 0305): one seed makes one long random sequence of use-case calls by a fixed cast, run over the
// server's own wiring on a virtual clock, with every rule in simRules checked against a small model after each step. A
// broken rule prints its seed and the shortest sequence that still breaks it, ready to paste into simRegressions.
//
//	go test ./server/cmd -run TestSimulation_FixedSeeds -sim.seeds=1:5000 -sim.steps=2000 -sim.procs=16
var (
	simSeeds = flag.String("sim.seeds", "", "seeds to run as from:to (to excluded), instead of the fixed list")
	simSteps = flag.Int("sim.steps", 150, "operations each seed runs")
	simProcs = flag.Int("sim.procs", 1, "worker processes the seed range is split across")
	simOnly  = flag.String("sim.only", "", "comma-separated op kinds to draw from, every kind when empty")
	simDB    = flag.String("sim.db", "", "a database file each run starts from a copy of, instead of an empty one; its cast, roles and rules are the data's own")
	simKey   = flag.String("sim.secret", "0123456789abcdef0123456789abcdef", "the auth secret the -sim.db data was sealed with")
)

// simFixedSeeds run in the normal suite.
var simFixedSeeds = []uint64{1, 2, 3, 4}

// simOp is one step: what happens, who does it, and two numbers the step reads as indexes into what exists by then, so
// a sequence stays runnable when a shrink drops the steps before it.
type simOp struct {
	Kind  string
	Actor int
	A, B  int
}

func (o simOp) String() string {
	return fmt.Sprintf(`{Kind: %q, Actor: %d, A: %d, B: %d},`, o.Kind, o.Actor, o.A, o.B)
}

// simOpDef is one kind of step: how often it is drawn and what it does to the world.
type simOpDef struct {
	kind   string
	weight int
	run    func(w *simWorld, a simActor, op simOp)
}

// simOpDefs is every kind of step, each domain's file adding its own.
func simOpDefs() []simOpDef {
	var all []simOpDef
	for _, defs := range [][]simOpDef{simClockOps, simTicketOps, simPlayOps, simStrangerOps, simDocOps, simMemoryOps, simMemoryReadOps, simTestOps, simPermOps, simCapOps, simAskOps} {
		all = append(all, defs...)
	}
	return all
}

var simOpsByKind = sync.OnceValue(func() map[string]simOpDef {
	out := map[string]simOpDef{}
	for _, d := range simOpDefs() {
		out[d.kind] = d
	}
	return out
})

// simViolation is a rule the world broke, and the step it broke at.
type simViolation struct {
	Rule   string
	Detail string
	Step   int
}

func (v *simViolation) String() string {
	return fmt.Sprintf("%s at step %d: %s", v.Rule, v.Step, v.Detail)
}

// simWorld is one run: the wired server, its cast, and the model of what must hold.
type simWorld struct {
	t      *testing.T
	ctx    context.Context
	svc    *coreServices
	store  *storage.Store
	db     *sql.DB
	actors []simActor
	turns  *simTurns
	// workspace and project are where the cast works; key seals what the store keeps secret; old are the tickets the
	// starting data already had more than one run going on.
	workspace, project, channel string
	key                         []byte
	old                         map[string]bool
	// mailTo, intakeSite and boardSite are the doors a stranger comes in by; unfenced is the first prompt that carried
	// a stranger's text outside markers.
	mailTo, intakeSite, boardSite string
	unfenced                      atomic.Pointer[string]
	// promptWords are the memory words the prompts of this step held.
	promptMu    sync.Mutex
	promptWords []string
	m           *simModel
	step        int
	bad         *simViolation
}

// violate records the first rule broken; later ones are its fallout.
func (w *simWorld) violate(rule, format string, args ...any) {
	if w.bad == nil {
		w.bad = &simViolation{Rule: rule, Detail: fmt.Sprintf(format, args...), Step: w.step}
	}
}

// now is the virtual clock.
func (w *simWorld) now() time.Time { return time.Now().UTC() }

// settle lets every consumer, relay and timer loop finish what the last step started.
func (w *simWorld) settle() { synctest.Wait() }

// classified refuses an error no adapter can map: a use-case answers a caller with one of the known refusals.
func (w *simWorld) classified(what string, err error) {
	if err == nil {
		return
	}
	for _, known := range []error{apperrs.ErrNotFound, apperrs.ErrForbidden, apperrs.ErrConflict, apperrs.ErrInvalid, apperrs.ErrUnauthorized, apperrs.ErrRateLimited} {
		if errors.Is(err, known) {
			return
		}
	}
	w.violate("a use-case refuses with a known error", "%s: %v", what, err)
}

// simRefused reports a refusal for lack of access: forbidden, or not found for what the caller may not know exists.
func simRefused(err error) bool {
	return errors.Is(err, apperrs.ErrForbidden) || errors.Is(err, apperrs.ErrNotFound) || errors.Is(err, apperrs.ErrUnauthorized)
}

// pick is the item an op's number names among those that exist, nil when there are none.
func pick[T any](items []*T, n int) *T {
	if len(items) == 0 {
		return nil
	}
	return items[n%len(items)]
}

var simClockOps = []simOpDef{
	{kind: "wait", weight: 6, run: func(w *simWorld, _ simActor, op simOp) {
		spans := []time.Duration{time.Second, time.Minute, 9 * time.Minute, 31 * time.Minute, 2 * time.Hour, 25 * time.Hour}
		time.Sleep(spans[op.A%len(spans)])
	}},
}

func newSimWorld(t *testing.T) *simWorld {
	t.Helper()
	// On memory when the host has it: a commit's fsync on a disk every other test run shares takes longer than the step.
	dir := t.TempDir()
	if shm, err := os.MkdirTemp("/dev/shm", "nexul-sim-"); err == nil {
		t.Cleanup(func() { _ = os.RemoveAll(shm) }) //nolint:errcheck // a close error says nothing about what the test checks
		dir = shm
	}
	path := filepath.Join(dir, "sim.db")
	key, secret := []byte(*simKey), *simKey
	if *simDB == "" {
		migrated.Copy(t, path)
	}
	if *simDB != "" {
		simCopy(t, *simDB, path)
		key = crypto.DeriveKey(secret)
	}
	db, err := storage.OpenDB(path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() }) //nolint:errcheck // a close error says nothing about what the test checks
	// The pool retires a connection after five minutes, which under a clock that jumps hours reopens one on every step.
	db.SetConnMaxLifetime(0)
	store := storage.New(db, key)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	bus := inprocess.New(inprocess.Options{Logger: logger, DedupeStore: store.ProcessedEvents, DeadLetterStore: store.DeadLetters})
	cfg := &config.Config{DBPath: filepath.Join(t.TempDir(), "nexul.db"), HTTPAddr: "127.0.0.1:0", AuthSecret: secret}
	svc := wireCoreServices(cfg, store, key, bus, logger)
	ctx, stop := context.WithCancel(context.Background())
	w := &simWorld{t: t, ctx: ctx, svc: svc, store: store, db: db, key: key, m: &simModel{}}
	w.fakeHarness()
	// The cast is written before any loop runs: a write past the store's one-writer lock beside a loop's own leaves that
	// loop in SQLite's busy wait, which a virtual clock never ends.
	if *simDB == "" {
		w.seedCast()
		w.loadModel()
	}
	if *simDB != "" {
		require.NoError(t, storage.Migrate(db))
		// The bubble's clock starts in 2000: move it past the data's newest row, or every stored time is in the future.
		var newest int64
		require.NoError(t, db.QueryRow(`SELECT MAX(created_at) FROM tickets`).Scan(&newest))
		time.Sleep(time.Until(time.Unix(newest, 0).Add(24 * time.Hour)))
		w.adoptCast()
	}
	wireDomainEventSubscriptions(ctx, bus, svc)
	wireLiveHubAndAgent(ctx, bus, store, svc, logger)
	go svc.ticketsSvc.RunClaimExpiry(ctx, store.CommitsTo(storage.ClaimExpiryWrites...).Next, logger)
	// As startOutboxRelay, without the five-second fallback poll: a day of virtual time would spend itself polling.
	relay := outbox.NewRelay(store.Outbox, bus, outbox.RelayConfig{Wake: store.CommitsTo(storage.OutboxRelayWrites...).Next, Logger: logger, Interval: 1000 * time.Hour})
	go func() { _ = relay.Run(ctx) }() //nolint:errcheck // it returns only once the test cancels its context
	t.Cleanup(func() {
		// A run outlives the request that started it, and one ending may start the next in the queue: stop the queue,
		// then end turns until none is left open.
		stop()
		synctest.Wait()
		for w.turns.end(0, harness.TurnInterrupted) {
			synctest.Wait()
		}
		_ = bus.Close() //nolint:errcheck // a close error says nothing about what the test checks
	})
	w.settle()
	w.seedPlays()
	w.seedStrangers()
	w.seedDocs()
	w.seedAsks()
	w.settle()
	w.baseline()
	simRuleCaps(w)
	return w
}

// simCopy copies the starting database, with its write-ahead log when it has one.
func simCopy(t *testing.T, from, to string) {
	t.Helper()
	for _, suffix := range []string{"", "-wal"} {
		in, err := os.Open(from + suffix)
		if err != nil && suffix != "" {
			continue
		}
		require.NoError(t, err)
		out, err := os.Create(to + suffix)
		require.NoError(t, err)
		_, err = io.Copy(out, in)
		require.NoError(t, errors.Join(err, in.Close(), out.Close()))
	}
}

// baseline notes what the starting data already breaks, so a rule reports only what the steps broke.
func (w *simWorld) baseline() {
	rows, err := w.db.Query(`SELECT target_id FROM play_trails WHERE target_type = 'ticket' AND state IN ('starting', 'running', 'waiting') GROUP BY target_id HAVING COUNT(*) > 1`)
	require.NoError(w.t, err)
	w.old = map[string]bool{}
	for rows.Next() {
		var id string
		require.NoError(w.t, rows.Scan(&id))
		w.old[id] = true
	}
	require.NoError(w.t, rows.Err())
	require.NoError(w.t, rows.Close())
	if len(w.old) > 0 {
		w.t.Logf("the starting data holds %d tickets with more than one run going", len(w.old))
	}
}

// as is a request by a: its own access memo, as every request has.
func (w *simWorld) as(a simActor) context.Context {
	ctx := access.WithMemo(identity.WithActor(w.ctx, a.actor), w.svc.accessSvc.NewMemo())
	if a.wrap != nil {
		ctx = a.wrap(ctx)
	}
	return ctx
}

// simRun plays ops on a fresh world and returns the first rule broken, nil when none was.
func simRun(t *testing.T, ops []simOp) (bad *simViolation) {
	t.Helper()
	kinds := simOpsByKind()
	synctest.Test(t, func(t *testing.T) {
		w := newSimWorld(t)
		for i, op := range ops {
			w.step = i
			w.stepOnce(kinds[op.Kind], op)
			if w.bad != nil {
				break
			}
		}
		bad = w.bad
		if testing.Verbose() {
			t.Logf("%d steps left %d tickets, %d docs, %d memories and %d turns started", len(ops), len(w.m.tickets), len(w.m.docs), len(w.m.memories), w.turns.n)
		}
	})
	return bad
}

func (w *simWorld) stepOnce(def simOpDef, op simOp) {
	defer func() {
		if r := recover(); r != nil {
			w.violate("no use-case panics", "%s: %v\n%s", op.Kind, r, debug.Stack())
		}
	}()
	if def.run == nil {
		return
	}
	def.run(w, w.actors[op.Actor%len(w.actors)], op)
	w.settle()
	for _, rule := range simRules {
		rule(w)
	}
}

// simGenerate draws n steps from seed, each kind as often as its weight says.
func simGenerate(seed uint64, n int) []simOp {
	defs := simOpDefs()
	if *simOnly != "" {
		keep := strings.Split(*simOnly, ",")
		kept := defs[:0:0]
		for _, d := range defs {
			for _, k := range keep {
				if strings.HasPrefix(d.kind, k) {
					kept = append(kept, d)
				}
			}
		}
		defs = kept
	}
	total := 0
	for _, d := range defs {
		total += d.weight
	}
	rng := rand.New(rand.NewPCG(seed, 0x51ed))
	ops := make([]simOp, 0, n)
	for range n {
		at := rng.IntN(total)
		for _, d := range defs {
			if at < d.weight {
				ops = append(ops, simOp{Kind: d.kind, Actor: rng.IntN(64), A: rng.IntN(1 << 12), B: rng.IntN(1 << 12)})
				break
			}
			at -= d.weight
		}
	}
	return ops
}

// simShrink drops steps while the same rule still breaks, by halves down to single steps, within a budget of replays.
func simShrink(t *testing.T, ops []simOp, rule string) []simOp {
	t.Helper()
	budget := 150
	if *simDB != "" {
		// A replay copies the whole starting database.
		budget = 25
	}
	still := func(try []simOp) bool {
		budget--
		bad := simRun(t, try)
		return bad != nil && bad.Rule == rule
	}
	for chunk := len(ops) / 2; chunk >= 1 && budget > 0; {
		shrunk := false
		for at := 0; at+chunk <= len(ops) && budget > 0; {
			try := append(append([]simOp{}, ops[:at]...), ops[at+chunk:]...)
			if still(try) {
				ops, shrunk = try, true
				continue
			}
			at += chunk
		}
		if chunk == 1 && !shrunk {
			break
		}
		if chunk > 1 {
			chunk /= 2
		}
	}
	return ops
}

// simSeed runs one seed and, on a broken rule, reports it with its shrunk sequence.
func simSeed(t *testing.T, seed uint64, steps int) {
	t.Helper()
	ops := simGenerate(seed, steps)
	bad := simRun(t, ops)
	if bad == nil {
		return
	}
	shrunk := simShrink(t, ops[:bad.Step+1], bad.Rule)
	last := simRun(t, shrunk)
	if last == nil {
		last = bad
	}
	lines := make([]string, len(shrunk))
	for i, op := range shrunk {
		lines[i] = "\t" + op.String()
	}
	t.Errorf("SIM VIOLATION seed %d (%d steps): %s\nshrunk to %d steps:\n%s", seed, steps, last, len(shrunk), strings.Join(lines, "\n"))
}

// TestSimulation_FixedSeeds_BreakNoRule runs the fixed seeds, or with -sim.seeds a range of them: no sequence of
// use-case calls by any of the cast breaks a rule the model holds.
func TestSimulation_FixedSeeds_BreakNoRule(t *testing.T) {
	t.Parallel()
	seeds := simFixedSeeds
	if *simSeeds != "" {
		from, to, err := simSeedRange(*simSeeds)
		require.NoError(t, err)
		if *simProcs > 1 {
			simFanOut(t, from, to, *simProcs)
			return
		}
		seeds = seeds[:0:0]
		for s := from; s < to; s++ {
			seeds = append(seeds, s)
		}
	}
	for _, seed := range seeds {
		t.Run("seed "+strconv.FormatUint(seed, 10), func(t *testing.T) {
			t.Parallel()
			simSeed(t, seed, *simSteps)
		})
	}
}

// TestSimulation_Regressions_StayFixed replays each sequence a seed once broke a rule with.
func TestSimulation_Regressions_StayFixed(t *testing.T) {
	t.Parallel()
	for name, ops := range simRegressions {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if bad := simRun(t, ops); bad != nil {
				t.Fatal(bad.String())
			}
		})
	}
}

func simSeedRange(s string) (from, to uint64, err error) {
	a, b, ok := strings.Cut(s, ":")
	if !ok {
		return 0, 0, fmt.Errorf("-sim.seeds wants from:to, got %q", s)
	}
	if from, err = strconv.ParseUint(a, 10, 64); err != nil {
		return 0, 0, err
	}
	to, err = strconv.ParseUint(b, 10, 64)
	return from, to, err
}

// simFanOut splits the seed range across procs copies of this test binary: the pure-Go SQLite engine's process-wide
// allocator lock keeps one process from using many cores.
func simFanOut(t *testing.T, from, to uint64, procs int) {
	t.Helper()
	span := (to - from + uint64(procs) - 1) / uint64(procs)
	var wg sync.WaitGroup
	for p := range procs {
		lo := from + uint64(p)*span
		hi := min(lo+span, to)
		if lo >= hi {
			break
		}
		wg.Go(func() {
			cmd := exec.Command(os.Args[0], "-test.run=^TestSimulation_FixedSeeds_BreakNoRule$", "-test.parallel=2", "-test.timeout=30m",
				fmt.Sprintf("-sim.seeds=%d:%d", lo, hi), fmt.Sprintf("-sim.steps=%d", *simSteps), "-sim.only="+*simOnly)
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Errorf("seeds %d:%d: %v\n%s", lo, hi, err, out)
			}
		})
	}
	wg.Wait()
}

// simQuery reads every row of query with scan; a failed read breaks "the store answers" and returns false.
func simQuery[T any](w *simWorld, what, query string, scan func(*sql.Rows) (T, error), args ...any) ([]T, bool) {
	rows, err := w.db.Query(query, args...)
	if err != nil {
		w.violate("the store answers", "read %s: %v", what, err)
		return nil, false
	}
	defer func() { _ = rows.Close() }() //nolint:errcheck // a close error says nothing about what the test checks
	var out []T
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			w.violate("the store answers", "scan %s: %v", what, err)
			return nil, false
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		w.violate("the store answers", "read %s: %v", what, err)
		return nil, false
	}
	return out, true
}
