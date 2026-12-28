import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { DocPresenceBar } from "@/components/doc/DocPresenceBar";

describe("DocPresenceBar", () => {
  it.each([
    [{ connected: false, synced: false }, "offline"],
    [{ connected: false, synced: true }, "offline"],
    [{ connected: true, synced: false }, "loading text"],
    [{ connected: true, synced: true }, "live"],
  ])("with %o says %s", (state, words) => {
    render(<DocPresenceBar session={{ participants: [], ...state }} updatedAt="2026-12-28T05:00:00Z" />);
    expect(screen.getByText(words)).toBeInTheDocument();
  });
});
