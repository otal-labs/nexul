import { hashKey, timeoutManager, useQueryClient, type Query, type QueryClient, type QueryKey } from "@tanstack/react-query";
import * as Application from "expo-application";
import Constants from "expo-constants";
import { defaultDatabaseDirectory, deleteDatabaseSync, openDatabaseSync, type SQLiteDatabase } from "expo-sqlite";
import * as Updates from "expo-updates";
import { useCallback, useSyncExternalStore } from "react";
import { AppState } from "react-native";

import { ApiError } from "@/api/errors";

const FILE = "kept-answers.db";
const QUIET_MS = 2_000;
const LONGEST_WAIT_MS = 30_000;
const LARGE_JSON = 200_000;
const MAX_JSON = 1_500_000;
const MAX_ALL_JSON = 40_000_000;
const MAX_ANSWERS = 400;
const MAX_UNUSED_MS = 30 * 24 * 60 * 60 * 1000;

// What of an answer is kept, for a definition whose cached value also holds rows the server hasn't confirmed.
export type Keep<Data> = (data: Data) => Data;

// Whether the server's answer grants the viewer less than the one before it.
export type Narrows<Data> = (before: Data, after: Data) => boolean;

export const grantsLess = (before: readonly string[] | undefined, after: readonly string[] | undefined): boolean =>
  (before ?? []).some((held) => !after?.includes(held));

interface Unwritten {
  data: unknown;
  updatedAt: number;
  part: Keep<unknown>;
  // Its keys are words people chose, so one that reads like a secret's name says nothing.
  wordKeys: boolean;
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
// Over the size limit when it was last written, so it isn't turned into JSON again this launch.
const tooBig = new Set<string>();
const unwritten = new Map<string, Unwritten>();
// The value of each query that is on disk or on its way there.
let known = new WeakMap<Query, unknown>();
// Patched while a write was out, so the value may be one the server hasn't confirmed.
const held = new Set<Query>();
// Patched for a write that was refused, refused itself, or read before everything was dropped: only an answer the server
// is asked for from now on makes one of these a fact again.
const unconfirmed = new WeakSet<Query>();
// The reads that were out when everything was dropped, whose answers may be from before the change that dropped it.
const askedBefore = new WeakSet<Promise<unknown>>();
let quiet: ReturnType<typeof timeoutManager.setTimeout> | undefined;
let waitingSince: number | undefined;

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
    "CREATE TABLE IF NOT EXISTS answers (scope TEXT NOT NULL, hash TEXT NOT NULL, updated_at INTEGER NOT NULL, used_at INTEGER NOT NULL, size INTEGER NOT NULL, json TEXT NOT NULL, PRIMARY KEY (scope, hash))",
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

// A net under what each definition leaves out: a field the server adds tomorrow under one of these names never reaches the disk.
const SECRET_FIELD = /(^|_)(secret|token|password|passphrase|credentials?|private_key|api_key|access_key|dsn|env|overrides|config_values|arguments)$/i;
const secretFields = new Map<string, boolean>();
const isSecretField = (field: string): boolean => {
  const known = secretFields.get(field);
  if (known !== undefined) return known;
  const secret = SECRET_FIELD.test(field);
  secretFields.set(field, secret);
  return secret;
};
const namesASecret = (value: unknown): boolean => {
  if (typeof value !== "object" || value === null) return false;
  if (Array.isArray(value)) return value.some(namesASecret);
  return Object.entries(value).some(([field, held]) => isSecretField(field) || namesASecret(held));
};

// Looking first costs half of a replacer, which is called for every field of a board that nearly never has such a name.
const secretsLeftOut = (value: unknown) => (namesASecret(value) ? (field: string, held: unknown) => (isSecretField(field) ? undefined : held) : undefined);

// One answer that can't be turned into JSON costs only itself.
const toJSON = ({ data, part, wordKeys }: Unwritten): string | undefined => {
  try {
    const kept = part(data);
    return JSON.stringify(kept, wordKeys ? undefined : secretsLeftOut(kept));
  } catch (error) {
    console.warn("kept answers: one answer could not be written", error);
    return undefined;
  }
};

// Answers with how much JSON it made, which is what writing one costs.
const writeRow = (open: SQLiteDatabase, hash: string, answer: Unwritten): number => {
  if (tooBig.has(hash)) return 0;
  const json = toJSON(answer);
  if (json === undefined || json.length > MAX_JSON) {
    open.runSync("DELETE FROM answers WHERE scope = ? AND hash = ?", scope, hash);
    missing.add(hash);
    if (json) tooBig.add(hash);
    return json?.length ?? 0;
  }
  open.runSync(
    "INSERT OR REPLACE INTO answers (scope, hash, updated_at, used_at, size, json) VALUES (?, ?, ?, ?, ?, ?)",
    scope, hash, answer.updatedAt, Date.now(), json.length, json,
  );
  missing.delete(hash);
  return json.length;
};

const PRUNE = `DELETE FROM answers WHERE rowid IN (
  SELECT rowid FROM (SELECT rowid, ROW_NUMBER() OVER newest AS place, SUM(size) OVER newest AS total FROM answers WINDOW newest AS (ORDER BY used_at DESC, rowid DESC))
  WHERE place > ? OR total > ?)`;

// Turning a large board into JSON holds up everything else, so an idle moment stops after one and leaves the rest to the
// next; an app on its way to the background may get no next one.
const write = (all: boolean) => {
  timeoutManager.clearTimeout(quiet);
  waitingSince = undefined;
  if (!scope || (unwritten.size === 0 && used.size === 0)) return;
  attempt((open) =>
    open.withTransactionSync(() => {
      const now = Date.now();
      for (const hash of used) open.runSync("UPDATE answers SET used_at = ? WHERE scope = ? AND hash = ?", now, scope, hash);
      let made = 0;
      for (const [hash, answer] of unwritten) {
        made += writeRow(open, hash, answer);
        unwritten.delete(hash);
        if (!all && made > LARGE_JSON) break;
      }
      open.runSync("DELETE FROM answers WHERE scope <> ? OR used_at < ?", scope, now - MAX_UNUSED_MS);
      open.runSync(PRUNE, MAX_ANSWERS, MAX_ALL_JSON);
    }),
  );
  used.clear();
  secretFields.clear();
  if (off) unwritten.clear();
  if (unwritten.size > 0) requestIdleCallback(writeSome);
};
const writeSome = () => write(false);

// Each change starts the wait again, so a reply that streams in is written once, after it stops; a cache that never goes
// quiet is still written every half a minute, and never in the frame that changed it.
const writeWhenQuiet = () => {
  timeoutManager.clearTimeout(quiet);
  waitingSince ??= Date.now();
  const longest = waitingSince + LONGEST_WAIT_MS - Date.now();
  quiet = timeoutManager.setTimeout(() => requestIdleCallback(writeSome), Math.max(0, Math.min(QUIET_MS, longest)));
};

const partOf = (query: Query) => query.meta?.kept as Keep<unknown> | undefined;

const keep = (query: Query) => {
  const { data, dataUpdatedAt } = query.state;
  const part = partOf(query);
  if (!part || data === undefined || known.get(query) === data) return;
  known.set(query, data);
  unwritten.set(query.queryHash, { data, updatedAt: dataUpdatedAt, part, wordKeys: query.meta?.wordKeys === true });
  writeWhenQuiet();
};

const forget = (query: Query) => {
  const hash = query.queryHash;
  unwritten.delete(hash);
  restored.delete(hash);
  held.delete(query);
  known.delete(query);
  unconfirmed.add(query);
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
export const keptOptions = <Data>(queryKey: QueryKey, part: Keep<Data>, more: { narrows?: Narrows<Data> | undefined; wordKeys?: true | undefined }) => ({
  meta: { kept: part, ...more },
  initialData: () => read(hashKey(queryKey)) as Data | undefined,
  initialDataUpdatedAt: () => restored.get(hashKey(queryKey)),
});

// Frames sent since the answer was saved are lost, so a kept answer is stale until the server has answered once.
export const isRestored = (queryHash: string): boolean => restored.has(queryHash);

// Everything kept goes, before this returns, and nothing the client still holds is written back: a query nobody has open
// is dropped from memory too, and one that is open is kept again only from an answer asked for after this.
export const dropAnswers = (client: QueryClient) => {
  timeoutManager.clearTimeout(quiet);
  waitingSince = undefined;
  client.removeQueries({ predicate: (query) => query.getObserversCount() === 0 });
  for (const query of client.getQueryCache().getAll()) {
    unconfirmed.add(query);
    if (query.promise) askedBefore.add(query.promise);
  }
  [missing, used, unwritten, tooBig, held].forEach((state) => state.clear());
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

const answeredFor = (client: QueryClient, query: Query) => {
  restored.delete(query.queryHash);
  if (query.promise && askedBefore.has(query.promise)) return;
  const before = known.get(query);
  const narrows = query.meta?.narrows as Narrows<unknown> | undefined;
  if (before !== undefined && narrows?.(before, query.state.data)) {
    dropAnswers(client);
    void client.invalidateQueries({ predicate: (other) => other !== query });
  }
  held.delete(query);
  unconfirmed.delete(query);
  keep(query);
};

const refusedFor = (query: Query) => {
  const neverConfirmed = restored.has(query.queryHash);
  forget(query);
  // The server's first word on it this launch is no, so the screen is left as if nothing had been kept.
  if (neverConfirmed) query.setState({ data: undefined, dataUpdatedAt: 0 });
};

// Follows a client's cache; the app has one, watched from the moment it is made.
export const keepAnswers = (client: QueryClient) => {
  client.getQueryCache().subscribe((event) => {
    const { query } = event;
    if (!scope || !partOf(query)) return;
    if (event.type === "added" && restored.has(query.queryHash)) known.set(query, query.state.data);
    if (event.type !== "updated") return;
    const { action } = event;
    if (action.type === "error" && isRefusal(action.error)) return refusedFor(query);
    if (action.type !== "success") return;
    if (!action.manual) return answeredFor(client, query);
    if (unconfirmed.has(query)) return;
    if (client.isMutating() > 0) return void held.add(query);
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
    if (status === "background") write(true);
  });
};

// False while a query shows what an earlier launch left: a failed read or a frame's patch changes the data and says nothing of
// what came since. An effect that acts on what the server says now waits for it.
export const useServerAnswered = (queryKey: QueryKey): boolean => {
  const client = useQueryClient();
  const queryHash = hashKey(queryKey);
  const subscribe = useCallback((onChange: () => void) => client.getQueryCache().subscribe(onChange), [client]);
  return useSyncExternalStore(subscribe, () => !restored.has(queryHash));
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

// An update may change what an answer looks like, so each build and each update over the air starts with nothing kept. A
// build without updates is told apart by when its config was made; one with neither keeps nothing.
export const keepAnswersOf = (session: { host: string; token: string } | null) => {
  // The last account's, which the next one's first saved change would otherwise write as its own.
  held.clear();
  restored.clear();
  const code = Updates.updateId ?? (Constants.expoConfig?.extra?.builtAt as string | undefined);
  scope = session && code ? JSON.stringify([Application.nativeBuildVersion, code, session.host, fingerprint(session.token)]) : null;
};
