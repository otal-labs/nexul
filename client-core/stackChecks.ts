interface CheckState {
  name: string;
  enabled: boolean;
  failing_since?: string;
}

// The checks a stack's Health names as failing: switched on and in an open episode. Web and phone must agree.
export const failingCheckNames = (checks: readonly CheckState[] | undefined): string[] =>
  (checks ?? []).filter((c) => c.enabled && c.failing_since).map((c) => c.name);
