import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { HarnessReadinessLine } from "@/components/settings/HarnessReadinessLine";
import type { HarnessReadiness } from "@/models/Pairing";

const mocks = vi.hoisted(() => ({
  useHarnessReadiness: vi.fn<() => HarnessReadiness | undefined>(),
  useListRunnableComputers: vi.fn(),
}));

vi.mock("@/hooks/PairingHooks", () => ({
  useHarnessReadiness: mocks.useHarnessReadiness,
  useListRunnableComputers: mocks.useListRunnableComputers,
}));

describe("HarnessReadinessLine", () => {
  it("renders nothing while readiness is still loading", () => {
    mocks.useHarnessReadiness.mockReturnValue(undefined);
    mocks.useListRunnableComputers.mockReturnValue({ data: undefined });
    render(<HarnessReadinessLine />);
    expect(screen.queryByText(/ready to run plays/i)).not.toBeInTheDocument();
    expect(screen.queryByText(/harness/i)).not.toBeInTheDocument();
  });

  it("names the computer when ready", () => {
    mocks.useHarnessReadiness.mockReturnValue({ state: "ready", computerId: "c1", harnessProjectId: "", provider: "", model: "", modelOptions: [], passedOver: [] });
    mocks.useListRunnableComputers.mockReturnValue({ data: [{ id: "c1", name: "Home" }] });
    render(<HarnessReadinessLine />);
    expect(screen.getByText("Chats outside a project start on Home.")).toBeInTheDocument();
  });

  it.each([
    ["ready", { state: "ready", computerId: "c9", harnessProjectId: "", provider: "", model: "", modelOptions: [], passedOver: [] }, "Chats outside a project start on Alice's build-box (shared)."],
    ["offline", { state: "offline", computerId: "c9", message: "" }, "Chats outside a project wait for T3 Code on Alice's build-box (shared)."],
  ] as [string, HarnessReadiness, string][])("says whose a shared computer is when %s", (_, readiness, line) => {
    mocks.useHarnessReadiness.mockReturnValue(readiness);
    mocks.useListRunnableComputers.mockReturnValue({ data: [{ id: "c9", name: "build-box", shared: { owner_id: "u-9", owner_name: "Alice", permissions: [] } }] });
    render(<HarnessReadinessLine />);
    expect(screen.getByText(line)).toBeInTheDocument();
  });

  it("falls back to a plain ready line when the computer name isn't loaded yet", () => {
    mocks.useHarnessReadiness.mockReturnValue({ state: "ready", computerId: "c1", harnessProjectId: "", provider: "", model: "", modelOptions: [], passedOver: [] });
    mocks.useListRunnableComputers.mockReturnValue({ data: undefined });
    render(<HarnessReadinessLine />);
    expect(screen.getByText("Chats outside a project start on your first computer.")).toBeInTheDocument();
  });

  it("shows the reason message when not ready", () => {
    mocks.useHarnessReadiness.mockReturnValue({
      state: "unpaired",
      message: "Add a computer in Settings to run plays.",
    });
    mocks.useListRunnableComputers.mockReturnValue({ data: [] });
    render(<HarnessReadinessLine />);
    expect(screen.getByText("Add a computer in Settings to run plays.")).toBeInTheDocument();
  });

  it("says a blocked line is about chats outside a project, with each computer's reason", () => {
    mocks.useHarnessReadiness.mockReturnValue({
      state: "no_computer_ready",
      message: "None of your computers can take a run right now.",
      passedOver: [
        { computer_id: "c1", name: "laptop", why: "offline", text: "laptop is offline" },
        { computer_id: "c2", name: "Home", why: "no_chat_folder", text: "Home has no chat folder" },
      ],
    });
    mocks.useListRunnableComputers.mockReturnValue({ data: [] });
    render(<HarnessReadinessLine />);
    expect(screen.getByText("Chats outside a project can't start: laptop is offline; Home has no chat folder.")).toBeInTheDocument();
  });
});
