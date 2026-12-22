import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import type { MachineMetrics } from "@nexul/client-core/machineMetrics";

import { MachineHealthRow } from "@/components/runner/MachineHealthRow";
import { getMachineMetricsKey, machineFollower } from "@/hooks/MachineHooks";
import type { Machine } from "@/models/Runner";
import { followFrame, isStale, seeded } from "@/test/followFrame";
import { resetViewer } from "@/test/viewerActions";

const mocks = vi.hoisted(() => ({ get: vi.fn(), patch: vi.fn() }));

vi.mock("@/api/client", () => ({ api: { get: mocks.get, patch: mocks.patch }, errorMessage: (e: Error) => e.message }));
vi.mock("@/hooks/useActionState", async () => (await import("@/test/viewerActions")).mockedActionState);

const box = (actions: string[]): Machine => ({ id: "m-1", name: "box", stack_root: "/data/nexul", first_seen: "", last_seen: "", actions });

const metrics = (overrides: Partial<MachineMetrics> = {}): MachineMetrics => ({
  machine_id: "m-1",
  from: "2026-12-08T10:01:00Z",
  step_seconds: 60,
  disk_used_percent: [null, 88, 91],
  memory_used_percent: [null, 40, 41],
  latest: { minute: "2026-12-09T10:00:00Z", disk_used: 91e9, disk_total: 100e9, memory_used: 4.1e9, memory_total: 10e9 },
  disk_alert: false,
  disk_limit_percent: 85,
  disk_window_minutes: 10,
  ...overrides,
});

const renderRow = (machine: Machine) =>
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <ul>
        <MachineHealthRow machine={machine} />
      </ul>
    </QueryClientProvider>,
  );

describe("MachineHealthRow", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    resetViewer();
  });

  it("charts the latest disk and memory and switches the disk rule on for a manager", async () => {
    mocks.get.mockResolvedValue({ data: metrics() });
    mocks.patch.mockResolvedValue({ data: {} });
    renderRow(box(["machines:see", "machines:write"]));

    expect(await screen.findByRole("img", { name: "Disk used over the last 24 hours, 91% now" })).toBeInTheDocument();
    expect(screen.getByText("91 GB of 100 GB")).toBeInTheDocument();
    expect(screen.getByRole("img", { name: "Memory used over the last 24 hours, 41% now" })).toBeInTheDocument();
    expect(mocks.get).toHaveBeenCalledWith("/api/machines/m-1/metrics");

    await userEvent.setup().click(screen.getByRole("switch", { name: "Alert when disk stays over 85% for 10 minutes" }));
    expect(mocks.patch).toHaveBeenCalledWith("/api/machines/m-1", { disk_alert: true });
  });

  it("says when the disk went over, and leaves the switch shut to a viewer who can't manage the machine", async () => {
    mocks.get.mockResolvedValue({ data: metrics({ disk_alert: true, disk_alert_since: "2026-12-09T09:50:00Z" }) });
    renderRow(box(["machines:see"]));

    expect(await screen.findByText(/^Over 85% since/)).toBeInTheDocument();
    expect(screen.getByRole("switch", { name: "Alert when disk stays over 85% for 10 minutes" })).toBeDisabled();
  });

  it("says so when no sample arrived in the last day", async () => {
    mocks.get.mockResolvedValue({ data: metrics({ latest: null, disk_used_percent: [null], memory_used_percent: [null] }) });
    renderRow(box(["machines:see"]));

    expect(await screen.findByText("No disk or memory samples from this machine in the last 24 hours.")).toBeInTheDocument();
    expect(screen.queryByRole("img")).not.toBeInTheDocument();
  });

  it("refetches only the sampled machine's chart, and the machine list once its disk crosses the rule", async () => {
    const client = seeded([
      [[getMachineMetricsKey, "m-1"], metrics()],
      [[getMachineMetricsKey, "m-2"], metrics({ machine_id: "m-2" })],
      [["machines"], []],
    ]);
    await followFrame(machineFollower, "machine.metrics_sampled", { machine_id: "m-1" }, client);
    expect(isStale(client, [getMachineMetricsKey, "m-1"])).toBe(true);
    expect(isStale(client, [getMachineMetricsKey, "m-2"])).toBe(false);
    expect(isStale(client, ["machines"])).toBe(false);

    await followFrame(machineFollower, "machine.threshold_crossed", { machine_id: "m-2" }, client);
    expect(isStale(client, [getMachineMetricsKey, "m-2"])).toBe(true);
    expect(isStale(client, ["machines"])).toBe(true);
  });
});
