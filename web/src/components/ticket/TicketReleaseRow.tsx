import { CheckIcon, PackageIcon } from "lucide-react";
import { useState } from "react";
import { Link } from "react-router";

import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { PropertyRowTrigger } from "@/components/ticket/PropertyRowTrigger";
import { menuItemClass } from "@/components/ticket/ticketFormPillStyles";
import { rowIconClass, rowLabelClass, rowValueClass } from "@/components/ticket/ticketPropertyRowStyle";
import { useFetchProjects } from "@/hooks/ProjectHooks";
import { useFetchReleases, useFetchTicketRelease, useSetTicketRelease } from "@/hooks/ReleaseHooks";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import { cn } from "@/lib/utils";
import { projectTokenById } from "@/models/Project";
import { releasePath } from "@/models/Release";
import type { Ticket } from "@/models/Ticket";

interface TicketReleaseRowProps {
  ticket: Ticket;
}

// The release a ticket ships in, picked from its own project's live releases; another project's joins from that release.
export const TicketReleaseRow = ({ ticket }: TicketReleaseRowProps) => {
  const [open, setOpen] = useState(false);
  const wsPath = useWorkspacePath();
  const { data: current } = useFetchTicketRelease(ticket.id);
  const { data: releases } = useFetchReleases(open ? ticket.project_id : undefined);
  const { data: projects } = useFetchProjects();
  const setRelease = useSetTicketRelease();
  const name = current?.name ?? "No release";

  const pick = (releaseId: string) => {
    setOpen(false);
    if (releaseId === (current?.id ?? "")) return;
    setRelease.mutate({ ticketId: ticket.id, releaseId });
  };

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <PropertyRowTrigger projectId={ticket.project_id} verb="change a ticket's release" label={`Release: ${name}`}>
          <span className={rowIconClass}>
            <PackageIcon className="size-3.5" aria-hidden />
          </span>
          <span className={rowLabelClass}>Release</span>
          <span className={cn(rowValueClass, !current && "text-muted-foreground")}>{name}</span>
        </PropertyRowTrigger>
      </PopoverTrigger>
      <PopoverContent align="start" className="w-56 p-1">
        <div className="flex max-h-64 flex-col gap-0.5 overflow-y-auto">
          {releases?.items.map((release) => (
            <button key={release.id} type="button" className={menuItemClass} onClick={() => pick(release.id)}>
              <span className="min-w-0 flex-1 truncate">{release.name}</span>
              {release.date && <span className="shrink-0 font-mono text-xs text-muted-foreground tabular-nums">{release.date}</span>}
              {release.id === current?.id && <CheckIcon className="size-3.5 shrink-0 text-muted-foreground" aria-hidden />}
            </button>
          ))}
          {current && (
            <Link
              className={cn(menuItemClass, "text-muted-foreground")}
              to={wsPath(releasePath(projectTokenById(projects ?? [], current.project_id), current.id))}
              onClick={() => setOpen(false)}
            >
              Open {current.name}
            </Link>
          )}
          <button type="button" className={cn(menuItemClass, "text-muted-foreground")} onClick={() => pick("")}>
            No release
          </button>
        </div>
      </PopoverContent>
    </Popover>
  );
};
