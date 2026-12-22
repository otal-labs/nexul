// One changed file of a pull request (internal/gitprovider/pr_diff.go); every string in it is its author's text.
export interface DiffFile {
  path: string;
  previous_path?: string;
  status: string;
  additions: number;
  deletions: number;
  /** The unified diff, empty for a binary file or one the git host gives no diff of. */
  patch: string;
  /** The patch was shortened or left out to keep the answer small. */
  cut?: boolean;
}

export interface PRDiff {
  head_sha: string;
  files: DiffFile[];
  cut?: boolean;
}
