import type { AutomationRunOutcome } from "@nexul/client-core/automationRun";

// The slice of internal/automations' Automation the phone reads; everything else is edited on the web.
export interface Automation {
  id: string;
  workspace_id: string;
  name: string;
  description: string;
  kind: "default" | "custom";
  enabled: boolean;
  creator_inactive?: boolean;
  subscriptions: string[];
  // Present when its code takes runs by hand, which people start on the web.
  run_inputs?: unknown;
  last_run?: { outcome: AutomationRunOutcome; started_at: string; error?: string } | null;
}

export const automationStateLabel = (a: Automation): string => {
  if (!a.enabled) return "Off";
  return a.creator_inactive ? "Stopped: creator's account not active" : "On";
};
