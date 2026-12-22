import { QueryClient, QueryClientProvider, notifyManager } from "@tanstack/react-query";
import { act, render, screen, within } from "@testing-library/react-native";

import type { OwnershipView } from "@nexul/client-core/stackOwnership";

import { api } from "@/api/client";
import { StackOwnership } from "@/components/deploys/StackOwnership";
import { dispatch } from "@/hooks/useLiveEvents";

jest.mock("@/api/client", () => ({ api: { get: jest.fn() } }));

notifyManager.setScheduler((callback) => callback());

const ownershipPath = "/api/stacks/s-1/ownership";
let view: OwnershipView;
let failure: Error | undefined;

const renderSection = async () => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  await render(
    <QueryClientProvider client={client}>
      <StackOwnership stackId="s-1" />
    </QueryClientProvider>,
  );
  return client;
};

const reads = () => jest.mocked(api.get).mock.calls.filter(([url]) => url === ownershipPath).length;

beforeEach(() => {
  failure = undefined;
  view = {
    stack_id: "s-1",
    owner: "alice",
    codeowners: true,
    rules: [
      { service: "api", owner: "bob" },
      { path: "web/", owner: "" },
    ],
    codeowners_file: { repository: "acme/shop", branch: "main", found: true, lines: [{ line: 1, pattern: "*", owners: ["@acme/ops", "@carol"] }], mapped: { "@carol": "carol" }, unmapped: ["@acme/ops"] },
  };
  jest.mocked(api.get).mockReset().mockImplementation(async (url: string) => {
    if (url === ownershipPath) {
      if (failure) throw failure;
      return view;
    }
    throw new Error(`unexpected GET ${url}`);
  });
});

describe("StackOwnership", () => {
  test("a failed read shows its error, not an empty ownership", async () => {
    failure = new Error("ownership route down");
    await renderSection();

    expect(await screen.findByText("ownership route down")).toBeTruthy();
    expect(screen.queryByText("Nobody")).toBeNull();
    expect(screen.queryByText("No owner rules.")).toBeNull();
  });

  test("a role reads by its name and who has this week, and a team rule as its team", async () => {
    view = { ...view, owner: "", owner_role: "r-1", roles: [{ id: "r-1", name: "Web team", on_now: "alice" }], rules: [{ team: "@acme/web", role: "r-1" }, { service: "api", role: "r-gone" }] };
    await renderSection();

    expect(await screen.findByText("Web team (alice this week)")).toBeTruthy();
    expect(screen.queryByText("Nobody")).toBeNull();
    const rules = within(screen.getByLabelText("Owner rules"));
    expect(rules.getByText("Team")).toBeTruthy();
    expect(rules.getByText("@acme/web")).toBeTruthy();
    expect(rules.getByText(/a role that no longer exists/)).toBeTruthy();
  });

  test("shows the owner, the rules in order and the unmapped CODEOWNERS owners; only a frame naming this stack rereads it", async () => {
    const client = await renderSection();

    expect(await screen.findByText("alice")).toBeTruthy();
    const rules = within(screen.getByLabelText("Owner rules"));
    const order = rules.getAllByText(/^(api|web\/)$/).map((node) => node.props.children);
    expect(order).toEqual(["api", "web/"]);
    expect(rules.getByText(/an account no longer active/)).toBeTruthy();
    expect(screen.getByText("On")).toBeTruthy();
    expect(within(screen.getByLabelText("Unmapped owners")).getByText("@acme/ops")).toBeTruthy();
    expect(screen.queryByText("@carol")).toBeNull();

    await act(async () => dispatch(client)({ topic: "stack.ownership_changed", type: "event", payload: { project_id: "p-1", stack_id: "s-2" } }));
    expect(reads()).toBe(1);

    view = { stack_id: "s-1", owner: "dave", codeowners: false, rules: view.rules };
    await act(async () => dispatch(client)({ topic: "stack.ownership_changed", type: "event", payload: { project_id: "p-1", stack_id: "s-1" } }));

    expect(await screen.findByText("dave")).toBeTruthy();
    expect(screen.getByText("Off")).toBeTruthy();
    expect(screen.queryByLabelText("Unmapped owners")).toBeNull();
    expect(reads()).toBe(2);
  });
});
