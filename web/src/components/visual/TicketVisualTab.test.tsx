import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { TicketVisualTab } from "@/components/visual/TicketVisualTab";
import type { VisualShot } from "@/models/VisualCheck";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { makeTicket } from "@/test/makeTicket";
import { renderWithClient } from "@/test/renderWithClient";
import { withOwner } from "@/test/viewer";

vi.mock("@/api/client", () => ({ api: { get: vi.fn(), post: vi.fn(), delete: vi.fn() }, errorMessage: vi.fn() }));
vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

const picture = (id: string) => ({ id, src: `/api/visual/pictures/${id}`, width: 768, height: 400 });
const baseline = (id: string, ticket: string) => ({ id, picture: picture("p-old"), ticket_id: ticket, approved_by: "alice", approved_at: "2026-12-22T10:00:00Z" });
const shot = (width: number, extra: Partial<VisualShot>): VisualShot => ({
  path: "/settings", width, state: "new", picture: picture("p-new"), author: "alice", by_agent: true, created_at: "2026-12-22T10:00:00Z", ...extra,
});

const renderTab = (shots: VisualShot[]) =>
  renderWithClient(<TicketVisualTab ticket={makeTicket({ id: "t-1", project_id: "p-1" })} check={{ pages: ["/settings"], widths: [768, 1024, 1440], shots }} />);

beforeEach(() => {
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  URL.createObjectURL = vi.fn(() => "blob:picture");
  vi.mocked(api.get).mockReset().mockImplementation(withOwner(() => Promise.resolve({ data: new Blob() })));
  vi.mocked(api.post).mockReset().mockResolvedValue({ data: {} });
  vi.mocked(api.delete).mockReset().mockResolvedValue({ data: {} });
});

describe("TicketVisualTab", () => {
  it("shows a page nobody pictured as missing, with nothing to approve", async () => {
    renderTab([]);
    expect(await screen.findAllByText(/No picture yet/)).toHaveLength(3);
    expect(screen.queryByRole("button", { name: /Approve/ })).not.toBeInTheDocument();
  });

  it("approves the picture and the baseline on screen", async () => {
    renderTab([shot(768, { state: "changed", changed_pixels: 1204, baseline: baseline("b-1", "t-0") })]);
    expect(await screen.findByText(/1,204 pixels changed/)).toBeInTheDocument();
    await userEvent.click(await screen.findByRole("button", { name: "Approve /settings at 768 px" }));
    expect(api.post).toHaveBeenCalledWith("/api/tickets/t-1/visual/approve", { path: "/settings", width: 768, picture_id: "p-new", baseline_id: "b-1" });
  });

  it("undoes only an approval made on this ticket", async () => {
    renderTab([shot(768, { state: "same", baseline: baseline("b-1", "t-1") }), shot(1024, { state: "same", baseline: baseline("b-2", "t-0") })]);
    const undo = await screen.findAllByRole("button", { name: /Undo approval/ });
    expect(undo).toHaveLength(1);
    await userEvent.click(within(undo[0] as HTMLElement).getByText("Undo approval"));
    expect(api.delete).toHaveBeenCalledWith("/api/visual/baselines/b-1");
  });
});
