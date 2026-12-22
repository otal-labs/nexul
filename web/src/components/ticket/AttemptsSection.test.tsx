import { act, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { ContextAwareConfirmation } from "react-confirm";
import { MemoryRouter } from "react-router";
import { toast } from "sonner";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { AttemptsSection } from "@/components/ticket/AttemptsSection";
import type { Attempts } from "@/models/Attempts";
import { renderWithClient } from "@/test/renderWithClient";

vi.mock("@/api/client", () => ({
  api: { get: vi.fn(), post: vi.fn(), put: vi.fn(), delete: vi.fn() },
  errorMessage: vi.fn(() => "failed"),
}));
vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn(), warning: vi.fn() } }));

const press: Attempts = {
  id: "at-1",
  ticket_id: "t-1",
  play_label: "Fix with AI",
  person_id: "u-1",
  wanted: 3,
  created_at: "2026-12-22T09:00:00Z",
  kept_trail_id: "",
  open: true,
  attempts: [
    { number: 1, branch: "ref-1-attempt-abc-1", state: "done", trail_id: "tr-1", started_at: "2026-12-22T09:00:00Z", ended_at: "2026-12-22T09:12:00Z", pull_request: { owner: "acme", repo: "shop", number: 7 } },
    { number: 2, branch: "ref-1-attempt-abc-2", state: "running", trail_id: "tr-2", started_at: "2026-12-22T09:12:00Z" },
    { number: 3, branch: "ref-1-attempt-abc-3", state: "" },
  ],
};

let presses: Attempts[];
let me: string;

const renderSection = () =>
  renderWithClient(
    <MemoryRouter>
      <AttemptsSection ticketId="t-1" workspaceId="ws-1" />
      <ContextAwareConfirmation.ConfirmationRoot />
    </MemoryRouter>,
  );

const row = async (n: number) => (await screen.findByText(`Attempt ${n}`)).closest("li")!;

describe("AttemptsSection", () => {
  beforeEach(() => {
    presses = [press];
    me = "u-1";
    vi.mocked(api.put).mockReset();
    vi.mocked(api.delete).mockReset();
    vi.mocked(api.get).mockImplementation(async (url: string) => {
      if (url === "/api/plays/attempts") return { data: presses };
      if (url === "/api/auth/me") return { data: { user: { id: me } } };
      return { data: [] };
    });
  });

  it("shows each attempt's state, time and pull request, and keeps an ended one once confirmed", async () => {
    const user = userEvent.setup();
    const kept = { ...press, open: false, kept_trail_id: "tr-1", notice: "attempt 2 is still going; stop it from its run" };
    vi.mocked(api.put).mockImplementation(async () => {
      presses = [kept];
      return { data: kept };
    });
    renderSection();

    expect(await row(1)).toHaveTextContent(/Done.*12 min.*#7/);
    expect(await row(3)).toHaveTextContent("Next");
    expect(within(await row(2)).queryByRole("button", { name: "Keep" }), "it still runs").not.toBeInTheDocument();
    await user.click(await within(await row(1)).findByRole("button", { name: "Keep" }));
    expect(api.put).not.toHaveBeenCalled();
    await user.click(within(await screen.findByRole("dialog")).getByRole("button", { name: "Keep" }));

    await waitFor(() => expect(api.put).toHaveBeenCalledWith("/api/plays/attempts/at-1/kept", { trail_id: "tr-1" }));
    expect(await screen.findByText("Kept")).toBeInTheDocument();
    expect(await row(3)).toHaveTextContent("Not started");
    expect(toast.warning).toHaveBeenCalledWith("attempt 2 is still going; stop it from its run");
    vi.mocked(api.delete).mockResolvedValue({ data: press });
    await act(() => user.click(screen.getByRole("button", { name: "Take back" })));
    expect(api.delete).toHaveBeenCalledWith("/api/plays/attempts/at-1/kept");
  });

  it("lets nobody but the person who pressed keep one", async () => {
    me = "u-2";
    renderSection();

    expect(await row(1)).toHaveTextContent("Done");
    await waitFor(() => expect(api.get).toHaveBeenCalledWith("/api/auth/me"));
    expect(screen.queryByRole("button", { name: "Keep" })).not.toBeInTheDocument();
  });
});
