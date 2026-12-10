import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { TrailSteerForm } from "@/components/play/TrailSteerForm";
import type { Trail } from "@/models/Trail";
import { usePlayRunStore } from "@/stores/playRunStore";

vi.mock("@/api/client", () => ({ api: { get: vi.fn(), post: vi.fn(), patch: vi.fn() }, errorMessage: vi.fn(() => "Refused") }));
vi.mock("@/hooks/AuthHooks", () => ({ useFetchMe: () => ({ data: { user: { id: "u-bob" } } }) }));
vi.mock("@/hooks/useCanActOnTrail", () => ({ useCanActOnTrail: () => false }));
vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

const running: Trail = {
  id: "tr-1",
  workspace_id: "ws-1",
  play_id: "play-1",
  play_label: "Fix with AI",
  target_type: "ticket",
  target_id: "t-1",
  project_id: "p-1",
  conversation_id: "c-1",
  starter_id: "u-alice",
  via: "web",
  selected_memory_ids: [],
  custom_instructions: "",
  computer_id: "c-1",
  provider: "",
  model: "",
  harness_session_id: "th-1",
  state: "running",
  started_at: "2026-10-10T10:00:00Z",
  ended_at: null,
  last_error: "",
  failure_reason: "",
  reply_message_id: "",
  activity: [],
  teammates_steer: false,
};

beforeEach(() => {
  vi.mocked(api.post).mockReset();
  usePlayRunStore.setState({ frames: {}, steps: {}, activeByTarget: {} });
});

describe("TrailSteerForm", () => {
  it("gives a teammate the composer once the starter lets teammates steer, from the live frame, and never the switch", async () => {
    vi.mocked(api.post).mockResolvedValue({ data: { ...running, teammates_steer: true } });
    const user = userEvent.setup();
    render(
      <QueryClientProvider client={new QueryClient()}>
        <TrailSteerForm trail={running} />
      </QueryClientProvider>,
    );
    expect(screen.queryByLabelText("Steer this run")).not.toBeInTheDocument();

    act(() =>
      usePlayRunStore.getState().applyFrame({
        trail_id: "tr-1", play_id: "play-1", target_type: "ticket", target_id: "t-1", state: "running", activity: null, ended_at: null, last_error: "", teammates_steer: true,
      }),
    );
    await user.type(screen.getByLabelText("Steer this run"), "The flag is called BETA_X.");
    await user.click(screen.getByRole("button", { name: "Send" }));

    expect(api.post).toHaveBeenCalledWith("/api/plays/runs/tr-1/steer", { message: "The flag is called BETA_X." });
    expect(screen.queryByRole("switch")).not.toBeInTheDocument();
  });
});
