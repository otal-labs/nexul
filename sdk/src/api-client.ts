// Typed client over the HTTP gateway, as a `dep_` personal access token (the CLI) or an automation's `dat_` token.

export class ApiError extends Error {
  constructor(
    readonly status: number,
    readonly body: unknown,
    message: string,
  ) {
    super(message);
    this.name = "ApiError";
  }
}

// FetchLike deliberately isn't `typeof fetch` — Bun's global fetch type
// carries Bun-specific extras (e.g. `preconnect`) that a plain mock or the
// standard DOM fetch signature doesn't have, and none of that is used here.
export type FetchLike = (input: string, init?: RequestInit) => Promise<Response>;

export interface ApiClientOptions {
  baseUrl: string;
  token: string;
  fetchImpl?: FetchLike;
  // Ends a request under way, and any wait to send it again, once it fires.
  signal?: AbortSignal;
}

// The waits before a failed request is sent again: 3 s in all, a tenth of a handler's default timeout.
const RETRY_WAITS_MS = [200, 800, 2000];
const PASSING = [429, 500, 502, 503, 504];

export function abortableSleep(ms: number, signal?: AbortSignal): Promise<void> {
  return new Promise((resolve, reject) => {
    if (signal?.aborted) return reject(signal.reason);
    const timer = setTimeout(() => {
      signal?.removeEventListener("abort", onAbort);
      resolve();
    }, ms);
    const onAbort = () => {
      clearTimeout(timer);
      reject(signal?.reason);
    };
    signal?.addEventListener("abort", onAbort, { once: true });
  });
}

// passed says whether answer is a failure worth sending the call again after. A POST whose work may be done is not sent
// twice: not when its reply was lost, and not after a RETRYABLE 503, which can come from halfway through the work.
function passed(verb: string, answer: Error): boolean {
  if (!(answer instanceof ApiError)) return verb !== "POST";
  if (verb !== "POST") return PASSING.includes(answer.status);
  const code = typeof answer.body === "object" && answer.body !== null && "code" in answer.body ? answer.body.code : undefined;
  return answer.status === 429 || (answer.status === 503 && code !== "RETRYABLE");
}

export class ApiClient {
  private readonly baseUrl: string;
  private readonly token: string;
  private readonly fetchImpl: FetchLike;
  private readonly signal: AbortSignal | undefined;

  constructor(opts: ApiClientOptions) {
    this.baseUrl = opts.baseUrl.replace(/\/+$/, "");
    this.token = opts.token;
    this.fetchImpl = opts.fetchImpl ?? fetch;
    this.signal = opts.signal;
  }

  // request sends a call that failed in passing again before the caller hears of it, since a handler that throws ends its
  // event's only run (ADR 0291); any other answer goes to the caller at once.
  async request<T>(method: string, path: string, body?: unknown): Promise<T> {
    const verb = method.toUpperCase();
    let failed: Error | undefined;
    for (const wait of [...RETRY_WAITS_MS, undefined]) {
      this.signal?.throwIfAborted();
      const answer = await this.send(method, path, body).catch((err: unknown) => (err instanceof Error ? err : new Error(String(err))));
      this.signal?.throwIfAborted();
      if (!(answer instanceof Error)) return (answer ? JSON.parse(answer) : undefined) as T;
      // An earlier try deleted it and only that reply was lost.
      if (failed && verb === "DELETE" && answer instanceof ApiError && answer.status === 404) break;
      const passing = passed(verb, answer);
      // A refusal of the second try can be the first one's own work, so it carries what the first one met.
      if (!passing && failed) answer.message += ` (sent again after: ${failed.message})`;
      if (!passing || wait === undefined) throw answer;
      failed = answer;
      await abortableSleep(wait, this.signal);
    }
    return undefined as T;
  }

  // send makes the call once: the answer's text, an ApiError when it is not an OK one, or why no answer came.
  private async send(method: string, path: string, body?: unknown): Promise<string> {
    const init: RequestInit = {
      method,
      headers: {
        Authorization: `Bearer ${this.token}`,
        ...(body !== undefined ? { "Content-Type": "application/json" } : {}),
      },
    };
    if (body !== undefined) init.body = JSON.stringify(body);
    if (this.signal) init.signal = this.signal;
    const res = await this.fetchImpl(`${this.baseUrl}${path}`, init);
    if (res.status === 204) return "";
    const text = await res.text();
    if (res.ok) return text;
    const answer = parseBody(text);
    throw new ApiError(res.status, answer, `${method} ${path} failed: ${res.status}${serverText(answer, text)}`);
  }

  readonly automations = {
    // Without a workspace it lists every workspace's automations the token's creator can read.
    list: <T = unknown>(workspaceId?: string) =>
      this.request<T>("GET", `/api/automations${workspaceId ? `?workspace_id=${encodeURIComponent(workspaceId)}` : ""}`),
    get: <T = unknown>(id: string) => this.request<T>("GET", `/api/automations/${id}`),
    updateConfig: <T = unknown>(id: string, configValues: unknown) =>
      this.request<T>("PATCH", `/api/automations/${id}/config`, { config_values: configValues }),
    setEnabled: <T = unknown>(id: string, enabled: boolean) =>
      this.request<T>("PATCH", `/api/automations/${id}/enabled`, { enabled }),
    versions: {
      push: <T = unknown>(id: string, code: string, message?: string, source?: string) =>
        this.request<T>("POST", `/api/automations/${id}/versions`, { code, message, source }),
      list: <T = unknown>(id: string) => this.request<T>("GET", `/api/automations/${id}/versions`),
      get: <T = unknown>(id: string, versionId: string) => this.request<T>("GET", `/api/automations/${id}/versions/${versionId}`),
      diff: <T = unknown>(id: string) => this.request<T>("GET", `/api/automations/${id}/versions/diff`),
      merge: <T = unknown>(id: string, versionId: string) => this.request<T>("POST", `/api/automations/${id}/versions/${versionId}/merge`),
      rollback: <T = unknown>(id: string, versionId: string) =>
        this.request<T>("POST", `/api/automations/${id}/versions/${versionId}/rollback`),
    },
    runs: {
      list: <T = unknown>(id: string, limit?: number) =>
        this.request<T>("GET", `/api/automations/${id}/runs${limit ? `?limit=${limit}` : ""}`),
      get: <T = unknown>(id: string, runId: string) => this.request<T>("GET", `/api/automations/${id}/runs/${runId}`),
    },
  };

  readonly secrets = {
    list: <T = unknown>() => this.request<T>("GET", "/api/automation-secrets"),
    set: (name: string, value: string) => this.request<void>("PUT", `/api/automation-secrets/${name}`, { value }),
    delete: (name: string) => this.request<void>("DELETE", `/api/automation-secrets/${name}`),
  };
}

// parseBody reads an error body as JSON, falling back to its text, since a proxy in front may answer in plain text.
function parseBody(text: string): unknown {
  if (!text) return undefined;
  try {
    return JSON.parse(text);
  } catch {
    return text;
  }
}

// serverText is the gateway's own message, so run history says why ("no play named …"), not only the status.
function serverText(body: unknown, text: string): string {
  const message = typeof body === "object" && body !== null && "message" in body ? body.message : undefined;
  if (typeof message === "string" && message) return `: ${message}`;
  return typeof body === "string" && text ? `: ${text.slice(0, 200)}` : "";
}
