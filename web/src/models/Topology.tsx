import type { Edge, Node } from "@xyflow/react";
import { z } from "zod";

import type { GatewayKind } from "@/models/DNS";

export const RelationKind = {
  DependsOn: "depends_on",
  ConnectsTo: "connects_to",
  Mounts: "mounts",
} as const;

export type RelationKind = (typeof RelationKind)[keyof typeof RelationKind];

export const ServiceStatus = {
  Healthy: "healthy",
  Running: "running",
  Stopped: "stopped",
  Failed: "failed",
} as const;

export type ServiceStatus = (typeof ServiceStatus)[keyof typeof ServiceStatus];

export const NodeType = {
  Service: "service",
  Network: "network",
  External: "external",
} as const;

export type NodeType = (typeof NodeType)[keyof typeof NodeType];

export const ExternalLabel = {
  Domain: "domain",
  Tunnel: "tunnel",
  Proxy: "proxy",
  Database: "database",
  Api: "api",
  Other: "other",
} as const;

export type ExternalLabel = (typeof ExternalLabel)[keyof typeof ExternalLabel];

export type ServiceNodeData = {
  service_id: string;
  name: string;
  runtime?: string | undefined;
  url?: string | undefined;
  status: ServiceStatus;
  replicas?: number | undefined;
  volume?: string | undefined;
  // The container's address on its docker network, reported by the runner when the service went healthy.
  address?: string | undefined;
};

export type NetworkNodeData = { name: string };

export type ExternalNodeData = {
  name: string;
  label: ExternalLabel;
  url?: string | undefined;
};

interface XY {
  x: number;
  y: number;
}

type StoredNode =
  | { id: string; type: typeof NodeType.Service; position: XY; data: ServiceNodeData }
  | { id: string; type: typeof NodeType.Network; position: XY; data: NetworkNodeData }
  | { id: string; type: typeof NodeType.External; position: XY; data: ExternalNodeData };

export type RelationEdgeData = {
  kind: RelationKind;
  // Overrides the kind's label on derived route edges (":3000"); never stored.
  label?: string | undefined;
  // Derived route wires only, never stored: the exposure the wire carries, and its service's status when it needs attention.
  exposure?: string | undefined;
  tone?: AttentionStatus | undefined;
  // Set while a hover traces routes this edge is not on; its label, drawn in the label layer, dims with it.
  dim?: boolean | undefined;
};

interface StoredEdge {
  id: string;
  source: string;
  target: string;
  type: "relation";
  data: RelationEdgeData;
}

// Where the owner last left the camera; saved with the map so a reload opens the canvas where it was.
// Width is the canvas pane's when the camera was saved: opened at another width the canvas fits again instead.
export interface Viewport extends XY {
  zoom: number;
  width?: number | undefined;
}

export interface Canvas {
  schema_version: 2;
  nodes: StoredNode[];
  edges: StoredEdge[];
  viewport?: Viewport | undefined;
  // The automatic layout the positions were last arranged by; below LANE_LAYOUT the canvas is laid out again once.
  layout?: number | undefined;
}

// A live push names the workspace whose canvas changed.
export const CanvasFrameSchema = z.object({ workspace_id: z.string() });

// View-only fields wired onto a service node at render time from the stacks/containers list; never persisted.
// Type aliases, not interfaces: React Flow node data must be assignable to Record<string, unknown>.
export type ServiceNodeExtras = {
  target?: string | undefined;
  // Set when the network box around the card already names this machine, so the card leaves it out.
  machineInBox?: boolean | undefined;
  strategy?: string | undefined;
  // The owning stack's id (service_id is now a container id, spec §2) — lets a node click open its stack page.
  stackId?: string | undefined;
  // The container's name in that stack, which is what its logs are addressed by.
  serviceName?: string | undefined;
};

// A hostname routed to a service through a gateway; derived from exposures at render time, never persisted.
export type HostnameNodeData = {
  hostname: string;
  // The status of the service it reaches, set only when that service needs attention.
  tone?: AttentionStatus | undefined;
};

export type AttentionStatus = typeof ServiceStatus.Failed | typeof ServiceStatus.Stopped;

// One route a gateway forwards: the row reads "→ service:port (address:port)" and owns a wire in and a wire out.
export type RouteRow = {
  id: string;
  service: string;
  port: number;
  address?: string | undefined;
  tone?: AttentionStatus | undefined;
};

// A gateway's service node, rendered as the hub its routes pass through; same id as the stored service node.
export type GatewayNodeData = ServiceNodeData & {
  target?: string | undefined;
  stackId?: string | undefined;
  serviceName?: string | undefined;
  kind: GatewayKind;
  routes: RouteRow[];
  // Every docker network the gateway is on; it sits outside the network boxes, so the card names them instead.
  networks: string[];
  // Each route row's height, worked out with its pill's (geometry.ts) so the row and the pill stay level.
  rowHeights?: number[] | undefined;
  // While a hover traces routes, the rows on them; the rest of the card's rows dim.
  litRoutes?: string[] | undefined;
};

export type ServiceNode = Node<ServiceNodeData & ServiceNodeExtras, "service">;
export type NetworkNode = Node<NetworkNodeData, "network">;
export type ExternalNode = Node<ExternalNodeData, "external">;
export type HostnameNode = Node<HostnameNodeData, "hostname">;
export type GatewayNode = Node<GatewayNodeData, "gateway">;
export type TopologyNode = ServiceNode | NetworkNode | ExternalNode | HostnameNode | GatewayNode;
// "relation" edges are stored and hand-drawn; "route" edges are derived wires and never persisted.
export type RelationEdge = Edge<RelationEdgeData, "relation" | "route">;

// A docker network and the service nodes on it; drawn as a dashed box around its members.
export interface NetworkGroup {
  name: string;
  memberIds: string[];
  // The machine every member runs on, shown once in the box header.
  machine?: string | undefined;
}

export const externalNodeSchema = z.object({
  name: z.string().trim().min(1, "Name is required"),
  label: z.enum(ExternalLabel),
  url: z.string().trim(),
});

export type ExternalNodeFormData = z.infer<typeof externalNodeSchema>;
