import type { BuildSource } from "@/models/Stack";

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

// One row of GET /api/stacks/catalog: a stack the viewer reads, who owns it, its state and its scorecard.
export interface CatalogEntry {
  id: string;
  project_id?: string;
  name: string;
  machine: string;
  build_source?: BuildSource;
  owner: string;
  health: CatalogHealth;
  last_deploy: { status: string; at: string } | null;
  open_tickets: number;
  runbooks: number;
  scorecard: { score: number; total: number; failing: ScorecardRule[] };
}
