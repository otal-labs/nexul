import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { TicketVisualTab } from "@/components/visual/TicketVisualTab";
import type { VisualBaseline, VisualShot } from "@/models/VisualCheck";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { makeTicket } from "@/test/makeTicket";
import { renderWithClient } from "@/test/renderWithClient";
import { withOwner } from "@/test/viewer";

vi.mock("@/api/client", () => ({ api: { get: vi.fn(), post: vi.fn(), delete: vi.fn() }, errorMessage: vi.fn() }));
const confirm = vi.hoisted(() => vi.fn());
vi.mock("@/hooks/useConfirmationDialog", () => ({ useConfirmationDialog: () => ({ open: confirm }) }));
vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

const picture = (id: string) => ({ id, src: `/api/visual/pictures/${id}`, width: 768, height: 400 });
const baseline = (id: string, width: number, extra: Partial<VisualBaseline> = {}): VisualBaseline => ({ id, path: "/settings", width, picture: picture("p-old"), ticket_id: "t-0", ticket_key: "ACME-2", ticket_merged: true, approved_by: "alice", approved_at: "2026-12-22T10:00:00Z", ...extra });
const shot = (width: number, extra: Partial<VisualShot>): VisualShot => ({
  path: "/settings", width, state: "new", picture: picture("p-new"), author: "alice", by_agent: true, created_at: "2026-12-22T10:00:00Z", ...extra,
});

const renderTab = (shots: VisualShot[], baselines: VisualBaseline[] = []) =>
  renderWithClient(
    <MemoryRouter><TicketVisualTab ticket={makeTicket({ id: "t-1", project_id: "p-1" })} check={{ pages: ["/settings"], widths: [768, 1024, 1440], shots, baselines }} />
    </MemoryRouter>,
  );

beforeEach(() => {
  confirm.mockReset();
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

  it("approves the picture and the baseline on screen, whose ticket and person it names", async () => {
    renderTab([shot(768, { state: "changed", changed_pixels: 1204 })], [baseline("b-1", 768)]);
    expect(await screen.findByText(/1,204 pixels changed/)).toBeInTheDocument();
    expect(screen.getByText(/counts for the whole project at once, before this ticket merges/)).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "ACME-2" }).closest("figcaption")).toHaveTextContent("Before, approved by alice on ACME-2");
    await userEvent.click(await screen.findByRole("button", { name: "Approve /settings at 768 px" }));
    expect(confirm).not.toHaveBeenCalled();
    expect(api.post).toHaveBeenCalledWith("/api/tickets/t-1/visual/approve", { path: "/settings", width: 768, picture_id: "p-new", baseline_id: "b-1" });
  });

  it("asks before replacing the approval of another ticket that hasn't merged", async () => {
    confirm.mockResolvedValueOnce(false).mockResolvedValueOnce(true);
    renderTab([shot(768, { state: "changed" })], [baseline("b-1", 768, { ticket_merged: false })]);
    const approve = await screen.findByRole("button", { name: "Approve /settings at 768 px" });
    await userEvent.click(approve);
    expect(confirm).toHaveBeenCalledWith(expect.objectContaining({ message: expect.stringContaining("ACME-2, which hasn't merged") }));
    expect(api.post).not.toHaveBeenCalled();
    await userEvent.click(approve);
    expect(api.post).toHaveBeenCalledOnce();
  });

  it("offers the undo wherever there is a baseline, naming another ticket's", async () => {
    renderTab([shot(768, { state: "changed" })], [baseline("b-1", 768, { ticket_id: "t-1", ticket_key: "ACME-1" }), baseline("b-2", 1024)]);
    expect(await screen.findByRole("button", { name: "Undo approval of /settings at 768 px" })).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Undo ACME-2's approval of /settings at 1024 px" }));
    expect(api.delete).toHaveBeenCalledWith("/api/visual/baselines/b-2");
  });
});
