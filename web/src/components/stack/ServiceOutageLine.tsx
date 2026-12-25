import { TriangleAlert, XCircle } from "lucide-react";
import { Link } from "react-router";

import type { DegradedEpisode, ServiceOutage } from "@nexul/client-core/episode";

import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import { degradedText, outageText } from "@/utils/OutageUtility";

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

// The same line for a container that runs while its healthcheck fails.
export const ServiceDegradedLine = ({ stackId, episode }: { stackId: string; episode: DegradedEpisode }) => {
  const wsPath = useWorkspacePath();
  return (
    <p className="flex items-start gap-1.5 text-xs text-foreground">
      <TriangleAlert className="mt-px size-3.5 shrink-0 text-warning-mark" aria-hidden />
      <Link to={wsPath(`/stacks/${stackId}/episodes/${episode.id}`)} className="hit-area line-clamp-2 min-w-0 wrap-anywhere hover:underline hover:underline-offset-2">
        {degradedText(episode)}
      </Link>
    </p>
  );
};
