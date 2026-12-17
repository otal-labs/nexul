import * as fc from "fast-check";
import { afterEach, describe, expect, it, vi } from "vitest";

import { splitHtmlPages, splitMessageBody } from "@nexul/client-core/chat";

// Fence lines in every form a writer or a stranger types, beside lines that each carry one word to find again.
const fences = ["```", "````", "```html-page", "```html-page x", "~~~", "~~~~", "~~~js", "    ```html-page", "\t```", "   ~~~", "```a```", "````b```", "", " "];
const worded = fc.tuple(fc.constantFrom("", "  ", "> ", "    ", "- "), fc.constantFrom("", "```", " ~~~", "````"));

const bodies = fc.array(fc.oneof(fc.constantFrom(...fences), worded), { minLength: 1, maxLength: 12 }).map((lines) => {
  const words: string[] = [];
  const body = lines.map((line, i) => {
    if (typeof line === "string") return line;
    words.push(`w${i}`);
    return line[0] + `w${i}` + line[1];
  });
  return { body: body.join("\n"), words };
});

afterEach(() => vi.restoreAllMocks());

describe("message body splitters", () => {
  it("never hide a line's text, whatever fences come before or after it", async () => {
    await fc.assert(
      fc.property(bodies, ({ body, words }) => {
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
      }),
    );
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
