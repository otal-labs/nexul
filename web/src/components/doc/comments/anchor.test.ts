import { describe, expect, it } from "vitest";

import { anchorFound, docBareText } from "@/components/doc/comments/anchor";

const editorBody = JSON.stringify({
  type: "doc",
  content: [
    { type: "paragraph", content: [{ type: "text", text: "Ship the " }, { type: "text", text: "new", marks: [{ type: "bold" }] }, { type: "text", text: " login flow" }] },
    { type: "paragraph", content: [{ type: "text", text: "on Monday." }] },
  ],
});

describe("anchorFound", () => {
  it("finds selected text across the editor's marked runs and blocks", () => {
    expect(anchorFound(docBareText(editorBody), "the new login flow on Monday")).toBe(true);
  });
  it("finds selected text through markdown marks and line breaks", () => {
    expect(anchorFound(docBareText("Ship the **new** login\nflow on [Monday](https://example.com)."), "the new login flow on Monday")).toBe(true);
  });
  it("loses the anchor once its words are edited away", () => {
    expect(anchorFound(docBareText(editorBody), "flow on Tuesday")).toBe(false);
  });
});
