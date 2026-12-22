import { useNavigate } from "react-router";

import { Button } from "@/components/ui/button";
import { useWizardDoor } from "@/hooks/useWizardStepOrder";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import { useProjectWizardStore } from "@/stores/projectWizardStore";

// The way out of a repository for a service nobody writes, on every step the add door can open on.
export const TemplateDoorLink = () => {
  const navigate = useNavigate();
  const wsPath = useWorkspacePath();
  const door = useWizardDoor();
  const projectId = useProjectWizardStore((s) => s.projectId);
  if (door !== "add" || !projectId) return null;
  return (
    <Button type="button" variant="ghost" className="text-muted-foreground" onClick={() => void navigate(wsPath(`/wizard/project/template?project=${projectId}`))}>
      Start from a template
    </Button>
  );
};
