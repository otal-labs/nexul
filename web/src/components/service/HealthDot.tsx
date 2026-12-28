import { DeployStatus, type DeployStatus as DeployStatusType } from "@nexul/client-core/deployStates";

import { cn } from "@/lib/utils";

const dotClass: Record<DeployStatusType, string> = {
  [DeployStatus.Pending]: "bg-warning-mark",
  [DeployStatus.Running]: "bg-info",
  [DeployStatus.Healthy]: "bg-success",
  [DeployStatus.Failed]: "bg-destructive",
};

interface HealthDotProps {
  status: DeployStatusType;
  className?: string;
}

// Decorative (aria-hidden): the adjacent badge/text carries the label.
export const HealthDot = ({ status, className }: HealthDotProps) => (
  <span
    aria-hidden
    className={cn(
      "size-2 rounded-full transition-colors duration-150 ease-standard",
      dotClass[status],
      className,
    )}
  />
);
