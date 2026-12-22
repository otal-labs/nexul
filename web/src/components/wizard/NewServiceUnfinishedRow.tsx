import { ChevronRight } from "lucide-react";

import type { NewService } from "@nexul/client-core/newService";

import { wizardCardClass } from "@/components/wizard/WizardCardList";
import { cn } from "@/lib/utils";
import { currentStep, newServiceStepLabels } from "@/models/NewService";

interface NewServiceUnfinishedRowProps {
  run: NewService;
  onOpen: () => void;
}

export const NewServiceUnfinishedRow = ({ run, onOpen }: NewServiceUnfinishedRowProps) => {
  const step = currentStep(run);
  return (
    <li>
      <button type="button" onClick={onOpen} className={cn(wizardCardClass, "flex w-full items-center gap-3 px-4 py-3 text-left")}>
        <span className="min-w-0 flex-1">
          <span className="block truncate text-sm font-medium">{run.answers.owner}/{run.answers.name}</span>
          {step && <span className="block text-sm text-muted-foreground">{step.status === "failed" ? "Stopped at" : "Next is"} {newServiceStepLabels[step.kind].toLowerCase()}</span>}
        </span>
        <ChevronRight className="size-4 shrink-0 text-muted-foreground" aria-hidden />
      </button>
    </li>
  );
};
