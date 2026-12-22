export const DeployStrategy = {
  Compose: "compose",
  Run: "run",
} as const;

export type DeployStrategy = (typeof DeployStrategy)[keyof typeof DeployStrategy];

export const DeployStatus = {
  Pending: "pending",
  Running: "running",
  Healthy: "healthy",
  Failed: "failed",
} as const;

export type DeployStatus = (typeof DeployStatus)[keyof typeof DeployStatus];

export const ContainerStatus = {
  Pending: "pending",
  Running: "running",
  Healthy: "healthy",
  Exited: "exited",
  Stopped: "stopped",
} as const;

export type ContainerStatus = (typeof ContainerStatus)[keyof typeof ContainerStatus];

// A doc of the stack's project that holds the team's steps for it; snippet is its first lines.
export interface Runbook {
  doc_id: string;
  title: string;
  snippet: string;
}
