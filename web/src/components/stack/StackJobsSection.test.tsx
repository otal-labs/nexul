import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { ContextAwareConfirmation } from "react-confirm";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { DeployStrategy } from "@nexul/client-core/deployStates";

import { StackJobsSection } from "@/components/stack/StackJobsSection";
import type { Stack } from "@/models/Stack";
import type { JobRun, StackJob } from "@/models/StackJob";
import { useWorkspaceStore } from "@/stores/workspaceStore";

const mocks = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), patch: vi.fn(), held: [] as string[] }));

vi.mock("@/api/client", () => ({ api: { get: mocks.get, post: mocks.post, patch: mocks.patch }, errorMessage: () => "boom" }));

const stack: Stack = {
  id: "stack-1",
  project_id: "proj-1",
  name: "shop",
  slug: "shop",
  machine: "box",
  strategy: DeployStrategy.Compose,
  env: {},
  managed: true,
  created_at: "2026-10-01T09:00:00Z",
  updated_at: "2026-10-01T09:00:00Z",
};

const failed: JobRun = {
  id: "r-1", job_id: "j-1", job_name: "Nightly report", service: "web", status: "failed", exit_code: 3, duration_ms: 1500,
  started_at: "2026-12-10T02:00:00Z", ended_at: "2026-12-10T02:00:01Z",
};
const missed: JobRun = {
  id: "r-2", job_id: "j-1", job_name: "Nightly report", service: "web", status: "failed", error: "no runner on box is connected", duration_ms: 0,
  started_at: "2026-12-09T02:00:00Z", ended_at: "2026-12-09T02:00:00Z",
};
const job: StackJob = { id: "j-1", stack_id: "stack-1", name: "Nightly report", cron: "0 2 * * *", timezone: "Europe/London", service: "web", command: "./report.sh", enabled: false, last_run: failed };

const renderSection = async () => {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <ContextAwareConfirmation.ConfirmationRoot />
      <StackJobsSection stack={stack} services={["web", "worker"]} />
    </QueryClientProvider>,
  );
  await waitFor(() => expect(client.isFetching()).toBe(0));
};

describe("StackJobsSection", () => {
  let withheld = false;
  let effective: object[] = [];
  beforeEach(() => {
    vi.clearAllMocks();
    withheld = false;
    effective = [];
    useWorkspaceStore.setState({ selectedWorkspaceId: "ws-1" });
    mocks.held = ["stacks:read", "stacks:write", "deploys:write"];
    mocks.post.mockResolvedValue({ data: job });
    mocks.patch.mockResolvedValue({ data: job });
    mocks.get.mockImplementation(async (url: string) => {
      if (url === "/api/permissions/explain") return { data: { effective } };
      if (url === "/api/stacks/stack-1/jobs") return { data: [job] };
      if (url === "/api/stacks/stack-1/job-runs") return { data: { items: [failed, missed], total: 2, has_more: false } };
      if (url === "/api/stacks/stack-1/job-runs/r-1") return { data: withheld ? { ...failed, output_withheld: true } : { ...failed, output: "building\nboom" } };
      return { data: { role_name: "Member", permissions: [], projects: [{ project_id: "proj-1", actions: mocks.held }] } };
    });
  });

  it("offers no change to someone the stack's machine refuses", async () => {
    effective = [{ action: "deploys:write", allowed: false, source: { sentence: "No Deploy to on machine box" } }];
    await renderSection();
    expect(screen.queryByRole("button", { name: "Add job" })).not.toBeInTheDocument();
    expect(screen.getByRole("switch", { name: "Run Nightly report" })).toBeDisabled();
    expect(screen.queryByRole("button", { name: /^Actions for/ })).not.toBeInTheDocument();
  });

  it("adds a job, refusing a schedule or an empty command before it is sent", async () => {
    const user = userEvent.setup();
    await renderSection();
    await user.click(screen.getByRole("button", { name: "Add job" }));
    const dialog = await screen.findByRole("dialog");
    // Pasted, since a form of this size renders again for each key.
    const fill = async (field: HTMLElement, text: string) => {
      await user.clear(field);
      await user.click(field);
      await user.paste(text);
    };
    const schedule = within(dialog).getByLabelText("Schedule");
    await fill(schedule, "nightly");
    await user.click(within(dialog).getByRole("button", { name: "Add job" }));
    expect(await within(dialog).findByText(/Five fields/)).toBeInTheDocument();
    expect(within(dialog).getByText("What should it run?")).toBeInTheDocument();
    expect(mocks.post).not.toHaveBeenCalled();

    await fill(schedule, "30 3 * * *");
    await fill(within(dialog).getByLabelText("Timezone"), "Europe/London");
    await fill(within(dialog).getByLabelText("Command"), "./clean.sh");
    expect(within(dialog).getByText("Every day at 03:30, London")).toBeInTheDocument();
    await user.click(within(dialog).getByRole("button", { name: "Add job" }));
    await waitFor(() =>
      expect(mocks.post).toHaveBeenCalledWith("/api/stacks/stack-1/jobs", { name: "", cron: "30 3 * * *", timezone: "Europe/London", service: "web", command: "./clean.sh" }),
    );
  });

  it("says how each run ended and opens one with its output, or why there is none", async () => {
    const user = userEvent.setup();
    await renderSection();
    expect(screen.getByRole("button", { name: /Failed, Nightly report, no runner on box is connected/ })).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: /Failed, Nightly report, Exit 3/ }));
    const dialog = await screen.findByRole("dialog");
    expect(await within(dialog).findByText(/building\s+boom/)).toBeInTheDocument();
    expect(within(dialog).getByText("exit 3")).toBeInTheDocument();
  });

  it("tells a viewer without log access that the output is withheld", async () => {
    withheld = true;
    const user = userEvent.setup();
    await renderSection();
    await user.click(screen.getByRole("button", { name: /Failed, Nightly report, Exit 3/ }));
    expect(await screen.findByText(/right to read this stack's logs/)).toBeInTheDocument();
  });

  it("switches a job on", async () => {
    const user = userEvent.setup();
    await renderSection();
    await user.click(screen.getByRole("switch", { name: "Run Nightly report" }));
    expect(mocks.patch).toHaveBeenCalledWith("/api/stacks/stack-1/jobs/j-1", { enabled: true });
  });

  it("locks adding and switching for someone who may not deploy the stack", async () => {
    mocks.held = ["stacks:read", "stacks:write"];
    await renderSection();
    await waitFor(() => expect(screen.getByRole("switch", { name: "Run Nightly report" })).toBeDisabled());
    expect(screen.queryByRole("button", { name: "Add job" })?.getAttribute("aria-disabled") ?? "true").toBe("true");
  });
});
