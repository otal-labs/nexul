import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { TicketPropertiesPanel } from "@/components/ticket/TicketPropertiesPanel";
import type { Ticket } from "@/models/Ticket";
import { useEmptyPropertiesStore } from "@/stores/emptyPropertiesStore";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { makeTicket } from "@/test/makeTicket";
import { renderWithClient } from "@/test/renderWithClient";
import { withOwner } from "@/test/viewer";

vi.mock("@/api/client", () => ({ api: { get: vi.fn(), patch: vi.fn() }, errorMessage: vi.fn() }));

const bare = makeTicket({ id: "t-1", project_id: "p-1", developer: "alice", tester: "", due_on: "", labels: [], category_id: "" });
const panel = (ticket: Ticket) => <TicketPropertiesPanel ticket={ticket} onTransition={vi.fn()} onSetType={vi.fn()} onAddLabel={vi.fn()} onRemoveLabel={vi.fn()} />;
const fold = () => screen.findByRole("button", { name: /empty propert/ });

beforeEach(() => {
  localStorage.clear();
  useEmptyPropertiesStore.setState({ open: {} });
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  vi.mocked(api.get).mockReset().mockImplementation(withOwner((url: string) => Promise.resolve({ data: url.endsWith("/release") ? null : [] })));
});

describe("a ticket's properties without a value", () => {
  it("wait behind one row, right after which the keyboard finds them, and stay open on the next ticket", async () => {
    const user = userEvent.setup();
    const { unmount } = renderWithClient(panel(bare));
    const row = await fold();
    expect(row).toHaveTextContent("6 empty properties");
    expect(row).toHaveAttribute("aria-expanded", "false");
    expect(screen.getByRole("button", { name: "Developer: alice" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Tester: no one" })).not.toBeInTheDocument();

    row.focus();
    await user.keyboard("{Enter}{Tab}");
    expect(screen.getByRole("button", { name: "Tester: no one" })).toHaveFocus();
    unmount();

    renderWithClient(panel({ ...bare, id: "t-2" }));
    expect(await screen.findByRole("button", { name: "Tester: no one" })).toBeInTheDocument();
  });

  it("keeps one in sight that was emptied while the ticket is open", async () => {
    const { rerender } = renderWithClient(panel(bare));
    await fold();
    rerender(panel({ ...bare, developer: "" }));
    expect(screen.getByRole("button", { name: "Developer: no one" })).toBeInTheDocument();
    expect(await fold()).toHaveTextContent("6 empty properties");
  });

  it("shows one that gets a value while it is folded, and keeps it once emptied again", async () => {
    const { rerender } = renderWithClient(panel(bare));
    await fold();
    rerender(panel({ ...bare, tester: "bob" }));
    expect(await screen.findByRole("button", { name: "Tester: bob" })).toBeInTheDocument();
    expect(await fold()).toHaveTextContent("5 empty properties");
    rerender(panel(bare));
    expect(screen.getByRole("button", { name: "Tester: no one" })).toBeInTheDocument();
  });

  it("does not move one filled in where it stands, so its focus stays", async () => {
    const user = userEvent.setup();
    const { rerender } = renderWithClient(panel(bare));
    await user.click(await fold());
    const tester = screen.getByRole("button", { name: "Tester: no one" });
    tester.focus();
    rerender(panel({ ...bare, tester: "bob" }));
    expect(tester).toHaveFocus();
    expect(tester).toHaveAccessibleName("Tester: bob");
  });
});
