import { WorkflowIcon } from "lucide-react";
import { useState } from "react";

import { pipelineOpen } from "@nexul/client-core/pipelines";

import { ActionButton } from "@/components/action/ActionButton";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { PipelineProgress } from "@/components/pipeline/PipelineProgress";
import { StartPipelineDialog } from "@/components/pipeline/StartPipelineDialog";
import { TicketWorkSection } from "@/components/ticket/TicketWorkSection";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { useAreaAccess } from "@/hooks/AccessHooks";
import { useFetchPipelineRun, useFetchPipelines } from "@/hooks/PipelineHooks";
import { useActionState } from "@/hooks/useActionState";
import type { Ticket } from "@/models/Ticket";
import { useWorkspaceStore } from "@/stores/workspaceStore";

interface TicketPipelineSectionProps {
  ticket: Ticket;
}

// The ticket's newest pipeline and, while none is open, a way to start one; absent while the workspace has none.
export const TicketPipelineSection = ({ ticket }: TicketPipelineSectionProps) => {
  const workspaceId = useWorkspaceStore((s) => s.selectedWorkspaceId);
  const canRead = useAreaAccess()?.("plays") ?? false;
  const { data: pipelines } = useFetchPipelines(workspaceId, canRead);
  const { data: run, error } = useFetchPipelineRun(ticket.id);
  const [picked, setPicked] = useState("");
  const mayStart = useActionState({ permission: "plays:run", projectId: ticket.project_id }).state !== "hidden";
  const startable = mayStart && run !== undefined && !(run && pipelineOpen(run)) && !!pipelines?.length;
  const starting = pipelines?.find((p) => p.id === picked);
  if (!run && !startable && !error) return null;

  return (
    <TicketWorkSection title="Pipeline">
      {error && <ErrorDisplay error={error} title="Couldn't load the pipeline." />}
      {run && <PipelineProgress run={run} projectId={ticket.project_id} />}
      {startable && (
        <div className="px-2">
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <ActionButton permission="plays:run" projectId={ticket.project_id} verb="run plays" variant="outline" size="sm" className="h-7 text-xs" icon={WorkflowIcon}>
                Start a pipeline
              </ActionButton>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="start" className="w-64">
              {pipelines.map((p) => (
                <DropdownMenuItem key={p.id} onSelect={() => setPicked(p.id)}>
                  <span className="truncate">{p.name}</span>
                </DropdownMenuItem>
              ))}
            </DropdownMenuContent>
          </DropdownMenu>
          {starting && <StartPipelineDialog pipeline={starting} ticketId={ticket.id} onClose={() => setPicked("")} />}
        </div>
      )}
    </TicketWorkSection>
  );
};
