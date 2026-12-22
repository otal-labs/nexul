import { useNavigate } from "react-router";

import { Button } from "@/components/ui/button";
import { ActionButton } from "@/components/action/ActionButton";
import { WizardFooter } from "@/components/wizard/WizardFooter";
import { useDeployStack } from "@/hooks/StackHooks";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import { deployPath, type Stack } from "@/models/Stack";

interface TemplateNotDeployedProps {
  stack: Stack;
  reason: string;
}

// The stack was made and its first deploy did not start: this deploys that stack, where the form would try to make a second one.
export const TemplateNotDeployed = ({ stack, reason }: TemplateNotDeployedProps) => {
  const deploy = useDeployStack();
  const navigate = useNavigate();
  const wsPath = useWorkspacePath();

  const again = async () => {
    try {
      const created = await deploy.mutateAsync({ stackId: stack.id });
      await navigate(wsPath(deployPath(created)), { replace: true });
    } catch {
      // The reason surfaces through the hook's toast; the stack is still there to try again.
    }
  };

  return (
    <div role="status" className="space-y-2">
      <p className="text-sm font-medium">{stack.name} was created, but its first deploy did not start.</p>
      <p className="text-sm text-pretty wrap-anywhere text-muted-foreground">{reason}</p>
      <WizardFooter
        skip={
          <Button type="button" variant="ghost" className="text-muted-foreground" onClick={() => void navigate(wsPath(`/stacks/${stack.id}/settings/environment`))}>
            Open the stack
          </Button>
        }
      >
        <ActionButton permission="deploys:write" projectId={stack.project_id} verb="deploy" type="button" loading={deploy.isPending} onClick={() => void again()}>
          Deploy {stack.name}
        </ActionButton>
      </WizardFooter>
    </div>
  );
};
