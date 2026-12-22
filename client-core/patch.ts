export type PatchRowKind = "hunk" | "context" | "add" | "remove" | "note";

export interface PatchRow {
  kind: PatchRowKind;
  text: string;
  // The line's number on each side: a removed line has none on the new side, an added one none on the old.
  oldNo?: number;
  newNo?: number;
}

const HUNK = /^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@/;
const KINDS: Record<string, PatchRowKind> = { "+": "add", "-": "remove", " ": "context", "": "context" };

// A file's unified diff as its rows with their line numbers. A line before the first hunk has no number, so it is dropped.
export const patchRows = (patch: string): PatchRow[] => {
  const rows: PatchRow[] = [];
  let oldNo = 0;
  let newNo = 0;
  let open = false;
  for (const line of patch === "" ? [] : patch.split("\n")) {
    const hunk = HUNK.exec(line);
    if (hunk) {
      oldNo = Number(hunk[1]);
      newNo = Number(hunk[2]);
      open = true;
      rows.push({ kind: "hunk", text: line });
      continue;
    }
    if (!open) continue;
    const kind = KINDS[line.charAt(0)] ?? "note";
    const row: PatchRow = { kind, text: kind === "note" ? line : line.slice(1).replace(/\r$/, "") };
    if (kind === "context" || kind === "remove") row.oldNo = oldNo++;
    if (kind === "context" || kind === "add") row.newNo = newNo++;
    rows.push(row);
  }
  return rows;
};

// What would make a line read as other code than it is: control and format characters, every bidirectional control among
// them, characters fonts draw nothing for, the blank braille cell, and any space or line separator but the plain space.
const HIDDEN = /[\p{Cc}\p{Cf}\p{Default_Ignorable_Code_Point}\p{Zs}\p{Zl}\p{Zp}\u2800]/gu;

export const showHidden = (text: string): string =>
  text.replace(HIDDEN, (c) => (c === "\t" || c === " " ? c : `‹U+${(c.codePointAt(0) ?? 0).toString(16).toUpperCase().padStart(4, "0")}›`));

export type DiffSide = "new" | "old";

// The line of a pull request's diff a ticket-thread message is about (ADR 0381); mirrors internal/platform/fence/diff_line.go.
export interface DiffLineRef {
  repo: string;
  number: number;
  path: string;
  line: number;
  side: DiffSide;
  commit: string;
}

// The side and number a comment on a row names: a removed line by its old number, any other by its new one.
export const rowLine = (row: PatchRow): { side: DiffSide; line: number } | undefined => {
  if (row.newNo !== undefined) return { side: "new", line: row.newNo };
  if (row.oldNo !== undefined) return { side: "old", line: row.oldNo };
  return undefined;
};

export const lineKey = (side: DiffSide, line: number): string => `${side}:${line}`;
