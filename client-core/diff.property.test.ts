// @vitest-environment node
import { describe, expect, it } from "vitest";

import { diffLines, diffWords, type DiffLine, type DiffStats } from "@nexul/client-core/diff";

const mulberry32 = (seed: number) => () => {
  seed = (seed + 0x6d2b79f5) | 0;
  let t = Math.imul(seed ^ (seed >>> 15), 1 | seed);
  t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
  return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
};

const side = (ops: DiffLine[], keep: "remove" | "add") => ops.filter((op) => op.type === "context" || op.type === keep).map((op) => op.text);

const lcsLength = (a: string[], b: string[]) => {
  const table = Array.from({ length: a.length + 1 }, () => new Array<number>(b.length + 1).fill(0));
  for (let i = a.length - 1; i >= 0; i--) {
    for (let j = b.length - 1; j >= 0; j--) {
      table[i]![j] = a[i] === b[j] ? table[i + 1]![j + 1]! + 1 : Math.max(table[i + 1]![j]!, table[i]![j + 1]!);
    }
  }
  return table[0]![0]!;
};

describe("the line and word diffs", () => {
  it("keep both texts whole, and keep every shared line as context, whatever the two share at the ends", () => {
    const next = mulberry32(1010);
    const lines = ["a", "b", "c", "", "same", "x y"];
    const text = () => Array.from({ length: Math.floor(next() * 9) }, () => lines[Math.floor(next() * lines.length)]!);
    for (let i = 0; i < 400; i++) {
      const before = text();
      const after = text();
      if (next() < 0.5) {
        const shared = text();
        before.unshift(...shared);
        after.unshift(...shared);
        before.push("tail");
        after.push("tail");
      }
      const stats: DiffStats = { cells: 0 };

      const ops = diffLines(before.join("\n"), after.join("\n"), stats);

      expect(side(ops, "remove")).toEqual(before.join("\n").split("\n"));
      expect(side(ops, "add")).toEqual(after.join("\n").split("\n"));
      expect(ops.filter((op) => op.type === "context")).toHaveLength(lcsLength(before.join("\n").split("\n"), after.join("\n").split("\n")));
      const [a, b] = [before.join("\n").split("\n"), after.join("\n").split("\n")];
      let start = 0;
      while (start < a.length && start < b.length && a[start] === b[start]) start++;
      let [endA, endB] = [a.length, b.length];
      while (endA > start && endB > start && a[endA - 1] === b[endB - 1]) [endA, endB] = [endA - 1, endB - 1];
      expect(stats.cells).toBe((endA - start + 1) * (endB - start + 1));
    }
  });

  it("read back as the two texts when words are diffed", () => {
    const next = mulberry32(1021);
    const tokens = ["alpha", "beta", " ", "  ", "\n", "gamma", "delta,"];
    const text = () =>
      Array.from({ length: Math.floor(next() * 12) }, () => tokens[Math.floor(next() * tokens.length)]!).join("");
    for (let i = 0; i < 400; i++) {
      const before = text();
      const after = text();

      const segments = diffWords(before, after);

      expect(segments.filter((s) => s.type !== "add").map((s) => s.text).join("")).toBe(before);
      expect(segments.filter((s) => s.type !== "remove").map((s) => s.text).join("")).toBe(after);
      segments.forEach((s, k) => k > 0 && expect(s.type === "context" && segments[k - 1]!.type === "context").toBe(false));
    }
  });
});
