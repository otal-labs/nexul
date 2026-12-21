import { diffLines, type DiffLine } from "@nexul/client-core/diff";
import { showInvisible } from "@nexul/client-core/visibleText";

/** A proposed edit to a doc: find and replace pairs against its markdown, applied only once a person accepts. */
export interface DocChangeRequest {
  id: string;
  doc_id: string;
  base_version: number;
  state: "open" | "accepted" | "declined";
  proposed_by: string;
  /** The play or agent it came through; empty from a person. */
  proposed_via: string;
  proposed_at: string;
  /** The doc's markdown with the edits applied to the live text; empty while stale. */
  after?: string;
  /** Why the edits no longer apply to the live text, once it changed under them. */
  stale?: string;
}

/** A doc's open change requests: everyone sees how many; a reviewer also gets each with the live text it changes. */
export interface DocChangeRequests {
  open: number;
  can_decide: boolean;
  current?: string;
  items: DocChangeRequest[];
}

export type DocChangeRow = DiffLine | { type: "fold"; count: number };

const blank = (line: DiffLine) => line.text.trim() === "";

// A change reads as its changed lines, blank ones included, with the nearest unchanged line of text either side; the rest folds into a count of text lines.
export const docChangeRows = (current: string, after: string): DocChangeRow[] => {
  const lines = diffLines(current, after);
  const kept = new Set<number>();
  lines.forEach((line, i) => {
    if (line.type === "context") return;
    kept.add(i);
    for (const step of [-1, 1]) {
      let j = i + step;
      while (lines[j]?.type === "context" && blank(lines[j]!)) j += step;
      if (lines[j]?.type === "context") kept.add(j);
    }
  });
  const rows: DocChangeRow[] = [];
  let folded = 0;
  lines.forEach((line, i) => {
    if (!kept.has(i)) {
      if (!blank(line)) folded++;
      return;
    }
    if (folded > 0) rows.push({ type: "fold", count: folded });
    folded = 0;
    rows.push(line);
  });
  if (folded > 0) rows.push({ type: "fold", count: folded });
  return rows;
};

// A changed line as a reviewer must see it: an empty one named, trailing spaces and tabs marked, invisible characters escaped.
export const shownChangeText = (text: string): string =>
  text === "" ? "(blank line)" : showInvisible(text).replace(/[ \t]+$/, (tail) => tail.replaceAll(" ", "·").replaceAll("\t", "→"));

// How many change requests wait on a doc, as its Changes side leads with it.
export const waitLine = (n: number): string => (n === 1 ? "1 change waits" : `${n} changes wait`);
