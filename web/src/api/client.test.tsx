import { AxiosError } from "axios";
import { toast } from "sonner";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { api, errorMessage } from "@/api/client";
import { useSessionStore } from "@/stores/sessionStore";
import { useSetupPassStore } from "@/stores/setupPassStore";
import { useViewAsStore } from "@/stores/viewAsStore";
import { useWorkspaceStore } from "@/stores/workspaceStore";

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

describe("errorMessage", () => {
  it.each([
    ["field error wins", { message: "m", code: "c", errors: { title: ["Title is required"] } }, "Title is required"],
    ["falls back to message", { message: "not found", code: "not_found" }, "not found"],
    ["a refusal shows the sentence of the rule behind it", { message: "forbidden: docs:lock required (Denied on doc Spec for role Client)", code: "FORBIDDEN", details: { action: "docs:lock", sentence: "Denied on doc Spec for role Client" } }, "Denied on doc Spec for role Client"],
    ["a refusal with no sentence keeps its message", { message: "forbidden: docs:lock required", code: "FORBIDDEN", details: { sentence: "" } }, "forbidden: docs:lock required"],
    ["an unconnected GitHub says who connects it, not the server's own trail", { message: "resolve git provider for acme/widgets: connector github is not connected: get credentials github: not found", code: "git_host_not_connected" }, "This instance isn't connected to GitHub. Its Owner connects it under Settings → Connectors."],
    ["a refusal names no row by its id", { message: "ticket 01a2a0ed-8342-7cb0-9a41-c96a05e42bc4 is done and is never reopened", code: "CONFLICT" }, "ticket is done and is never reopened"],
    ["falls back to default", undefined, "Something went wrong"],
  ])("%s", (_name, data, expected) => {
    if (data === undefined) {
      expect(errorMessage(undefined)).toBe(expected);
      return;
    }
    const error = { response: { data } };
    expect(errorMessage(error)).toBe(expected);
  });

  it("falls back to the axios error's own message when the response has no body", () => {
    expect(errorMessage(new Error("Network Error"))).toBe("Network Error");
  });

  it("says the server can't be reached in plain words when no answer came back", () => {
    expect(errorMessage(new AxiosError("Network Error", "ERR_NETWORK"))).toBe("Can't reach the server. Check your connection and try again.");
  });

  it("says a write that timed out may not have saved, not axios's timeout text", () => {
    expect(errorMessage(new AxiosError("timeout of 15000ms exceeded", "ECONNABORTED"))).toBe("The server didn't answer in time, so this may not have saved. Check, then try again.");
  });

  it("gives a 500's reference in place of its hidden message, and plain words for a proxy's page", () => {
    const fault = { response: { status: 500, data: { message: "internal error", code: "INTERNAL", request_id: "r-1" } } };
    expect(errorMessage(fault)).toContain("reference: r-1");
    expect(errorMessage({ response: { status: 502, data: "<html>502 Bad Gateway</html>" } })).toBe("The server can't be reached right now. Try again in a moment.");
  });

  it("returns the first field error even when a message exists", () => {
    const error = { response: { data: { message: "validation failed", code: "invalid", errors: { name: ["a"], title: ["b"] } } } };
    expect(errorMessage(error)).toBe("a");
  });
});

const captureAuth = async () => {
  let captured: { headers: Record<string, string> } | undefined;
  await api.get("/ping", {
    adapter: async (config) => {
      captured = config;
      return { data: {}, status: 200, statusText: "OK", headers: {}, config };
    },
  });
  return captured?.headers.Authorization;
};

const FUTURE = "2999-01-01T00:00:00Z";

describe("api client interceptors", () => {
  beforeEach(() => {
    useSessionStore.setState({ token: null, isLoggedIn: false });
    useSetupPassStore.setState({ token: null, expiresAt: null, code: null });
  });

  it("clears a refused setup pass on 401 without redirecting to /login", async () => {
    useSetupPassStore.getState().unlock({ token: "pass-1", expires_at: FUTURE }, "nxs_abc");
    const assignMock = vi.fn();
    Object.defineProperty(window, "location", {
      configurable: true,
      value: { pathname: "/", assign: assignMock },
    });
    const error = { response: { status: 401, data: { message: "unauthorized", code: "unauthorized" } }, message: "401" };
    await expect(api.get("/api/dns/zones", { adapter: async (config) => Promise.reject({ ...error, config }) })).rejects.toMatchObject({
      message: "401",
    });
    expect(useSetupPassStore.getState().token).toBeNull();
    expect(assignMock).not.toHaveBeenCalled();
  });

  it("does not send an expired setup pass", async () => {
    useSetupPassStore.getState().unlock({ token: "pass-1", expires_at: "2000-01-01T00:00:00Z" }, "nxs_abc");
    expect(await captureAuth()).toBeUndefined();
    expect(useSetupPassStore.getState().token).toBeNull();
  });

  it("sends the setup pass as the bearer when there is no session", async () => {
    useSetupPassStore.getState().unlock({ token: "pass-1", expires_at: FUTURE }, "nxs_abc");
    expect(await captureAuth()).toBe("Bearer pass-1");
  });

  it("prefers the session over a leftover setup pass", async () => {
    useSetupPassStore.getState().unlock({ token: "pass-1", expires_at: FUTURE }, "nxs_abc");
    useSessionStore.getState().login("tok-1");
    expect(await captureAuth()).toBe("Bearer tok-1");
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("injects the bearer token from the session store", async () => {
    useSessionStore.getState().login("tok-1");
    let captured: { headers: Record<string, string> } | undefined;
    await api.get("/ping", {
      adapter: async (config) => {
        captured = config;
        return { data: {}, status: 200, statusText: "OK", headers: {}, config };
      },
    });
    expect(captured?.headers.Authorization).toBe("Bearer tok-1");
  });

  it("does not add the header when no token is present", async () => {
    let captured: { headers: Record<string, string> } | undefined;
    await api.get("/ping", {
      adapter: async (config) => {
        captured = config;
        return { data: {}, status: 200, statusText: "OK", headers: {}, config };
      },
    });
    expect(captured?.headers.Authorization).toBeUndefined();
  });

  it("logs out, forgets the stored workspace and redirects on a 401 response", async () => {
    useSessionStore.getState().login("tok-1");
    useWorkspaceStore.getState().selectWorkspace("ws-1", "acme");
    const assignMock = vi.fn();
    Object.defineProperty(window, "location", {
      configurable: true,
      value: { pathname: "/", assign: assignMock },
    });
    const error = {
      response: { status: 401, data: { message: "unauthorized", code: "unauthorized" } },
      message: "Request failed",
    };
    await expect(
      api.get("/ping", { adapter: async (config) => Promise.reject({ ...error, config }) }),
    ).rejects.toMatchObject({ message: "Request failed" });
    expect(useSessionStore.getState().isLoggedIn).toBe(false);
    expect(useWorkspaceStore.getState()).toMatchObject({ selectedWorkspaceId: "", selectedWorkspaceSlug: "" });
    expect(localStorage.getItem("workspace")).toBeNull();
    expect(assignMock).toHaveBeenCalledWith("/login");
  });

  it("does not redirect when already on /login", async () => {
    const assignMock = vi.fn();
    Object.defineProperty(window, "location", {
      configurable: true,
      value: { pathname: "/login", assign: assignMock },
    });
    const error = {
      response: { status: 401, data: { message: "unauthorized", code: "unauthorized" } },
      message: "Request failed",
    };
    await expect(
      api.get("/ping", { adapter: async (config) => Promise.reject({ ...error, config }) }),
    ).rejects.toMatchObject({ message: "Request failed" });
    expect(assignMock).not.toHaveBeenCalled();
  });

  // Resolves once the request is out, carrying the session of that moment, with the server's refusal still to come.
  const sentToBeRefused = () =>
    new Promise<() => Promise<unknown>>((sent) => {
      const answer = api
        .get("/ping", {
          adapter: (config) =>
            new Promise((_, reject) => {
              sent(() => {
                reject({ response: { status: 401, data: { message: "unauthorized", code: "unauthorized" } }, message: "401", config });
                return answer;
              });
            }),
        })
        .catch(() => undefined);
    });

  it("ignores a 401 that answers for the last account's session after the next one signed in", async () => {
    const assignMock = vi.fn();
    Object.defineProperty(window, "location", { configurable: true, value: { pathname: "/", assign: assignMock } });
    useSessionStore.getState().login("tok-alice");
    const refuseNow = await sentToBeRefused();
    useSessionStore.getState().logout();
    useSessionStore.getState().login("tok-bob");
    await refuseNow();
    expect(useSessionStore.getState().token).toBe("tok-bob");
    expect(assignMock).not.toHaveBeenCalled();
  });

  it("a 401 in a tab left on an old session keeps what the account signed in from another tab stored, and opens the app as them", async () => {
    const assignMock = vi.fn();
    Object.defineProperty(window, "location", { configurable: true, value: { pathname: "/acme/board", assign: assignMock } });
    useSessionStore.getState().login("tok-alice");
    useWorkspaceStore.getState().selectWorkspace("ws-1", "acme");
    const session = JSON.stringify({ state: { token: "tok-bob", isLoggedIn: true }, version: 0 });
    const pins = JSON.stringify({ state: { pinned: { "ws-2": ["doc-9"] } }, version: 0 });
    localStorage.setItem("session", session);
    localStorage.setItem("doc-pins", pins);
    const refuseNow = await sentToBeRefused();
    await refuseNow();
    expect(useSessionStore.getState().token).toBeNull();
    expect({ session: localStorage.getItem("session"), pins: localStorage.getItem("doc-pins") }).toEqual({ session, pins });
    expect(assignMock).toHaveBeenCalledWith("/");
  });

  // A 403 is how the server passes on what GitHub or another service refused it.
  it("shows another service's refusal in its own words and keeps the person signed in", async () => {
    useSessionStore.setState({ token: "abc" });
    const data = { message: "list installations: GitHub refused Nexul's request: Bad credentials", code: "FORBIDDEN" };
    const refused = await api
      .get("/api/repositories/installations", { adapter: (config) => Promise.reject({ config, response: { status: 403, headers: {}, data }, message: "Request failed" }) })
      .catch((error: unknown) => error);

    expect(errorMessage(refused)).toBe(data.message);
    expect(useSessionStore.getState().token).toBe("abc");
  });

  it.each<[string, "blob" | "text", (body: string) => unknown]>([
    ["a file", "blob", (body) => new Blob([body], { type: "application/json" })],
    ["a text", "text", (body) => body],
  ])("reads why %s was refused, though the refusal came the way the file would have", async (_name, responseType, sent) => {
    const refusal = JSON.stringify({ message: "forbidden: docs:read required", code: "FORBIDDEN", details: { sentence: "Denied on doc Spec for role Client" } });
    const failed = await api
      .get("/api/attachments/a-1", {
        responseType,
        adapter: async (config) => {
          const response = { data: sent(refusal), status: 403, statusText: "Forbidden", headers: {}, config };
          throw new AxiosError("Request failed with status code 403", "ERR_BAD_REQUEST", config, undefined, response);
        },
      })
      .catch((error: unknown) => error);
    expect(errorMessage(failed)).toBe("Denied on doc Spec for role Client");
  });

  it("does not log out on non-401 errors", async () => {
    useSessionStore.getState().login("tok-1");
    const error = {
      response: { status: 500, data: { message: "boom", code: "internal" } },
      message: "Request failed",
    };
    await expect(
      api.get("/ping", { adapter: async (config) => Promise.reject({ ...error, config }) }),
    ).rejects.toMatchObject({ message: "Request failed" });
    expect(useSessionStore.getState().isLoggedIn).toBe(true);
  });
});

const alice = { workspaceId: "ws-1", workspaceName: "Acme", userId: "u-alice", name: "Alice", avatarUrl: "" };

const sentHeaders = async () => {
  let captured: Record<string, unknown> = {};
  await api.get("/ping", {
    adapter: async (config) => {
      captured = { ...config.headers };
      return { data: {}, status: 200, statusText: "OK", headers: {}, config };
    },
  });
  return captured;
};

const refuse = (status: number, headers: Record<string, string>) =>
  api.get("/ping", {
    adapter: async (config) =>
      Promise.reject({ config, response: { status, headers, data: { message: "Nova now holds permissions you don't", code: "FORBIDDEN" } }, message: "Request failed" }),
  });

describe("api client while viewing as another member", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    useSessionStore.getState().login("tok-1");
    useViewAsStore.setState({ target: null });
  });

  it("sends both view headers only while a target is set", async () => {
    expect(await sentHeaders()).not.toHaveProperty("X-View-As-User");

    useViewAsStore.getState().start(alice);
    expect(await sentHeaders()).toMatchObject({ "X-View-As-User": "u-alice", "X-View-As-Workspace": "ws-1" });

    useViewAsStore.getState().exit();
    expect(await sentHeaders()).not.toHaveProperty("X-View-As-Workspace");
  });

  it("leaves the view when the server refuses it, and stays signed in", async () => {
    useViewAsStore.getState().start(alice);
    await expect(refuse(403, { "x-view-as": "refused" })).rejects.toBeDefined();
    expect(useViewAsStore.getState().target).toBeNull();
    expect(useSessionStore.getState().isLoggedIn).toBe(true);
    expect(toast.error).toHaveBeenCalledWith("Stopped viewing as Alice: Nova now holds permissions you don't");
  });

  it("an expired session ends the view, so the next sign-in in the tab starts as itself", async () => {
    useViewAsStore.getState().start(alice);
    await expect(refuse(401, {})).rejects.toBeDefined();
    expect(useViewAsStore.getState().target).toBeNull();
    expect(sessionStorage.getItem("view-as")).not.toContain("u-alice");
  });

  it("keeps the view on an ordinary 403, such as a write the view turns away", async () => {
    useViewAsStore.getState().start(alice);
    await expect(refuse(403, {})).rejects.toBeDefined();
    expect(useViewAsStore.getState().target).toEqual(alice);
    expect(toast.error).not.toHaveBeenCalled();
  });
});
