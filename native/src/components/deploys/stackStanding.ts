import { CATALOG_HEALTH_LABEL, type CatalogHealth } from "@nexul/client-core/catalog";
import { DeployStatus } from "@nexul/client-core/deployStates";

import type { StackWithLatestDeploy } from "@/hooks/StackHooks";
import { deployTitle } from "@/models/Stack";

export type Standing = "failing" | "deploying" | "unread" | "healthy" | "undeployed";

export interface StackStanding extends StackWithLatestDeploy {
  standing: Standing;
  // Why it needs a look, in one line; empty for one that doesn't.
  reason: string;
  dot: string;
  // When the deploy the reason names began; a service that is down has no time here to give.
  since: string | undefined;
}

const HEALTH_DOT = { down: "bg-destructive", degraded: "bg-warning-mark" } as const;

// A deploy under way comes first, since what it changes is what the rest would say.
export const stackStanding = (row: StackWithLatestDeploy, health: CatalogHealth | undefined): StackStanding => {
  const { latest } = row;
  const since = latest?.created_at;
  if (latest && (latest.status === DeployStatus.Pending || latest.status === DeployStatus.Running))
    return { ...row, standing: "deploying", reason: `Deploying ${deployTitle(latest)}`, dot: "bg-info", since };
  const ill = health === "down" || health === "degraded" ? health : undefined;
  const failed = latest?.status === DeployStatus.Failed && `Deploy failed · ${deployTitle(latest)}`;
  if (ill || failed)
    return {
      ...row,
      standing: "failing",
      reason: [ill && CATALOG_HEALTH_LABEL[ill], failed || (latest && deployTitle(latest))].filter(Boolean).join(" · "),
      dot: ill && !failed ? HEALTH_DOT[ill] : "bg-destructive",
      since: failed ? since : undefined,
    };
  if (row.unread) return { ...row, standing: "unread", reason: "Its last deploy could not be read", dot: "bg-muted-foreground", since };
  if (!latest) return { ...row, standing: "undeployed", reason: "", dot: "bg-muted-foreground", since };
  return { ...row, standing: "healthy", reason: "", dot: "bg-success", since };
};
