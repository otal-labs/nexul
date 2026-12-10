import { describe, expect, it } from "vitest";

import { showInvisible } from "@/utils/VisibleTextUtility";

// Every character either earlier helper revealed: all format characters, and the listed invisible ranges.
const revealed = (code: number) =>
  /\p{Cf}/u.test(String.fromCodePoint(code)) || (code >= 0x2060 && code <= 0x206f) || (code >= 0xe0000 && code <= 0xe007f);

describe("showInvisible", () => {
  // A right-to-left override makes a command read in another order than the shell runs it.
  it("shows a bidi override, a zero-width space and a tag character as escapes, and leaves plain text alone", () => {
    expect(showInvisible("echo hi‮gnp.exe​\u{E0041}")).toBe("echo hi\\u202egnp.exe\\u200b\\u{e0041}");
    expect(showInvisible('relation "users" does not exist\n  at main.go:12 ✓')).toBe('relation "users" does not exist\n  at main.go:12 ✓');
  });

  it("reveals every invisible character", () => {
    const hidden: string[] = [];
    for (let code = 0; code <= 0x10ffff; code++) {
      if ((code < 0xd800 || code > 0xdfff) && revealed(code) && showInvisible(String.fromCodePoint(code)).length < 4) hidden.push(code.toString(16));
    }
    expect(hidden).toEqual([]);
  });
});
