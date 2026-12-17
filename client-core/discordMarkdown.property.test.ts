// @vitest-environment node
import * as fc from "fast-check";
import { expect, test } from "vitest";

import { parseDiscordMarkdown, type InlinePart } from "@nexul/client-core/discordMarkdown";

// Pieces of what a bot or a mailed post writes, markup and hostile targets alike.
const pieces = [
  "[", "]", "(", ")", "](", "label", " ", "\n", "> ", "- ", "**", "*", "_", "`", "<t:1700000000:R>", "<t:99999999999999999:F>",
  "https://example.com/a", "http://example.com/b?x=1", "javascript:alert(1)", "JaVaScRiPt:alert(1)", "data:text/html,x", "//evil.example.com",
  "/api/attachments/x", "vbscript:x", "https://example.com/(x)", "@alice", "‮", "&lt;",
];

const walk = (parts: InlinePart[], inLink: boolean, visit: (part: InlinePart, inLink: boolean) => void) => {
  for (const part of parts) {
    visit(part, inLink);
    if (part.kind === "bold" || part.kind === "italic") walk(part.parts, inLink, visit);
    if (part.kind === "link") walk(part.parts, true, visit);
  }
};

test("a post's markup never links anywhere but an http(s) address, and never nests a link in a link's label", async () => {
  await fc.assert(
    fc.property(fc.string({ unit: fc.constantFrom(...pieces), minLength: 1, maxLength: 14 }), (text) => {
      for (const line of parseDiscordMarkdown(text, ["alice"])) {
        if (line.kind === "blank") continue;
        walk(line.parts, false, (part, inLink) => {
          if (part.kind !== "link" && part.kind !== "url") return;
          expect(new URL(part.url).protocol, text).toMatch(/^https?:$/);
          expect(inLink, text).toBe(false);
        });
      }
    }),
  );
});
