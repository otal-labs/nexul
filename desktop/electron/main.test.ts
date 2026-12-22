// @vitest-environment node
import { chmodSync, mkdtempSync, readdirSync, readFileSync, rmSync, statSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { pathToFileURL } from "node:url";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { IpcChannels } from "./ipc";
import type { PublicVaultState } from "./state";

type PermissionCheck = (contents: unknown, permission: string, origin: string) => boolean;
type PermissionRequest = (contents: unknown, permission: string, callback: (granted: boolean) => void, details: { requestingUrl: string }) => void;
type Handler = (event: unknown, arg?: unknown) => unknown;

const shell = vi.hoisted(() => ({
  handlers: new Map<string, (event: unknown, arg?: unknown) => unknown>(),
  events: new Map<string, (event: unknown, url?: string) => void>(),
  permissions: {} as { check: PermissionCheck; request: PermissionRequest },
  loaded: [] as string[],
  sent: [] as string[],
  userData: "",
}));

vi.mock("electron", () => {
  class BrowserWindow {
    static getAllWindows = () => [];
    webContents = {
      setWindowOpenHandler: () => undefined,
      on: (name: string, listener: never) => void shell.events.set(name, listener),
      getURL: () => shell.loaded.at(-1) ?? "",
      send: () => void shell.sent.push(shell.loaded.at(-1) ?? ""),
    };
    once = () => undefined;
    on = () => undefined;
    loadFile = async (file: string) => void shell.loaded.push(pathToFileURL(file).href);
    loadURL = async (url: string) => void shell.loaded.push(url);
  }
  return {
    app: { whenReady: () => Promise.resolve(), getPath: () => shell.userData, on: () => undefined, quit: () => undefined },
    BrowserWindow,
    dialog: {},
    session: {
      fromPartition: () => ({
        setPermissionCheckHandler: (check: PermissionCheck) => void (shell.permissions.check = check),
        setPermissionRequestHandler: (request: PermissionRequest) => void (shell.permissions.request = request),
      }),
    },
    ipcMain: { handle: (name: string, handler: Handler) => void shell.handlers.set(name, handler) },
    Menu: { setApplicationMenu: () => undefined, buildFromTemplate: () => ({}) },
  };
});

const ACME = "https://acme.example.com";
const GLOBEX = "https://globex.example.com";
const entry = (id: string, instanceUrl: string) => ({ id, instanceUrl, token: `tok-${id}`, expiresAtSec: 4e9, addedAtSec: 1 });

let probes: Map<string, { resolve: (response: Response) => void; reject: (error: Error) => void }>;
const vaultFile = () => path.join(shell.userData, "vault.json");
const call = (from: string, channel: string, arg?: unknown) => shell.handlers.get(channel)?.({ senderFrame: { url: from } }, arg);
const launcher = () => shell.loaded[0] ?? "";
const answer = (origin: string) => probes.get(origin)?.resolve(new Response(""));

beforeEach(async () => {
  vi.resetModules();
  shell.handlers.clear();
  shell.events.clear();
  shell.loaded = [];
  shell.sent = [];
  shell.userData = mkdtempSync(path.join(tmpdir(), "nexul-desktop-"));
  writeFileSync(vaultFile(), JSON.stringify({ instances: [entry("acme", ACME), entry("globex", GLOBEX)], activeId: "acme" }));
  chmodSync(vaultFile(), 0o644);
  probes = new Map();
  vi.stubGlobal("fetch", (url: string) => new Promise((resolve, reject) => probes.set(new URL(url).origin, { resolve, reject })));
  await import("./main");
  await vi.waitFor(() => expect(probes.has(ACME)).toBe(true));
});

afterEach(() => {
  vi.unstubAllGlobals();
  rmSync(shell.userData, { recursive: true, force: true });
});

describe("the shell's window", () => {
  it.each(Object.values(IpcChannels).filter((channel) => channel !== IpcChannels.stateChanged))("answers %s for the launcher alone", async (channel) => {
    for (const page of [`${ACME}/tickets`, "https://github.com/login", "file:///tmp/other.html"]) {
      expect(() => call(page, channel, "globex")).toThrow("only the launcher");
    }
    expect(readFileSync(vaultFile(), "utf8")).toContain("globex");
    expect(() => call(launcher(), channel, "unknown")).not.toThrow();
  });

  it("never sends its list of servers to a server's page", async () => {
    answer(ACME);
    await vi.waitFor(() => expect(shell.loaded.at(-1)).toBe(ACME));
    const before = shell.sent.length;

    void call(launcher(), IpcChannels.refresh);

    expect(before).toBeGreaterThan(0);
    expect(shell.sent).toHaveLength(before);
    expect(shell.sent.every((page) => page === launcher())).toBe(true);
  });

  it.each([
    ["answers", (origin: string) => answer(origin)],
    ["fails", (origin: string) => probes.get(origin)?.reject(new Error("connection refused"))],
  ])("stays on the server picked last when an earlier one %s late", async (_, late) => {
    void call(launcher(), IpcChannels.connect, "globex");
    await vi.waitFor(() => expect(probes.has(GLOBEX)).toBe(true));
    answer(GLOBEX);
    await vi.waitFor(() => expect(shell.loaded.at(-1)).toBe(GLOBEX));

    late(ACME);
    const status = async () => ((await call(launcher(), IpcChannels.listInstances)) as PublicVaultState).instances.find((i) => i.id === "acme")?.connection.status;
    await vi.waitFor(async () => expect(await status()).toMatch(/^(connected|unreachable)$/));

    expect(shell.loaded.at(-1)).toBe(GLOBEX);
  });

  it("stays on a server picked twice when its first try fails after the second one loaded", async () => {
    const first = probes.get(ACME);
    void call(launcher(), IpcChannels.connect, "acme");
    await vi.waitFor(() => expect(probes.get(ACME)).not.toBe(first));
    answer(ACME);
    await vi.waitFor(() => expect(shell.loaded.at(-1)).toBe(ACME));

    first?.reject(new Error("no response within 5000ms"));
    await new Promise((resolve) => setImmediate(resolve));

    expect(shell.loaded.at(-1)).toBe(ACME);
  });

  it.each(["media", "geolocation", "notifications", "clipboard-read"])("gives %s to the active server alone", (permission) => {
    const granted = (url: string) => {
      const callback = vi.fn();
      shell.permissions.request(null, permission, callback, { requestingUrl: url });
      const checked = shell.permissions.check(null, permission, url);
      expect(callback).toHaveBeenCalledWith(checked);
      return checked;
    };

    expect(granted(`${ACME}/chat`)).toBe(true);
    for (const url of [`${GLOBEX}/`, "https://login.example.com/authorize", launcher(), "", "null"]) expect(granted(url)).toBe(false);
  });

  it("stops a main-frame redirect to a page anyone on the network could forge", () => {
    const redirect = (url: string, isMainFrame = true) => {
      const event = { url, isMainFrame, preventDefault: vi.fn() };
      shell.events.get("will-redirect")?.(event);
      return event.preventDefault.mock.calls.length > 0;
    };

    expect(redirect("http://github.com/login")).toBe(true);
    expect(redirect("https://login.example.com/authorize")).toBe(false);
    expect(redirect("http://github.com/login", false)).toBe(false);
  });

  it("keeps the vault readable by its owner alone, also one written before", () => {
    expect(statSync(vaultFile()).mode & 0o077).toBe(0);
    expect(readdirSync(shell.userData)).toEqual(["vault.json"]);
  });
});
