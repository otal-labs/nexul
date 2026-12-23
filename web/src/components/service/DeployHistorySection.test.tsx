import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { DeployStatus, DeployStrategy } from "@nexul/client-core/deployStates";

import { DeployFilterToggle } from "@/components/service/DeployFilterToggle";
import { DeployHistorySection } from "@/components/service/DeployHistorySection";
import type { Deploy } from "@/models/Stack";
import { pagedDeploys } from "@/test/deployPages";

const access = vi.hoisted(() => ({ areas: ["deploys"] as string[] }));
vi.mock("@/hooks/AccessHooks", () => ({ useAreaAccess: () => (area: string) => access.areas.includes(area) }));
vi.mock("@/hooks/usePersonNamer", () => ({ useActorNamer: () => (by?: string) => by }));
const runnable = vi.hoisted(() => ({ play: undefined as unknown }));
vi.mock("@/hooks/StackHooks", async (actual) => ({
  ...(await actual<object>()),
  useFetchStack: () => ({ data: { id: "stack-1", project_id: "proj-1" } }),
}));
const get = vi.hoisted(() => vi.fn());
vi.mock("@/api/client", () => ({ api: { get }, errorMessage: (e: Error) => e.message }));
vi.mock("@/hooks/PlayHooks", () => ({ useInvestigatePlay: () => runnable.play }));
vi.mock("@/hooks/PairingProjectHooks", () => ({ useRunBlockedReason: () => "" }));

const deploys: Deploy[] = [
  {
    id: "d-1",
    stack_id: "stack-1",
    service: "api",
    target: "10.0.0.1:22",
    image: "ghcr.io/oscar/api:v1",
    status: DeployStatus.Healthy,
    strategy: DeployStrategy.Compose,
    created_at: "2026-08-12T09:00:00Z",
    updated_at: "2026-08-12T09:00:00Z",
  },
  {
    id: "d-2",
    stack_id: "stack-1",
    service: "api",
    target: "10.0.0.1:22",
    image: "",
    status: DeployStatus.Failed,
    strategy: DeployStrategy.Compose,
    created_at: "2026-08-12T10:00:00Z",
    updated_at: "2026-08-12T10:00:00Z",
  },
];

const serve = (history: Deploy[]) => get.mockImplementation(pagedDeploys(async () => ({ data: history })));

const renderSection = (ui: React.ReactElement) =>
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter>{ui}</MemoryRouter>
    </QueryClientProvider>,
  );

const section = <DeployHistorySection stackId="stack-1" lastHealthy={deploys[0]} />;

describe("DeployHistorySection", () => {
  beforeEach(() => {
    vi.useFakeTimers({ toFake: ["Date"] });
    vi.setSystemTime(new Date("2026-08-12T12:00:00Z"));
    serve(deploys);
  });

  afterEach(() => {
    vi.useRealTimers();
    runnable.play = undefined;
  });

  it("offers Diagnose beside each failed row, outside its link, only to someone who may run the play", async () => {
    renderSection(section);
    expect(await screen.findAllByRole("listitem")).toHaveLength(2);
    expect(screen.queryByRole("button", { name: "Diagnose" })).not.toBeInTheDocument();
    cleanup();

    runnable.play = { id: "play-crash", label: "Investigate a crash", description: "", repository: "app", builtin_key: "investigate-crash", can_run: true };
    renderSection(section);
    const [failed, healthy] = await screen.findAllByRole("listitem");
    expect(within(healthy!).queryByRole("button", { name: "Diagnose" })).not.toBeInTheDocument();
    const diagnose = within(failed!).getByRole("button", { name: "Diagnose" });
    expect(diagnose.closest("a")).toBeNull();
  });

  it("shows a no-data state instead of a silent empty list", async () => {
    serve([]);
    renderSection(section);
    expect(await screen.findByText("No deploys yet. Deploy the stack and each run shows here.")).toBeInTheDocument();
  });

  it("shows a failed load as an error, not as a stack that never deployed", async () => {
    get.mockRejectedValue(new Error("boom"));
    renderSection(section);
    expect(await screen.findByText("Something went wrong")).toBeInTheDocument();
    expect(screen.queryByText(/No deploys yet/)).not.toBeInTheDocument();
  });

  it("lists each deploy on one row by its image's last segment, its outcome and when, never the id", async () => {
    renderSection(section);
    expect(await screen.findByTitle("ghcr.io/oscar/api:v1")).toHaveTextContent("api:v1");
    expect(screen.getByText("repository")).toBeInTheDocument();
    expect(screen.queryByText("d-1")).not.toBeInTheDocument();
    const list = within(screen.getByRole("list"));
    expect(list.getByText("Succeeded")).toBeInTheDocument();
    expect(list.getByText("Failed")).toBeInTheDocument();
    expect(screen.queryByText("healthy")).not.toBeInTheDocument();
    expect(screen.getAllByText(/^12 Aug \d\d:\d\d$/)).toHaveLength(2);
    expect(screen.getByText("live")).toBeInTheDocument();
  });

  it("asks the server for the failed deploys, and back", async () => {
    vi.useRealTimers();
    const user = userEvent.setup();
    serve([deploys[0]!]);
    renderSection(
      <>
        <DeployFilterToggle />
        {section}
      </>,
    );
    expect(await screen.findByText("Succeeded")).toBeInTheDocument();
    await user.click(screen.getByRole("radio", { name: "Failed" }));
    expect(await screen.findByText("No failed deploys.")).toBeInTheDocument();
    expect(get).toHaveBeenLastCalledWith("/api/stacks/stack-1/deploys?limit=25&offset=0&status=failed");
    await user.click(screen.getByRole("radio", { name: "All" }));
    expect(await screen.findByText("Succeeded")).toBeInTheDocument();
  });

  it("loads the newest 25 and the next window behind one button, never the whole history up front", async () => {
    vi.useRealTimers();
    const user = userEvent.setup();
    serve(Array.from({ length: 30 }, (_, i) => ({ ...deploys[0]!, id: `d-${i}`, image: `ghcr.io/oscar/api:v${i}` })));
    renderSection(<DeployHistorySection stackId="stack-1" lastHealthy={undefined} />);
    expect(await screen.findAllByRole("link")).toHaveLength(25);
    expect(get).toHaveBeenCalledTimes(1);
    await user.click(screen.getByRole("button", { name: "Show 5 older" }));
    await vi.waitFor(() => expect(screen.getAllByRole("link")).toHaveLength(30));
    expect(get).toHaveBeenLastCalledWith("/api/stacks/stack-1/deploys?limit=25&offset=25");
    expect(screen.queryByRole("button", { name: /older/ })).not.toBeInTheDocument();
  });
});
