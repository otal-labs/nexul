// Durable steps (ADR 0291): a step's result is stored against the event, so when the same event is delivered again
// after a restart, a finished step hands back its result instead of running its side effect a second time.

export interface StepRunOptions {
  // How many more times a failing step runs before the handler fails, each after twice the last wait; 0 by default.
  retries?: number;
  // The first wait between attempts, 1000 by default and at most an hour.
  backoffMs?: number;
}

export interface Step {
  // run calls fn once per event and stores what it returns, which must be JSON; a stored result is returned as JSON.
  run<T>(name: string, fn: () => T | Promise<T>, opts?: StepRunOptions): Promise<T>;
  // sleep waits ms without counting against the handler timeout; after a restart it waits only what is left.
  sleep(name: string, ms: number): Promise<void>;
}

export interface StepReport {
  name: string;
  ok: boolean;
  result?: unknown;
  error?: string;
  attempts: number;
  startedAt: number;
}

export interface StepDeps {
  // The done steps' results by name, from the event frame.
  stored: Record<string, unknown>;
  report: (report: StepReport) => void;
  // pause waits ms of time the run timeout does not count.
  pause: (ms: number) => Promise<void>;
  // Fires when the run times out or its connection closes; no step starts after it.
  signal?: AbortSignal;
  // Resolves once the server says the step may start, and never on a connection whose server is gone: the event may have
  // been handed to another host by then, and the step done there. Absent, a step starts at once.
  mayStart?: (name: string) => Promise<void>;
  // Whether the server said it stores step results; without it a step would run again on every redelivery.
  serverStores: boolean;
}

export const MAX_STEPS = 100;
export const MAX_STEP_RESULT_BYTES = 32 * 1024;
export const MAX_STEP_SLEEP_MS = 60 * 60 * 1000;
const MAX_STEP_NAME = 200;
const MAX_RETRIES = 10;
const DEFAULT_BACKOFF_MS = 1000;

export function createStep({ stored, report, pause, signal, mayStart, serverStores }: StepDeps): Step {
  const seen = new Set<string>();

  const claim = (name: string) => {
    if (!serverStores) throw new Error('this Nexul server does not store steps: update it to a version whose hello lists "steps" to use ctx.step');
    if (!name || name.length > MAX_STEP_NAME) throw new Error(`a step name is 1 to ${MAX_STEP_NAME} characters`);
    if (seen.has(name)) throw new Error(`step "${name}" ran twice; each step in a handler needs its own name`);
    if (seen.size >= MAX_STEPS) throw new Error(`a handler runs at most ${MAX_STEPS} steps`);
    seen.add(name);
  };

  const run = async <T>(name: string, fn: () => T | Promise<T>, opts: StepRunOptions = {}): Promise<T> => {
    claim(name);
    if (Object.hasOwn(stored, name)) return stored[name] as T;
    const retries = Math.min(Math.max(opts.retries ?? 0, 0), MAX_RETRIES);
    const backoffMs = Math.min(Math.max(opts.backoffMs ?? DEFAULT_BACKOFF_MS, 0), MAX_STEP_SLEEP_MS);
    const startedAt = Date.now();
    let attempts = 0;
    const fail = (message: string) => report({ name, ok: false, error: message, attempts, startedAt });
    const attempt = async (): Promise<unknown> => {
      signal?.throwIfAborted();
      await mayStart?.(name);
      signal?.throwIfAborted();
      attempts++;
      try {
        return await fn();
      } catch (err) {
        if (attempts > retries) {
          fail(err instanceof Error ? err.message : String(err));
          throw err;
        }
        await pause(backoffMs * 2 ** (attempts - 1));
        return attempt();
      }
    };
    const json = JSON.stringify((await attempt()) ?? null);
    if (new TextEncoder().encode(json).length > MAX_STEP_RESULT_BYTES) {
      const message = `step "${name}" returned over ${MAX_STEP_RESULT_BYTES} bytes of JSON`;
      fail(message);
      throw new Error(message);
    }
    const result = JSON.parse(json) as T;
    stored[name] = result;
    report({ name, ok: true, result, attempts, startedAt });
    return result;
  };

  const sleep = async (name: string, ms: number): Promise<void> => {
    if (!(ms >= 0 && ms <= MAX_STEP_SLEEP_MS)) throw new Error(`step.sleep waits 0 to ${MAX_STEP_SLEEP_MS}ms`);
    const { wake_at } = await run(name, () => ({ wake_at: Date.now() + ms }));
    const left = wake_at - Date.now();
    if (left > 0) await pause(left);
  };

  return { run, sleep };
}
