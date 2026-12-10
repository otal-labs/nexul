import { describe, expect, it } from "vitest";

import { showInvisible } from "@/utils/VisibleTextUtility";

describe("showInvisible", () => {
  // A right-to-left override makes a command read in another order than the shell runs it.
  it("shows a bidi override, a zero-width space and a tag character as escapes, and leaves plain text alone", () => {
    expect(showInvisible("echo hi\u202Egnp.exe\u200B\u{E0041}")).toBe("echo hi\\u202egnp.exe\\u200b\\u{e0041}");
    expect(showInvisible('{"command": "ls -la"}')).toBe('{"command": "ls -la"}');
  });
});
