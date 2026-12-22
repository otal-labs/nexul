import { CheckCircle2Icon, CircleDashedIcon, CirclePauseIcon, HandIcon, LoaderCircleIcon, type LucideIcon } from "lucide-react";
import { useState } from "react";

import { pipelineGateDecides, pipelineStepEntry, pipelineStepName, pipelineStepState, type PipelineEntry, type PipelineRun, type PipelineStep, type PipelineStepState } from "@nexul/client-core/pipelines";

import { TrailDetail } from "@/components/play/TrailDetail";
import { usePersonNamer } from "@/hooks/usePersonNamer";
import { cn } from "@/lib/utils";

const marks: Record<PipelineStepState, { icon: LucideIcon; tone: string; label: string }> = {
  ahead: { icon: CircleDashedIcon, tone: "text-muted-foreground", label: "Not started" },
  running: { icon: LoaderCircleIcon, tone: "text-warning motion-safe:animate-spin", label: "Running" },
  waiting: { icon: HandIcon, tone: "text-info", label: "Waits for a decision" },
  stopped: { icon: CirclePauseIcon, tone: "text-destructive", label: "Stopped" },
  done: { icon: CheckCircle2Icon, tone: "text-success", label: "Done" },
};

const entryLine = (entry: PipelineEntry, run: PipelineRun, nameOf: (id: string) => string): string => {
  const by = entry.by ? nameOf(entry.by) : "Someone";
  if (entry.outcome === "approved") return `${by} approved`;
  if (entry.outcome === "sent_back") return `${by} sent it back to ${pipelineStepName(run.steps[entry.to ?? 0] ?? { kind: "play" })}`;
  return "";
};

interface PipelineStepRowProps {
  run: PipelineRun;
  step: PipelineStep;
  index: number;
}

export const PipelineStepRow = ({ run, step, index }: PipelineStepRowProps) => {
  const nameOf = usePersonNamer();
  const [open, setOpen] = useState(false);
  const state = pipelineStepState(run, index);
  const { icon: Icon, tone, label } = marks[state];
  const entry = pipelineStepEntry(run, index);
  const line = entry && entryLine(entry, run, nameOf);
  const name = pipelineStepName(step);

  return (
    <li className="grid grid-cols-[0.875rem_minmax(0,1fr)] gap-x-2 text-xs">
      <Icon role="img" aria-label={label} className={cn("mt-0.5 size-3.5", tone)} />
      <div className="min-w-0 space-y-0.5">
        <p className={cn("truncate", state === "ahead" ? "text-muted-foreground" : "text-foreground")}>
          {entry?.trail_id && (
            <button type="button" className="underline-offset-4 hover:underline" onClick={() => setOpen(true)}>
              {name}
            </button>
          )}
          {!entry?.trail_id && name}
        </p>
        {step.kind === "gate" && state === "waiting" && <p className="text-muted-foreground">{pipelineGateDecides(step)}</p>}
        {state === "stopped" && run.reason && <p className="wrap-anywhere text-muted-foreground">{run.reason}</p>}
        {line && <p className="text-muted-foreground">{line}</p>}
        {line && entry.note && <p className="border-l border-border pl-2 wrap-anywhere whitespace-pre-wrap text-muted-foreground">{entry.note}</p>}
        {entry?.trail_id && <TrailDetail trailId={open ? entry.trail_id : null} onClose={() => setOpen(false)} />}
      </div>
    </li>
  );
};
