// A project's docs written as files to a branch of one of its repositories (ADR 0301); null until an Owner sets it up.
export interface DocsMirror {
  project_id: string;
  repository: string;
  path: string;
  branch: string;
  enabled: boolean;
  pushed_at: string | null;
  pushed_docs: number;
  error: string;
}
