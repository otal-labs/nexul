import { screen } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { TicketSubTicketsSection } from "@/components/ticket/TicketSubTicketsSection";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { makeTicket } from "@/test/makeTicket";
import { renderWithClient } from "@/test/renderWithClient";
import { withOwner } from "@/test/viewer";

vi.mock("@/api/client", () => ({ api: { get: vi.fn(), delete: vi.fn() }, errorMessage: vi.fn() }));

const piece = (number: number, extra = {}) => ({ id: `t-${number}`, project_id: "p-1", prefix: "BE", number, title: `Piece ${number}`, status: "open", done: false, ...extra });

const show = (children: unknown[]) => {
  vi.mocked(api.get).mockImplementation(
    withOwner((url: string) => {
      if (url === "/api/tickets/t-1/ticket-links") return Promise.resolve({ data: { found_in: null, bugs_found: [], blocked_by: [], blocks: [], blocked: false, parent: null, children } });
      if (url === "/api/plays/goals/t-1") return Promise.resolve({ data: { approval: null, opted_in: false, pieces: [] } });
      return Promise.resolve({ data: [] });
    }),
  );
  return renderWithClient(
    <MemoryRouter>
      <TicketSubTicketsSection ticket={makeTicket({ id: "t-1", project_id: "p-1" })} />
    </MemoryRouter>,
  );
};

beforeEach(() => useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" }));

describe("TicketSubTicketsSection", () => {
  it("draws nothing on a ticket that was never split", async () => {
    const { container } = show([]);
    await vi.waitFor(() => expect(api.get).toHaveBeenCalledWith("/api/tickets/t-1/ticket-links"));
    expect(container).toBeEmptyDOMElement();
  });

  it("lists the pieces, and locks the × beside one merged into another ticket until its un-merge", async () => {
    show([piece(3, { done: true, merged: true }), piece(4)]);
    expect(await screen.findByRole("heading", { name: "Sub-tickets · 1 of 2 done" })).toBeInTheDocument();
    expect(await screen.findByRole("button", { name: "Remove link to BE-3" })).toHaveAccessibleDescription("BE-3 is merged into another ticket. Un-merge it first.");
    expect(screen.getByRole("button", { name: "Remove link to BE-4" })).not.toHaveAttribute("aria-disabled");
  });
});
