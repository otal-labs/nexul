// Composition root (ws-30): domain logic lives in token/state/vault/probe.ts; this just wires them to Electron.
import { app, BrowserWindow, dialog, ipcMain, Menu, session } from "electron";
import type { MenuItemConstructorOptions } from "electron";
import fs from "node:fs";
import path from "node:path";

import type { ImportTokenResult, Result } from "./ipc";
import { IpcChannels } from "./ipc";
import { instanceIdFor, parseConnectionToken } from "./token";
import { probeInstance } from "./probe";
import {
  activeInstance,
  initialState,
  publicState,
  vaultReducer,
  type InstanceEntry,
  type PublicVaultState,
  type VaultState,
} from "./state";
import { loadVault, saveVault, type KVStore } from "./vault";
import { isAllowedNavigation, isAllowedRedirect, isLauncher, originOf } from "./navigation";

// The shell's own page; everything else the window shows is the server's SPA at the active instance origin.
const LAUNCHER_PATH = path.join(__dirname, "..", "dist", "index.html");

// Named partition so the instance session (auth token, cookies) survives restarts, isolated per-app.
const INSTANCE_PARTITION = "persist:nexul";

const nowSec = (): number => Math.floor(Date.now() / 1000);

let win: BrowserWindow | null = null;
let vault: VaultState = initialState();
let kv: KVStore;

// Every pick of an instance gets a number, so a probe that answers late can tell it was superseded, even by the same one.
let picks = 0;
const latestPick = new Map<string, number>();

app.whenReady().then(() => {
  kv = fileKV(path.join(app.getPath("userData"), "vault.json"));
  vault = loadVault(kv);
  registerIpc();
  guardPermissions();
  buildMenu();
  createWindow();
  const entry = activeInstance(vault);
  if (entry !== null) void loadInstance(entry);
});

app.on("window-all-closed", () => {
  if (process.platform !== "darwin") app.quit();
});

app.on("activate", () => {
  if (BrowserWindow.getAllWindows().length === 0) createWindow();
});

function createWindow(): void {
  win = new BrowserWindow({
    width: 1200,
    height: 800,
    show: false,
    title: "Nexul",
    webPreferences: {
      preload: path.join(__dirname, "preload.js"),
      session: session.fromPartition(INSTANCE_PARTITION),
      contextIsolation: true,
      nodeIntegration: false,
      sandbox: true,
      webSecurity: true,
      allowRunningInsecureContent: false,
    },
  });
  win.once("ready-to-show", () => win?.show());
  // Popups are never needed because the OAuth dance happens in the same frame, so window.open is denied outright.
  win.webContents.setWindowOpenHandler(() => ({ action: "deny" }));
  win.webContents.on("will-navigate", (event, url) => {
    const current = win?.webContents.getURL() ?? "";
    const activeOrigin = activeInstance(vault)?.instanceUrl ?? null;
    if (!isAllowedNavigation(url, current, activeOrigin)) {
      event.preventDefault();
    }
  });
  win.webContents.on("will-redirect", (event) => {
    if (event.isMainFrame && !isAllowedRedirect(event.url, activeInstance(vault)?.instanceUrl ?? null)) event.preventDefault();
  });
  win.on("closed", () => {
    win = null;
  });
  void win.loadFile(LAUNCHER_PATH);
}

// Electron grants every page the microphone, camera, location and the rest without asking. Only the active instance gets
// them; the page of a sign-in provider, or a frame inside the instance's own page, does not.
function guardPermissions(): void {
  const isActive = (url: string): boolean => activeInstance(vault)?.instanceUrl === originOf(url);
  const instanceSession = session.fromPartition(INSTANCE_PARTITION);
  instanceSession.setPermissionCheckHandler((_contents, _permission, requestingOrigin) => isActive(requestingOrigin));
  instanceSession.setPermissionRequestHandler((_contents, _permission, callback, details) =>
    callback(isActive(details.requestingUrl)),
  );
}

function showLauncher(): void {
  if (win === null) return;
  void win.loadFile(LAUNCHER_PATH);
}

// Every page the window shows gets the bridge, so each call is answered for the launcher alone.
function handleFromLauncher<T>(channel: string, handler: (arg: unknown) => T): void {
  ipcMain.handle(channel, (event, arg: unknown): T => {
    if (!isLauncher(event.senderFrame?.url, LAUNCHER_PATH)) throw new Error("only the launcher can do this");
    return handler(arg);
  });
}

function registerIpc(): void {
  handleFromLauncher(IpcChannels.importToken, (rawToken): ImportTokenResult => {
    if (typeof rawToken !== "string" || rawToken.trim() === "") {
      return { ok: false, error: "no token given" };
    }
    const parsed = parseConnectionToken(rawToken.trim());
    if (!parsed.ok) return { ok: false, error: parsed.error };
    const entry: InstanceEntry = {
      id: instanceIdFor(parsed.claims.instanceUrl),
      instanceUrl: parsed.claims.instanceUrl,
      token: rawToken.trim(),
      expiresAtSec: parsed.claims.expiresAtSec,
      addedAtSec: nowSec(),
    };
    dispatch({ type: "INSTANCE_ADDED", entry });
    saveVault(kv, vault);
    broadcast();
    return { ok: true, id: entry.id };
  });

  handleFromLauncher(IpcChannels.listInstances, (): PublicVaultState => publicState(vault));

  handleFromLauncher(IpcChannels.connect, (id): Result => {
    if (typeof id !== "string") return { ok: false, error: "bad instance id" };
    const entry = vault.instances.find((i) => i.id === id);
    if (entry === undefined) return { ok: false, error: "unknown instance" };
    void loadInstance(entry);
    return { ok: true };
  });

  handleFromLauncher(IpcChannels.remove, (id): Result => {
    if (typeof id !== "string") return { ok: false, error: "bad instance id" };
    const wasActive = vault.activeId === id;
    dispatch({ type: "INSTANCE_REMOVED", id });
    saveVault(kv, vault);
    broadcast();
    if (wasActive) showLauncher();
    return { ok: true };
  });

  handleFromLauncher(IpcChannels.refresh, (): Promise<void> => refreshAll());
}

// Navigates the window only once the probe succeeds; on failure the launcher stays "unreachable" to retry.
// A probe takes seconds: one that answers after another instance was picked updates its badge and leaves the window alone,
// and one that answers after the same instance was picked again says nothing, since the newer probe does.
async function loadInstance(entry: InstanceEntry): Promise<void> {
  const pick = ++picks;
  latestPick.set(entry.id, pick);
  dispatch({ type: "ACTIVE_SET", id: entry.id });
  dispatch({ type: "CONNECT_STARTED", id: entry.id });
  saveVault(kv, vault);
  broadcast();
  const outcome = await probeInstance(entry.instanceUrl, nowSec(), entry.expiresAtSec);
  if (latestPick.get(entry.id) !== pick) return;
  const ownsWindow = pick === picks && vault.activeId === entry.id;
  if (outcome.kind === "connected") {
    dispatch({ type: "CONNECT_SUCCEEDED", id: entry.id });
    broadcast();
    if (win !== null && ownsWindow) void win.loadURL(entry.instanceUrl);
    return;
  }
  dispatch({
    type: "CONNECT_FAILED",
    id: entry.id,
    error:
      outcome.kind === "expired"
        ? "connection token has expired — re-import it"
        : outcome.error,
  });
  broadcast();
  if (ownsWindow) showLauncher();
}

async function refreshAll(): Promise<void> {
  const ids = vault.instances.map((i) => i.id);
  for (const id of ids) dispatch({ type: "CONNECT_STARTED", id });
  broadcast();
  await Promise.all(
    ids.map(async (id) => {
      const entry = vault.instances.find((i) => i.id === id);
      if (entry === undefined) return;
      const outcome = await probeInstance(entry.instanceUrl, nowSec(), entry.expiresAtSec);
      dispatch(
        outcome.kind === "connected"
          ? { type: "CONNECT_SUCCEEDED", id }
          : {
              type: "CONNECT_FAILED",
              id,
              error:
                outcome.kind === "expired"
                  ? "connection token has expired — re-import it"
                  : outcome.error,
            },
      );
    }),
  );
  broadcast();
}

function buildMenu(): void {
  const template: MenuItemConstructorOptions[] = [
    ...(process.platform === "darwin" ? [{ role: "appMenu" as const }] : []),
    {
      label: "Instances",
      submenu: [
        { label: "Add instance…", click: () => showLauncher() },
        { type: "separator" },
        ...(vault.instances.length === 0
          ? [{ label: "No instances yet", enabled: false }]
          : vault.instances.map((entry) => ({
              label: entry.instanceUrl,
              type: "radio" as const,
              checked: entry.id === vault.activeId,
              click: () => void loadInstance(entry),
            }))),
        { type: "separator" },
        { label: "Manage instances", click: () => showLauncher() },
        {
          label: "Remove current instance…",
          enabled: vault.activeId !== null,
          click: () => void removeActive(),
        },
      ],
    },
    {
      label: "View",
      submenu: [
        { role: "reload" },
        { role: "forceReload" },
        { role: "toggleDevTools" },
        { type: "separator" },
        { role: "resetZoom" },
        { role: "zoomIn" },
        { role: "zoomOut" },
      ],
    },
  ];
  Menu.setApplicationMenu(Menu.buildFromTemplate(template));
}

async function removeActive(): Promise<void> {
  const entry = activeInstance(vault);
  if (entry === null || win === null) return;
  const { response } = await dialog.showMessageBox(win, {
    type: "question",
    buttons: ["Remove", "Cancel"],
    defaultId: 1,
    cancelId: 1,
    message: `Remove ${entry.instanceUrl} from this app?`,
    detail: "Its connection token is deleted from the vault. You can re-import it later.",
  });
  if (response !== 0) return;
  dispatch({ type: "INSTANCE_REMOVED", id: entry.id });
  saveVault(kv, vault);
  broadcast();
  showLauncher();
}

function dispatch(action: Parameters<typeof vaultReducer>[1]): void {
  vault = vaultReducer(vault, action);
}

function broadcast(): void {
  // The state names every server, so an instance's page is never sent it; the launcher reads it afresh when it loads.
  if (win !== null && isLauncher(win.webContents.getURL(), LAUNCHER_PATH)) {
    win.webContents.send(IpcChannels.stateChanged, publicState(vault));
  }
  buildMenu();
}

// Adapts one JSON file to vault.ts's KVStore; the vault stores a single key, so the file is its value.
function fileKV(filePath: string): KVStore {
  return {
    get: () => {
      try {
        return fs.readFileSync(filePath, "utf8");
      } catch {
        return null;
      }
    },
    // Connection tokens: owner-only, and renamed into place so a write cut short never empties the vault.
    set: (_key: string, value: string) => {
      const next = `${filePath}.new`;
      fs.rmSync(next, { force: true });
      fs.writeFileSync(next, value, { encoding: "utf8", mode: 0o600, flush: true });
      fs.renameSync(next, filePath);
    },
  };
}
