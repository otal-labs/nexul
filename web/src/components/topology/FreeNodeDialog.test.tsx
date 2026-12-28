import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { FreeNodeDialog } from "@/components/topology/FreeNodeDialog";
import { NodeType, type ExternalNode, type NetworkNode } from "@/models/Topology";
import { useFlowStore } from "@/stores/flowStore";
import { useWorkspaceStore } from "@/stores/workspaceStore";
import { resetViewer, viewer } from "@/test/viewerActions";

const mocks = vi.hoisted(() => ({ get: vi.fn(), put: vi.fn(), _delete: vi.fn() }));

vi.mock("@/api/client", () => ({ api: { get: mocks.get, put: mocks.put, delete: mocks._delete } }));

vi.mock("@/hooks/useActionState", async () => (await import("@/test/viewerActions")).mockedActionState);

const networkNode: NetworkNode = {
  id: "net-main",
  type: NodeType.Network,
  position: { x: 0, y: 0 },
  data: { name: "app-net" },
};

const wrap = (ui: React.ReactNode) => (
  <QueryClientProvider client={new QueryClient()}>{ui}</QueryClientProvider>
);

describe("FreeNodeDialog", () => {
  beforeEach(() => {
    resetViewer();
    viewer.instance = ["topology:write", "topology:delete"];
    mocks.get.mockReset();
    mocks.put.mockReset();
    mocks._delete.mockReset();
    mocks.get.mockResolvedValue({ data: { schema_version: 2, nodes: [], edges: [] } });
    mocks.put.mockResolvedValue({ data: { schema_version: 2, nodes: [], edges: [] } });
    mocks._delete.mockResolvedValue({ data: { schema_version: 2, nodes: [], edges: [] } });
    useFlowStore.setState({ workspaceId: "ws-1", nodes: [networkNode], edges: [], selectedNodeId: null });
    useWorkspaceStore.getState().selectWorkspace("ws-1", "acme");
  });

  it("saves an edited network node name via full canvas PUT", async () => {
    const onClose = vi.fn();
    render(wrap(<FreeNodeDialog node={networkNode} onClose={onClose} />));

    fireEvent.change(screen.getByLabelText(/network name/i), { target: { value: "frontend-net" } });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));

    await waitFor(() => {
      expect(mocks.put).toHaveBeenCalledWith(
        "/api/topology",
        expect.objectContaining({ schema_version: 2 }),
        { params: { workspace: "ws-1" } },
      );
    });
    expect(onClose).toHaveBeenCalled();
  });

  it("saves an edited external node with its label and address", async () => {
    const billing: ExternalNode = { id: "ext-1", type: NodeType.External, position: { x: 0, y: 0 }, data: { name: "Billing", label: "api", url: "https://billing.example.com" } };
    useFlowStore.setState({ nodes: [billing] });
    render(wrap(<FreeNodeDialog node={billing} onClose={() => {}} />));

    fireEvent.change(screen.getByLabelText("Name"), { target: { value: "Payments" } });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));

    await waitFor(() => expect(mocks.put).toHaveBeenCalled());
    expect(mocks.put.mock.calls[0]?.[1].nodes).toEqual([{ ...billing, data: { ...billing.data, name: "Payments" } }]);
  });

  it("opens filled in when a node is picked after the canvas drew it empty", () => {
    const client = new QueryClient();
    const dialog = (node: NetworkNode | null) => (
      <QueryClientProvider client={client}>
        <FreeNodeDialog node={node} onClose={vi.fn()} />
      </QueryClientProvider>
    );
    const { rerender } = render(dialog(null));
    rerender(dialog(networkNode));
    expect(screen.getByLabelText(/network name/i)).toHaveValue("app-net");
  });

  it("deletes a free node via DELETE /api/topology/nodes/{id}", async () => {
    const onClose = vi.fn();
    render(wrap(<FreeNodeDialog node={networkNode} onClose={onClose} />));

    fireEvent.click(screen.getByRole("button", { name: "Delete" }));

    await waitFor(() => {
      expect(mocks._delete).toHaveBeenCalledWith("/api/topology/nodes/net-main", {
        params: { workspace: "ws-1" },
      });
    });
    expect(onClose).toHaveBeenCalled();
  });

  it("locks Save and Delete for a viewer who can only read topology, and sends nothing", async () => {
    viewer.instance = [];
    viewer.showLocked = true;
    render(wrap(<FreeNodeDialog node={networkNode} onClose={vi.fn()} />));

    for (const name of ["Save", "Delete"]) {
      const button = screen.getByRole("button", { name });
      fireEvent.click(button);
      expect(button).toHaveAttribute("aria-disabled", "true");
    }
    expect(mocks.put).not.toHaveBeenCalled();
    expect(mocks._delete).not.toHaveBeenCalled();
  });
});
