import { abortableSleep, ApiClient } from "./api-client.ts";
import { buildCtx, eventRepository, logText, type Ctx } from "./context.ts";
import { defaultConfigValues, toJsonSchema, type ConfigSchema, type ConfigValues, type InputValues } from "./config-schema.ts";
import type { Automation } from "./define-automation.ts";
import type { EventPayloads, Topic } from "./events.generated.ts";
import { announceFrame, runCrashedFrame, runFinishedFrame, runLogFrame, runStartedFrame, stepFinishedFrame, stepStartedFrame, type Frame } from "./protocol.ts";
import { createStep } from "./step.ts";

const DEFAULT_TIMEOUT_MS = 30_000;
const DEFAULT_MAX_PAUSED_MS = 6 * 60 * 60 * 1000;
const MAX_BACKOFF_MS = 30_000;
// Mirrors PingInterval in internal/automations/protocol.go: a server that lists "pings" sends a frame at least this often.
const PING_MS = 30_000;
const MAX_SILENT_PINGS = 3;
// How long a handler told to stop may take to end before the host is asked to restart its thread.
const MAX_STOP_MS = 5000;

export type LogFn = (level: "info" | "warn" | "error", message: string, meta?: Record<string, unknown>) => void;

export interface DialinOptions {
  url: string;
  token: string;
  timeoutMs?: number;
  logger?: LogFn;
  // Turns the hello's pool into what ctx.secrets holds, once per connection and before the first event; a host uses it
  // to swap references for values. Without it the pool is handed in as it came.
  resolveSecrets?: (pool: Record<string, string>) => Promise<Record<string, string>>;
  // Called with true when a run starts and false when it ends, so a host knows when the automation is idle.
  onRunState?: (running: boolean) => void;
  // The most one run may spend paused in step sleeps and retry waits, all told; 6 hours by default.
  maxPausedMs?: number;
  // Called when a handler goes on after its run ended, once the client has stopped, so a host can end its thread;
  // without it the next event starts beside that handler.
  onStuckRun?: () => void;
}

class TimeoutError extends Error {}

// runInputsOf is what an automation with an onRun handler asks for; code bundled with an older SDK has neither.
function runInputsOf<S extends ConfigSchema, I extends ConfigSchema>(automation: Automation<S, I>): unknown {
  return automation.getRunHandler?.() ? toJsonSchema(automation.inputs) : undefined;
}

function toWsUrl(baseUrl: string): string {
  return baseUrl.replace(/\/+$/, "").replace(/^http/, "ws") + "/ws/automations";
}

// withDeadline rejects once the handler has run ms, not counting the time it spent paused in a step's wait, once its
// pauses add up past maxPausedMs, and as soon as signal fires.
function withDeadline<T>(fn: (pause: (wait: number) => Promise<void>) => Promise<T>, ms: number, maxPausedMs: number, signal: AbortSignal): Promise<T> {
  return new Promise((resolve, reject) => {
    let deadline = Date.now() + ms;
    let paused = 0;
    let timer: ReturnType<typeof setTimeout>;
    const arm = () => {
      timer = setTimeout(() => {
        if (Date.now() < deadline) return arm();
        reject(new TimeoutError(`handler timed out after ${ms}ms`));
      }, deadline - Date.now());
    };
    arm();
    const onAbort = () => reject(signal.reason);
    signal.addEventListener("abort", onAbort, { once: true });
    const pause = (wait: number) => {
      if (paused + wait > maxPausedMs) return Promise.reject(new Error(`a run stays paused in step waits for at most ${maxPausedMs}ms in all`));
      paused += wait;
      deadline += wait;
      return abortableSleep(wait, signal);
    };
    const settle = () => {
      clearTimeout(timer);
      signal.removeEventListener("abort", onAbort);
    };
    fn(pause).then(
      (v) => {
        settle();
        resolve(v);
      },
      (err) => {
        settle();
        reject(err);
      },
    );
  });
}

// captureConsole redirects console output to `log` until the returned function
// is called, so a handler that reaches for plain console.log (as most
// will, out of habit) still shows up in the run's captured logs
// without every automation author having to learn ctx.log first. Safe only
// because delivery is strictly sequential (ADR 0046): exactly one handler
// runs at a time, so there's never a second call racing this global swap.
function captureConsole(log: (message: string) => void): () => void {
  const original = { log: console.log, error: console.error, warn: console.warn, info: console.info };
  const capture = (...args: unknown[]) => log(args.map(logText).join(" "));
  console.log = capture;
  console.error = capture;
  console.warn = capture;
  console.info = capture;
  return () => void Object.assign(console, original);
}

// endedWithin says whether work settled within ms.
function endedWithin(work: Promise<unknown>, ms: number): Promise<boolean> {
  return new Promise((resolve) => {
    const timer = setTimeout(() => resolve(false), ms);
    const ended = () => {
      clearTimeout(timer);
      resolve(true);
    };
    work.then(ended, ended);
  });
}

function sleep(ms: number): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

// DialinClient is the SDK's implementation of the server's dial-in protocol
// (internal/automations/dialin.go): connect, announce first, receive
// config/secrets on hello, then process events one at a time, reporting
// each run back before the server sends the next (ADR 0046).
export class DialinClient<S extends ConfigSchema, I extends ConfigSchema = ConfigSchema> {
  private readonly log: LogFn;
  private config: ConfigValues<S>;
  private secrets: Record<string, string> = {};
  private secretsReady: Promise<void> = Promise.resolve();
  private ws: WebSocket | undefined;
  private stopped = false;
  private lastRun: Promise<void> = Promise.resolve();
  // Set by a hello, the server's answer to an announce it takes.
  private greeted = false;
  // Set by a hello that lists "steps": only such a server stores step results, so only then may a step run.
  private stepsStored = false;
  // Set by a hello that lists "step_go": the server answers each step_started, and an older one would close over it.
  private stepsAsk = false;
  // The steps waiting for their step_go, by run and name.
  private readonly waitingSteps = new Map<string, () => void>();

  constructor(
    private readonly automation: Automation<S, I>,
    private readonly opts: DialinOptions,
  ) {
    this.log = opts.logger ?? ((level, message, meta) => console.error(JSON.stringify({ level, message, ...meta })));
    this.config = defaultConfigValues(automation.configSchema);
  }

  // run connects and reconnects with exponential backoff until stop() is
  // called — the SDK's own resilience, since nothing supervises a
  // bring-your-own-server automation the way the automations host would.
  async run(): Promise<void> {
    let backoffMs = 1000;
    while (!this.stopped) {
      try {
        this.greeted = false;
        await this.connectOnce();
        // A server that sends it away before the hello, such as one that can't read its secrets, is not dialled every second.
        if (this.greeted) backoffMs = 1000;
      } catch (err) {
        this.log("error", "automation dial-in connection failed", { error: String(err) });
      }
      if (this.stopped) return;
      await sleep(backoffMs);
      backoffMs = Math.min(backoffMs * 2, MAX_BACKOFF_MS);
    }
  }

  stop(): void {
    this.stopped = true;
    this.ws?.close();
  }

  private connectOnce(): Promise<void> {
    return new Promise((resolve, reject) => {
      const ws = new WebSocket(`${toWsUrl(this.opts.url)}?token=${encodeURIComponent(this.opts.token)}`);
      this.ws = ws;
      this.stepsStored = false;
      this.stepsAsk = false;
      let settled = false;
      // A run belongs to its connection: once it closes, the server has recorded the run and may deliver the event again.
      const closed = new AbortController();
      const end = (settle: () => void) => {
        clearInterval(watch);
        closed.abort(new Error("the connection closed, so this run stopped"));
        if (settled) return;
        settled = true;
        settle();
      };
      // A server that lost power closes nothing; counted in intervals, since a thread that was blocked misses only one.
      let silent = 0;
      const watch = setInterval(() => {
        if (++silent < MAX_SILENT_PINGS) return;
        ws.close();
        end(() => reject(new Error("the server went silent")));
      }, PING_MS);

      ws.addEventListener("open", () => {
        ws.send(
          JSON.stringify(
            announceFrame(
              this.automation.name,
              this.automation.description,
              this.automation.subscriptions,
              toJsonSchema(this.automation.configSchema),
              runInputsOf(this.automation),
            ),
          ),
        );
        this.log("info", "automation connected", { name: this.automation.name });
      });
      ws.addEventListener("message", (ev) => {
        silent = 0;
        const frame = JSON.parse(ev.data as string) as Frame;
        // An older server is silent while idle, so its silence says nothing.
        if (frame.type === "hello" && !frame.features?.includes("pings")) clearInterval(watch);
        void this.handleFrame(frame, ws, closed.signal).catch((err) =>
          this.log("error", "frame handling failed", { error: String(err) }),
        );
      });
      ws.addEventListener("close", () => end(resolve));
      ws.addEventListener("error", () => end(() => reject(new Error("automation websocket error"))));
    });
  }

  private async handleFrame(frame: Frame, ws: WebSocket, signal: AbortSignal): Promise<void> {
    if (frame.type === "hello") {
      this.greeted = true;
      this.stepsStored = frame.features?.includes("steps") === true;
      this.stepsAsk = frame.features?.includes("step_go") === true;
      this.config = (frame.config_values as ConfigValues<S>) ?? defaultConfigValues(this.automation.configSchema);
      this.secretsReady = this.openSecrets(frame.secrets ?? {});
      return this.secretsReady;
    }
    if (frame.type === "step_go") {
      this.waitingSteps.get(`${frame.run_id}/${frame.name}`)?.();
      return;
    }
    if (frame.type === "event" || frame.type === "run") {
      await this.runHandler(frame, ws, signal);
    }
  }

  // A failed resolution leaves the automation with no secrets, never with the pool as it came.
  private async openSecrets(pool: Record<string, string>): Promise<void> {
    if (!this.opts.resolveSecrets) {
      this.secrets = pool;
      return;
    }
    try {
      this.secrets = await this.opts.resolveSecrets(pool);
    } catch (err) {
      this.secrets = {};
      this.log("error", "secrets could not be resolved", { error: err instanceof Error ? err.name : "unknown" });
    }
  }

  private async runHandler(frame: Frame, ws: WebSocket, signal: AbortSignal): Promise<void> {
    const runId = frame.run_id;
    const topic = frame.topic ?? "";
    if (!runId || (frame.type === "event" && !topic)) return;
    await this.secretsReady;
    // The server sends the next event as soon as a run is reported, which can be before its handler has stopped.
    const run = async () => {
      if (signal.aborted || this.stopped) return;
      this.opts.onRunState?.(true);
      try {
        await this.deliver(runId, topic, frame, ws, signal);
      } finally {
        this.opts.onRunState?.(false);
      }
    };
    this.lastRun = this.lastRun.then(run, run);
    await this.lastRun;
  }

  private async deliver(runId: string, topic: string, frame: Frame, ws: WebSocket, connection: AbortSignal): Promise<void> {
    // Fires when the run ends before its handler does: at its timeout, or with its connection.
    const cut = new AbortController();
    const signal = cut.signal;
    const onClose = () => cut.abort(connection.reason);
    connection.addEventListener("abort", onClose, { once: true });
    // Nothing is sent for a run the server has already recorded: its connection closed, or it was reported.
    const send = (f: Frame) => {
      if (!signal.aborted) ws.send(JSON.stringify(f));
    };
    send(runStartedFrame(runId));

    const handle = this.handlerOf(frame, topic);
    if (!handle) {
      send(runCrashedFrame(runId, frame.type === "run" ? "no onRun handler registered" : `no handler registered for topic ${topic}`));
      return;
    }

    const emitLog = (message: string, meta?: Record<string, unknown>) => {
      const line = logText({ ts: new Date().toISOString(), run_id: runId, message, ...meta });
      send(runLogFrame(runId, `${line}\n`));
    };
    const timeoutMs = this.opts.timeoutMs ?? DEFAULT_TIMEOUT_MS;
    const maxPausedMs = this.opts.maxPausedMs ?? DEFAULT_MAX_PAUSED_MS;
    const api = new ApiClient({
      baseUrl: this.opts.url,
      token: this.opts.token,
      signal,
    });
    const mayStart = (name: string) => {
      const key = `${runId}/${name}`;
      return new Promise<void>((resolve, reject) => {
        this.waitingSteps.set(key, resolve);
        signal.addEventListener("abort", () => reject(signal.reason), { once: true });
        send(stepStartedFrame(runId, name));
      }).finally(() => this.waitingSteps.delete(key));
    };
    const releaseConsole = captureConsole(emitLog);
    let handling: Promise<boolean> = Promise.resolve(false);

    try {
      const success = await withDeadline(
        (pause) => {
          const step = createStep({
            stored: { ...frame.steps },
            report: (r) => send(stepFinishedFrame(runId, r)),
            pause,
            signal,
            ...(this.stepsAsk && { mayStart }),
            serverStores: this.stepsStored,
          });
          const ctx = buildCtx(api, this.config, this.secrets, emitLog, eventRepository(topic, frame.payload), step);
          handling = (async () => handle(ctx))();
          return handling;
        },
        timeoutMs,
        maxPausedMs,
        signal,
      );
      send(runFinishedFrame(runId, success === true ? "success" : "failure"));
    } catch (err) {
      if (err instanceof TimeoutError) {
        emitLog(err.message);
        send(runFinishedFrame(runId, "failure"));
        cut.abort(err);
        return;
      }
      send(runCrashedFrame(runId, err instanceof Error ? err.message : String(err)));
    } finally {
      const ended = await endedWithin(handling, Math.min(timeoutMs, MAX_STOP_MS));
      connection.removeEventListener("abort", onClose);
      releaseConsole();
      if (!ended) this.giveUpOn(runId);
    }
  }

  // handlerOf binds a frame's handler to its payload: a run by hand's to the values given, an event's to the event.
  private handlerOf(frame: Frame, topic: string): ((ctx: Ctx<S>) => Promise<boolean>) | undefined {
    if (frame.type === "run") {
      const onRun = this.automation.getRunHandler();
      return onRun && ((ctx) => onRun((frame.payload ?? {}) as InputValues<I>, ctx));
    }
    const on = this.automation.getHandler(topic);
    return on && ((ctx) => on(frame.payload as EventPayloads[Topic], ctx));
  }

  private giveUpOn(runId: string): void {
    this.log("warn", "handler went on after its run ended", { run_id: runId });
    if (!this.opts.onStuckRun) return;
    this.stop();
    this.opts.onStuckRun();
  }
}
