import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import type { StackStats } from "@nexul/client-core/stackStats";

import { ResourcesSection } from "@/components/stack/ResourcesSection";
import { stackFollower } from "@/hooks/StackHooks";
import type { Stack } from "@/models/Stack";
import { followFrame, isStale, seeded } from "@/test/followFrame";
import { renderWithClient } from "@/test/renderWithClient";

const mocks = vi.hoisted(() => ({ get: vi.fn() }));

vi.mock("@/api/client", () => ({ api: { get: mocks.get }, errorMessage: (e: Error) => e.message }));

const stats = (overrides: Partial<StackStats> = {}): StackStats => ({
  from: "2026-12-10T09:00:00Z",
  step_seconds: 60,
  services: [
    { service: "db", cpu_millicores: [null, 100, 50], memory_used: [null, 300e6, 400e6], memory_limit: 1.5e9 },
    { service: "web", cpu_millicores: [null, 900, 1500], memory_used: [null, 100e6, 600e6], memory_limit: 1e9 },
  ],
  deploys: [{ id: "dep-1", status: "healthy", ref: "main", created_at: "2026-12-10T09:01:00Z" }],
  host_memory: 1.5e9,
  ...overrides,
});

const renderSection = () =>
  renderWithClient(<ResourcesSection stack={{ id: "s-1" } as Stack} />);

describe("ResourcesSection", () => {
  beforeEach(() => vi.clearAllMocks());

  it("charts every service summed against the machine's memory, then one picked service against its own limit, with each deploy marked", async () => {
    mocks.get.mockResolvedValue({ data: stats() });
    renderSection();

    expect(await screen.findByRole("img", { name: "CPU used over the last hour, 155% now" })).toBeInTheDocument();
    // db has no limit of its own and reports the machine's 1.5 GB; the sum never reads past the machine.
    expect(screen.getByText("1 GB of 1.5 GB")).toBeInTheDocument();
    expect(screen.getAllByText("Deploy main · healthy")).toHaveLength(2);
    expect(mocks.get).toHaveBeenCalledWith("/api/stacks/s-1/stats", { params: { hours: 1 } });

    await userEvent.setup().click(screen.getByRole("radio", { name: "web" }));
    expect(screen.getByRole("img", { name: "CPU used over the last hour, 150% now" })).toBeInTheDocument();
    expect(screen.getByText("600 MB of 1 GB")).toBeInTheDocument();
  });

  it("asks for the week when the range changes, and says when nothing was sampled", async () => {
    mocks.get.mockResolvedValue({ data: stats({ services: [], deploys: [] }) });
    renderSection();
    await screen.findByText("No CPU or memory samples from this stack's containers in the last hour. Containers on a Windows host are not charted yet.");

    await userEvent.setup().click(screen.getByRole("radio", { name: "7d" }));
    expect(await screen.findByText("No CPU or memory samples from this stack's containers in the last 7 days. Containers on a Windows host are not charted yet.")).toBeInTheDocument();
    expect(mocks.get).toHaveBeenLastCalledWith("/api/stacks/s-1/stats", { params: { hours: 168 } });
  });

  it("says the deploys are hidden from someone who may not read them, instead of drawing none", async () => {
    mocks.get.mockResolvedValue({ data: stats({ deploys: [], deploys_hidden: true }) });
    renderSection();
    expect(await screen.findByText("You can't read this stack's deploys, so none is marked.")).toBeInTheDocument();
    expect(screen.getByText("1 GB of 1.5 GB")).toBeInTheDocument();
  });

  it("refetches only the charts of the stacks the machine's frame names, whichever range they show", async () => {
    const client = seeded([
      [["getStackStats", "s-1", 1], stats()],
      [["getStackStats", "s-1", 168], stats()],
      [["getStackStats", "s-2", 1], stats()],
      [["getStackStats", "s-3", 1], stats()],
    ]);
    await followFrame(stackFollower, "stack.stats_sampled", { machine: "box", stack_ids: ["s-1", "s-2"], minute: "2026-12-10T09:02:00Z" }, client);
    expect([["s-1", 1], ["s-1", 168], ["s-2", 1], ["s-3", 1]].map(([id, hours]) => isStale(client, ["getStackStats", id, hours]))).toEqual([true, true, true, false]);
  });
});
