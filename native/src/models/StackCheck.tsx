// A stack's check as GET /api/stacks/{id}/checks answers it; the phone reads only what its Health line shows.
export interface StackCheck {
  id: string;
  name: string;
  enabled: boolean;
  // Set while the check is in an open episode.
  failing_since?: string;
}

export interface StackChecks {
  checks: StackCheck[];
}
