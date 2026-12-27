import { afterEach, beforeEach, describe, expect, it, jest } from "bun:test";
import { defineAutomation } from "../src/define-automation.ts";
import { DialinClient } from "../src/client.ts";
import type { ConfigSchema } from "../src/config-schema.ts";

// FakeWebSocket stands in for the real WebSocket so these tests exercise the
// wire protocol (announce -> hello -> event -> run report) without a real
// server or network — the same approach the mock-first SDK asks its own
// users to take.
class FakeWebSocket extends EventTarget {
  static instances: FakeWebSocket[] = [];
  sent: Array<Record<string, unknown> & { type: string }> = [];
  readyState = 0;
  private waiters: Array<() => void> = [];

  constructor(public url: string) {
    super();
    FakeWebSocket.instances.push(this);
    queueMicrotask(() => {
      this.readyState = 1;
      this.dispatchEvent(new Event("open"));
    });
  }

  send(data: string): void {
    this.sent.push(JSON.parse(data));
    for (const wake of this.waiters.splice(0)) wake();
  }

  // sentFrame resolves with the first sent frame of this type, waking on each send instead of sleeping.
  async sentFrame(...types: string[]): Promise<{ type: string }> {
    for (;;) {
      const frame = this.sent.find((f) => types.includes(f.type));
      if (frame) return frame;
      await new Promise<void>((resolve) => this.waiters.push(resolve));
    }
  }

  close(): void {
    this.readyState = 3;
    this.dispatchEvent(new Event("close"));
  }

  emit(frame: unknown): void {
    this.dispatchEvent(Object.assign(new Event("message"), { data: JSON.stringify(frame) }));
  }
}

let realWebSocket: typeof WebSocket;

beforeEach(() => {
  realWebSocket = globalThis.WebSocket;
  FakeWebSocket.instances = [];
  globalThis.WebSocket = FakeWebSocket as unknown as typeof WebSocket;
});

afterEach(() => {
  globalThis.WebSocket = realWebSocket;
});

async function connect<S extends ConfigSchema, I extends ConfigSchema>(client: DialinClient<S, I>, hello: Record<string, unknown> = { features: ["steps"] }) {
  const runPromise = client.run();
  const ws = FakeWebSocket.instances[0]!;
  await ws.sentFrame("announce");
  ws.emit({ type: "hello", config_values: {}, secrets: { API_KEY: "s3cr3t" }, ...hello });
  return { ws, runPromise };
}

const tick = () => new Promise((r) => setTimeout(r, 5));

// a, a sleep, then b: the handler the stop and redelivery cases share.
function sleepyAutomation(calls: string[]) {
  const automation = defineAutomation({ name: "x", description: "y" });
  automation.on("ticket.created", async (_p, ctx) => {
    await ctx.step.run("a", () => {
      calls.push("a");
      return 1;
    });
    await ctx.step.sleep("wait", 80);
    await ctx.step.run("b", () => {
      calls.push("b");
      return 2;
    });
    return true;
  });
  return automation;
}

describe("DialinClient and a server that vanishes", () => {
  const MINUTE = 60_000;
  const automation = defineAutomation({ name: "x", description: "y" });
  let client: DialinClient<ConfigSchema>;

  beforeEach(() => {
    jest.useFakeTimers();
    client = new DialinClient(automation, { url: "http://instance", token: "dat_x", logger: () => {} });
  });
  afterEach(() => {
    client.stop();
    jest.useRealTimers();
  });

  // Moves the clock on and lets a reconnect that became due happen.
  const pass = async (ms: number) => {
    jest.advanceTimersByTime(ms);
    for (let i = 0; i < 10; i++) await Promise.resolve();
  };

  it("dials again when a server that promised pings sends nothing more", async () => {
    await connect(client, { features: ["steps", "pings"] });

    await pass(1.5 * MINUTE);
    await pass(1000);

    expect(FakeWebSocket.instances).toHaveLength(2);
  });

  it("dials again when the server never answers the announce", async () => {
    void client.run();
    await FakeWebSocket.instances[0]!.sentFrame("announce");

    await pass(1.5 * MINUTE);
    await pass(1000);

    expect(FakeWebSocket.instances).toHaveLength(2);
  });

  it("waits longer each time a server sends it away before its hello", async () => {
    void client.run();
    for (const [at, wait] of [1000, 2000, 4000].entries()) {
      const ws = FakeWebSocket.instances[at]!;
      await ws.sentFrame("announce");
      ws.close();
      await pass(0);
      await pass(wait - 1);
      expect(FakeWebSocket.instances).toHaveLength(at + 1);
      await pass(1);
      expect(FakeWebSocket.instances).toHaveLength(at + 2);
    }
  });

  it("stays on an idle connection while pings arrive", async () => {
    const { ws } = await connect(client, { features: ["steps", "pings"] });

    for (let i = 0; i < 10; i++) {
      await pass(MINUTE);
      ws.emit({ type: "ping" });
    }

    expect(FakeWebSocket.instances).toHaveLength(1);
  });

  it("stays on an older server that never pings", async () => {
    await connect(client, { features: ["steps"] });

    for (let i = 0; i < 10; i++) await pass(MINUTE);

    expect(FakeWebSocket.instances).toHaveLength(1);
  });
});

describe("DialinClient protocol", () => {
  it("announces name, description and subscriptions on connect", async () => {
    const automation = defineAutomation({ name: "board-pair", description: "moves tickets" });
    automation.on("ticket.created", async () => true);
    const client = new DialinClient(automation, { url: "http://instance", token: "dat_x" });

    const { ws } = await connect(client);

    expect(ws.sent[0]).toMatchObject({ type: "announce", name: "board-pair", description: "moves tickets", subscriptions: ["ticket.created"] });
    client.stop();
  });

  it("runs the handler with secrets from hello and reports success", async () => {
    let seenSecret: string | undefined;
    const automation = defineAutomation({ name: "x", description: "y" });
    automation.on("ticket.created", async (_payload, ctx) => {
      seenSecret = ctx.secrets.API_KEY;
      return true;
    });
    const client = new DialinClient(automation, { url: "http://instance", token: "dat_x" });
    const { ws } = await connect(client);

    ws.emit({ type: "event", run_id: "r1", event_id: "e1", topic: "ticket.created", payload: { ticket: { id: "t1" } } });
    await ws.sentFrame("run_finished", "run_crashed");

    expect(seenSecret).toBe("s3cr3t");
    expect(ws.sent).toContainEqual({ type: "run_started", run_id: "r1" });
    expect(ws.sent).toContainEqual({ type: "run_finished", run_id: "r1", outcome: "success" });
    client.stop();
  });

  it("holds the first event until resolveSecrets has answered, then runs with what it returned", async () => {
    let answer: (secrets: Record<string, string>) => void = () => {};
    const resolveSecrets = () => new Promise<Record<string, string>>((resolve) => (answer = resolve));
    let seen: Record<string, string> | undefined;
    const automation = defineAutomation({ name: "x", description: "y" });
    automation.on("ticket.created", async (_payload, ctx) => {
      seen = ctx.secrets;
      return true;
    });
    const client = new DialinClient(automation, { url: "http://instance", token: "dat_x", resolveSecrets });
    const { ws } = await connect(client);

    ws.emit({ type: "event", run_id: "r1", event_id: "e1", topic: "ticket.created", payload: {} });
    await Promise.resolve();
    expect(ws.sent.some((f) => f.type === "run_started")).toBe(false);

    answer({ API_KEY: "resolved" });
    await ws.sentFrame("run_finished", "run_crashed");

    expect(seen).toEqual({ API_KEY: "resolved" });
    client.stop();
  });

  it("runs with no secrets, never the pool as it came, when resolveSecrets fails", async () => {
    let seen: Record<string, string> | undefined;
    const automation = defineAutomation({ name: "x", description: "y" });
    automation.on("ticket.created", async (_payload, ctx) => {
      seen = ctx.secrets;
      return true;
    });
    const resolveSecrets = async () => {
      throw new Error("supervisor gone");
    };
    const client = new DialinClient(automation, { url: "http://instance", token: "dat_x", resolveSecrets, logger: () => {} });
    const { ws } = await connect(client);

    ws.emit({ type: "event", run_id: "r1", event_id: "e1", topic: "ticket.created", payload: {} });
    await ws.sentFrame("run_finished", "run_crashed");

    expect(seen).toEqual({});
    client.stop();
  });

  it("reports a falsy return as a failed run, not a crash", async () => {
    const automation = defineAutomation({ name: "x", description: "y" });
    automation.on("ticket.created", async () => false);
    const client = new DialinClient(automation, { url: "http://instance", token: "dat_x" });
    const { ws } = await connect(client);

    ws.emit({ type: "event", run_id: "r1", event_id: "e1", topic: "ticket.created", payload: {} });
    await ws.sentFrame("run_finished", "run_crashed");

    expect(ws.sent).toContainEqual({ type: "run_finished", run_id: "r1", outcome: "failure" });
    client.stop();
  });

  it("reports a thrown error as a crash", async () => {
    const automation = defineAutomation({ name: "x", description: "y" });
    automation.on("ticket.created", async () => {
      throw new Error("boom");
    });
    const client = new DialinClient(automation, { url: "http://instance", token: "dat_x" });
    const { ws } = await connect(client);

    ws.emit({ type: "event", run_id: "r1", event_id: "e1", topic: "ticket.created", payload: {} });
    await ws.sentFrame("run_finished", "run_crashed");

    expect(ws.sent).toContainEqual({ type: "run_crashed", run_id: "r1", error: "boom" });
    client.stop();
  });

  it("reports a hung handler as a failed run once the timeout elapses (not a crash)", async () => {
    const automation = defineAutomation({ name: "x", description: "y" });
    automation.on("ticket.created", () => new Promise<boolean>(() => {}));
    const client = new DialinClient(automation, { url: "http://instance", token: "dat_x", timeoutMs: 20 });
    const { ws } = await connect(client);

    ws.emit({ type: "event", run_id: "r1", event_id: "e1", topic: "ticket.created", payload: {} });
    await ws.sentFrame("run_finished", "run_crashed");

    expect(ws.sent).toContainEqual({ type: "run_finished", run_id: "r1", outcome: "failure" });
    expect(ws.sent.map((f) => f.type)).not.toContain("run_crashed");
    client.stop();
  });

  it("hands back a stored step without running it again, and reports a retried one with its attempts", async () => {
    const calls: string[] = [];
    const automation = defineAutomation({ name: "x", description: "y" });
    automation.on("ticket.created", async (_p, ctx) => {
      const posted = await ctx.step.run("post", () => {
        calls.push("post");
        return { n: 2 };
      });
      let tries = 0;
      await ctx.step.run("notify", () => {
        calls.push("notify");
        if (++tries < 2) throw new Error("flaky");
        return posted.n;
      }, { retries: 1, backoffMs: 0 });
      return true;
    });
    const client = new DialinClient(automation, { url: "http://instance", token: "dat_x" });
    const { ws } = await connect(client);

    ws.emit({ type: "event", run_id: "r1", event_id: "e1", topic: "ticket.created", payload: {}, steps: { post: { n: 1 } } });
    await ws.sentFrame("run_finished", "run_crashed");

    expect(calls).toEqual(["notify", "notify"]);
    const steps = ws.sent.filter((f) => f.type === "step_finished");
    expect(steps).toEqual([expect.objectContaining({ name: "notify", outcome: "success", payload: 1, attempts: 2 })]);
    expect(ws.sent).toContainEqual({ type: "run_finished", run_id: "r1", outcome: "success" });
    client.stop();
  });

  it("reports a step out of retries as failed and crashes the run", async () => {
    const automation = defineAutomation({ name: "x", description: "y" });
    automation.on("ticket.created", async (_p, ctx) => {
      await ctx.step.run("post", () => Promise.reject(new Error("down")), { retries: 2, backoffMs: 0 });
      return true;
    });
    const client = new DialinClient(automation, { url: "http://instance", token: "dat_x" });
    const { ws } = await connect(client);

    ws.emit({ type: "event", run_id: "r1", event_id: "e1", topic: "ticket.created", payload: {} });
    await ws.sentFrame("run_finished", "run_crashed");

    expect(ws.sent).toContainEqual(expect.objectContaining({ type: "step_finished", name: "post", outcome: "failure", error: "down", attempts: 3 }));
    expect(ws.sent).toContainEqual({ type: "run_crashed", run_id: "r1", error: "down" });
    client.stop();
  });

  it("does not count a step's sleep against the handler timeout", async () => {
    jest.useFakeTimers();
    try {
      const automation = defineAutomation({ name: "x", description: "y" });
      automation.on("ticket.created", async (_p, ctx) => {
        await ctx.step.sleep("wait", 60_000);
        return true;
      });
      const client = new DialinClient(automation, { url: "http://instance", token: "dat_x", timeoutMs: 30_000 });
      const { ws } = await connect(client);

      ws.emit({ type: "event", run_id: "r1", event_id: "e1", topic: "ticket.created", payload: {} });
      const ended = () => ws.sent.find((f) => f.type === "run_finished" || f.type === "run_crashed");
      for (let second = 0; second < 120 && !ended(); second++) {
        jest.advanceTimersByTime(1000);
        for (let i = 0; i < 10; i++) await Promise.resolve();
      }

      expect(ended()).toEqual({ type: "run_finished", run_id: "r1", outcome: "success" });
      client.stop();
    } finally {
      jest.useRealTimers();
    }
  });

  it("stops a sleeping handler when its connection closes, as switching the automation off does", async () => {
    const calls: string[] = [];
    const client = new DialinClient(sleepyAutomation(calls), { url: "http://instance", token: "dat_x" });
    const { ws } = await connect(client);
    ws.emit({ type: "event", run_id: "r1", event_id: "e1", topic: "ticket.created", payload: {} });
    while (ws.sent.filter((f) => f.type === "step_finished").length < 2) await tick();

    client.stop();
    await new Promise((r) => setTimeout(r, 200));

    expect(calls).toEqual(["a"]);
  });

  it("runs a step once when the event is redelivered on a new connection while the first delivery sleeps", async () => {
    const calls: string[] = [];
    const client = new DialinClient(sleepyAutomation(calls), { url: "http://instance", token: "dat_x" });
    const { ws } = await connect(client);
    ws.emit({ type: "event", run_id: "r1", event_id: "e1", topic: "ticket.created", payload: {} });
    while (ws.sent.filter((f) => f.type === "step_finished").length < 2) await tick();
    const stored = Object.fromEntries(ws.sent.filter((f) => f.type === "step_finished").map((f) => [f.name, f.payload]));

    ws.close();
    while (FakeWebSocket.instances.length < 2) await new Promise((r) => setTimeout(r, 20));
    const ws2 = FakeWebSocket.instances[1]!;
    await ws2.sentFrame("announce");
    ws2.emit({ type: "hello", config_values: {}, secrets: {}, features: ["steps"] });
    ws2.emit({ type: "event", run_id: "r2", event_id: "e1", topic: "ticket.created", payload: {}, steps: stored });
    await ws2.sentFrame("run_finished", "run_crashed");
    await new Promise((r) => setTimeout(r, 150));
    client.stop();

    expect(calls).toEqual(["a", "b"]);
    expect(ws.sent.map((f) => f.type)).not.toContain("run_finished");
  });

  it("starts no step on a connection whose server is gone, though nothing closed it", async () => {
    const calls: string[] = [];
    const client = new DialinClient(sleepyAutomation(calls), { url: "http://instance", token: "dat_x" });
    const { ws } = await connect(client, { features: ["steps", "pings", "step_go"] });
    ws.emit({ type: "event", run_id: "r1", event_id: "e1", topic: "ticket.created", payload: {} });
    while (ws.sent.filter((f) => f.type === "step_finished").length < 2) {
      for (const name of ["a", "wait"]) ws.emit({ type: "step_go", run_id: "r1", name });
      await tick();
    }

    // The server vanishes during the sleep, and another host may finish b before this one wakes.
    await new Promise((r) => setTimeout(r, 200));
    expect(calls).toEqual(["a"]);

    ws.emit({ type: "step_go", run_id: "r1", name: "b" });
    await ws.sentFrame("run_finished", "run_crashed");
    client.stop();
    expect(calls).toEqual(["a", "b"]);
    expect(ws.sent).toContainEqual({ type: "run_finished", run_id: "r1", outcome: "success" });
  });

  it("refuses a step before running it when the server never said it stores steps", async () => {
    const calls: string[] = [];
    const client = new DialinClient(sleepyAutomation(calls), { url: "http://instance", token: "dat_x" });
    const { ws } = await connect(client, {});
    ws.emit({ type: "event", run_id: "r1", event_id: "e1", topic: "ticket.created", payload: {} });
    await ws.sentFrame("run_finished", "run_crashed");

    expect(calls).toEqual([]);
    expect(ws.sent.map((f) => f.type)).not.toContain("step_finished");
    const crashed = ws.sent.find((f) => f.type === "run_crashed") as { error: string } | undefined;
    expect(crashed?.error).toMatch(/does not store steps/);
    client.stop();
  });

  it("fails a run whose waits add up past the cap on paused time", async () => {
    const automation = defineAutomation({ name: "x", description: "y" });
    automation.on("ticket.created", async (_p, ctx) => {
      await ctx.step.run("flaky", () => Promise.reject(new Error("down")), { retries: 10, backoffMs: 60 * 60 * 1000 });
      return true;
    });
    const client = new DialinClient(automation, { url: "http://instance", token: "dat_x", maxPausedMs: 0 });
    const { ws } = await connect(client);
    ws.emit({ type: "event", run_id: "r1", event_id: "e1", topic: "ticket.created", payload: {} });
    await ws.sentFrame("run_finished", "run_crashed");

    const crashed = ws.sent.find((f) => f.type === "run_crashed") as { error: string } | undefined;
    expect(crashed?.error).toMatch(/paused/);
    client.stop();
  });

  it("crashes a run for a topic with no registered handler", async () => {
    const automation = defineAutomation({ name: "x", description: "y" });
    const client = new DialinClient(automation, { url: "http://instance", token: "dat_x" });
    const { ws } = await connect(client);

    ws.emit({ type: "event", run_id: "r1", event_id: "e1", topic: "doc.created", payload: {} });
    await ws.sentFrame("run_crashed");

    const crashed = ws.sent.find((f) => (f as { type: string }).type === "run_crashed") as { error: string } | undefined;
    expect(crashed?.error).toMatch(/no handler registered/);
    client.stop();
  });

  it("captures plain console.log calls during the handler as run_log frames", async () => {
    const automation = defineAutomation({ name: "x", description: "y" });
    automation.on("ticket.created", async () => {
      console.log("hello from handler");
      return true;
    });
    const client = new DialinClient(automation, { url: "http://instance", token: "dat_x" });
    const { ws } = await connect(client);

    ws.emit({ type: "event", run_id: "r1", event_id: "e1", topic: "ticket.created", payload: {} });
    await ws.sentFrame("run_finished", "run_crashed");

    const logFrame = ws.sent.find((f) => (f as { type: string }).type === "run_log") as { log: string } | undefined;
    expect(logFrame?.log).toContain("hello from handler");
    client.stop();
  });

  it("logs an error with its message and what JSON cannot hold, and cuts what one frame cannot, without failing the run", async () => {
    const automation = defineAutomation({ name: "x", description: "y" });
    automation.on("ticket.created", async (_p, ctx) => {
      const loop: Record<string, unknown> = { name: "loop" };
      loop.self = loop;
      console.error("charge failed:", new Error("card declined"));
      console.log(loop, 10n);
      ctx.log("retrying", { cause: new Error("timed out") });
      // The worst case: each of these characters takes six bytes in a frame.
      ctx.log("\u0001".repeat(3_000_000));
      throw new Error("\u0001".repeat(3_000_000));
    });
    const client = new DialinClient(automation, { url: "http://instance", token: "dat_x" });
    const { ws } = await connect(client);

    ws.emit({ type: "event", run_id: "r1", event_id: "e1", topic: "ticket.created", payload: {} });
    const crashed = (await ws.sentFrame("run_finished", "run_crashed")) as { type: string; error?: string };

    expect(crashed.error?.slice(0, 1)).toBe("\u0001");
    const lines = ws.sent.filter((f) => f.type === "run_log").map((f) => String(f.log));
    expect(lines).toEqual([expect.stringContaining("card declined"), expect.stringContaining("loop"), expect.stringContaining("timed out"), expect.stringContaining("(cut)")]);
    for (const frame of ws.sent) expect(new TextEncoder().encode(JSON.stringify(frame)).length).toBeLessThan(2 << 20);
    client.stop();
  });

  it("queues a play from a git event in that event's repository, and from any other event in the play's own", async () => {
    const realFetch = globalThis.fetch;
    const bodies: unknown[] = [];
    globalThis.fetch = (async (_url: string, init?: RequestInit) => {
      bodies.push(JSON.parse(String(init?.body)));
      return new Response(JSON.stringify({ id: "q-1", state: "queued", reason: "" }), { status: 200 });
    }) as typeof fetch;
    try {
      const automation = defineAutomation({ name: "x", description: "y" });
      automation.on("git.pr_opened", async (_payload, ctx) => !!(await ctx.runPlay("Review", "t-1")));
      automation.on("git.provider_event", async (_payload, ctx) => !!(await ctx.runPlay("Review", "t-2")));
      automation.on("ticket.created", async (_payload, ctx) => !!(await ctx.runPlay("Review", "t-3")));
      const client = new DialinClient(automation, { url: "http://instance", token: "dat_x" });
      const { ws } = await connect(client);

      for (const [runId, topic, payload] of [
        ["r1", "git.pr_opened", { owner: "acme", repo: "acme-e2e", pr: { number: 1 } }],
        ["r2", "git.provider_event", { provider: "github", repository: { full_name: "acme/acme" } }],
        ["r3", "ticket.created", { ticket: { id: "t-3" } }],
      ] as const) {
        ws.emit({ type: "event", run_id: runId, event_id: runId, topic, payload });
        await ws.sentFrame("run_finished", "run_crashed");
        ws.sent.length = 0;
      }

      expect(bodies).toEqual([
        { play: "Review", ticket_id: "t-1", repository: "acme/acme-e2e" },
        { play: "Review", ticket_id: "t-2", repository: "acme/acme" },
        { play: "Review", ticket_id: "t-3" },
      ]);
      client.stop();
    } finally {
      globalThis.fetch = realFetch;
    }
  });

  it("starts no step and no request for a run after its timeout, and cancels the request in flight", async () => {
    const started: string[] = [];
    let handlerEnded: () => void = () => {};
    const ended = new Promise<void>((resolve) => (handlerEnded = resolve));
    const outcomes: string[] = [];
    const realFetch = globalThis.fetch;
    globalThis.fetch = ((url: string, init?: RequestInit) => {
      started.push(new URL(url).pathname);
      return new Promise((_resolve, reject) => init?.signal?.addEventListener("abort", () => reject(new Error("cancelled"))));
    }) as typeof fetch;
    const automation = defineAutomation({ name: "x", description: "y" });
    automation.on("ticket.created", async (_p, ctx) => {
      const attempt = (work: Promise<unknown>) => work.then(() => outcomes.push("done"), () => outcomes.push("refused"));
      await attempt(ctx.api.request("GET", "/slow"));
      await attempt(ctx.api.request("POST", "/late"));
      await attempt(ctx.step.run("charge", () => started.push("charge")));
      handlerEnded();
      return true;
    });
    const client = new DialinClient(automation, { url: "http://instance", token: "dat_x", timeoutMs: 20 });
    try {
      const { ws } = await connect(client);
      ws.emit({ type: "event", run_id: "r1", event_id: "e1", topic: "ticket.created", payload: {} });
      await ended;

      expect(ws.sent).toContainEqual({ type: "run_finished", run_id: "r1", outcome: "failure" });
      expect(started).toEqual(["/slow"]);
      expect(outcomes).toEqual(["refused", "refused", "refused"]);
    } finally {
      client.stop();
      globalThis.fetch = realFetch;
    }
  });

  it("holds the next event until a timed-out handler has ended, and keeps its late lines out of that run's log", async () => {
    const real = console.log;
    const order: string[] = [];
    const states: boolean[] = [];
    const automation = defineAutomation({ name: "x", description: "y" });
    automation.on("ticket.created", async (payload) => {
      const { n, ms } = payload as unknown as { n: number; ms: number };
      order.push(`start ${n}`);
      await new Promise((r) => setTimeout(r, ms));
      console.log(`from run ${n}`);
      order.push(`end ${n}`);
      return true;
    });
    const client = new DialinClient(automation, { url: "http://instance", token: "dat_x", timeoutMs: 100, onRunState: (running) => states.push(running), logger: () => {} });
    const { ws } = await connect(client);
    ws.emit({ type: "event", run_id: "r1", event_id: "e1", topic: "ticket.created", payload: { n: 1, ms: 130 } });
    await ws.sentFrame("run_finished");
    ws.emit({ type: "event", run_id: "r2", event_id: "e2", topic: "ticket.created", payload: { n: 2, ms: 0 } });
    while (states.length < 4) await tick();
    client.stop();

    expect(order).toEqual(["start 1", "end 1", "start 2", "end 2"]);
    const lines = ws.sent.filter((f) => f.type === "run_log" && String(f.log).includes("from run"));
    expect(lines).toEqual([expect.objectContaining({ run_id: "r2", log: expect.stringContaining("from run 2") })]);
    expect(console.log).toBe(real);
  });

  it("stops for the host to end the thread when a handler goes on after its timeout, and starts no other event", async () => {
    const started: string[] = [];
    const automation = defineAutomation({ name: "x", description: "y" });
    automation.on("ticket.created", (payload) => {
      started.push((payload as unknown as { n: string }).n);
      return new Promise<boolean>(() => {});
    });
    let stuck: () => void = () => {};
    const told = new Promise<void>((resolve) => (stuck = resolve));
    const client = new DialinClient(automation, { url: "http://instance", token: "dat_x", timeoutMs: 20, onStuckRun: stuck, logger: () => {} });
    const { ws, runPromise } = await connect(client);
    ws.emit({ type: "event", run_id: "r1", event_id: "e1", topic: "ticket.created", payload: { n: "hangs" } });
    await ws.sentFrame("run_finished");
    ws.emit({ type: "event", run_id: "r2", event_id: "e2", topic: "ticket.created", payload: { n: "next" } });

    await told;
    await runPromise;
    expect(ws.sent.at(-1)).toEqual({ type: "run_finished", run_id: "r1", outcome: "failure" });
    expect(started).toEqual(["hangs"]);
  });

  it("never runs an event whose connection closed while it waited", async () => {
    let answer: (secrets: Record<string, string>) => void = () => {};
    const resolveSecrets = () => new Promise<Record<string, string>>((resolve) => (answer = resolve));
    let ran = false;
    const automation = defineAutomation({ name: "x", description: "y" });
    automation.on("ticket.created", async () => (ran = true));
    const client = new DialinClient(automation, { url: "http://instance", token: "dat_x", resolveSecrets });
    const { ws } = await connect(client);
    ws.emit({ type: "event", run_id: "r1", event_id: "e1", topic: "ticket.created", payload: {} });

    client.stop();
    answer({});
    await tick();

    expect(ran).toBe(false);
  });
});

describe("DialinClient and a run by hand", () => {
  const byHand = () => defineAutomation({ name: "x", description: "y", inputs: { pr: { type: "string", label: "Pull request link", required: true } } });
  const announced = async (automation: ReturnType<typeof byHand>) => {
    FakeWebSocket.instances = [];
    const client = new DialinClient(automation, { url: "http://x", token: "t", logger: () => {} });
    const { ws, runPromise } = await connect(client);
    client.stop();
    await runPromise;
    return ws.sent[0]!;
  };

  it("announces the values it asks for only once it has a handler for them", async () => {
    expect(await announced(byHand())).not.toHaveProperty("run_inputs");

    const sent = await announced(byHand().onRun(async () => true));

    expect(sent.run_inputs).toEqual({ type: "object", properties: { pr: { type: "string", title: "Pull request link" } }, required: ["pr"] });
  });

  it("hands onRun the values and the usual ctx, and reports the run like an event's", async () => {
    let got: unknown;
    const automation = byHand().onRun(async ({ pr }, ctx) => {
      got = { pr, key: ctx.secrets.API_KEY };
      return true;
    });
    const client = new DialinClient(automation, { url: "http://x", token: "t", logger: () => {} });
    const { ws, runPromise } = await connect(client);

    ws.emit({ type: "run", run_id: "r1", payload: { pr: "https://example.com/1" } });
    const finished = await ws.sentFrame("run_finished", "run_crashed");

    expect(finished).toMatchObject({ type: "run_finished", run_id: "r1", outcome: "success" });
    expect(got).toEqual({ pr: "https://example.com/1", key: "s3cr3t" });
    client.stop();
    await runPromise;
  });
});
