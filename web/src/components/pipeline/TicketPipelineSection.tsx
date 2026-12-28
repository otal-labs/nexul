import { pipelineOpen } from "@nexul/client-core/pipelines";

import { ErrorDisplay } from "@/components/ErrorDisplay";
import { PipelineProgress } from "@/components/pipeline/PipelineProgress";
import { StartPipelineMenu } from "@/components/pipeline/StartPipelineMenu";
import { TicketWorkSection } from "@/components/ticket/TicketWorkSection";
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
  const mayStart = useActionState({ permission: "plays:run", projectId: ticket.project_id }).state !== "hidden";
  const startable = mayStart && run !== undefined && !(run && pipelineOpen(run)) && !!pipelines?.length;
  if (!run && !startable && !error) return null;

  return (
    <TicketWorkSection title="Pipeline">
      {error && <ErrorDisplay error={error} title="Couldn't load the pipeline." />}
      {run && <PipelineProgress run={run} projectId={ticket.project_id} />}
      {startable && (
        <StartPipelineMenu pipelines={pipelines} ticket={ticket} />
      )}
    </TicketWorkSection>
  );
};
