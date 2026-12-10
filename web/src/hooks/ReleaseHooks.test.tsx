import { describe, expect, it } from "vitest";

import { getReleaseTicketsKey, getTicketReleaseKey, releaseFollower } from "@/hooks/ReleaseHooks";
import { followFrame, isStale, seeded } from "@/test/followFrame";

const page = (...ids: string[]) => ({ items: ids.map((id) => ({ id })), total: ids.length });

describe("releaseFollower", () => {
  it("refetches only the release pages that list the ticket a frame names", async () => {
    const holding = [getReleaseTicketsKey, "r-1"];
    const other = [getReleaseTicketsKey, "r-2"];
    const client = seeded([
      [holding, page("t-1", "t-2")],
      [other, page("t-3")],
    ]);
    await followFrame(releaseFollower, "ticket.status_changed", { ticket: { id: "t-2" } }, client);
    expect(isStale(client, holding)).toBe(true);
    expect(isStale(client, other)).toBe(false);
  });

  it("refetches the release a ticket joined, and that ticket's release row", async () => {
    const joined = [getReleaseTicketsKey, "r-1"];
    const row = [getTicketReleaseKey, "t-9"];
    const client = seeded([
      [joined, page("t-1")],
      [row, null],
    ]);
    await followFrame(releaseFollower, "release.updated", { release: { id: "r-1", project_id: "p-1" }, ticket_id: "t-9" }, client);
    expect(isStale(client, joined)).toBe(true);
    expect(isStale(client, row)).toBe(true);
  });
});
