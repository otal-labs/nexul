import { afterEach, beforeEach, describe, expect, it, jest, mock } from "bun:test";
import { ApiClient, ApiError } from "../src/api-client.ts";

function fakeFetch(response: { status: number; body?: unknown }) {
  return mock(async (_input: string, _init?: RequestInit) => new Response(response.body !== undefined ? JSON.stringify(response.body) : null, { status: response.status }));
}

// answers replies with each entry in turn, the last one over and over: a status, "lost" for no reply at all, or
// "retryable" for the 503 of a call that may have stopped halfway.
function answers(...script: Array<number | "lost" | "retryable">) {
  let n = 0;
  const fetchImpl = mock(async (_input: string, _init?: RequestInit) => {
    const next = script[Math.min(n++, script.length - 1)]!;
    if (next === "lost") throw new Error("The socket connection was closed unexpectedly");
    if (next === "retryable") return Response.json({ message: `answer ${n}`, code: "RETRYABLE" }, { status: 503 });
    return new Response(JSON.stringify({ message: `answer ${n}` }), { status: next });
  });
  const controller = new AbortController();
  const api = new ApiClient({ baseUrl: "https://x", token: "t", fetchImpl, signal: controller.signal });
  return { api, fetchImpl, controller };
}

// settled runs work with the clock moved on by itself, and says how it ended and how long it waited.
async function settled(work: Promise<unknown>): Promise<{ result: unknown; waited: number }> {
  const started = Date.now();
  let result: { value: unknown } | undefined;
  work.then(
    (value) => (result = { value }),
    (value) => (result = { value }),
  );
  while (!result) {
    for (let i = 0; i < 20; i++) await Promise.resolve();
    if (!result) jest.advanceTimersByTime(50);
  }
  return { result: result.value, waited: Date.now() - started };
}

describe("ApiClient, when a call fails in passing", () => {
  beforeEach(() => void jest.useFakeTimers());
  afterEach(() => void jest.useRealTimers());

  const passing = [429, 500, 502, 503, "retryable", 504, "lost"] as const;
  it.each(["GET", "PUT", "PATCH", "DELETE"].flatMap((method) => passing.map((failure) => [method, failure] as const)))(
    "sends a %s again after %p, and the caller sees only the answer",
    async (method, failure) => {
      const { api, fetchImpl } = answers(failure, 200);
      expect((await settled(api.request(method, "/api/tickets/t1", { a: 1 }))).result).toEqual({ message: "answer 2" });
      expect(fetchImpl.mock.calls.map(([, init]) => init?.body)).toEqual(['{"a":1}', '{"a":1}']);
    },
  );

  it.each([
    [429, 2],
    [503, 2],
    ["retryable", 1],
    [500, 1],
    [502, 1],
    [504, 1],
    ["lost", 1],
  ] as const)("after %p a POST is sent %d time(s), since any other may have done its work", async (failure, times) => {
    const { api, fetchImpl } = answers(failure, 200);
    await settled(api.request("POST", "/api/tickets", {}));
    expect(fetchImpl).toHaveBeenCalledTimes(times);
  });

  it.each([400, 401, 403, 404, 409, 422, 501])("hands a %d to the caller at once", async (status) => {
    const { api, fetchImpl } = answers(status, 200);
    const { result, waited } = await settled(api.request("PATCH", "/api/tickets/t1", {}));
    expect(result).toMatchObject({ status, message: `PATCH /api/tickets/t1 failed: ${status}: answer 1` });
    expect([fetchImpl.mock.calls.length, waited]).toEqual([1, 0]);
  });

  it("gives up with the real cause, well inside the 30 seconds a handler has", async () => {
    const { api, fetchImpl } = answers(503);
    const { result, waited } = await settled(api.request("GET", "/api/statuses"));
    expect(result).toMatchObject({ name: "ApiError", status: 503, message: "GET /api/statuses failed: 503: answer 4" });
    expect(fetchImpl).toHaveBeenCalledTimes(4);
    expect(waited).toBeLessThan(5000);
  });

  it("takes a deleted thing that is gone the second time as deleted", async () => {
    const { api } = answers("lost", 404);
    expect((await settled(api.request("DELETE", "/api/tickets/t1"))).result).toBeUndefined();
  });

  it("says what the first try met when the second is refused, which can be the first one's own work", async () => {
    const { api } = answers("lost", 409);
    const { result } = await settled(api.request("PATCH", "/api/tickets/t1", { expected_updated_at: "x" }));
    expect(result).toMatchObject({
      status: 409,
      message: "PATCH /api/tickets/t1 failed: 409: answer 2 (sent again after: The socket connection was closed unexpectedly)",
    });
  });

  it("sends nothing more once its handler is stopped", async () => {
    const { api, fetchImpl, controller } = answers(503);
    const call = api.request("GET", "/api/statuses");
    setTimeout(() => controller.abort(new Error("the run ended")), 100);
    const { result, waited } = await settled(call);
    expect(result).toEqual(new Error("the run ended"));
    expect([fetchImpl.mock.calls.length, waited]).toEqual([1, 100]);
  });
});

describe("ApiClient", () => {
  it("sends the token as a Bearer header and JSON-encodes the body", async () => {
    const fetchImpl = fakeFetch({ status: 200, body: { ok: true } });
    const api = new ApiClient({ baseUrl: "https://instance.example.com/", token: "dep_abc", fetchImpl });

    await api.request("POST", "/api/automations", { name: "x" });

    const [url, init] = fetchImpl.mock.calls[0]!;
    expect(url).toBe("https://instance.example.com/api/automations");
    expect((init!.headers as Record<string, string>).Authorization).toBe("Bearer dep_abc");
    expect(init!.body).toBe(JSON.stringify({ name: "x" }));
  });

  it("treats 204 as no content", async () => {
    const api = new ApiClient({ baseUrl: "https://x", token: "t", fetchImpl: fakeFetch({ status: 204 }) });
    await expect(api.request("DELETE", "/api/automations/1")).resolves.toBeUndefined();
  });

  it("throws ApiError with status and parsed body on a non-2xx response", async () => {
    const api = new ApiClient({ baseUrl: "https://x", token: "t", fetchImpl: fakeFetch({ status: 403, body: { error: "forbidden" } }) });
    await expect(api.request("GET", "/api/automations")).rejects.toMatchObject(
      new ApiError(403, { error: "forbidden" }, "GET /api/automations failed: 403"),
    );
  });

  it("carries the server's message in an ApiError, so run history says why", async () => {
    const body = { message: 'not found: no play named "Fix" in this workspace', code: "NOT_FOUND" };
    const api = new ApiClient({ baseUrl: "https://x", token: "t", fetchImpl: fakeFetch({ status: 404, body }) });
    await expect(api.request("POST", "/api/plays/queue", {})).rejects.toMatchObject(
      new ApiError(404, body, 'POST /api/plays/queue failed: 404: not found: no play named "Fix" in this workspace'),
    );
  });

  it("keeps a plain-text error body rather than failing to parse it", async () => {
    const fetchImpl = mock(async () => new Response("Bad Request", { status: 400 }));
    const api = new ApiClient({ baseUrl: "https://x", token: "t", fetchImpl });
    await expect(api.request("GET", "/api/automations")).rejects.toMatchObject(
      new ApiError(400, "Bad Request", "GET /api/automations failed: 400: Bad Request"),
    );
  });

  it("wires the automations version-push helper to the right path and payload", async () => {
    const fetchImpl = fakeFetch({ status: 201, body: { id: "v1" } });
    const api = new ApiClient({ baseUrl: "https://x", token: "t", fetchImpl });
    await api.automations.versions.push("auto-1", "console.log(1)", "initial", "src");
    const [url, init] = fetchImpl.mock.calls[0]!;
    expect(url).toBe("https://x/api/automations/auto-1/versions");
    expect(JSON.parse(init!.body as string)).toEqual({ code: "console.log(1)", message: "initial", source: "src" });
  });

  it("lists one workspace's automations when given one, and every readable workspace's without", async () => {
    const fetchImpl = fakeFetch({ status: 200, body: [] });
    const api = new ApiClient({ baseUrl: "https://x", token: "t", fetchImpl });
    await api.automations.list("ws-1");
    await api.automations.list();
    expect(fetchImpl.mock.calls.map(([url]) => url)).toEqual([
      "https://x/api/automations?workspace_id=ws-1",
      "https://x/api/automations",
    ]);
  });
});
