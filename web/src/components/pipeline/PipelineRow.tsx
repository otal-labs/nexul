import { PencilIcon, Trash2Icon } from "lucide-react";
import { useState } from "react";

import { pipelineStepName, type Pipeline } from "@nexul/client-core/pipelines";

import { ActionButton } from "@/components/action/ActionButton";
import { PipelineDialog } from "@/components/pipeline/PipelineDialog";
import { useDeletePipeline } from "@/hooks/PipelineHooks";
import { useConfirmationDialog } from "@/hooks/useConfirmationDialog";

interface PipelineRowProps {
  pipeline: Pipeline;
}

// One pipeline: its name over its steps in order, a gate marked as one.
export const PipelineRow = ({ pipeline }: PipelineRowProps) => {
  const { open: confirm } = useConfirmationDialog();
  const remove = useDeletePipeline(pipeline.workspace_id, pipeline.id);
  const [editing, setEditing] = useState(false);

  const onDelete = async () => {
    const ok = await confirm({ title: `Delete ${pipeline.name}?`, message: "Tickets it is already going on finish as they started.", confirmLabel: "Delete pipeline" });
    if (ok) remove.mutate();
  };

  return (
    <li className="flex items-center gap-3 px-4 py-2.5">
      <div className="min-w-0 flex-1">
        <p className="truncate text-sm font-medium">{pipeline.name}</p>
        <p className="text-xs text-muted-foreground">
          {pipeline.steps.map((s) => (s.kind === "gate" ? `Gate: ${pipelineStepName(s)}` : pipelineStepName(s))).join(" → ")}
        </p>
      </div>
      <ActionButton permission="plays:write" verb="change pipelines" variant="ghost" size="icon" className="size-8" icon={PencilIcon} aria-label={`Edit ${pipeline.name}`} onClick={() => setEditing(true)} />
      <ActionButton permission="plays:delete" verb="delete pipelines" variant="ghost" size="icon" className="size-8" icon={Trash2Icon} aria-label={`Delete ${pipeline.name}`} disabled={remove.isPending} onClick={() => void onDelete()} />
      {editing && <PipelineDialog workspaceId={pipeline.workspace_id} pipeline={pipeline} onClose={() => setEditing(false)} />}
    </li>
  );
};
