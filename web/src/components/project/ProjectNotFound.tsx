import { Link } from "react-router";

import { EmptyState } from "@/components/EmptyState";
import { Button } from "@/components/ui/button";
import { useAreaAccess } from "@/hooks/AccessHooks";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";

export const ProjectNotFound = () => {
  const canOpenBoard = useAreaAccess()?.("tickets") ?? false;
  const wsPath = useWorkspacePath();
  return (
    <EmptyState
      title="Project not found"
      action={
        canOpenBoard && (
          <Button asChild size="sm">
            <Link to={wsPath("/board")}>Go to your board</Link>
          </Button>
        )
      }
    />
  );
};
