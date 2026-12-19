import { describe, expect, it } from "vitest";

import { anchorFound, docBareText, docPlainText } from "@nexul/client-core/docComments";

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

describe("docPlainText", () => {
  const structured = JSON.stringify({
    type: "doc",
    content: [
      { type: "heading", content: [{ type: "text", text: "Problem" }] },
      { type: "paragraph", content: [{ type: "text", text: "Reviewers point at text." }] },
      { type: "bulletList", content: [{ type: "listItem", content: [{ type: "paragraph", content: [{ type: "text", text: "Select" }] }] }, { type: "listItem", content: [{ type: "paragraph", content: [{ type: "text", text: "Comment" }] }] }] },
      { type: "paragraph", content: [{ type: "text", text: "Ask " }, { type: "mention", attrs: { type: "person", id: "u1", label: "alice" } }, { type: "text", text: " today" }] },
    ],
  });
  it("puts each block on its own line and keeps a mention's label", () => {
    expect(docPlainText(structured)).toBe("Problem\nReviewers point at text.\nSelect\nComment\nAsk @alice today\n");
  });
  it("matches a selection made across a mention", () => {
    expect(anchorFound(docBareText(structured), "Ask @alice today")).toBe(true);
  });
});
