import * as fc from "fast-check";
import { describe, expect, it } from "vitest";

import { parseSecretReference } from "./secretReference";

// The same property as FuzzParse_AReferenceIsTheWholeValueAndRebuildsExactly in internal/platform/secretref, over the
// same white space (Go's unicode.IsSpace), so the two parsers cannot disagree on a value.
const goSpace = new Set([9, 10, 11, 12, 13, 32, 0x85, 0xa0, 0x1680, ...Array.from({ length: 11 }, (_, k) => 0x2000 + k), 0x2028, 0x2029, 0x202f, 0x205f, 0x3000].map((cp) => String.fromCodePoint(cp)));
const edged = (part: string) => goSpace.has([...part][0]!) || goSpace.has([...part].at(-1)!);

const pieces = ["Acme", "web", "port", "", " ", String.fromCodePoint(0xa0), String.fromCodePoint(0x2003), String.fromCodePoint(0x85), String.fromCodePoint(0x200b), "a b", "/", "op://", "x"];

const readsAsGoDoes = (value: string) => {
  const parsed = parseSecretReference(value);
  if (!value.startsWith("op://")) {
    expect(parsed.kind, value).toBe("literal");
    return;
  }
  const parts = value.slice("op://".length).split("/");
  const wellFormed = parts.length >= 3 && parts.length <= 4 && parts.every((p) => p !== "" && !edged(p));
  expect(parsed.kind === "reference", value).toBe(wellFormed);
  if (parsed.kind !== "reference") return;
  const { vault, item, section, field } = parsed.ref;
  expect(["op:/", vault, item, ...(section ? [section] : []), field].join("/"), value).toBe(value);
};

describe("parseSecretReference", () => {
  it("reads a value as the Go parser does: off the scheme is a literal, on it a reference only when well formed, and a reference rebuilds exactly", async () => {
    const value = fc
      .tuple(fc.constantFrom("op://", ""), fc.array(fc.constantFrom(...pieces), { maxLength: 5 }), fc.constantFrom("/", ""))
      .map(([scheme, parts, separator]) => scheme + parts.join(separator));
    await fc.assert(fc.property(value, readsAsGoDoes));
    for (const fixed of ["op://Acme/web/port", "op://Acme/web/section/port", "op://Acme/web", "op://", "see op://Acme/web/port", "OP://Acme/web/port", ""]) readsAsGoDoes(fixed);
  });
});
