import type { NewServiceAnswers, NewServicePlan } from "@nexul/client-core/newService";

import { errorMessage } from "@/api/client";
import { InlineNotice } from "@/components/InlineNotice";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { settingsListClass } from "@/components/settings/SettingsRow";
import { Button } from "@/components/ui/button";
import { NewServiceAccessNotice } from "@/components/wizard/NewServiceAccessNotice";
import { WizardFooter } from "@/components/wizard/WizardFooter";
import { useFetchNewServicePlan } from "@/hooks/NewServiceHooks";
import { newServiceStepLabels } from "@/models/NewService";

interface NewServiceReviewStepProps {
  projectId: string;
  answers: NewServiceAnswers;
  busy: boolean;
  onMake: () => void;
  onBack: () => void;
}

// The notice above the list already says who gives the missing permission, so its row doesn't say it again.
const blockedOf = (plan: NewServicePlan, step: NewServicePlan["steps"][number]) =>
  step.kind === "repository" && plan.account && plan.account.access !== "ready" ? undefined : step.blocked;

// What will be made, asked of the server without making it. Nothing exists until Make it.
export const NewServiceReviewStep = ({ projectId, answers, busy, onMake, onBack }: NewServiceReviewStepProps) => {
  const { data: plan, error, isPending, isFetching } = useFetchNewServicePlan(projectId, answers);

  return (
    <div className="space-y-5">
      {isPending && <LoadingDisplay />}
      {error && <InlineNotice title="It can't be made like this">{errorMessage(error)}</InlineNotice>}
      {plan?.account && <NewServiceAccessNotice account={plan.account} />}
      {plan && !error && (
        <ul className={settingsListClass} aria-label="What will be made">
          {plan.steps.map((step) => {
            const blocked = blockedOf(plan, step);
            return (
              <li key={step.kind} className="space-y-1 py-3">
                <div className="flex flex-wrap gap-x-4">
                  <span className="w-24 shrink-0 text-sm text-muted-foreground">{newServiceStepLabels[step.kind]}</span>
                  <span className="min-w-0 flex-1 text-sm font-medium wrap-anywhere">{step.makes}</span>
                </div>
                {blocked && <p className="text-xs text-pretty wrap-anywhere text-destructive">{blocked}</p>}
              </li>
            );
          })}
        </ul>
      )}
      {plan && plan.notes.length > 0 && (
        <ul className="space-y-1 text-xs text-pretty text-muted-foreground" aria-label="Notes">
          {plan.notes.map((note) => <li key={note}>{note}</li>)}
        </ul>
      )}
      <WizardFooter onBack={onBack}>
        <Button type="button" loading={busy} disabled={!plan || !!error || plan.blocked || isFetching || busy} onClick={onMake}>
          Make it
        </Button>
      </WizardFooter>
    </div>
  );
};
