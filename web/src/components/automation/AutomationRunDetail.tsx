import type { AutomationRun } from "@nexul/client-core/automationRun";

import { AutomationRunLogView } from "@/components/automation/AutomationRunLogView";
import { AutomationRunStepList } from "@/components/automation/AutomationRunStepList";

interface AutomationRunDetailProps {
  run: Pick<AutomationRun, "id" | "error" | "steps" | "logs">;
}

// What one run did: its error, its steps and its logs.
export const AutomationRunDetail = ({ run }: AutomationRunDetailProps) => (
  <div className="space-y-4">
    {run.error && (
      <p className="rounded-r-md border-l-2 border-destructive bg-destructive/5 px-3 py-2 font-mono text-xs whitespace-pre-wrap break-words">{run.error}</p>
    )}
    {run.steps && run.steps.length > 0 && <AutomationRunStepList runId={run.id} steps={run.steps} />}
    <AutomationRunLogView logs={run.logs} />
  </div>
);
