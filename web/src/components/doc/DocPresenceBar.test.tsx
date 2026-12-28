import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { DocPresenceBar } from "@/components/doc/DocPresenceBar";

describe("DocPresenceBar", () => {
  it.each([
    ["editing", { connected: false, synced: false }, "offline"],
    ["editing", { connected: false, synced: true }, "offline"],
    ["editing", { connected: true, synced: false }, "loading text"],
    ["editing", { connected: true, synced: true }, "live"],
    ["viewing", { connected: true, synced: false }, "live"],
    ["viewing", { connected: false, synced: false }, "offline"],
  ] as const)("to somebody %s with %o says %s", (activity, state, words) => {
    render(<DocPresenceBar session={{ participants: [], user: { name: "Alice", color: "#3b82f6", activity }, ...state }} updatedAt="2026-12-28T05:00:00Z" />);
    expect(screen.getByText(words)).toBeInTheDocument();
  });
});
