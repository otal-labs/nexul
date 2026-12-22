import { screen } from "@testing-library/react";
import { expect, it, vi } from "vitest";

import { api } from "@/api/client";
import { PlayRunStatsSection } from "@/components/agent/PlayRunStatsSection";
import type { Play } from "@/models/Play";
import { renderWithClient } from "@/test/renderWithClient";

vi.mock("@/api/client", () => ({ api: { get: vi.fn() }, errorMessage: vi.fn() }));

const figures = (runs: number) => ({ days: 7, runs, succeeded: 0, redone: 0, failed: 0, stopped: 0, median_seconds: null });
const show = (started: number, reached: number) => {
  vi.mocked(api.get).mockResolvedValue({ data: { week: figures(reached), month: { ...figures(reached), days: 30 } } });
  renderWithClient(<PlayRunStatsSection play={{ id: "p-1", workspace_id: "ws-1", runs_7d: started } as Play & { runs_7d: number }} />);
};

it("says why its count is lower than the row's, when it is", async () => {
  show(12, 5);
  expect(await screen.findByText("7 more runs started in the last 7 days and reached no computer")).toBeInTheDocument();
});

it("says nothing when both counts are the same", async () => {
  show(5, 5);
  expect(await screen.findAllByText("5")).toHaveLength(2);
  expect(screen.queryByText(/reached no computer/)).not.toBeInTheDocument();
});
