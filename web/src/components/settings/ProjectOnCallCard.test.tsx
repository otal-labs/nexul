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
  mocks.get.mockImplementation(async (url: string) => {
    if (url === "/api/projects/p-1/on-call") return { data: onCall };
    return { data: url === "/api/auth/me" ? { user: { login: "alice" } } : [{ id: "r-ops", name: "Ops" }] };
  });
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

it("offers each week only what the viewer can do about it", async () => {
  mocks.state["stacks:write"] = "hidden";
  const week = (from: string, to: string, rest: object) => ({ starts_at: `2027-${from}T00:00:00Z`, ends_at: `2027-${to}T00:00:00Z`, ...rest });
  show({
    role_id: "r-ops",
    role: "Ops",
    on_now: "bob",
    people: ["alice", "bob"],
    weeks: [week("01-11", "01-18", { login: "bob", for: "alice" }), week("01-18", "01-25", { login: "alice" }), week("01-25", "02-01", { login: "bob", asked: "alice" })],
  });
  expect(await screen.findByText("bob is on call for alice.")).toBeInTheDocument();
  expect(await screen.findByRole("button", { name: "Hand over 18 Jan to 25 Jan" })).toBeEnabled();
  expect(screen.getByRole("button", { name: "Take 25 Jan to 1 Feb" })).toBeEnabled();
  expect(screen.getByText("bob asks you to take it")).toBeInTheDocument();
  expect(screen.getAllByRole("listitem")[0]).toHaveTextContent("Taken over from you");
  expect(screen.queryByRole("button", { name: /11 Jan/ })).not.toBeInTheDocument();
});
