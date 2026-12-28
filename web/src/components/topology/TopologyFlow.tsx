import { useEffect, useRef, useState } from "react";
import { useNavigate } from "react-router";
import {
  Background,
  BackgroundVariant,
  ReactFlow,
  useReactFlowStoreApi,
  ViewportPortal,
  type NodeMouseHandler,
  type OnMoveEnd,
  type OnNodeDrag,
} from "@xyflow/react";

import { AddNodeDialog } from "@/components/topology/AddNodeDialog";
import { CanvasEmptyHint } from "@/components/topology/CanvasEmptyHint";
import { ExternalNode as ExternalNodeView } from "@/components/topology/ExternalNode";
import { isRelation, onConnect, onEdgesChange } from "@/components/topology/flowActions";
import { FreeNodeDialog } from "@/components/topology/FreeNodeDialog";
import { GatewayNode as GatewayNodeView } from "@/components/topology/GatewayNode";
import { HostnameNode as HostnameNodeView } from "@/components/topology/HostnameNode";
import { LaneFade } from "@/components/topology/LaneFade";
import { LaneHeaders } from "@/components/topology/LaneHeaders";
import { NetworkBox } from "@/components/topology/NetworkBox";
import { NetworkNode as NetworkNodeView } from "@/components/topology/NetworkNode";
import { RelationEdge as RelationEdgeView } from "@/components/topology/RelationEdge";
import { RouteEdge as RouteEdgeView } from "@/components/topology/RouteEdge";
import { ServiceNode as ServiceNodeView } from "@/components/topology/ServiceNode";
import { TopologyToolbar } from "@/components/topology/TopologyToolbar";
import { useAreaAccess } from "@/hooks/AccessHooks";
import { useFetchTopology, useSaveTopology } from "@/hooks/TopologyHooks";
import { useActionState } from "@/hooks/useActionState";
import { useTopologyView } from "@/hooks/useTopologyView";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import { NodeType, type ExternalNode, type NetworkNode, type RelationEdge, type TopologyNode } from "@/models/Topology";
import { useFlowStore } from "@/stores/flowStore";

const nodeTypes = {
  service: ServiceNodeView,
  network: NetworkNodeView,
  external: ExternalNodeView,
  hostname: HostnameNodeView,
  gateway: GatewayNodeView,
};
const edgeTypes = { relation: RelationEdgeView, route: RouteEdgeView };

// Needs the ReactFlowProvider mounted by TopologyCanvas.
export const TopologyFlow = () => {
  const navigate = useNavigate();
  const { viewportStore } = useReactFlowStoreApi();
  const wsPath = useWorkspacePath();
  const can = useAreaAccess();
  const canOpenStack = can?.("stacks") ?? false;
  const canReadLogs = can?.("stackLogs") ?? false;
  const canWrite = useActionState({ permission: "topology:write" }).state === "live";
  const canDelete = useActionState({ permission: "topology:delete" }).state === "live";
  const nodes = useFlowStore((s) => s.nodes);
  const storeViewport = useFlowStore((s) => s.setViewport);
  const selectedNodeId = useFlowStore((s) => s.selectedNodeId);
  const selectNode = useFlowStore((s) => s.selectNode);
  const save = useSaveTopology();
  const { isPending } = useFetchTopology();
  const { viewNodes, viewEdges, networkRects, lanes, handleNodesChange, summary, arrange, fit, frame, trace } = useTopologyView();

  const [addingExternal, setAddingExternal] = useState(false);

  // Pan and zoom are part of the map: saved a moment after the camera stops, so a reload opens where it was left.
  const viewportSave = useRef<number | undefined>(undefined);
  // A save still pending when the canvas goes (a workspace switch) would write this camera into the next one.
  useEffect(() => () => window.clearTimeout(viewportSave.current), []);
  const handleMoveEnd: OnMoveEnd = (_, viewport) => {
    if (isPending || !canWrite) return;
    // Restoring the saved camera on load ends a move too; the same values are not worth a write.
    const saved = useFlowStore.getState().viewport;
    if (saved && saved.x === viewport.x && saved.y === viewport.y && saved.zoom === viewport.zoom) return;
    storeViewport({ ...viewport, width: viewportStore.getState().width });
    window.clearTimeout(viewportSave.current);
    viewportSave.current = window.setTimeout(() => void save.mutateAsync(), 600);
  };

  const selectedNode = nodes.find((n) => n.id === selectedNodeId) ?? null;
  const freeNode =
    selectedNode?.type === NodeType.Network || selectedNode?.type === NodeType.External
      ? (selectedNode as NetworkNode | ExternalNode)
      : null;

  // A service (and a gateway is one) has a whole page — its stack's page; only hand-drawn nodes edit in place.
  // stackId is wired in at render time from the containers list (wiring.ts); a node deployed before that wiring
  // ran has none yet, so the click is a no-op rather than a broken link.
  const handleNodeClick: NodeMouseHandler<TopologyNode> = (_, node) => {
    if (node.type === NodeType.Service || node.type === "gateway") {
      const { stackId, serviceName } = node.data;
      if (!stackId || !canOpenStack) return;
      // With stacks:logs the click lands on the service's logs rather than the stack overview.
      const logs = canReadLogs && serviceName ? `/logs/${encodeURIComponent(serviceName)}` : "";
      void navigate(wsPath(`/stacks/${stackId}${logs}`));
      return;
    }
    if (node.type === NodeType.Network || node.type === NodeType.External) selectNode(node.id);
  };
  // Pills aren't stored, so moving one has nothing to save.
  const handleNodeDragStop: OnNodeDrag<TopologyNode> = (_, node) => {
    if (node.type === "hostname") return;
    void save.mutateAsync();
  };

  return (
    <div className="flex h-full w-full flex-col">
      <TopologyToolbar summary={summary} lanes={lanes} onAddExternal={() => setAddingExternal(true)} onArrange={arrange} onFit={fit} onFrame={frame} />
      <div className="relative min-h-0 flex-1 bg-surface-2">
      <ReactFlow<TopologyNode, RelationEdge>
        nodes={viewNodes}
        edges={viewEdges}
        nodeTypes={nodeTypes}
        edgeTypes={edgeTypes}
        onNodesChange={handleNodesChange}
        onEdgesChange={onEdgesChange}
        isValidConnection={isRelation}
        onConnect={(connection) => {
          onConnect(connection);
          save.mutate();
        }}
        onDelete={() => save.mutate()}
        onNodeClick={handleNodeClick}
        onNodeDragStop={handleNodeDragStop}
        onMoveEnd={handleMoveEnd}
        onNodeMouseEnter={(_, node) => trace.set(node.id)}
        onNodeMouseLeave={() => trace.set(null)}
        minZoom={0.5}
        nodesDraggable={canWrite}
        nodesConnectable={canWrite}
        edgesReconnectable={canWrite}
        deleteKeyCode={canDelete && canWrite ? "Backspace" : null}
        proOptions={{ hideAttribution: true }}
      >
        <Background variant={BackgroundVariant.Dots} gap={24} size={1.5} />
        <ViewportPortal>
          {networkRects.map((rect) => (
            <NetworkBox key={rect.name} rect={rect} />
          ))}
          <LaneHeaders lanes={lanes} />
        </ViewportPortal>
      </ReactFlow>
      <LaneFade lanes={lanes} />
      {!isPending && nodes.length === 0 && <CanvasEmptyHint onAddNode={() => setAddingExternal(true)} />}
      </div>
      <AddNodeDialog kind={NodeType.External} open={addingExternal} onClose={() => setAddingExternal(false)} />
      <FreeNodeDialog key={freeNode?.id} node={freeNode} onClose={() => selectNode(null)} />
    </div>
  );
};
