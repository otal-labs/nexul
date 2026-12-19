import { XIcon } from "lucide-react";
import { Link } from "react-router";

import { releaseTicketKey } from "@nexul/client-core/releases";

import { ActionButton } from "@/components/action/ActionButton";
import { PRChip } from "@/components/ticket/PRChip";
import { useFetchProjects } from "@/hooks/ProjectHooks";
import { useSetTicketRelease } from "@/hooks/ReleaseHooks";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import { ticketPath } from "@/models/Ticket";
import type { ReleaseEntry } from "@/models/Release";

interface ReleaseTicketRowProps {
  entry: ReleaseEntry;
  releaseProjectId: string;
}

// One ticket: its key, title, developer and pull requests, and the way to take it out of the release.
export const ReleaseTicketRow = ({ entry, releaseProjectId }: ReleaseTicketRowProps) => {
  const wsPath = useWorkspacePath();
  const { data: projects } = useFetchProjects();
  const setRelease = useSetTicketRelease();
  const project = projects?.find((p) => p.id === entry.project_id);
  const key = releaseTicketKey(entry, projects);

  return (
    <li className="group flex min-h-11 flex-wrap items-center gap-x-3 gap-y-1 py-2 pr-1 text-sm">
      <span className="w-20 shrink-0 font-mono text-xs text-muted-foreground tabular-nums">{key}</span>
      <Link to={wsPath(ticketPath(entry, project?.prefix))} className="min-w-0 flex-1 basis-48 truncate hover:underline">
        {entry.title}
      </Link>
      {entry.developer && <span className="shrink-0 text-xs text-muted-foreground">{entry.developer}</span>}
      {entry.pull_requests.length > 0 && (
        <span className="flex shrink-0 flex-wrap gap-1.5">
          {entry.pull_requests.map((pr) => (
            <PRChip key={`${pr.owner}/${pr.repo}#${pr.number}`} pr={pr} />
          ))}
        </span>
      )}
      <ActionButton
        permission="tickets:write"
        projectId={releaseProjectId}
        verb="change a release's tickets"
        variant="ghost"
        size="icon"
        icon={XIcon}
        aria-label={`Take ${key || entry.title} out of the release`}
        className="size-7 text-muted-foreground"
        onClick={() => setRelease.mutate({ ticketId: entry.id, releaseId: "" })}
      />
    </li>
  );
};
