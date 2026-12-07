// @vitest-environment node
import { describe, expect, it } from "vitest";

import css from "@/index.css?raw";

// The bodies of the rules that make an overlay show and go at once from a key or with data-instant.
const instantRules = () => [...css.matchAll(/:root\[data-input="key"\][^{]*\{([^}]*)\}/g)].map((match) => match[1]!);

describe("index.css keyboard-instant overlays", () => {
  it("cut the exit hold short instead of removing it", () => {
    // A hold removed mid-exit cancels under a name Radix no longer matches, so the overlay and its aria-hidden never leave.
    const rules = instantRules();
    expect(rules).toHaveLength(2);
    for (const body of rules) {
      expect(body).toMatch(/animation-duration: 0s/);
      expect(body).not.toMatch(/animation:\s*none/);
    }
  });
});
