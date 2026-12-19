import { describe, expect, it } from "vitest";

import { docChangeRows, shownChangeText } from "@nexul/client-core/docChanges";

describe("docChangeRows", () => {
  it("keeps one unchanged line either side of a change and folds the rest", () => {
    const current = ["# Plan", "a", "b", "c", "old", "d", "e"].join("\n");
    const after = ["# Plan", "a", "b", "c", "new", "d", "e"].join("\n");
    expect(docChangeRows(current, after)).toEqual([
      { type: "fold", count: 3 },
      { type: "context", text: "c" },
      { type: "remove", text: "old" },
      { type: "add", text: "new" },
      { type: "context", text: "d" },
      { type: "fold", count: 1 },
    ]);
  });
  it("shows a change made only of blank lines, and never counts or keeps a blank line as context", () => {
    expect(docChangeRows("a\n\nb", "a\nb")).toContainEqual({ type: "remove", text: "" });
    expect(docChangeRows("x\n\ny\n\nold", "x\n\ny\n\nnew")).toEqual([
      { type: "fold", count: 1 },
      { type: "context", text: "y" },
      { type: "remove", text: "old" },
      { type: "add", text: "new" },
    ]);
  });
  it("names a blank changed line and marks whitespace a reader can't see", () => {
    expect(shownChangeText("")).toBe("(blank line)");
    expect(shownChangeText("done  ")).toBe("done··");
    expect(shownChangeText("a\u200bb")).toBe("a\\u200bb");
  });
  it("folds an unchanged doc into one count", () => {
    expect(docChangeRows("a\nb", "a\nb")).toEqual([{ type: "fold", count: 2 }]);
  });
});
