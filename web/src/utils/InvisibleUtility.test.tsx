import { describe, expect, it } from "vitest";

import { showInvisible } from "@/utils/InvisibleUtility";

describe("showInvisible", () => {
  it("writes tag characters, bidirectional controls and zero-width characters out, and leaves other text alone", () => {
    expect(showInvisible("exit 1\u{E0049}\u{E0067}‮ ok​")).toBe("exit 1\\u{E0049}\\u{E0067}\\u{202E} ok\\u{200B}");
    expect(showInvisible("relation \"users\" does not exist\n  at main.go:12 ✓")).toBe("relation \"users\" does not exist\n  at main.go:12 ✓");
  });
});
