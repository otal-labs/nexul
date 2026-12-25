// @vitest-environment node
import { describe, expect, it } from "vitest";

import { diffLines, diffWords, type DiffStats } from "@nexul/client-core/diff";

describe("diffLines", () => {
  it("marks a changed line as one remove and one add", () => {
    expect(diffLines("a\nb\nc", "a\nx\nc")).toEqual([
      { type: "context", text: "a" },
      { type: "remove", text: "b" },
      { type: "add", text: "x" },
      { type: "context", text: "c" },
    ]);
  });

  it("marks every line as added when the before side is empty", () => {
    expect(diffLines("", "a\nb")).toEqual([
      { type: "remove", text: "" },
      { type: "add", text: "a" },
      { type: "add", text: "b" },
    ]);
  });

  it("marks every line as removed when the after side is empty", () => {
    expect(diffLines("a\nb", "")).toEqual([
      { type: "remove", text: "a" },
      { type: "remove", text: "b" },
      { type: "add", text: "" },
    ]);
  });

  it("does not count a repeated line twice when the trimmed runs meet", () => {
    expect(diffLines("a\na", "a\na\na")).toEqual([
      { type: "context", text: "a" },
      { type: "context", text: "a" },
      { type: "add", text: "a" },
    ]);
  });
});

describe("two long texts that differ throughout", () => {
  it("are told as one removed and one added, with no table of every pair", () => {
    const lines = (word: string) => Array.from({ length: 20_000 }, (_, i) => `${word}${i}`);
    const stats: DiffStats = { cells: 0 };
    const ops = diffLines(["same", ...lines("a"), "end"].join("\n"), ["same", ...lines("b"), "end"].join("\n"), stats);
    expect(stats.cells).toBe(0);
    expect(ops.map((op) => op.type)).toEqual(["context", ...lines("a").map(() => "remove"), ...lines("b").map(() => "add"), "context"]);
  });
});

describe("diffWords", () => {
  it("returns one context segment when both sides are identical", () => {
    expect(diffWords("the quick fox", "the quick fox")).toEqual([{ type: "context", text: "the quick fox" }]);
  });

  it("marks a replaced word inside a line as one remove and one add", () => {
    expect(diffWords("the quick fox", "the slow fox")).toEqual([
      { type: "context", text: "the " },
      { type: "remove", text: "quick" },
      { type: "add", text: "slow" },
      { type: "context", text: " fox" },
    ]);
  });

  it("marks an inserted word as one add", () => {
    expect(diffWords("the fox", "the quick fox")).toEqual([
      { type: "context", text: "the " },
      { type: "add", text: "quick " },
      { type: "context", text: "fox" },
    ]);
  });

  it("marks a removed word as one remove", () => {
    expect(diffWords("the quick fox", "the fox")).toEqual([
      { type: "context", text: "the " },
      { type: "remove", text: "quick " },
      { type: "context", text: "fox" },
    ]);
  });

  it("marks everything as added when the before side is empty", () => {
    expect(diffWords("", "new words")).toEqual([{ type: "add", text: "new words" }]);
  });

  it("marks everything as removed when the after side is empty", () => {
    expect(diffWords("old words", "")).toEqual([{ type: "remove", text: "old words" }]);
  });

  it("returns nothing when both sides are empty", () => {
    expect(diffWords("", "")).toEqual([]);
  });

  it("merges adjacent words of the same type into one run", () => {
    const segments = diffWords("keep one two three keep", "keep four five keep");

    expect(segments.filter((segment) => segment.type === "remove")).toHaveLength(1);
    expect(segments.filter((segment) => segment.type === "add")).toHaveLength(1);
  });

  // The mutation run counts every step of its 25 million cells, which takes longer than a test may.
  it.skipIf("__stryker__" in globalThis)("shows two changed words of a 2,500 word paragraph, not the whole of it", () => {
    const words = Array.from({ length: 2500 }, (_, i) => `word${i}`);
    const edited = words.map((word, i) => (i === 10 || i === 2490 ? "changed" : word));

    const out = diffWords(words.join(" "), edited.join(" "));

    expect(out.filter((segment) => segment.type === "add")).toHaveLength(2);
  });

  it("builds a table sized by the edit, not by the text, for a one-word edit in 5,000 paragraphs", () => {
    const paragraphs = Array.from({ length: 5000 }, (_, i) => `paragraph ${i}`);
    const edited = [...paragraphs.slice(0, 2500), "paragraph changed", ...paragraphs.slice(2501)];
    const stats: DiffStats = { cells: 0 };

    const out = diffWords(paragraphs.join("\n"), edited.join("\n"), stats);

    expect(stats.cells).toBeLessThan(100);
    expect(out.filter((segment) => segment.type !== "context")).toEqual([
      { type: "remove", text: "2500" },
      { type: "add", text: "changed" },
    ]);
  });
});
