import { create } from "zustand";

import {
  RelationKind,
  type Canvas,
  type RelationEdge,
  type TopologyNode,
  type Viewport,
} from "@/models/Topology";
import { mergeCanvas } from "@/utils/CanvasMergeUtility";

interface LeftCanvas {
  mine: Canvas;
  server: Canvas;
}

// No @xyflow/react import here, on purpose: it would land xyflow's runtime in the eager bundle.
export type FlowStore = {
  // The workspace whose canvas the store holds, so a switch never shows or saves the previous one's.
  workspaceId: string;
  nodes: TopologyNode[];
  edges: RelationEdge[];
  viewport: Viewport | null;
  // The automatic layout the stored positions were arranged by (LANE_LAYOUT in TopologyLayout); 0 when never.
  layout: number;
  selectedNodeId: string | null;
  // What the server last answered for this canvas, so what was drawn since can be told from what others changed.
  server: Canvas;
  // The other workspaces' canvases as they were left, whose saves may still be on their way.
  left: Record<string, LeftCanvas>;
  // Opens a workspace's canvas, or takes a newer answer for the open one.
  setCanvas: (canvas: Canvas, workspaceId: string) => void;
  // Takes an answer without opening the canvas. After a save, `sent` is what the answer already holds of this tab's changes.
  takeAnswer: (canvas: Canvas, workspaceId: string, sent?: Canvas) => void;
  setViewport: (viewport: Viewport) => void;
  setLayout: (layout: number) => void;
  toCanvas: (workspaceId?: string) => Canvas;
  setNodes: (nodes: TopologyNode[]) => void;
  setEdges: (edges: RelationEdge[]) => void;
  selectNode: (id: string | null) => void;
};

const toCanvasNode = ({ id, type, position, data }: TopologyNode): Canvas["nodes"][number] => ({
  id,
  type,
  position,
  data,
}) as Canvas["nodes"][number];

const toRelationEdge = ({ id, source, target, data }: Pick<RelationEdge, "id" | "source" | "target" | "data">) => ({
  id,
  source,
  target,
  type: "relation" as const,
  data: { kind: data?.kind ?? RelationKind.DependsOn },
});

// The API answers null for an empty list.
const toStored = (canvas: Canvas): Canvas => ({ ...canvas, nodes: (canvas.nodes ?? []).map(toCanvasNode), edges: (canvas.edges ?? []).map(toRelationEdge) });

// A card already on screen keeps what React Flow measured, so an answer in the middle of a drag doesn't make it blink.
const toFlow = (canvas: Canvas, onScreen: TopologyNode[] = []) => {
  const cards = new Map(onScreen.map((node) => [node.id, node]));
  return {
    viewport: canvas.viewport ?? null,
    layout: canvas.layout ?? 0,
    nodes: canvas.nodes.map((node) => ({ ...cards.get(node.id), ...node }) as TopologyNode),
    edges: canvas.edges,
  };
};

const EMPTY: Canvas = { schema_version: 2, nodes: [], edges: [] };

export const useFlowStore = create<FlowStore>((set, get) => ({
  workspaceId: "",
  nodes: [],
  edges: [],
  viewport: null,
  layout: 0,
  selectedNodeId: null,

  server: EMPTY,
  left: {},

  setCanvas: (canvas, workspaceId) => {
    const { workspaceId: open, server, left, toCanvas, takeAnswer } = get();
    if (open !== workspaceId) {
      const back = left[workspaceId] ?? { mine: toStored(canvas), server: toStored(canvas) };
      set({
        workspaceId,
        ...toFlow(back.mine),
        server: back.server,
        selectedNodeId: null,
        ...(open && { left: { ...left, [open]: { mine: toCanvas(), server } } }),
      });
    }
    takeAnswer(canvas, workspaceId);
  },

  takeAnswer: (canvas, workspaceId, sent) =>
    set((s) => {
      const answer = toStored(canvas);
      if (s.workspaceId === workspaceId) return { ...toFlow(mergeCanvas(sent ?? s.server, s.toCanvas(), answer), s.nodes), server: answer };
      const left = s.left[workspaceId];
      if (!left) return s;
      return { left: { ...s.left, [workspaceId]: { mine: mergeCanvas(sent ?? left.server, left.mine, answer), server: answer } } };
    }),

  toCanvas: (workspaceId): Canvas => {
    const { nodes, edges, viewport, layout, left, workspaceId: open } = get();
    if (workspaceId !== undefined && workspaceId !== open) return left[workspaceId]!.mine;
    return {
      schema_version: 2,
      ...(viewport && { viewport }),
      ...(layout > 0 && { layout }),
      nodes: nodes.map(toCanvasNode),
      edges: edges.map(toRelationEdge),
    };
  },

  setNodes: (nodes) => set({ nodes }),
  setEdges: (edges) => set({ edges }),
  setViewport: (viewport) => set({ viewport }),
  setLayout: (layout) => set({ layout }),

  selectNode: (id) => set({ selectedNodeId: id }),
}));
