import type { NewService } from "@nexul/client-core/newService";

import { Microheader } from "@/components/Microheader";
import { NewServiceUnfinishedRow } from "@/components/wizard/NewServiceUnfinishedRow";
import { RepositorySearch } from "@/components/wizard/RepositorySearch";
import { WizardCardList } from "@/components/wizard/WizardCardList";
import { WizardFooter } from "@/components/wizard/WizardFooter";
import { currentStep } from "@/models/NewService";

interface NewServicePickStepProps {
  runs: NewService[];
  onPick: (template: string) => void;
  onCarryOn: (id: string) => void;
  onBack: () => void;
}

export const NewServicePickStep = ({ runs, onPick, onCarryOn, onBack }: NewServicePickStepProps) => {
  const unfinished = runs.filter(currentStep);
  return (
    <div className="space-y-8">
      <RepositorySearch templatesOnly label="Search template repositories" onSelect={(repo) => onPick(repo.full_name)} onName={onPick} />
      {unfinished.length > 0 && (
        <section className="space-y-2">
          <Microheader>Not finished</Microheader>
          <WizardCardList aria-label="Not finished">
            {unfinished.map((run) => <NewServiceUnfinishedRow key={run.id} run={run} onOpen={() => onCarryOn(run.id)} />)}
          </WizardCardList>
        </section>
      )}
      <WizardFooter onBack={onBack} />
    </div>
  );
};
