import { CheckCircle2, XCircle } from "lucide-react";

import { KEPT_FROM_EARLIER, keptFromEarlier, stepTiming, type AutomationRunStep } from "@nexul/client-core/automationRun";

import { AutomationStepStatus } from "@/enums/Automation";
import { cn } from "@/lib/utils";

interface AutomationRunStepListProps {
  runId: string;
  steps: AutomationRunStep[];
}

// One row per durable step in the order it started; a step an earlier delivery of the event finished says so.
export const AutomationRunStepList = ({ runId, steps }: AutomationRunStepListProps) => (
  <section aria-label="Steps" className="space-y-2">
    <h3 className="font-mono text-xs text-muted-foreground uppercase">Steps</h3>
    <ol className="divide-y divide-border rounded-md border border-border">
      {steps.map((step) => {
        const done = step.status === AutomationStepStatus.Done;
        const Icon = done ? CheckCircle2 : XCircle;
        return (
          <li key={step.name} className="grid grid-cols-[auto_minmax(0,1fr)_auto] items-start gap-x-3 px-3 py-2 font-mono text-xs">
            <Icon aria-label={done ? "Done" : "Failed"} className={cn("mt-0.5 size-3.5", done ? "text-success" : "text-destructive")} />
            <span className="min-w-0 break-words">
              {step.name}
              {step.error && <span className="block text-destructive">{step.error}</span>}
              {keptFromEarlier(step, runId) && <span className="block text-muted-foreground">{KEPT_FROM_EARLIER}</span>}
            </span>
            <span className="text-right text-muted-foreground tabular-nums">{stepTiming(step)}</span>
          </li>
        );
      })}
    </ol>
  </section>
);
