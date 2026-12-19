import { diffLines, type DiffLine } from "@nexul/client-core/diff";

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

// Blank lines only space markdown's blocks, so they never stand as the unchanged line beside a change.
const textLines = (markdown: string) => markdown.split("\n").filter((line) => line.trim() !== "").join("\n");

// A change reads as its changed lines with one unchanged line either side; longer unchanged stretches fold into a count.
export const docChangeRows = (current: string, after: string): DocChangeRow[] => {
  const lines = diffLines(textLines(current), textLines(after));
  const changed = (i: number) => (lines[i]?.type ?? "context") !== "context";
  const rows: DocChangeRow[] = [];
  let folded = 0;
  lines.forEach((line, i) => {
    if (line.type === "context" && !changed(i - 1) && !changed(i + 1)) {
      folded++;
      return;
    }
    if (folded > 0) rows.push({ type: "fold", count: folded });
    folded = 0;
    rows.push(line);
  });
  if (folded > 0) rows.push({ type: "fold", count: folded });
  return rows;
};
