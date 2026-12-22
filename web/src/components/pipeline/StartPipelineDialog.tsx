import { HandIcon, LaptopIcon } from "lucide-react";

import { pipelineGateDecides, pipelineStepName, type Pipeline } from "@nexul/client-core/pipelines";

import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { useStartPipeline } from "@/hooks/PipelineHooks";

interface StartPipelineDialogProps {
  pipeline: Pipeline;
  ticketId: string;
  onClose: () => void;
}

// What the press agrees to: every step in order, whose computer each play runs on and who decides each gate. It sends the
// revision shown, so a list that changed under the dialog is refused, and shows as it is now, instead of started.
export const StartPipelineDialog = ({ pipeline, ticketId, onClose }: StartPipelineDialogProps) => {
  const start = useStartPipeline(ticketId, pipeline.workspace_id);
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{`Start ${pipeline.name}`}</DialogTitle>
          <DialogDescription>You agree to each play below running once as you, on your own computers, with your tokens.</DialogDescription>
        </DialogHeader>
        <ol aria-label={`Steps of ${pipeline.name}`} className="max-h-[50vh] divide-y divide-border overflow-y-auto rounded-md border border-border">
          {pipeline.steps.map((step, i) => (
            <li key={i} className="flex min-w-0 items-center gap-3 px-3 py-2">
              <span className="w-5 shrink-0 font-mono text-xs text-muted-foreground tabular-nums">{i + 1}</span>
              {step.kind === "play" && <LaptopIcon aria-hidden className="size-4 shrink-0 text-muted-foreground" />}
              {step.kind === "gate" && <HandIcon aria-hidden className="size-4 shrink-0 text-info" />}
              <div className="min-w-0">
                <p className="truncate text-sm">{pipelineStepName(step)}</p>
                <p className="text-xs text-muted-foreground">{step.kind === "play" ? "Runs on your computer" : `Waits: ${pipelineGateDecides(step)}`}</p>
              </div>
            </li>
          ))}
        </ol>
        <DialogFooter>
          <Button type="button" variant="outline" onClick={onClose}>
            Cancel
          </Button>
          <Button type="button" disabled={start.isPending} onClick={() => start.mutate({ id: pipeline.id, rev: pipeline.rev }, { onSuccess: onClose })}>
            Start on my computer
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
};
