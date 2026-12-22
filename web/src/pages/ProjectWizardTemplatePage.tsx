import { Navigate, useNavigate, useSearchParams } from "react-router";

import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { ShowcaseSurface } from "@/components/showcase/ShowcaseSurface";
import { Button } from "@/components/ui/button";
import { TemplatePickStep } from "@/components/wizard/TemplatePickStep";
import { TemplateRail } from "@/components/wizard/TemplateRail";
import { TemplateSettingsStep } from "@/components/wizard/TemplateSettingsStep";
import { WizardShell } from "@/components/wizard/WizardShell";
import { WizardStepHeader } from "@/components/wizard/WizardStepHeader";
import { useFetchServiceTemplates } from "@/hooks/StackHooks";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";

// The template door: a stack from a compose file bundled with the server, with no repository. The URL holds the project and the pick.
export const ProjectWizardTemplatePage = () => {
  const navigate = useNavigate();
  const wsPath = useWorkspacePath();
  const [searchParams, setSearchParams] = useSearchParams();
  const { data: templates, isPending, error } = useFetchServiceTemplates();
  const projectId = searchParams.get("project");
  const template = templates?.find((t) => t.id === searchParams.get("template"));
  if (!projectId) return <Navigate to={wsPath("/")} replace />;
  const repositoryPath = wsPath(`/wizard/project/repository?project=${projectId}&add=1`);
  const pick = (id?: string) => setSearchParams({ project: projectId, ...(id && { template: id }) });

  return (
    <ShowcaseSurface quiet>
      <WizardShell
        rail={<TemplateRail picked={template?.title} onPick={() => pick()} />}
        exit={
          <Button variant="ghost" size="sm" className="-mr-2 h-7 px-2 text-muted-foreground" onClick={() => void navigate(wsPath("/"))}>
            Exit
          </Button>
        }
      >
        <WizardStepHeader
          title={template ? template.title : "Which service?"}
          lead={template ? template.description : "Each is a compose file that ships with Nexul and deploys without a repository."}
        />
        <div className="mt-8">
          {isPending && <LoadingDisplay />}
          {error && <ErrorDisplay error={error} title="Couldn't load the templates." />}
          {templates && !template && <TemplatePickStep templates={templates} onPick={pick} onBack={() => void navigate(repositoryPath)} />}
          {template && <TemplateSettingsStep key={template.id} template={template} projectId={projectId} onBack={() => pick()} />}
        </div>
      </WizardShell>
    </ShowcaseSurface>
  );
};
