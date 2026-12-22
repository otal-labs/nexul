import { CircleCheck, CircleDashed, CircleX, type LucideIcon } from "lucide-react";

import { NoFillBadge } from "@/components/ui/badge";
import { CheckState, type CheckRun, type CheckState as CheckStateType } from "@/models/CodeReview";

const iconByState: Record<Exclude<CheckStateType, "none">, LucideIcon> = {
  [CheckState.Pending]: CircleDashed,
  [CheckState.Passing]: CircleCheck,
  [CheckState.Failing]: CircleX,
};

const colorByState: Record<Exclude<CheckStateType, "none">, string> = {
  [CheckState.Pending]: "text-info",
  [CheckState.Passing]: "text-success",
  [CheckState.Failing]: "text-destructive",
};

const isFailed = (run: CheckRun) =>
  run.status === "completed" && !["success", "neutral", "skipped"].includes(run.conclusion ?? "");

interface ChecksBadgeProps {
  checks: CheckStateType;
  runs: readonly CheckRun[];
}

// Failing links to the first failed run on its git host, since that is where its log is.
export const ChecksBadge = ({ checks, runs }: ChecksBadgeProps) => {
  if (checks === CheckState.None) return null;
  const badge = (
    <NoFillBadge icon={iconByState[checks]} color={colorByState[checks]}>
      checks {checks}
    </NoFillBadge>
  );
  const failed = checks === CheckState.Failing ? runs.find(isFailed) : undefined;
  if (!failed?.html_url) return badge;
  return (
    <a href={failed.html_url} target="_blank" rel="noreferrer" title={`${failed.name} failed`} className="hover:underline">
      {badge}
    </a>
  );
};
