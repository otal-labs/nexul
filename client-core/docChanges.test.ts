import { describe, expect, it } from "vitest";

import { docChangeRows } from "@nexul/client-core/docChanges";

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
  it("leaves blank lines out, so the line beside a change is the text next to it", () => {
    expect(docChangeRows("a\n\nold\n\nb", "a\n\nnew\n\nb")).toEqual([
      { type: "context", text: "a" },
      { type: "remove", text: "old" },
      { type: "add", text: "new" },
      { type: "context", text: "b" },
    ]);
  });
  it("folds an unchanged doc into one count", () => {
    expect(docChangeRows("a\nb", "a\nb")).toEqual([{ type: "fold", count: 2 }]);
  });
});
