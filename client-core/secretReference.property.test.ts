import { describe, expect, it } from "vitest";

import { parseSecretReference } from "./secretReference";

const mulberry32 = (seed: number) => () => {
  seed = (seed + 0x6d2b79f5) | 0;
  let t = Math.imul(seed ^ (seed >>> 15), 1 | seed);
  t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
  return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
};

// The same property as FuzzParse_AReferenceIsTheWholeValueAndRebuildsExactly in internal/platform/secretref, over the
// same white space (Go's unicode.IsSpace), so the two parsers cannot disagree on a value.
const goSpace = new Set([9, 10, 11, 12, 13, 32, 0x85, 0xa0, 0x1680, ...Array.from({ length: 11 }, (_, k) => 0x2000 + k), 0x2028, 0x2029, 0x202f, 0x205f, 0x3000].map((cp) => String.fromCodePoint(cp)));
const edged = (part: string) => goSpace.has([...part][0]!) || goSpace.has([...part].at(-1)!);

describe("parseSecretReference", () => {
  it("reads a value as the Go parser does: off the scheme is a literal, on it a reference only when well formed, and a reference rebuilds exactly", () => {
    const next = mulberry32(1266);
    const pieces = ["Acme", "web", "port", "", " ", String.fromCodePoint(0xa0), String.fromCodePoint(0x2003), String.fromCodePoint(0x85), String.fromCodePoint(0x200b), "a b", "/", "op://", "x"];
    const values = ["op://Acme/web/port", "op://Acme/web/section/port", "op://Acme/web", "op://", "see op://Acme/web/port", "OP://Acme/web/port", ""];
    for (let i = 0; i < 1500; i++) {
      const parts = Array.from({ length: Math.floor(next() * 6) }, () => pieces[Math.floor(next() * pieces.length)]!);
      values.push((next() < 0.8 ? "op://" : "") + parts.join(next() < 0.8 ? "/" : ""));
    }
    for (const value of values) {
      const parsed = parseSecretReference(value);
      if (!value.startsWith("op://")) {
        expect(parsed.kind, value).toBe("literal");
        continue;
      }
      const parts = value.slice("op://".length).split("/");
      const wellFormed = parts.length >= 3 && parts.length <= 4 && parts.every((p) => p !== "" && !edged(p));
      expect(parsed.kind === "reference", value).toBe(wellFormed);
      if (parsed.kind !== "reference") continue;
      const { vault, item, section, field } = parsed.ref;
      expect(["op:/", vault, item, ...(section ? [section] : []), field].join("/"), value).toBe(value);
    }
  });
});
