import type { StackWithBranches } from "@/models/Stack";

// A project's compose stack with no builds, rules or outages; a test names the fields it is about.
export const makeStack = (fields: Partial<StackWithBranches> = {}): StackWithBranches => ({
  id: "stack-1",
  project_id: "proj-1",
  name: "api",
  slug: "api",
  machine: "instance",
  strategy: "compose",
  managed: true,
  created_at: "2026-10-01T09:00:00Z",
  updated_at: "2026-10-01T09:00:00Z",
  ...fields,
});
