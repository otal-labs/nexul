import type { ReleaseState } from "@nexul/client-core/releases";

// A project's named group of tickets (internal/tickets/releases.go); the phone reads only the fields it shows.
export interface Release {
  id: string;
  project_id: string;
  name: string;
  // YYYY-MM-DD, or "" while undated.
  date: string;
  state: ReleaseState;
  archived: boolean;
}

export interface ReleasePullRequest {
  owner: string;
  repo: string;
  number: number;
  title: string;
  state: "open" | "merged" | "closed";
}

// One ticket of a release the reader may open, as GET /api/releases/{id}/tickets lists it.
export interface ReleaseEntry {
  id: string;
  project_id: string;
  number: number;
  title: string;
  developer: string;
  pull_requests: ReleasePullRequest[];
}

export interface ReleasePage<T> {
  items: T[];
  total: number;
}
