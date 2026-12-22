import { describe, expect, test } from "bun:test";
import type { AutomationTarget, AutomationsApi, RemoteState } from "../src/automations-api.ts";
import { Supervisor } from "../src/supervisor.ts";
import { realClock } from "../src/secret-check.ts";
import { Fingerprinter } from "../src/secret-fingerprints.ts";
import type { SpawnOptions, WorkerFactory, WorkerHandle } from "../src/worker.ts";

const target: AutomationTarget = { id: "a1", name: "Ticket finished", token: "dat_h.a1.x", workspace_id: "ws-1", workspace: "acme" };
const other: AutomationTarget = { id: "a2", name: "PR opened", token: "dat_h.a2.y", workspace_id: "ws-1", workspace: "acme" };
const cfg = { serverUrl: "http://server", timeoutMs: 30_000, heartbeatTimeoutMs: 90_000, memoryMb: 128 };
const noPool = { resolve: async () => ({}) };

function fakeApi(states: RemoteState[]): AutomationsApi {
  let i = 0;
  return {
    fetchAssignments: async () => ({ removed: false, automations: [] }),
    reportManagers: async () => {},
    fetchState: async () => states[Math.min(i++, states.length - 1)] as RemoteState,
  };
}

function fakeWorkers(): WorkerFactory & { spawns: SpawnOptions[]; terminated: string[] } {
  const spawns: SpawnOptions[] = [];
  const terminated: string[] = [];
  return {
    spawns,
    terminated,
    spawn(opts: SpawnOptions): WorkerHandle {
      spawns.push(opts);
      return {
        async terminate() {
          terminated.push(opts.automationId);
        },
      };
    },
  };
}

function state(overrides: Partial<RemoteState> = {}): RemoteState {
  return { enabled: true, configValues: "{}", activeVersionId: "v1", activeCode: "export default {}", ...overrides };
}

describe("Supervisor", () => {
  test("a failed fetch leaves the previous worker running untouched", async () => {
    const workers = fakeWorkers();
    let call = 0;
    const api: AutomationsApi = {
      fetchAssignments: async () => ({ removed: false, automations: [] }),
      reportManagers: async () => {},
      fetchState: async () => {
        call += 1;
        if (call === 2) throw new Error("network blip");
        return state();
      },
    };
    const sup = new Supervisor(api, workers, cfg, noPool);

    await sup.reconcile([target]);
    await sup.reconcile([target]);

    expect(workers.spawns).toHaveLength(1);
    expect(workers.terminated).toHaveLength(0);
  });

  test("skips spawning when enabled but there is no active version yet", async () => {
    const workers = fakeWorkers();
    const sup = new Supervisor(fakeApi([state({ activeCode: null, activeVersionId: null })]), workers, cfg, noPool);

    await sup.reconcile([target]);

    expect(workers.spawns).toHaveLength(0);
  });

  test("spawns a worker with the automation's host-scoped token", async () => {
    const workers = fakeWorkers();
    const sup = new Supervisor(fakeApi([state()]), workers, cfg, noPool);

    await sup.reconcile([target]);

    expect(workers.spawns).toHaveLength(1);
    expect(workers.spawns[0]?.automationId).toBe("a1");
    expect(workers.spawns[0]?.token).toBe("dat_h.a1.x");
  });

  test("does not respawn when nothing changed", async () => {
    const workers = fakeWorkers();
    const sup = new Supervisor(fakeApi([state(), state()]), workers, cfg, noPool);

    await sup.reconcile([target]);
    await sup.reconcile([target]);

    expect(workers.spawns).toHaveLength(1);
  });

  test("respawns when the active version changes", async () => {
    const workers = fakeWorkers();
    const sup = new Supervisor(fakeApi([state({ activeVersionId: "v1" }), state({ activeVersionId: "v2" })]), workers, cfg, noPool);

    await sup.reconcile([target]);
    await sup.reconcile([target]);

    expect(workers.spawns).toHaveLength(2);
    expect(workers.terminated).toEqual(["a1"]);
  });

  test("respawns when the config values change, since the worker got the old ones at hello", async () => {
    const workers = fakeWorkers();
    const sup = new Supervisor(fakeApi([state({ configValues: '{"channel":"a"}' }), state({ configValues: '{"channel":"b"}' })]), workers, cfg, noPool);

    await sup.reconcile([target]);
    await sup.reconcile([target]);

    expect(workers.spawns).toHaveLength(2);
  });

  test("respawns with the new token when the instance hands out another", async () => {
    const workers = fakeWorkers();
    const sup = new Supervisor(fakeApi([state(), state()]), workers, cfg, noPool);

    await sup.reconcile([target]);
    await sup.reconcile([{ ...target, token: "dat_h.a1.rotated" }]);

    expect(workers.terminated).toEqual(["a1"]);
    expect(workers.spawns.map((s) => s.token)).toEqual(["dat_h.a1.x", "dat_h.a1.rotated"]);
  });

  test("terminates the worker when the automation is disabled", async () => {
    const workers = fakeWorkers();
    const sup = new Supervisor(fakeApi([state({ enabled: true }), state({ enabled: false })]), workers, cfg, noPool);

    await sup.reconcile([target]);
    await sup.reconcile([target]);

    expect(workers.spawns).toHaveLength(1);
    expect(workers.terminated).toEqual(["a1"]);
  });

  test("stops the worker of an automation moved off this host and starts one placed on it", async () => {
    const workers = fakeWorkers();
    const sup = new Supervisor(fakeApi([state()]), workers, cfg, noPool);

    await sup.reconcile([target]);
    await sup.reconcile([other]);

    expect(workers.terminated).toEqual(["a1"]);
    expect(workers.spawns.map((s) => s.automationId)).toEqual(["a1", "a2"]);

    await sup.reconcile([other, target]);
    expect(workers.spawns.map((s) => s.automationId)).toEqual(["a1", "a2", "a1"]);
  });

  test("stopAll terminates every running worker", async () => {
    const workers = fakeWorkers();
    const sup = new Supervisor(fakeApi([state()]), workers, cfg, noPool);
    await sup.reconcile([target]);

    await sup.stopAll();

    expect(workers.terminated).toEqual(["a1"]);
  });
});

const turns = async () => {
  for (let i = 0; i < 30; i++) await Promise.resolve();
};
const running = (versionId: string) => state({ activeVersionId: versionId, activeCode: versionId });

// Workers that take, as a thread does, a while to end: each stop waits for finishStops. live holds the code each runs.
function slowWorkers() {
  const live = new Map<number, string>();
  const stops: (() => void)[] = [];
  const spawned: { opts: SpawnOptions; endOnItsOwn: () => void }[] = [];
  const factory: WorkerFactory = {
    spawn(opts, onStale) {
      const me = spawned.length;
      const end = () => live.delete(me);
      live.set(me, opts.code);
      spawned.push({ opts, endOnItsOwn: () => [end(), onStale()] });
      return { terminate: () => new Promise((resolve) => stops.push(() => [end(), resolve()])) };
    },
  };
  const finishStops = async () => {
    await turns();
    while (stops.length > 0) {
      stops.shift()?.();
      await turns();
    }
  };
  return { factory, live, spawned, finishStops };
}

describe("one automation never has two workers", () => {
  test("two passes over a merged version start it once", async () => {
    const w = slowWorkers();
    const sup = new Supervisor(fakeApi([running("v1"), running("v2")]), w.factory, cfg, noPool);
    await sup.reconcile([target]);

    const passes = [sup.reconcile([target]), sup.reconcile([target])];
    await w.finishStops();
    await Promise.all(passes);

    expect([...w.live.values()]).toEqual(["v2"]);
    expect(w.spawned).toHaveLength(2);
  });

  test("a version merged while a changed secret restarts the worker is the one that runs", async () => {
    const w = slowWorkers();
    const sup = new Supervisor(fakeApi([running("v1"), running("v2")]), w.factory, cfg, { resolve: async () => ({ DB: "old" }) });
    await sup.reconcile([target]);
    await w.spawned[0]?.opts.resolvePool({ DB: "op://acme/db/password" });

    await sup.checkSecrets({ resolve: async (_workspace, refs) => new Map(refs.map((ref) => [ref, { ok: true as const, value: "new" }])) });
    const pass = sup.reconcile([target]);
    await w.finishStops();
    await pass;
    await turns();

    expect([...w.live.values()]).toEqual(["v2"]);
  });

  test("the late end of a replaced worker leaves its replacement alone", async () => {
    const w = slowWorkers();
    const sup = new Supervisor(fakeApi([running("v1"), running("v2")]), w.factory, cfg, noPool);
    await sup.reconcile([target]);
    const pass = sup.reconcile([target]);
    await w.finishStops();
    await pass;

    w.spawned[0]?.endOnItsOwn();
    await sup.reconcile([target]);

    expect([...w.live.values()]).toEqual(["v2"]);
    expect(w.spawned).toHaveLength(2);
  });

  test("a host that shuts down in the middle of a restart ends with no worker", async () => {
    const w = slowWorkers();
    const sup = new Supervisor(fakeApi([running("v1"), running("v2")]), w.factory, cfg, noPool);
    await sup.reconcile([target]);

    const both = [sup.reconcile([target]), turns().then(() => sup.stopAll())];
    await w.finishStops();
    await Promise.all(both);

    expect(w.live.size).toBe(0);
  });

  test("a worker stuck in its own loop does not keep a fixed version from starting", async () => {
    const waits: (() => void)[] = [];
    const clock = { ...realClock, after: (_ms: number, fn: () => void) => (waits.push(fn), () => {}) };
    const w = slowWorkers();
    const sup = new Supervisor(fakeApi([running("stuck"), running("fixed")]), w.factory, cfg, noPool, { fingerprinter: new Fingerprinter(), clock });
    await sup.reconcile([target]);

    const pass = sup.reconcile([target]);
    await turns();
    expect(w.spawned).toHaveLength(1);
    waits.forEach((giveUp) => giveUp());
    await pass;

    expect(w.spawned.map((s) => s.opts.code)).toEqual(["stuck", "fixed"]);
  });
});
