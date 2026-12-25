import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { ContainerStatus } from "@nexul/client-core/deployStates";

import { ServiceRow } from "@/components/stack/ServiceRow";
import type { Machine } from "@/models/Runner";
import type { Container } from "@/models/Stack";
import { renderWithClient, testClient } from "@/test/renderWithClient";
import { resetViewer } from "@/test/viewerActions";

const mocks = vi.hoisted(() => ({ post: vi.fn() }));

vi.mock("@/api/client", () => ({ api: { post: mocks.post }, errorMessage: (e: Error) => e.message }));
vi.mock("@/components/terminal/LazyTerminal", () => ({
  LazyTerminalDialog: ({ title, socketPath }: { title: string; socketPath: string }) => <p>{`terminal ${title} ${socketPath}`}</p>,
}));
vi.mock("@/hooks/useActionState", async () => (await import("@/test/viewerActions")).mockedActionState);
vi.mock("@/hooks/AccessHooks", () => ({ useAreaAccess: () => () => false }));

const machine = (overrides: Partial<Machine> = {}): Machine => ({
  id: "m-1",
  name: "prod",
  stack_root: "",
  first_seen: "",
  last_seen: "",
  actions: ["machines:see", "machines:shell"],
  shell_enabled: true,
  ...overrides,
});

const container = (status: ContainerStatus) =>
  ({ id: "c-1", stack_id: "st-1", name: "web", container_name: "shop-web-1", status, image: "shop:1", declared: {}, ports: [], networks: [] }) as unknown as Container;

const renderRow = (on: Machine | undefined, status: ContainerStatus = ContainerStatus.Running, asleep = false) =>
  renderWithClient(<ServiceRow listed container={container(status)} machine={on} hostnames={[]} asleep={asleep} deployNote="" />, testClient());

describe("ServiceRow", () => {
  beforeEach(() => {
    resetViewer();
    mocks.post.mockReset().mockResolvedValue({ data: { id: "j-1", machine_id: "m-1", container: "shop-web-1" } });
  });

  it.each([
    ["without Run commands on the machine", machine({ actions: ["machines:see", "machines:deploy"] }), ContainerStatus.Running, false],
    ["for a machine the viewer can't see", undefined, ContainerStatus.Running, false],
    ["for a container that is down", machine(), ContainerStatus.Exited, false],
    ["for a copy that is asleep", machine(), ContainerStatus.Running, true],
  ])("offers no terminal %s", (_name, on, status, asleep) => {
    renderRow(on, status, asleep);
    expect(screen.queryByRole("button", { name: "Terminal in web" })).not.toBeInTheDocument();
  });

  it("locks the terminal while the machine's switch is off", async () => {
    renderRow(machine({ shell_enabled: false }));
    await userEvent.click(screen.getByRole("button", { name: "Terminal in web" }));
    expect(screen.getByRole("button", { name: "Terminal in web" })).toHaveAccessibleDescription(/Commands from Nexul are off on prod/);
    expect(mocks.post).not.toHaveBeenCalled();
  });

  it("opens a terminal in the service's container", async () => {
    renderRow(machine());
    await userEvent.click(screen.getByRole("button", { name: "Terminal in web" }));
    expect(await screen.findByText("terminal shop-web-1 /runners/terminals/j-1")).toBeInTheDocument();
    expect(mocks.post).toHaveBeenCalledWith("/api/stacks/st-1/services/web/terminals", { cols: 80, rows: 24 });
  });

  it("keeps an open terminal's window when its container stops, so why it ended can be read", async () => {
    const { rerender } = renderRow(machine());
    await userEvent.click(screen.getByRole("button", { name: "Terminal in web" }));
    await screen.findByText("terminal shop-web-1 /runners/terminals/j-1");
    rerender(<ServiceRow listed container={container(ContainerStatus.Stopped)} machine={machine()} hostnames={[]} asleep={false} deployNote="" />);
    expect(screen.queryByRole("button", { name: "Terminal in web" })).not.toBeInTheDocument();
    expect(screen.getByText("terminal shop-web-1 /runners/terminals/j-1")).toBeInTheDocument();
  });
});
