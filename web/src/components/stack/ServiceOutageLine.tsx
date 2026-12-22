import { XCircle } from "lucide-react";
import { Link } from "react-router";

import type { ServiceOutage } from "@nexul/client-core/episode";

import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import { outageText } from "@/utils/OutageUtility";

interface ServiceOutageLineProps {
  stackId: string;
  outage: ServiceOutage;
}

// Status is an icon in its own hue beside plain text, which opens the outage's own page.
export const ServiceOutageLine = ({ stackId, outage }: ServiceOutageLineProps) => {
  const wsPath = useWorkspacePath();
  return (
    <p className="flex items-center gap-1.5 text-xs text-foreground">
      <XCircle className="size-3.5 shrink-0 text-destructive" aria-hidden />
      <Link to={wsPath(`/stacks/${stackId}/episodes/${outage.id}`)} className="hit-area min-w-0 wrap-anywhere hover:underline hover:underline-offset-2">
        {outageText(outage)}
      </Link>
    </p>
  );
};
