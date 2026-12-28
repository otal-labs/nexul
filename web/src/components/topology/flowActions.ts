import { addEdge, type Connection, type EdgeChangeset, type NodeChangeset } from "@xyflow/react";

import { RelationKind, type RelationEdge, type TopologyNode } from "@/models/Topology";
import { useFlowStore } from "@/stores/flowStore";

// Split out of flowStore so the always-mounted useLiveEvents doesn't drag xyflow into the eager bundle.
export const onNodesChange = (changes: NodeChangeset<TopologyNode>) => {
  const { nodes, setNodes } = useFlowStore.getState();
  setNodes(changes.applyTo(nodes));
};

export const onEdgesChange = (changes: EdgeChangeset<RelationEdge>) => {
  const { edges, setEdges } = useFlowStore.getState();
  setEdges(changes.applyTo(edges));
};

// The server refuses the whole canvas for a line from a card to itself, or to one it doesn't store, such as a hostname.
export const isRelation = ({ source, target }: Pick<Connection, "source" | "target">) =>
  source !== target && [source, target].every((id) => useFlowStore.getState().nodes.some((node) => node.id === id));

export const onConnect = (connection: Connection) => {
  const { edges, setEdges } = useFlowStore.getState();
  setEdges(
    addEdge(
      {
        id: `${connection.source}-${connection.sourceHandle ?? ""}-${connection.target}`,
        source: connection.source,
        target: connection.target,
        type: "relation",
        data: { kind: RelationKind.DependsOn },
      } satisfies RelationEdge,
      edges,
    ),
  );
};
