import { useState } from "react";

import { ActionButton } from "@/components/action/ActionButton";
import { EmptyRow } from "@/components/EmptyRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { PipelineDialog } from "@/components/pipeline/PipelineDialog";
import { PipelineRow } from "@/components/pipeline/PipelineRow";
import { useFetchPipelines } from "@/hooks/PipelineHooks";
import { useWorkspaceStore } from "@/stores/workspaceStore";

// The workspace's pipelines, under the ticket plays they are made of.
export const PipelinesSection = () => {
  const workspaceId = useWorkspaceStore((s) => s.selectedWorkspaceId);
  const { data: pipelines, error, isPending } = useFetchPipelines(workspaceId);
  const [creating, setCreating] = useState(false);

  return (
    <section aria-labelledby="pipelines" className="pt-10">
      <div className="flex flex-wrap items-start justify-between gap-3 px-4 pb-3">
        <div className="min-w-0">
          <h2 id="pipelines" className="text-base font-semibold">
            Pipelines
          </h2>
          <p className="text-sm text-muted-foreground">Ticket plays in a fixed order, with gates where a person approves the work or sends it back. Start one from a ticket.</p>
        </div>
        <ActionButton permission="plays:write" verb="create pipelines" variant="outline" onClick={() => setCreating(true)}>
          New pipeline
        </ActionButton>
      </div>
      <div className="border-y border-border">
        {isPending && <LoadingDisplay label="Loading pipelines…" />}
        {error && <ErrorDisplay error={error} title="Couldn't load pipelines." />}
        {pipelines && pipelines.length === 0 && <EmptyRow>No pipelines yet.</EmptyRow>}
        {pipelines && pipelines.length > 0 && (
          <ul className="divide-y divide-border">
            {pipelines.map((p) => (
              <PipelineRow key={p.id} pipeline={p} />
            ))}
          </ul>
        )}
      </div>
      {creating && <PipelineDialog workspaceId={workspaceId} onClose={() => setCreating(false)} />}
    </section>
  );
};
