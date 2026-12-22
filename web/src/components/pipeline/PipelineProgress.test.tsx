import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, expect, it, vi } from "vitest";

import type { PipelineRun } from "@nexul/client-core/pipelines";

import { PipelineProgress } from "@/components/pipeline/PipelineProgress";
import { renderWithClient } from "@/test/renderWithClient";

const mocks = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), me: "u-alice" }));

vi.mock("@/api/client", () => ({ api: { get: mocks.get, post: mocks.post }, errorMessage: () => "boom" }));
vi.mock("@/hooks/AuthHooks", () => ({ useFetchMe: () => ({ data: { user: { id: mocks.me } } }) }));
vi.mock("@/hooks/usePersonNamer", () => ({ usePersonNamer: () => (id: string) => id.replace("u-", "") }));
vi.mock("@/hooks/useActionState", () => ({ useActionState: ({ answer }: { answer?: { allowed: boolean } }) => ({ state: answer?.allowed ? "live" : "hidden" }) }));

const run = (over: Partial<PipelineRun>): PipelineRun => ({
  id: "run-1",
  pipeline_id: "p-1",
  name: "Ship it",
  ticket_id: "t-1",
  person_id: "u-alice",
  steps: [{ kind: "play", name: "Plan" }, { kind: "gate", name: "Look", role: "Lead", role_id: "r-lead" }, { kind: "play", name: "Build" }],
  step: 1,
  state: "waiting",
  log: [{ step: 0, outcome: "done", by: "u-alice", at: "" }],
  rev: 7,
  started_at: "2026-12-22T10:00:00Z",
  can_decide: false,
  ...over,
});

beforeEach(() => {
  vi.clearAllMocks();
  mocks.me = "u-alice";
  mocks.post.mockResolvedValue({ data: { run: null } });
});

it("tells someone who can't decide who does, and offers them no decision", () => {
  renderWithClient(<PipelineProgress run={run({})} projectId="p-1" />);
  expect(screen.getByText("Lead decides")).toBeInTheDocument();
  expect(screen.queryByRole("button", { name: "Approve" })).not.toBeInTheDocument();
  expect(screen.getByRole("button", { name: "Cancel pipeline" })).toBeInTheDocument();
});

it("sends the work back with a note, for the revision the person read", async () => {
  renderWithClient(<PipelineProgress run={run({ can_decide: true })} projectId="p-1" />);
  await userEvent.click(screen.getByRole("button", { name: "Send back" }));
  const send = screen.getAllByRole("button", { name: "Send back" }).at(-1)!;
  expect(send).toBeDisabled();
  await userEvent.type(screen.getByLabelText("What has to change"), "Cover empty names.");
  await userEvent.click(send);
  expect(mocks.post).toHaveBeenCalledWith("/api/plays/pipeline-runs/run-1/decision", { approve: false, to: 0, note: "Cover empty names.", rev: 7 });
});

it("offers running a stopped step again only to the person whose computer it uses", () => {
  const stopped = run({ step: 0, state: "stopped", reason: "bob sent it back at Look" });
  mocks.me = "u-bob";
  const { unmount } = renderWithClient(<PipelineProgress run={stopped} projectId="p-1" />);
  expect(screen.getByText("bob sent it back at Look")).toBeInTheDocument();
  expect(screen.queryByRole("button")).not.toBeInTheDocument();
  unmount();
  mocks.me = "u-alice";
  renderWithClient(<PipelineProgress run={stopped} projectId="p-1" />);
  expect(screen.getByRole("button", { name: "Run it again on my computer" })).toBeInTheDocument();
});
