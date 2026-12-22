import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, expect, it, vi } from "vitest";

import { GoalPieceRun } from "@/components/ticket/GoalPieceRun";
import { useFetchGoalRuns } from "@/hooks/GoalRunHooks";
import type { GoalRuns } from "@/models/GoalRuns";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { asOwner, settle } from "@/test/viewer";

const mocks = vi.hoisted(() => ({ get: vi.fn(), put: vi.fn(), del: vi.fn() }));
vi.mock("@/api/client", () => ({ api: { get: mocks.get, put: mocks.put, delete: mocks.del }, errorMessage: () => "boom" }));

const goal = (agreed_by: string): GoalRuns => ({
  approval: { goal_id: "g-1", play_id: "p-1", max_parallel: 1, approved_by: "u-9", approved_at: "2026-08-02T12:00:00Z" },
  opted_in: false,
  pieces: [{ ticket_id: "t-1", state: "", agreed_by, developer: "", blocked: true, ticket_done: false }],
});

let runnable: { id: string }[];

const Piece = () => {
  const { data } = useFetchGoalRuns("g-1", true);
  return data ? <GoalPieceRun goalId="g-1" projectId="pr-1" goal={data} piece={data.pieces[0]} siblings={[]} /> : null;
};

beforeEach(() => {
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
  runnable = [{ id: "p-1" }];
  mocks.get.mockImplementation(
    asOwner((url) => {
      if (url === "/api/plays/goals/g-1") return goal("");
      return url.endsWith("/plays/applicable") ? runnable : { people: [] };
    }),
  );
  mocks.put.mockImplementation(() => Promise.resolve({ data: goal("u-viewer") }));
  mocks.del.mockImplementation(() => Promise.resolve({ data: goal("") }));
});

const show = () =>
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <Piece />
    </QueryClientProvider>,
  );

it("offers no run to somebody who may not run the approved play here", async () => {
  runnable = [{ id: "p-other" }];
  show();
  await vi.waitFor(() => expect(mocks.get).toHaveBeenCalledWith("/api/workspaces/ws-1/plays/applicable", expect.anything()));
  await settle();
  expect(screen.queryByRole("button")).not.toBeInTheDocument();
});

it("keeps the keyboard on the button as a yes to running a piece becomes the way to take it back", async () => {
  show();
  await userEvent.click(await screen.findByRole("button", { name: "Run on my computer" }));
  const takeBack = await screen.findByRole("button", { name: "Don't run it" });
  expect(mocks.put).toHaveBeenCalledWith("/api/plays/goals/g-1/pieces/t-1");
  expect(takeBack).toHaveFocus();
  await userEvent.keyboard("{Enter}");
  expect(await screen.findByRole("button", { name: "Run on my computer" })).toHaveFocus();
  expect(mocks.del).toHaveBeenCalledWith("/api/plays/goals/g-1/pieces/t-1");
});
