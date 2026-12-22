import { useState } from "react";
import { Navigate, useNavigate, useSearchParams } from "react-router";

import type { NewService, NewServiceAnswers } from "@nexul/client-core/newService";

import { errorMessage } from "@/api/client";
import { EmptyState } from "@/components/EmptyState";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { ShowcaseSurface } from "@/components/showcase/ShowcaseSurface";
import { Button } from "@/components/ui/button";
import { NewServicePickStep } from "@/components/wizard/NewServicePickStep";
import { NewServiceRail } from "@/components/wizard/NewServiceRail";
import { NewServiceReviewStep } from "@/components/wizard/NewServiceReviewStep";
import { NewServiceRunStep } from "@/components/wizard/NewServiceRunStep";
import { NewServiceSettingsStep } from "@/components/wizard/NewServiceSettingsStep";
import { WizardFooter } from "@/components/wizard/WizardFooter";
import { WizardShell } from "@/components/wizard/WizardShell";
import { WizardStepHeader } from "@/components/wizard/WizardStepHeader";
import {
  useDismissNewService,
  useFetchNewService,
  useFetchNewServiceAccounts,
  useFetchNewServices,
  useFetchTemplateScan,
  useIsNewServiceRunning,
  useRunNewService,
  useStartNewService,
} from "@/hooks/NewServiceHooks";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import { currentStep, type NewServiceFormData } from "@/models/NewService";
import { deployPath } from "@/models/Stack";

interface FlowProps {
  projectId: string;
  onExit: () => void;
}

// A team's own code from a template repository: pick, answer, read what it will make, make it. The URL holds the template
// and the run, so a reload or a second tab opens the same place.
export const ProjectWizardNewServicePage = () => {
  const navigate = useNavigate();
  const wsPath = useWorkspacePath();
  const [searchParams] = useSearchParams();
  const projectId = searchParams.get("project");
  const runId = searchParams.get("run");
  const exit = () => void navigate(wsPath("/"));
  if (!projectId) return <Navigate to={wsPath("/")} replace />;
  return runId ? <RunFlow projectId={projectId} runId={runId} onExit={exit} /> : <FormFlow projectId={projectId} onExit={exit} />;
};

const exitButton = (onExit: () => void) => (
  <Button variant="ghost" size="sm" className="-mr-2 h-7 px-2 text-muted-foreground" onClick={onExit}>
    Exit
  </Button>
);

const FormFlow = ({ projectId, onExit }: FlowProps) => {
  const navigate = useNavigate();
  const wsPath = useWorkspacePath();
  const [searchParams, setSearchParams] = useSearchParams();
  const template = searchParams.get("template");
  const [filled, setFilled] = useState<{ answers: NewServiceAnswers; form: NewServiceFormData } | null>(null);
  const [reviewing, setReviewing] = useState(false);
  const { data: runs } = useFetchNewServices(projectId);
  const start = useStartNewService(projectId);
  const run = useRunNewService(projectId);

  const pick = (name?: string) => {
    setReviewing(false);
    setFilled(null);
    setSearchParams({ project: projectId, ...(name && { template: name }) });
  };
  const make = async (answers: NewServiceAnswers) => {
    try {
      const made = await start.mutateAsync(answers);
      run.mutate(made.id);
      setSearchParams({ project: projectId, run: made.id }, { replace: true });
    } catch {
      // The hook's toast says why; nothing was made, and the review reads the plan again.
    }
  };
  const answers = template && reviewing ? filled?.answers : undefined;
  const stage = answers ? 2 : Number(!!template);

  return (
    <ShowcaseSurface quiet>
      <WizardShell rail={<NewServiceRail template={template} stage={stage} onOpen={(i) => (i === 0 ? pick() : setReviewing(false))} />} exit={exitButton(onExit)}>
        {!template && (
          <>
            <WizardStepHeader title="Which template?" lead="A repository on GitHub marked as a template. Nexul makes a new one from it, then deploys it." />
            <div className="mt-8">
              <NewServicePickStep
                runs={runs ?? []}
                onPick={pick}
                onCarryOn={(id) => setSearchParams({ project: projectId, run: id })}
                onBack={() => void navigate(wsPath(`/wizard/project/template?project=${projectId}`))}
              />
            </div>
          </>
        )}
        {template && !answers && (
          <>
            <WizardStepHeader title="Name it and place it" lead={`From ${template}. You see what will be made before anything is.`} />
            <div className="mt-8">
              <SettingsLoader template={template} projectId={projectId} before={filled?.form ?? null} onBack={() => pick()} onDone={(a, form) => { setFilled({ answers: a, form }); setReviewing(true); }} />
            </div>
          </>
        )}
        {answers && (
          <>
            <WizardStepHeader title="This will be made" lead="In this order. A step that fails stops it there, and you can carry on from it." />
            <div className="mt-8">
              <NewServiceReviewStep projectId={projectId} answers={answers} busy={start.isPending} onMake={() => void make(answers)} onBack={() => setReviewing(false)} />
            </div>
          </>
        )}
      </WizardShell>
    </ShowcaseSurface>
  );
};

interface SettingsLoaderProps {
  template: string;
  projectId: string;
  before: NewServiceFormData | null;
  onDone: (answers: NewServiceAnswers, form: NewServiceFormData) => void;
  onBack: () => void;
}

// The form opens once the template is read and the accounts are known, or says what is missing.
const SettingsLoader = ({ template, projectId, before, onDone, onBack }: SettingsLoaderProps) => {
  const scan = useFetchTemplateScan(template);
  const accounts = useFetchNewServiceAccounts(projectId);
  const error = scan.error ?? accounts.error;
  const ready = scan.data && accounts.data && scan.data.candidates.length > 0 && accounts.data.length > 0;
  return (
    <>
      {!error && (!scan.data || !accounts.data) && <LoadingDisplay />}
      {error && <ErrorDisplay error={error} title={scan.error ? "Couldn't read the template." : "Couldn't read your GitHub accounts."} />}
      {scan.data?.candidates.length === 0 && <EmptyState size="compact" title="Nothing to deploy in it" message={`${template} has no compose file or Dockerfile.`} />}
      {accounts.data?.length === 0 && (
        <EmptyState size="compact" title="No GitHub account to make it in" message="A new repository goes in an account this workspace uses. Attach one of its repositories to a project first." />
      )}
      {ready && <NewServiceSettingsStep template={template} projectId={projectId} scan={scan.data} accounts={accounts.data} before={before} onDone={onDone} onBack={onBack} />}
      {!ready && <WizardFooter onBack={onBack} />}
    </>
  );
};

const titleOf = (run: NewService | undefined, running: boolean) => {
  if (run && !currentStep(run)) return "It's made";
  return running || !run ? "Making it" : "Not finished yet";
};

const RunFlow = ({ projectId, runId, onExit }: FlowProps & { runId: string }) => {
  const navigate = useNavigate();
  const wsPath = useWorkspacePath();
  const { data: run, error } = useFetchNewService(projectId, runId);
  const carryOn = useRunNewService(projectId);
  const dismiss = useDismissNewService(projectId);
  const pressed = useIsNewServiceRunning(runId);
  const running = pressed || !!run?.steps.some((s) => s.status === "running");
  const done = !!run && !currentStep(run);
  const leave = async (to: string) => {
    try {
      await dismiss.mutateAsync(runId);
      await navigate(wsPath(to), { replace: true });
    } catch {
      // The hook's toast says why; the run is still here.
    }
  };

  return (
    <ShowcaseSurface quiet>
      <WizardShell rail={<NewServiceRail template={run?.answers.template ?? null} stage={done ? 4 : 3} />} exit={exitButton(onExit)}>
        <WizardStepHeader title={titleOf(run, running)} lead={run && `${run.answers.owner}/${run.answers.name}, from ${run.answers.template}`} />
        <div className="mt-8">
          {error && <ErrorDisplay error={error} title={errorMessage(error)} />}
          {!run && !error && <LoadingDisplay />}
          {run && (
            <NewServiceRunStep
              run={run}
              running={running}
              onCarryOn={() => carryOn.mutate(run.id)}
              onDismiss={() => void leave("/")}
              onChange={() => void leave(`/wizard/project/new-service?project=${projectId}&template=${encodeURIComponent(run.answers.template)}`)}
              onOpenStack={(id) => void navigate(wsPath(`/stacks/${id}`))}
              onOpenDeploy={(stackId, id) => void navigate(wsPath(deployPath({ id, stack_id: stackId })))}
            />
          )}
        </div>
      </WizardShell>
    </ShowcaseSurface>
  );
};
