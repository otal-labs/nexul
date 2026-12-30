import { mkdirSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { DatabaseSync, type SQLInputValue } from "node:sqlite";

// Tests only: expo-sqlite's calls on Node's own SQLite, laid out as an iPhone's folders are.
const phone = path.join(tmpdir(), `nexul-phone-${process.pid}`);
export const keptFile = path.join(phone, "Library/Caches/kept-answers.db");

export const emptyPhone = () => rmSync(phone, { recursive: true, force: true });

const openDatabaseSync = (name: string, _options: object, directory: string) => {
  mkdirSync(directory, { recursive: true });
  const db = new DatabaseSync(path.join(directory, name));
  return {
    execSync: (sql: string) => db.exec(sql),
    closeSync: () => db.close(),
    getFirstSync: (sql: string, ...params: SQLInputValue[]) => db.prepare(sql).get(...params) ?? null,
    runSync: (sql: string, ...params: SQLInputValue[]) => db.prepare(sql).run(...params),
    withTransactionSync: (work: () => void) => {
      db.exec("BEGIN");
      try {
        work();
        db.exec("COMMIT");
      } catch (error) {
        db.exec("ROLLBACK");
        throw error;
      }
    },
  };
};

export const sqliteFake = {
  defaultDatabaseDirectory: path.join(phone, "Documents/SQLite"),
  openDatabaseSync,
  deleteDatabaseSync: (name: string, directory: string) => rmSync(path.join(directory, name)),
};

export interface KeptRow {
  hash: string;
  updated_at: number;
  used_at: number;
  json: string;
}

// What the next launch would find, read from the file itself.
export const keptRows = (): KeptRow[] => {
  try {
    const db = new DatabaseSync(keptFile, { readOnly: true });
    const rows = db.prepare("SELECT hash, updated_at, used_at, json FROM answers ORDER BY hash").all() as unknown as KeptRow[];
    db.close();
    return rows;
  } catch {
    return [];
  }
};
