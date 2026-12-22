// The fixed, ordered board stages a status column belongs to; mirrors internal/workspace's Status.Kind.
export const StatusKind = {
  Backlog: "backlog",
  Progress: "progress",
  Review: "review",
  Testing: "testing",
  Done: "done",
} as const;

export type StatusKind = (typeof StatusKind)[keyof typeof StatusKind];
