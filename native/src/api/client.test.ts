import { api } from "@/api/client";
import { ApiError, errorMessage } from "@/api/errors";
import { readSessionToken, useSessionStore } from "@/stores/sessionStore";

jest.mock("expo-secure-store", () => {
  const secrets = new Map<string, string>();
  return {
    getItem: (key: string) => secrets.get(key) ?? null,
    setItem: (key: string, value: string) => void secrets.set(key, value),
    deleteItemAsync: async (key: string) => void secrets.delete(key),
  };
});

const mockFetch = jest.fn();
globalThis.fetch = mockFetch;

const respond = (status: number, body: unknown) =>
  mockFetch.mockResolvedValue({ ok: status < 300, status, text: async () => JSON.stringify(body) });

describe("api", () => {
  beforeEach(() => {
    mockFetch.mockReset();
    useSessionStore.getState().signIn("https://nexul.example.com", "ses_abc");
  });

  test("a 401 from any call signs the phone out", async () => {
    respond(401, { message: "unauthorized", code: "UNAUTHORIZED" });

    await expect(api.get("/api/auth/me")).rejects.toBeInstanceOf(ApiError);
    expect(useSessionStore.getState()).toMatchObject({ host: null, signedIn: false });
  });

  test("any other failure keeps the session", async () => {
    respond(500, { message: "boom", code: "INTERNAL" });

    await expect(api.get("/api/auth/me")).rejects.toMatchObject({ status: 500 });
    expect(useSessionStore.getState().signedIn).toBe(true);
  });

  // A 403 is how the server passes on what GitHub or another service refused it.
  test("another service's refusal reads in its own words and keeps the session", async () => {
    respond(403, { message: "list pull requests: GitHub refused Nexul's request: Bad credentials", code: "FORBIDDEN" });

    const refused = await api.get("/api/projects/p1/repos").catch((error: unknown) => error);
    expect(errorMessage(refused)).toBe("list pull requests: GitHub refused Nexul's request: Bad credentials");
    expect(useSessionStore.getState().signedIn).toBe(true);
  });

  test("a signed-out call fails without reaching the network", async () => {
    useSessionStore.getState().signOut();

    await expect(api.get("/api/auth/me")).rejects.toMatchObject({ status: 401 });
    expect(mockFetch).not.toHaveBeenCalled();
  });

  // Settling would run the write's onSuccess or onError, and both put the earlier account's data into the cache.
  test.each([
    ["an answer", 200],
    ["a 401", 401],
    ["a failure", 500],
  ])("%s for an earlier session reaches nobody and keeps the new one signed in", async (_, status) => {
    let finish: (response: unknown) => void = () => undefined;
    mockFetch.mockReturnValue(new Promise((resolve) => (finish = resolve)));
    const settled = jest.fn();
    api.put("/api/email/preference", { address: "alice@example.com" }).then(settled, settled);
    useSessionStore.getState().signOut();
    useSessionStore.getState().signIn("https://acme.example.com", "ses_new");

    finish({ ok: status < 300, status, text: async () => "{}" });
    await new Promise((resolve) => setImmediate(resolve));

    expect(settled).not.toHaveBeenCalled();
    expect({ host: useSessionStore.getState().host, token: readSessionToken() }).toEqual({ host: "https://acme.example.com", token: "ses_new" });
  });

  describe("a call given a deadline", () => {
    beforeEach(() => jest.useFakeTimers());
    afterEach(() => jest.useRealTimers());

    test("fails once the deadline passes, cuts the connection and says the change may not have saved", async () => {
      mockFetch.mockReturnValue(new Promise(() => {}));

      const move = api.patch("/api/tickets/t-1/status", { status: "st-2" }, 15_000);
      const settled = jest.fn();
      move.catch(settled);
      await jest.advanceTimersByTimeAsync(14_999);
      expect(settled).not.toHaveBeenCalled();
      await jest.advanceTimersByTimeAsync(1);

      const error = await move.catch((e: unknown) => e);
      expect(errorMessage(error)).toBe("The server didn't answer in time, so this may not have saved. Check, then try again.");
      expect((mockFetch.mock.calls[0][1] as RequestInit).signal?.aborted).toBe(true);
      expect(useSessionStore.getState().signedIn).toBe(true);
    });

    test("answers as usual when the server replies in time", async () => {
      respond(200, { id: "t-1" });

      await expect(api.patch("/api/tickets/t-1/status", { status: "st-2" }, 15_000)).resolves.toEqual({ id: "t-1" });
      expect(jest.getTimerCount()).toBe(0);
    });
  });

  test("calls go to the stored host with the bearer token", async () => {
    respond(200, { user: { id: "u1" } });

    await expect(api.post("/api/things", { a: 1 })).resolves.toEqual({ user: { id: "u1" } });
    expect(mockFetch).toHaveBeenCalledWith("https://nexul.example.com/api/things", {
      method: "POST",
      headers: { Accept: "application/json", "Content-Type": "application/json", Authorization: "Bearer ses_abc" },
      body: '{"a":1}',
      signal: expect.any(AbortSignal),
    });
  });
});
