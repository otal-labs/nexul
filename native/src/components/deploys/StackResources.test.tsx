import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, userEvent, waitFor } from "@testing-library/react-native";

import type { StackStats } from "@nexul/client-core/stackStats";

import { api } from "@/api/client";
import { StackResources } from "@/components/deploys/StackResources";
import { dispatch } from "@/hooks/useLiveEvents";

jest.mock("@/api/client", () => ({ api: { get: jest.fn() } }));

const GB = 1e9;
const stats = (webMemory: number): StackStats => ({
  from: "2026-09-29T09:00:00Z",
  step_seconds: 60,
  services: [
    { service: "web", cpu_millicores: [100, 200], memory_used: [GB, webMemory], memory_limit: 4 * GB },
    { service: "worker", cpu_millicores: [50, 50], memory_used: [GB, GB], memory_limit: 4 * GB },
  ],
  deploys: [{ id: "d-1", status: "healthy", ref: "main", created_at: "2026-09-29T09:00:30Z" }],
  host_memory: 8 * GB,
});

let client: QueryClient;
const renderResources = () => {
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <StackResources stackId="s-1" />
    </QueryClientProvider>,
  );
};

const statsCalls = () => jest.mocked(api.get).mock.calls.filter(([url]) => url.startsWith("/api/stacks/s-1/stats"));

beforeEach(() => jest.mocked(api.get).mockReset());

test("a failed read shows the server's message instead of empty charts", async () => {
  jest.mocked(api.get).mockRejectedValue(new Error("stats store is down"));
  await renderResources();

  expect(await screen.findByText(/stats store is down/)).toBeTruthy();
  expect(screen.queryByText("CPU")).toBeNull();
});

test("a sample frame refetches only the stacks it names", async () => {
  jest.mocked(api.get).mockResolvedValue(stats(GB));
  await renderResources();
  expect(await screen.findByText("2 GB of 8 GB")).toBeTruthy();

  jest.mocked(api.get).mockResolvedValue(stats(3 * GB));
  dispatch(client)({ topic: "stack.stats_sampled", type: "event", payload: { machine: "acme-box", stack_ids: ["s-2"], minute: "2026-09-29T09:02:00Z" } });
  await new Promise((resolve) => setTimeout(resolve, 0));
  expect(statsCalls()).toHaveLength(1);

  dispatch(client)({ topic: "stack.stats_sampled", type: "event", payload: { machine: "acme-box", stack_ids: ["s-2", "s-1"], minute: "2026-09-29T09:02:00Z" } });
  expect(await screen.findByText("4 GB of 8 GB")).toBeTruthy();
  expect(statsCalls()).toHaveLength(2);
});

test("picking a service charts it alone, falls back to the whole stack when it leaves, and a wider range reads that range", async () => {
  jest.mocked(api.get).mockResolvedValue(stats(GB));
  await renderResources();

  await userEvent.press(await screen.findByRole("radio", { name: "worker" }));
  expect(await screen.findByText("1 GB of 4 GB")).toBeTruthy();

  const withoutWorker = stats(3 * GB);
  jest.mocked(api.get).mockResolvedValue({ ...withoutWorker, services: withoutWorker.services.filter((s) => s.service !== "worker") });
  dispatch(client)({ topic: "stack.stats_sampled", type: "event", payload: { machine: "acme-box", stack_ids: ["s-1"], minute: "2026-09-29T09:02:00Z" } });
  expect(await screen.findByText("3 GB of 4 GB")).toBeTruthy();

  jest.mocked(api.get).mockResolvedValue({ ...stats(GB), services: [], deploys: [] });
  await userEvent.press(screen.getByRole("radio", { name: "Last 7 days" }));
  expect(await screen.findByText(/samples from this stack's containers in the last 7 days/)).toBeTruthy();
  await waitFor(() => expect(statsCalls().at(-1)?.[0]).toBe("/api/stacks/s-1/stats?hours=168"));
});
