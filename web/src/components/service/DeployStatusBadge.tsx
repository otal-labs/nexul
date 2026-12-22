import { DeployStatus, type DeployStatus as DeployStatusType } from "@nexul/client-core/deployStates";
import { deployOutcome } from "@nexul/client-core/deployOutcome";
import { CheckCircle2, Clock, Loader2, XCircle, type LucideIcon } from "lucide-react";

import { NoFillBadge } from "@/components/ui/badge";
import { cn } from "@/lib/utils";

// Colored icon beside the outcome word in plain text, never a filled/tinted chip; semantic tokens carry color instead of background tint.
const config: Record<DeployStatusType, { icon: LucideIcon; color: string; iconClassName?: string; textClassName?: string }> = {
  [DeployStatus.Pending]: { icon: Clock, color: "text-warning" },
  [DeployStatus.Running]: { icon: Loader2, color: "text-info", iconClassName: "animate-spin motion-reduce:animate-none" },
  [DeployStatus.Healthy]: { icon: CheckCircle2, color: "text-success" },
  [DeployStatus.Failed]: { icon: XCircle, color: "text-destructive", textClassName: "text-foreground" },
};

interface DeployStatusBadgeProps {
  status: DeployStatusType;
  className?: string;
}

export const DeployStatusBadge = ({ status, className }: DeployStatusBadgeProps) => {
  const { icon, color, iconClassName, textClassName } = config[status];
  return (
    <NoFillBadge icon={icon} color={color} iconClassName={iconClassName} className={cn(textClassName, className)}>
      {deployOutcome(status)}
    </NoFillBadge>
  );
};
