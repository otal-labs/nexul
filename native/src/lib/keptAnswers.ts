import { hashKey, timeoutManager, type Query, type QueryClient, type QueryKey } from "@tanstack/react-query";
import * as Application from "expo-application";
import { defaultDatabaseDirectory, deleteDatabaseSync, openDatabaseSync, type SQLiteDatabase } from "expo-sqlite";
import * as Updates from "expo-updates";
import { AppState } from "react-native";

import { ApiError } from "@/api/errors";

const FILE = "kept-answers.db";
const QUIET_MS = 2_000;
const MAX_JSON = 1_500_000;
const MAX_ANSWERS = 400;
const MAX_UNUSED_MS = 30 * 24 * 60 * 60 * 1000;

// What of an answer is kept, for a definition whose cached value also holds rows the server hasn't confirmed.
export type Keep<Data> = (data: Data) => Data;

interface Unwritten {
  data: unknown;
  updatedAt: number;
  part: Keep<unknown>;
}

// Whose answers these are and the code that wrote them; null while signed out, when nothing is read or written.
let scope: string | null = null;
let db: SQLiteDatabase | null = null;
let off = false;

// Asked for and not on disk, so a query still loading doesn't look again on each render.
const missing = new Set<string>();
// Shown from disk and not answered by the server since, by when each was saved.
const restored = new Map<string, number>();
const used = new Set<string>();
const unwritten = new Map<string, Unwritten>();
// The value of each query that is on disk or on its way there.
let known = new WeakMap<Query, unknown>();
// Patched while a write was out, so the value may be one the server hasn't confirmed.
const held = new Set<Query>();
// Patched for a write that was refused: only the server's own answer makes one of these a fact again.
const unconfirmed = new WeakSet<Query>();
let quiet: ReturnType<typeof timeoutManager.setTimeout> | undefined;

// iOS copies Documents to a backup and never Caches; Android's file is left out by allowBackup and the backup rules.
const directory = () => defaultDatabaseDirectory.replace(/\/Documents\/SQLite$/, "/Library/Caches");

const discard = () => {
  const open = db;
  db = null;
  try {
    open?.closeSync();
  } catch {
    // A damaged file can refuse to close; it is deleted next either way.
  }
  try {
    deleteDatabaseSync(FILE, directory());
  } catch {
    // There may be no file.
  }
};

const opened = (): SQLiteDatabase => {
  if (db) return db;
  db = openDatabaseSync(FILE, {}, directory());
  // json comes last, so pruning by date never reads through the answers themselves.
  db.execSync(
    "CREATE TABLE IF NOT EXISTS answers (scope TEXT NOT NULL, hash TEXT NOT NULL, updated_at INTEGER NOT NULL, used_at INTEGER NOT NULL, json TEXT NOT NULL, PRIMARY KEY (scope, hash))",
  );
  return db;
};

// A damaged file, a failed read or a full disk is an empty store: the file goes, and nothing is kept until the next launch.
const attempt = <T>(work: (open: SQLiteDatabase) => T): T | undefined => {
  if (off) return undefined;
  try {
    return work(opened());
  } catch (error) {
    console.warn("kept answers: nothing is kept until the next launch", error);
    off = true;
    discard();
    return undefined;
  }
};

const parsed = (json: string): unknown => {
  try {
    return JSON.parse(json) as unknown;
  } catch {
    return undefined;
  }
};

const writeRow = (open: SQLiteDatabase, hash: string, { data, updatedAt, part }: Unwritten) => {
  const json = JSON.stringify(part(data));
  if (json.length > MAX_JSON) {
    open.runSync("DELETE FROM answers WHERE scope = ? AND hash = ?", scope, hash);
    missing.add(hash);
    return;
  }
  open.runSync("INSERT OR REPLACE INTO answers (scope, hash, updated_at, used_at, json) VALUES (?, ?, ?, ?, ?)", scope, hash, updatedAt, Date.now(), json);
  missing.delete(hash);
};

const write = () => {
  timeoutManager.clearTimeout(quiet);
  if (!scope || (unwritten.size === 0 && used.size === 0)) return;
  attempt((open) =>
    open.withTransactionSync(() => {
      const now = Date.now();
      for (const hash of used) open.runSync("UPDATE answers SET used_at = ? WHERE scope = ? AND hash = ?", now, scope, hash);
      for (const [hash, answer] of unwritten) writeRow(open, hash, answer);
      open.runSync("DELETE FROM answers WHERE scope <> ? OR used_at < ?", scope, now - MAX_UNUSED_MS);
      open.runSync("DELETE FROM answers WHERE rowid NOT IN (SELECT rowid FROM answers ORDER BY used_at DESC, rowid DESC LIMIT ?)", MAX_ANSWERS);
    }),
  );
  used.clear();
  unwritten.clear();
};

// Each change starts the wait again, so a reply that streams in is written once, after it stops.
const writeWhenQuiet = () => {
  timeoutManager.clearTimeout(quiet);
  quiet = timeoutManager.setTimeout(() => requestIdleCallback(write), QUIET_MS);
};

const partOf = (query: Query) => query.meta?.kept as Keep<unknown> | undefined;

const keep = (query: Query) => {
  const { data, dataUpdatedAt } = query.state;
  const part = partOf(query);
  if (!part || data === undefined || known.get(query) === data) return;
  known.set(query, data);
  unwritten.set(query.queryHash, { data, updatedAt: dataUpdatedAt, part });
  writeWhenQuiet();
};

const forget = (hash: string) => {
  unwritten.delete(hash);
  restored.delete(hash);
  if (missing.has(hash)) return;
  missing.add(hash);
  attempt((open) => open.runSync("DELETE FROM answers WHERE scope = ? AND hash = ?", scope, hash));
};

const isRefusal = (error: unknown) => error instanceof ApiError && [401, 403, 404].includes(error.status);

const read = (hash: string): unknown => {
  if (!scope || missing.has(hash)) return undefined;
  const row = attempt((open) => open.getFirstSync<{ json: string; updated_at: number }>("SELECT json, updated_at FROM answers WHERE scope = ? AND hash = ?", scope, hash));
  const data = row ? parsed(row.json) : undefined;
  if (!row || data === undefined) {
    missing.add(hash);
    return undefined;
  }
  restored.set(hash, row.updated_at);
  used.add(hash);
  writeWhenQuiet();
  return data;
};

// What a definition's options carry so its last answer is on screen in the first render, read when the query is made.
export const keptOptions = <Data>(queryKey: QueryKey, part: Keep<Data>) => ({
  meta: { kept: part },
  initialData: () => read(hashKey(queryKey)) as Data | undefined,
  initialDataUpdatedAt: () => restored.get(hashKey(queryKey)),
});

// Frames sent since the answer was saved are lost, so a kept answer is stale until the server has answered once.
export const isRestored = (queryHash: string): boolean => restored.has(queryHash);

// Follows a client's cache; the app has one, watched from the moment it is made.
export const keepAnswers = (client: QueryClient) => {
  client.getQueryCache().subscribe((event) => {
    const { query } = event;
    if (!scope || !partOf(query)) return;
    if (event.type === "added" && restored.has(query.queryHash)) known.set(query, query.state.data);
    if (event.type !== "updated") return;
    const { action } = event;
    if (action.type === "error" && isRefusal(action.error)) {
      const neverConfirmed = restored.has(query.queryHash);
      forget(query.queryHash);
      // The server's first word on it this launch is no, so the screen is left as if nothing had been kept.
      if (neverConfirmed) query.setState({ data: undefined, dataUpdatedAt: 0 });
      return;
    }
    if (action.type !== "success") return;
    if (!action.manual) {
      restored.delete(query.queryHash);
      held.delete(query);
      unconfirmed.delete(query);
      keep(query);
      return;
    }
    if (unconfirmed.has(query)) return;
    if (client.isMutating() > 0) {
      held.add(query);
      return;
    }
    keep(query);
  });
  client.getMutationCache().subscribe((event) => {
    if (event.type !== "updated" || held.size === 0) return;
    const refused = event.action.type === "error";
    if (!refused && (event.action.type !== "success" || client.isMutating() > 0)) return;
    // Which write changed which query isn't known, so one refusal leaves every held one waiting for the server.
    for (const query of held) {
      if (refused) unconfirmed.add(query);
      if (!refused) keep(query);
    }
    held.clear();
  });
  AppState.addEventListener("change", (status) => {
    if (status === "background") write();
  });
};

// Everything kept goes, before this returns.
export const dropAnswers = () => {
  timeoutManager.clearTimeout(quiet);
  [missing, restored, used, unwritten].forEach((state) => state.clear());
  known = new WeakMap();
  try {
    // Rows first, so they are gone even where the file can't be deleted.
    db?.execSync("DELETE FROM answers");
  } catch {
    // The file goes next.
  }
  discard();
  off = false;
};

// 64 bits of a 256-bit token: enough that no two sessions share it, too few to say anything of the token.
const fingerprint = (token: string): string => {
  let a = 0xdeadbeef;
  let b = 0x41c6ce57;
  for (let i = 0; i < token.length; i++) {
    const code = token.charCodeAt(i);
    a = Math.imul(a ^ code, 0x9e3779b1);
    b = Math.imul(b ^ code, 0x5f356495);
  }
  return [a, b].map((half) => (half >>> 0).toString(36)).join("-");
};

// An update may change what an answer looks like, so each build and each update over the air starts with nothing kept.
export const keepAnswersOf = (session: { host: string; token: string } | null) => {
  // The last account's, which the next one's first saved change would otherwise write as its own.
  held.clear();
  scope = session && JSON.stringify([Application.nativeBuildVersion, Updates.updateId, session.host, fingerprint(session.token)]);
};
