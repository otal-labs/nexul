// The fixed rules every stack is scored on, in the order GET /api/stacks/catalog lists a failing set (ADR 0292).
export const SCORECARD_RULES = ["owner", "runbook", "health_check", "crash_tickets", "error_rate", "backups", "status_page"] as const;

export type ScorecardRule = (typeof SCORECARD_RULES)[number];

export const SCORECARD_RULE_LABEL: Record<ScorecardRule, string> = {
  owner: "Owner",
  runbook: "Runbook",
  health_check: "Health check",
  crash_tickets: "Crash tickets",
  error_rate: "Error-rate rule",
  backups: "Backups",
  status_page: "Status page",
};

// The rules a stack passes by its own settings, which a campaign can file tickets for; backups cover every stack at once.
export const CAMPAIGN_RULES: ScorecardRule[] = SCORECARD_RULES.filter((rule) => rule !== "backups");

// A project's campaign for one rule: while enabled, each stack failing it gets a ticket. play is empty for a play the
// viewer can't see, or one that no longer runs on the project's tickets.
export interface Campaign {
  rule: ScorecardRule;
  play_id: string;
  play: string;
  enabled: boolean;
  // failing counts the project's stacks the viewer reads that fail the rule; left_out those of them that get no ticket,
  // since someone who reads the project's tickets can't open them.
  failing: number;
  left_out: number;
}

export type CatalogHealth = "ok" | "degraded" | "down";

export const CATALOG_HEALTH_LABEL: Record<CatalogHealth, string> = { ok: "Up", degraded: "Degraded", down: "Down" };

// One row of GET /api/stacks/catalog: a stack the viewer reads, who owns it, its state and its scorecard.
export interface CatalogEntry {
  id: string;
  project_id?: string;
  name: string;
  machine: string;
  build_source?: { repo_owner?: string; repo_name?: string };
  owner: string;
  health: CatalogHealth;
  last_deploy: { status: string; at: string } | null;
  // The viewer may not read the stack's deploys, so whether it has one is not said.
  last_deploy_hidden?: boolean;
  open_tickets: number;
  runbooks: number;
  scorecard: { score: number; total: number; failing: ScorecardRule[] };
}

export interface CatalogFilter {
  query: string;
  projectId: string;
  health: CatalogHealth | "";
  failing: ScorecardRule | "";
}

// One window of GET /api/stacks/catalog: total counts every stack the filter keeps, passing those of them that pass every rule.
export interface CatalogPage {
  items: CatalogEntry[];
  total: number;
  passing: number;
}

// The rows a filter keeps, for the phone, which reads the whole catalog: the text matches the stack's name, owner or repository; the other filters match exactly.
export const filterCatalog = (entries: CatalogEntry[], filter: CatalogFilter): CatalogEntry[] => {
  const query = filter.query.trim().toLowerCase();
  return entries.filter((entry) => {
    if (filter.projectId && entry.project_id !== filter.projectId) return false;
    if (filter.health && entry.health !== filter.health) return false;
    if (filter.failing && !entry.scorecard.failing.includes(filter.failing)) return false;
    if (!query) return true;
    const repo = entry.build_source?.repo_name ? `${entry.build_source.repo_owner}/${entry.build_source.repo_name}` : "";
    return [entry.name, entry.owner, repo].some((text) => text.toLowerCase().includes(query));
  });
};
