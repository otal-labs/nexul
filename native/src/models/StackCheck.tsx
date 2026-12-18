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

// The names the Health line reads as failing: enabled checks in an open episode, the same rule as the web's Health cell.
export const failingCheckNames = (checks: StackChecks | undefined): string[] =>
  (checks?.checks ?? []).filter((c) => c.enabled && c.failing_since).map((c) => c.name);
