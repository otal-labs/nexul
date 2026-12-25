export type DiffLineType = "context" | "add" | "remove";

export interface DiffLine {
  type: DiffLineType;
  text: string;
}

export type DiffSegment = DiffLine;

export interface DiffStats {
  cells: number;
}

// The largest table built, 4,000 changed words against as many, each with the space after it: 2 bytes a cell, and three times as many each way ended the tab.
const maxCells = 64_000_000;

// shortcut: past maxCells what differs is all removed and then all added, until a compare needs more; swap in a diff dependency then.
const diffTokens = (a: string[], b: string[], stats?: DiffStats): DiffLine[] => {
  let start = 0;
  while (start < a.length && start < b.length && a[start] === b[start]) start++;
  let endA = a.length;
  let endB = b.length;
  while (endA > start && endB > start && a[endA - 1] === b[endB - 1]) {
    endA--;
    endB--;
  }

  const n = endA - start;
  const m = endB - start;
  const compared = n * m <= maxCells;
  if (stats && compared) stats.cells += (n + 1) * (m + 1);

  const lcs = Array.from({ length: compared ? n + 1 : 0 }, () => new Uint16Array(m + 1));
  for (let i = lcs.length - 2; i >= 0; i--) {
    for (let j = m - 1; j >= 0; j--) {
      lcs[i]![j] = a[start + i] === b[start + j] ? lcs[i + 1]![j + 1]! + 1 : Math.max(lcs[i + 1]![j]!, lcs[i]![j + 1]!);
    }
  }

  const out: DiffLine[] = a.slice(0, start).map((text) => ({ type: "context", text }));
  let i = 0;
  let j = 0;
  while (compared && i < n && j < m) {
    if (a[start + i] === b[start + j]) {
      out.push({ type: "context", text: a[start + i]! });
      i++;
      j++;
      continue;
    }
    if (lcs[i + 1]![j]! >= lcs[i]![j + 1]!) {
      out.push({ type: "remove", text: a[start + i]! });
      i++;
      continue;
    }
    out.push({ type: "add", text: b[start + j]! });
    j++;
  }
  while (i < n) {
    out.push({ type: "remove", text: a[start + i]! });
    i++;
  }
  while (j < m) {
    out.push({ type: "add", text: b[start + j]! });
    j++;
  }
  for (const text of a.slice(endA)) out.push({ type: "context", text });
  return out;
};

export const diffLines = (before: string, after: string, stats?: DiffStats): DiffLine[] =>
  diffTokens(before.split("\n"), after.split("\n"), stats);

const wordTokens = (text: string): string[] => text.split(/(\s+)/).filter(Boolean);

// Whitespace kept between two changed words belongs to both sides, so a changed phrase reads as one del and one ins.
export const diffWords = (before: string, after: string, stats?: DiffStats): DiffSegment[] => {
  const ops = diffTokens(wordTokens(before), wordTokens(after), stats);
  const out: DiffSegment[] = [];
  let removed = "";
  let added = "";

  const push = (type: DiffLineType, text: string) => {
    const last = out[out.length - 1];
    if (last?.type === type) {
      last.text += text;
      return;
    }
    out.push({ type, text });
  };
  const flush = () => {
    if (removed) push("remove", removed);
    if (added) push("add", added);
    removed = "";
    added = "";
  };

  ops.forEach((op, k) => {
    const prev = ops[k - 1];
    const next = ops[k + 1];
    const bridge = op.type === "context" && !op.text.trim() && prev && prev.type !== "context" && next && next.type !== "context";
    if (op.type === "context" && !bridge) {
      flush();
      push("context", op.text);
      return;
    }
    if (op.type !== "add") removed += op.text;
    if (op.type !== "remove") added += op.text;
  });
  flush();
  return out;
};
