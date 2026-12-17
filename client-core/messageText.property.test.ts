import * as fc from "fast-check";
import { describe, expect, it } from "vitest";

import { tokenizeMessageText, type MessageTextPart } from "./messageText";

const spell = (part: MessageTextPart) => (part.kind === "link" ? part.url : part.text);

const handles = ["alice", "bob", "sam-2"];
const pieces = ["see ", "https://example.com/a(b)", "https://example.com/x?y=1", ").", ",", " @alice", "@bob", "ann@bob.example.com", "x@sam-2", "(@sam-2)", "\n", "javascript:alert(1)", "[https://example.com/p]", "!", " "];

const tokenizesFaithfully = (text: string) => {
  const parts = tokenizeMessageText(text, handles);

  expect(parts.map(spell).join(""), text).toBe(text);
  let at = 0;
  for (const part of parts) {
    at += spell(part).length;
    if (part.kind === "link") expect(part.url, text).not.toMatch(/[.,;:!?'"]$/);
    if (part.kind !== "mention") continue;
    const start = at - part.text.length;
    expect(text.slice(Math.max(0, start - 1), start), text).not.toMatch(/[\w.]/);
  }
};

describe("tokenizeMessageText", () => {
  it("loses and adds no character, ends no link on sentence punctuation, and mentions only a handle off a word", async () => {
    await fc.assert(fc.property(fc.string({ unit: fc.constantFrom(...pieces), minLength: 1, maxLength: 7 }), tokenizesFaithfully));
    for (const text of ["write to ann@bob.example.com or a.b@alice.example.com", "(see https://example.com/a_(b)).", "https://example.com/x]."]) tokenizesFaithfully(text);
    expect(tokenizeMessageText("ann@bob.example.com, cc @bob", ["bob"]).filter((p) => p.kind === "mention")).toEqual([{ kind: "mention", text: "@bob" }]);
  });
});
