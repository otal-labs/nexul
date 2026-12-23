import { useState } from "react";
import type { UseQueryResult } from "@tanstack/react-query";
import type { Control } from "react-hook-form";

import { errorMessage } from "@/api/client";
import { InlineNotice } from "@/components/InlineNotice";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { SettingsHint } from "@/components/settings/SettingsHint";
import { RailpackFields } from "@/components/stack/RailpackFields";
import type { RailpackFormData } from "@/components/stack/railpackForm";
import { Button } from "@/components/ui/button";
import { WizardManualDockerfile } from "@/components/wizard/WizardManualDockerfile";
import { manualCandidate, type BuildPlan } from "@/models/Repository";
import { railpackLanguage } from "@/models/Stack";
import { useProjectWizardStore } from "@/stores/projectWizardStore";

interface WizardRailpackPlanProps {
  control: Control<RailpackFormData>;
  plan: UseQueryResult<BuildPlan | null>;
  repository: string;
  // Whether a step for the variables comes before the first deploy.
  variables: boolean;
}

// A repository with neither file: what Railpack makes of it on the picked machine, each part open to change before the first deploy.
export const WizardRailpackPlan = ({ control, plan, repository, variables }: WizardRailpackPlanProps) => {
  const setCandidate = useProjectWizardStore((s) => s.setCandidate);
  const [naming, setNaming] = useState(false);
  if (naming) return <WizardManualDockerfile onContinue={(path) => setCandidate(manualCandidate(repository, path))} />;
  const found = plan.data;
  return (
    <section aria-label="Build without a Dockerfile" className="space-y-5 border-t border-border pt-5">
      <div className="flex flex-wrap items-start justify-between gap-x-4 gap-y-2">
        <div className="min-w-0">
          <h3 className="text-sm font-medium">Build without a Dockerfile</h3>
          <SettingsHint className="mt-0.5">
            {found?.language ? `Railpack ${found.version} reads this as ${railpackLanguage(found.language)}.` : "Railpack reads the repository on the machine you pick."}
          </SettingsHint>
        </div>
        <Button type="button" variant="ghost" size="sm" className="text-muted-foreground" onClick={() => setNaming(true)}>
          Name a Dockerfile
        </Button>
      </div>
      {plan.isLoading && <LoadingDisplay label="Reading the repository" />}
      {plan.error && <InlineNotice title="Couldn't read the repository">{errorMessage(plan.error)}</InlineNotice>}
      {found?.problem && (
        <InlineNotice tone="warning" title="It doesn't build as it is">
          <p className="max-h-60 overflow-y-auto whitespace-pre-line">{found.problem}</p>
        </InlineNotice>
      )}
      {!plan.isLoading && <RailpackFields control={control} plan={found} variables={variables} />}
    </section>
  );
};
