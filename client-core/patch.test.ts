import { describe, expect, it } from "vitest";

import { patchRows, rowLine, showHidden } from "@nexul/client-core/patch";

describe("patchRows", () => {
  it("numbers both sides across hunks, and reads a line that looks like a header by its sign", () => {
    const rows = patchRows("@@ -3,2 +3,3 @@ func main() {\n a\n--- b\n+++ c\n+\n\\ No newline at end of file\n@@ -20 +21 @@\n-x\r\n+y");
    expect(rows).toEqual([
      { kind: "hunk", text: "@@ -3,2 +3,3 @@ func main() {" },
      { kind: "context", text: "a", oldNo: 3, newNo: 3 },
      { kind: "remove", text: "-- b", oldNo: 4 },
      { kind: "add", text: "++ c", newNo: 4 },
      { kind: "add", text: "", newNo: 5 },
      { kind: "note", text: "\\ No newline at end of file" },
      { kind: "hunk", text: "@@ -20 +21 @@" },
      { kind: "remove", text: "x", oldNo: 20 },
      { kind: "add", text: "y", newNo: 21 },
    ]);
    expect(rows.map(rowLine).filter(Boolean)).toEqual([
      { side: "new", line: 3 },
      { side: "old", line: 4 },
      { side: "new", line: 4 },
      { side: "new", line: 5 },
      { side: "old", line: 20 },
      { side: "new", line: 21 },
    ]);
  });

  it("reads no rows from an empty patch or from text that is no diff", () => {
    expect(patchRows("")).toEqual([]);
    expect(patchRows("<script>alert(1)</script>\n+x")).toEqual([]);
  });
});

describe("showHidden", () => {
  it("names a character that would reorder or hide code, and leaves tabs and other scripts alone", () => {
    expect(showHidden("if (a\u202e) \u200bb\tdéjà 漢字")).toBe("if (a‹U+202E›) ‹U+200B›b\tdéjà 漢字");
  });
});
