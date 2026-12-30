import { REQUEST_TIMEOUT_MS, requestTimeoutMs, timedOutMessage } from "@nexul/client-core/requestTimeout";

import { ApiError, RequestTimedOut } from "@/api/errors";
import { readSessionToken, useSessionStore } from "@/stores/sessionStore";

const parseBody = async (response: Response): Promise<unknown> => {
  const text = await response.text();
  if (text === "") return null;
  try {
    return JSON.parse(text) as unknown;
  } catch {
    return text;
  }
};

type Method = "GET" | "POST" | "PUT" | "PATCH" | "DELETE";

export interface RequestOptions {
  method?: Method;
  body?: unknown;
  token?: string;
  timeoutMs?: number;
}

// The deadline covers the body too, aborts the connection, and rejects even when a stalled fetch ignores the abort.
const within = <T>(method: Method, timeoutMs: number, work: (signal: AbortSignal) => Promise<T>): Promise<T> => {
  const controller = new AbortController();
  let timer: ReturnType<typeof setTimeout> | undefined;
  const deadline = new Promise<never>((_, reject) => {
    timer = setTimeout(() => {
      reject(new RequestTimedOut(timedOutMessage(method)));
      controller.abort();
    }, timeoutMs);
  });
  return Promise.race([work(controller.signal), deadline]).finally(() => clearTimeout(timer));
};

// The one fetch every call goes through: JSON in and out, a bearer when there is one, ApiError on a non-2xx.
export const requestJSON = async <T>(url: string, options: RequestOptions = {}): Promise<T> => {
  const method = options.method ?? "GET";
  const headers: Record<string, string> = { Accept: "application/json" };
  if (options.body !== undefined) headers["Content-Type"] = "application/json";
  if (options.token) headers.Authorization = `Bearer ${options.token}`;
  const init = { method, headers, body: options.body === undefined ? null : JSON.stringify(options.body) };
  const { response, body } = await within(method, options.timeoutMs ?? REQUEST_TIMEOUT_MS, async (signal) => {
    const answer = await fetch(url, { ...init, signal });
    return { response: answer, body: await parseBody(answer) };
  });
  if (!response.ok) throw new ApiError(response.status, body, `${method} ${url} failed: ${response.status}`);
  return body as T;
};

// Someone else signed in while the request was out.
const replaced = (token: string): boolean => readSessionToken() !== null && readSessionToken() !== token;

// Not a rejection: a write's onError puts the old value back, which would be the earlier account's data in the next one's cache.
const unanswered = (): Promise<never> => new Promise(() => undefined);

const call = async <T>(method: Method, path: string, body?: unknown, timeoutMs?: number): Promise<T> => {
  const { host } = useSessionStore.getState();
  const token = readSessionToken();
  if (!host || !token) throw new ApiError(401, null, `${method} ${path} failed: signed out`);
  try {
    const answer = await requestJSON<T>(`${host}${path}`, { method, body, token, timeoutMs: timeoutMs ?? requestTimeoutMs(path) });
    return replaced(token) ? await unanswered() : answer;
  } catch (error) {
    if (replaced(token)) return unanswered();
    // A 401 from any call means the session is gone: back to first-run, cache cleared.
    if (error instanceof ApiError && error.status === 401) useSessionStore.getState().signOut();
    throw error;
  }
};

export const api = {
  get: <T>(path: string) => call<T>("GET", path),
  post: <T>(path: string, body?: unknown) => call<T>("POST", path, body),
  put: <T>(path: string, body?: unknown) => call<T>("PUT", path, body),
  patch: <T>(path: string, body?: unknown, timeoutMs?: number) => call<T>("PATCH", path, body, timeoutMs),
  delete: <T>(path: string, timeoutMs?: number) => call<T>("DELETE", path, undefined, timeoutMs),
};
