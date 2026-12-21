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

// The rows a filter keeps: the text matches the stack's name, owner or repository; the other filters match exactly.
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
