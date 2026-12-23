import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { ContextAwareConfirmation } from "react-confirm";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { FailedEventsSection } from "@/components/settings/FailedEventsSection";
import { renderWithClient } from "@/test/renderWithClient";

const mocks = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), delete: vi.fn(), owner: true }));

vi.mock("@/api/client", () => ({ api: { get: mocks.get, post: mocks.post, delete: mocks.delete }, errorMessage: (e: Error) => e.message }));
vi.mock("@/hooks/AccessHooks", async (original) => ({ ...(await original<object>()), useIsInstanceOwner: () => mocks.owner }));
vi.mock("@/hooks/useActionState", async () => (await import("@/test/liveActions")).liveActions);
vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

const failed = (id: string, topic: string) => ({ id, topic, payload: {}, error: `boom ${id}`, attempts: 3, created_at: "2026-12-01T10:00:00Z" });

const renderSection = () =>
  renderWithClient(
    <>
      <ContextAwareConfirmation.ConfirmationRoot />
      <FailedEventsSection />
    </>,
  );

describe("FailedEventsSection", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mocks.owner = true;
    mocks.get.mockResolvedValue({ data: { items: [failed("ev-2:auto-1", "ticket.created"), failed("ev-1", "doc.updated")], total: 42 } });
    mocks.delete.mockResolvedValue({ data: { deleted: 1 } });
    mocks.post.mockResolvedValue({ data: {} });
  });

  it("deletes the picked ones, or all from the newest listed down, each only once it is confirmed", async () => {
    const user = userEvent.setup();
    renderSection();
    await user.click(await screen.findByRole("checkbox", { name: "Pick ticket.created" }));
    await user.click(screen.getByRole("button", { name: "Delete 1 picked" }));
    expect(await screen.findByText("Delete 1 failed event?")).toBeInTheDocument();
    expect(mocks.delete).not.toHaveBeenCalled();
    await user.click(screen.getByRole("button", { name: "Delete" }));
    await waitFor(() => expect(mocks.delete).toHaveBeenLastCalledWith("/api/instance/failed-events?id=ev-2%3Aauto-1"));

    await user.click(await screen.findByRole("button", { name: "Delete all 42" }));
    await user.click(await screen.findByRole("button", { name: "Delete" }));
    await waitFor(() => expect(mocks.delete).toHaveBeenLastCalledWith("/api/instance/failed-events?through=ev-2%3Aauto-1"));
  });

  it("offers someone who is no Owner a replay and nothing to delete", async () => {
    mocks.owner = false;
    const user = userEvent.setup();
    renderSection();
    await user.click((await screen.findAllByRole("button", { name: "Replay" }))[1] as HTMLElement);
    expect(mocks.post).toHaveBeenCalledWith("/api/instance/failed-events/ev-1/replay");
    expect(screen.queryByRole("checkbox")).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Delete/ })).not.toBeInTheDocument();
  });
});
