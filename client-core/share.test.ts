// @vitest-environment node
import { describe, expect, it } from "vitest";

import { formatShare } from "@nexul/client-core/share";

describe("formatShare", () => {
  it.each([
    [0, "0%"],
    [0.0004, "<0.1%"],
    [0.004, "0.4%"],
    [0.072, "7.2%"],
    [0.126, "13%"],
    [1, "100%"],
  ])("%s reads %s", (share, text) => {
    expect(formatShare(share)).toBe(text);
  });
});
