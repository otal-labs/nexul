import { describe, expect, it } from "vitest";

import { ticketEvidenceFollower } from "@/hooks/TicketEvidenceHooks";
import { followFrame, isStale, seeded } from "@/test/followFrame";

describe("ticketEvidenceFollower", () => {
  // A board open on another project, or another ticket's rail, must not refetch on every check run.
  it("refetches only the named ticket's evidence and its project's proven set", async () => {
    const client = seeded([
      [["getTicketEvidence", "t-1"], {}],
      [["getTicketEvidence", "t-2"], {}],
      [["getProvenTickets", "p-1"], {}],
      [["getProvenTickets", "p-2"], {}],
    ]);
    await followFrame(ticketEvidenceFollower, "ticket.evidence_changed", { ticket_id: "t-1", project_id: "p-1", cause: "checks" }, client);
    expect(isStale(client, ["getTicketEvidence", "t-1"])).toBe(true);
    expect(isStale(client, ["getProvenTickets", "p-1"])).toBe(true);
    expect(isStale(client, ["getTicketEvidence", "t-2"])).toBe(false);
    expect(isStale(client, ["getProvenTickets", "p-2"])).toBe(false);
  });

  it("leaves the proven set alone for a CI report, which never proves", async () => {
    const client = seeded([
      [["getTicketEvidence", "t-1"], {}],
      [["getProvenTickets", "p-1"], {}],
    ]);
    await followFrame(ticketEvidenceFollower, "ticket.evidence_changed", { ticket_id: "t-1", project_id: "p-1", cause: "report" }, client);
    expect(isStale(client, ["getTicketEvidence", "t-1"])).toBe(true);
    expect(isStale(client, ["getProvenTickets", "p-1"])).toBe(false);
  });
});
