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

it("says why a step's run waits in the queue instead of showing it as running", async () => {
  const running = run({ steps: [{ kind: "play", name: "Plan", play_id: "pl-1" }], step: 0, state: "running", log: [] });
  const item = { id: "q-1", target_type: "ticket", target_id: "t-1", play_id: "pl-1", person_id: "u-alice", priority: "normal", status: "queued", queued_at: "2026-12-22T10:00:00Z", waiting_on: [], reason: "no_computer_ready" };
  mocks.get.mockResolvedValue({ data: { items: [item], breakers: [] } });
  const { unmount } = renderWithClient(<PipelineProgress run={running} projectId="p-1" />);
  expect(await screen.findByRole("img", { name: "Queued" })).toBeInTheDocument();
  expect(screen.getByText("Queued: none of their computers can take it")).toBeInTheDocument();
  expect(screen.queryByRole("img", { name: "Running" })).not.toBeInTheDocument();
  unmount();
  mocks.get.mockResolvedValue({ data: { items: [{ ...item, status: "started" }], breakers: [] } });
  renderWithClient(<PipelineProgress run={running} projectId="p-1" />);
  expect(await screen.findByRole("img", { name: "Running" })).toBeInTheDocument();
});
