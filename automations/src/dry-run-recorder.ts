// What a dry run's code meets instead of the outside: reads of the instance are real, every other call is listed and
// answered from here (ADR 0500). It is not a full lock: code that finds a way past these names is not stopped.
import { createRequire, syncBuiltinESMExports } from "node:module";

export type DryCallKind = "api" | "web" | "connection" | "program";

export interface DryCall {
  kind: DryCallKind;
  method: string;
  // The API path, the URL, or what a socket or a program was asked to open.
  target: string;
  body?: string;
  // The status the code was answered with; a refused connection or program has none.
  status?: number;
  // True when Nexul made the answer up because the call was not made; false for a real read.
  made_up: boolean;
}

export interface RecorderOptions {
  serverUrl: string;
  token: string;
  // The real fetch, taken before stopWaysOut replaces it.
  realFetch: (url: string, init: RequestInit) => Promise<Response>;
  onCall: (call: DryCall) => void;
}

export const MAX_TEXT = 8 * 1024;
const MADE_UP_ID = /\/dry-run-\d+(\/|$)/i;

export const cut = (text: string, max = MAX_TEXT): string => (text.length > max ? `${text.slice(0, max)}… (cut)` : text);

const isRecord = (v: unknown): v is Record<string, unknown> => typeof v === "object" && v !== null && !Array.isArray(v);

function parsed(text: string): unknown {
  try {
    return JSON.parse(text);
  } catch {
    return undefined;
  }
}

const answer = (status: number, body?: unknown): Response =>
  new Response(body === undefined ? null : JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });

// recordingFetch reads the instance's API for real, as the dry run's own read-only token, and only lists everything else.
export function recordingFetch({ serverUrl, token, realFetch, onCall }: RecorderOptions): (input: string | URL | Request, init?: RequestInit) => Promise<Response> {
  const instance = new URL(serverUrl);
  // What the made-up writes left behind, by path, so a later read of it finds it.
  const written = new Map<string, { status: number; body: unknown }>();
  let made = 0;

  // A redirect is not followed, since it could leave the instance.
  const read = (method: string, path: string) =>
    realFetch(`${instance.origin}${path}`, { method, headers: { Authorization: `Bearer ${token}` }, redirect: "manual" });

  const recordAt = async (path: string): Promise<Record<string, unknown> | undefined> => {
    const kept = written.get(path.toLowerCase());
    if (kept) return isRecord(kept.body) ? kept.body : undefined;
    if (MADE_UP_ID.test(path)) return undefined;
    const res = await read("GET", path).catch(() => undefined);
    const body = res?.ok ? parsed(await res.text()) : undefined;
    return isRecord(body) ? body : undefined;
  };

  // A change answers with the record it changes as it would read afterwards: the path's own, or for a path such as
  // /api/tickets/1/status, its parent's.
  const change = async (path: string, sent: unknown): Promise<unknown> => {
    const parent = path.slice(0, path.lastIndexOf("/"));
    const own = await recordAt(path);
    const above = own || parent.split("/").length < 4 ? undefined : await recordAt(parent);
    const record = { ...(own ?? above), ...(isRecord(sent) ? sent : {}) };
    written.set((above ? parent : path).toLowerCase(), { status: 200, body: record });
    return record;
  };

  const create = (path: string, sent: unknown): unknown => {
    made++;
    const record = { ...(isRecord(sent) ? sent : {}), id: `dry-run-${made}`, key: `DRY-RUN-${made}` };
    written.set(`${path}/${record.id}`.toLowerCase(), { status: 200, body: record });
    // What ctx.runPlay reads.
    return path === "/api/plays/queue" ? { ...record, state: "queued", reason: "" } : record;
  };

  const write = async (method: string, path: string, body: string): Promise<Response> => {
    if (method === "DELETE") {
      written.set(path.toLowerCase(), { status: 404, body: { message: "this dry run deleted it" } });
      return answer(204);
    }
    const sent = parsed(body);
    return answer(200, method === "POST" ? create(path, sent) : await change(path, sent));
  };

  const madeUpRead = (path: string): Response | undefined => {
    const kept = written.get(path.toLowerCase());
    if (kept) return answer(kept.status, kept.body);
    // Nothing hangs off a record that was never made.
    return MADE_UP_ID.test(path) ? answer(200, []) : undefined;
  };

  return async (input, init) => {
    const req = new Request(input as string, init);
    const url = new URL(req.url);
    const { method } = req;
    const reads = method === "GET" || method === "HEAD";
    const ours = url.origin === instance.origin && url.pathname.startsWith("/api/");
    const body = reads ? "" : await req.text();
    const call: DryCall = { kind: ours ? "api" : "web", method, target: ours ? `${url.pathname}${url.search}` : url.href, made_up: true };
    if (body) call.body = cut(body);

    if (!ours) {
      onCall({ ...call, status: 200 });
      return answer(200, {});
    }
    const res = reads ? madeUpRead(url.pathname) : await write(method, url.pathname, body);
    if (res) {
      onCall({ ...call, status: res.status });
      return res;
    }
    const real = await read(method, `${url.pathname}${url.search}`);
    onCall({ ...call, status: real.status, made_up: false });
    return real;
  };
}

// The names a script opens a connection or starts a program by, and what a dry run lists each as.
const WAYS_OUT: [module: string, kind: DryCallKind, names: string[]][] = [
  ["node:net", "connection", ["connect", "createConnection", "createServer"]],
  ["node:tls", "connection", ["connect", "createServer"]],
  ["node:http", "web", ["request", "get", "createServer", "ClientRequest"]],
  ["node:https", "web", ["request", "get", "createServer"]],
  ["node:http2", "connection", ["connect", "createServer", "createSecureServer"]],
  ["node:dgram", "connection", ["createSocket"]],
  ["node:child_process", "program", ["exec", "execFile", "execFileSync", "execSync", "fork", "spawn", "spawnSync"]],
  // A thread starts with none of these names replaced.
  ["node:worker_threads", "program", ["Worker"]],
  ["node:cluster", "program", ["fork"]],
  ["bun:ffi", "program", ["dlopen", "linkSymbols", "cc"]],
];
const BUN_WAYS_OUT: [kind: DryCallKind, names: string[]][] = [
  ["connection", ["connect", "listen", "serve", "udpSocket", "SQL", "sql", "postgres", "redis", "RedisClient", "s3", "S3Client"]],
  ["program", ["spawn", "spawnSync", "$"]],
];
const GLOBAL_WAYS_OUT: [name: string, kind: DryCallKind][] = [
  ["WebSocket", "connection"],
  ["EventSource", "connection"],
  ["Worker", "program"],
];

const ADDRESS_FIELDS = ["protocol", "host", "hostname", "port", "path", "method"];

// Only the address and the command: options also carry headers and environments.
function describe(args: unknown[]): string {
  const words = args.map((arg) => {
    if (typeof arg === "string" || typeof arg === "number") return String(arg);
    if (arg instanceof URL) return arg.href;
    if (Array.isArray(arg)) return arg.filter((a) => typeof a === "string" || typeof a === "number").join(" ");
    if (!isRecord(arg)) return "";
    return ADDRESS_FIELDS.flatMap((name) => (arg[name] === undefined ? [] : [`${name}=${String(arg[name])}`])).join(" ");
  });
  return cut(words.filter(Boolean).join(" "), 500);
}

// stopWaysOut replaces the usual ways to reach outside this process, before the script loads: fetch by the recording one,
// and each socket, server or program by a function that lists the attempt and throws.
export function stopWaysOut(fetchImpl: ReturnType<typeof recordingFetch>, onCall: (call: DryCall) => void): void {
  const refuse = (kind: DryCallKind, name: string) =>
    function refused(...args: unknown[]): never {
      onCall({ kind, method: name, target: describe(args), made_up: true });
      throw new Error(`a dry run lists ${name} and does not run it`);
    };
  const require = createRequire(import.meta.url);
  // Loaded first: one of these modules may use another while it loads.
  const loaded = WAYS_OUT.map(([module]) => require(module) as Record<string, unknown>);
  WAYS_OUT.forEach(([module, kind, names], i) => {
    for (const name of names) loaded[i]![name] = refuse(kind, `${module.split(":")[1]}.${name}`);
  });
  const { Socket } = loaded[0] as unknown as typeof import("node:net");
  Socket.prototype.connect = refuse("connection", "net.Socket.connect");
  syncBuiltinESMExports();

  // Bun.fetch alone can't be replaced; the dead proxy in this process's environment stops it (dry-run.ts).
  for (const [kind, names] of BUN_WAYS_OUT) for (const name of names) Object.assign(Bun, { [name]: refuse(kind, `Bun.${name}`) });
  for (const [name, kind] of GLOBAL_WAYS_OUT) Object.assign(globalThis, { [name]: refuse(kind, name) });
  Object.assign(globalThis, { fetch: fetchImpl });
}
