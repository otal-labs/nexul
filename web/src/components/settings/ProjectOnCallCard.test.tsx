import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import { beforeEach, expect, it, vi } from "vitest";

import { ProjectOnCallCard } from "@/components/settings/ProjectOnCallCard";
import { useWorkspaceStore } from "@/stores/workspaceStore";

const mocks = vi.hoisted(() => ({ get: vi.fn(), state: {} as Record<string, string> }));

vi.mock("@/api/client", () => ({ api: { get: mocks.get }, errorMessage: () => "boom" }));
vi.mock("@/hooks/useActionState", () => ({ useActionState: ({ permission }: { permission: string }) => ({ state: mocks.state[permission] }) }));

beforeEach(() => {
  vi.clearAllMocks();
  mocks.state = { "stacks:read": "live", "stacks:write": "live" };
  useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
});

const show = (onCall: unknown) => {
  mocks.get.mockImplementation(async (url: string) => ({ data: url === "/api/projects/p-1/on-call" ? onCall : [{ id: "r-ops", name: "Ops" }] }));
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <ProjectOnCallCard projectId="p-1" />
    </QueryClientProvider>,
  );
};

it.each([
  [{ role_id: "", role: "", on_now: "" }, "Off. Nobody is paged."],
  [{ role_id: "r-gone", role: "", on_now: "" }, /no longer exists, so nobody is paged/],
  [{ role_id: "r-ops", role: "Ops", on_now: "" }, /Nobody with the role Ops can open this project's stacks/],
  [{ role_id: "r-ops", role: "Ops", on_now: "alice" }, "alice is on call."],
])("says whether a crash would page anyone: %j", async (onCall, text) => {
  show(onCall);
  expect(await screen.findByText(text)).toBeInTheDocument();
});

it("says it couldn't load instead of showing that nobody is on call", async () => {
  mocks.get.mockRejectedValue(new Error("down"));
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <ProjectOnCallCard projectId="p-1" />
    </QueryClientProvider>,
  );
  expect(await screen.findByText("Couldn't load who is on call.")).toBeInTheDocument();
  expect(screen.queryByText("Nobody")).not.toBeInTheDocument();
});

it("shows who is on call, but no way to change it, to someone who only reads the stacks", async () => {
  mocks.state["stacks:write"] = "hidden";
  show({ role_id: "r-ops", role: "Ops", on_now: "alice" });
  await screen.findByText("alice is on call.");
  expect(screen.getByRole("combobox")).toBeDisabled();
});
