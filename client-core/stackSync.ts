// The file a project's stacks are compared with (ADR 0450); null until a person sets it up.
export interface StackSync {
  project_id: string;
  owner: string;
  repo: string;
  path: string;
  enabled: boolean;
  commit: string;
  compared_at: string | null;
  differences: number;
  error: string;
}

export interface StackSyncChange {
  kind: "create_stack" | "change_stack" | "add_hostname";
  stack: string;
  machine: string;
  hostname?: string;
  starts?: string;
  fields: { name: string; now: string; file: string }[];
  blocked?: string;
}

// What applying the file would do now; digest names this exact plan, and an apply of any other is refused.
export interface StackSyncPlan {
  digest: string;
  repository: string;
  path: string;
  changes: StackSyncChange[];
  not_in_file: { stack: string; machine: string; hostname?: string }[];
  notes: string[];
  blocked: boolean;
}

export interface StackSyncApplied {
  done: StackSyncChange[];
  error?: string;
}
