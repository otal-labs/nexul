import { afterEach, describe, expect, it, vi } from "vitest";

import { splitHtmlPages, splitMessageBody } from "@nexul/client-core/chat";

const mulberry32 = (seed: number) => () => {
  seed = (seed + 0x6d2b79f5) | 0;
  let t = Math.imul(seed ^ (seed >>> 15), 1 | seed);
  t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
  return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
};

// Fence lines in every form a writer or a stranger types, beside lines that each carry one word to find again.
const fences = ["```", "````", "```html-page", "```html-page x", "~~~", "~~~~", "~~~js", "    ```html-page", "\t```", "   ~~~", "```a```", "````b```", "", " "];
const worded = (word: string, next: () => number) => ["", "  ", "> ", "    ", "- "][Math.floor(next() * 5)] + word + ["", "```", " ~~~", "````"][Math.floor(next() * 4)];

const bodies = (seed: number, count: number) => {
  const next = mulberry32(seed);
  return Array.from({ length: count }, () => {
    const words: string[] = [];
    const lines = Array.from({ length: 1 + Math.floor(next() * 12) }, (_, i) => {
      if (next() < 0.5) return fences[Math.floor(next() * fences.length)]!;
      words.push(`w${i}`);
      return worded(`w${i}`, next);
    });
    return { body: lines.join("\n"), words };
  });
};

afterEach(() => vi.restoreAllMocks());

describe("message body splitters", () => {
  it("never hide a line's text, whatever fences come before or after it", () => {
    for (const { body, words } of bodies(1206, 2000)) {
      const shown = splitMessageBody(body)
        .map((s) => (s.kind === "text" ? s.text : s.kind === "code" ? s.code : s.kind === "image" ? s.alt : s.name))
        .join("\n");
      const lifted = splitHtmlPages(body)
        .map((p) => (p.kind === "text" ? p.text : p.code))
        .join("\n");
      for (const word of words) {
        expect(shown, body).toMatch(new RegExp(`\\b${word}\\b`));
        expect(lifted, body).toMatch(new RegExp(`\\b${word}\\b`));
      }
    }
  });

  // A mail into a channel is anyone's text: a line of unclosed fences reread the rest of the body for every line.
  it("read each line a bounded number of times however many fences never close", () => {
    const lines = 2000;
    for (const opener of ["```x y", "~~~x", "```html-page x"]) {
      const body = Array.from({ length: lines }, () => opener).join("\n");
      const replace = vi.spyOn(String.prototype, "replace");
      splitMessageBody(body);
      splitHtmlPages(body);
      expect(replace.mock.calls.length, opener).toBeLessThan(20 * lines);
      replace.mockRestore();
    }
  });
});
