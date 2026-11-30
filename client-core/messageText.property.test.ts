import { describe, expect, it } from "vitest";

import { tokenizeMessageText, type MessageTextPart } from "./messageText";

const mulberry32 = (seed: number) => () => {
  seed = (seed + 0x6d2b79f5) | 0;
  let t = Math.imul(seed ^ (seed >>> 15), 1 | seed);
  t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
  return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
};

const spell = (part: MessageTextPart) => (part.kind === "link" ? part.url : part.text);

describe("tokenizeMessageText", () => {
  it("loses and adds no character, ends no link on sentence punctuation, and mentions only a handle off a word", () => {
    const next = mulberry32(486);
    const handles = ["alice", "bob", "sam-2"];
    const pieces = ["see ", "https://example.com/a(b)", "https://example.com/x?y=1", ").", ",", " @alice", "@bob", "ann@bob.example.com", "x@sam-2", "(@sam-2)", "\n", "javascript:alert(1)", "[https://example.com/p]", "!", " "];
    const cases = ["write to ann@bob.example.com or a.b@alice.example.com", "(see https://example.com/a_(b)).", "https://example.com/x]."];
    for (let i = 0; i < 500; i++) cases.push(Array.from({ length: 1 + Math.floor(next() * 7) }, () => pieces[Math.floor(next() * pieces.length)]!).join(""));

    for (const text of cases) {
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
    }
    expect(tokenizeMessageText("ann@bob.example.com, cc @bob", ["bob"]).filter((p) => p.kind === "mention")).toEqual([{ kind: "mention", text: "@bob" }]);
  });
});
