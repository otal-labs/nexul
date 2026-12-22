import type { NewService, NewServiceStep } from "@nexul/client-core/newService";

import { TickerRow, type CheckOutcome } from "@/components/TickerRow";
import { Button } from "@/components/ui/button";
import { WizardFooter } from "@/components/wizard/WizardFooter";
import { currentStep, newServiceStepLabels } from "@/models/NewService";

interface NewServiceRunStepProps {
  run: NewService;
  running: boolean;
  onCarryOn: () => void;
  // Forgets the run; what it made stays.
  onDismiss: () => void;
  // Back to the form with these answers, offered only while nothing is made.
  onChange: () => void;
  onOpenStack: (stackId: string) => void;
  onOpenDeploy: (stackId: string, deployId: string) => void;
}

const outcomeOf = (step: NewServiceStep): CheckOutcome => {
  if (step.status === "done") return { state: "ok" };
  if (step.status === "running") return { state: "pending" };
  if (step.status === "failed") return { state: "failed", message: step.error ?? "" };
  return { state: "idle" };
};

const detailOf = ({ answers: a }: NewService, kind: NewServiceStep["kind"]): string =>
  ({
    repository: `${a.owner}/${a.name}`,
    attach: "In this project",
    stack: `${a.name} on ${a.machine}`,
    deploy: "Its page shows how it goes",
    hostname: a.hostname ?? "",
  })[kind];

export const NewServiceRunStep = ({ run, running, onCarryOn, onDismiss, onChange, onOpenStack, onOpenDeploy }: NewServiceRunStepProps) => {
  const stopped = !running && currentStep(run);
  const done = !currentStep(run);
  const refOf = (kind: NewServiceStep["kind"]) => run.steps.find((s) => s.kind === kind)?.ref;
  const stackId = refOf("stack");
  const deployId = refOf("deploy");
  const nothingMade = !refOf("repository");

  return (
    <div>
      <ul className="space-y-4" aria-label="Steps">
        {run.steps.map((step) => (
          <TickerRow key={step.kind} label={newServiceStepLabels[step.kind]} why={detailOf(run, step.kind)} outcome={outcomeOf(step)} />
        ))}
      </ul>
      {stopped && !nothingMade && <p className="mt-6 text-sm text-pretty text-muted-foreground">What is ticked stays. Carrying on does the rest with the same answers.</p>}
      <WizardFooter
        skip={
          <>
            {stopped && nothingMade && <Button type="button" variant="ghost" className="text-muted-foreground" onClick={onChange}>Change answers</Button>}
            {stopped && !nothingMade && <Button type="button" variant="ghost" className="text-muted-foreground" onClick={onDismiss}>Dismiss</Button>}
            {done && deployId && stackId && <Button type="button" variant="ghost" className="text-muted-foreground" onClick={() => onOpenStack(stackId)}>Open the stack</Button>}
          </>
        }
      >
        {!done && <Button type="button" loading={running} onClick={onCarryOn}>{running ? "Making it" : "Carry on"}</Button>}
        {done && stackId && (
          <Button type="button" onClick={() => (deployId ? onOpenDeploy(stackId, deployId) : onOpenStack(stackId))}>
            {deployId ? "Watch the deploy" : "Open the stack"}
          </Button>
        )}
      </WizardFooter>
    </div>
  );
};
