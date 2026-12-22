import { CheckCircle2, Loader2, XCircle, type LucideIcon } from "lucide-react";

import { NoFillBadge } from "@/components/ui/badge";
import { jobRunLabel, type JobRunStatus } from "@/models/StackJob";

const config: Record<JobRunStatus, { icon: LucideIcon; color: string; iconClassName?: string }> = {
  running: { icon: Loader2, color: "text-info", iconClassName: "animate-spin motion-reduce:animate-none" },
  succeeded: { icon: CheckCircle2, color: "text-success" },
  failed: { icon: XCircle, color: "text-destructive" },
};

export const JobRunStatusBadge = ({ status, className }: { status: JobRunStatus; className?: string }) => {
  const { icon, color, iconClassName } = config[status];
  return (
    <NoFillBadge icon={icon} color={color} iconClassName={iconClassName} className={className}>
      {jobRunLabel[status]}
    </NoFillBadge>
  );
};
