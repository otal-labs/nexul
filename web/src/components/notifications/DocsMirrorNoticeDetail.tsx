import { GitBranchIcon } from "lucide-react";
import { Link } from "react-router";

import { EmptyState } from "@/components/EmptyState";
import { Button } from "@/components/ui/button";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import type { Notification } from "@/models/Notification";

// A failed push may be the one that removes a doc restricted since, so the notice leads to the card that retries it.
export const DocsMirrorNoticeDetail = ({ notification }: { notification: Notification }) => {
  const wsPath = useWorkspacePath();
  return (
    <EmptyState
      icon={GitBranchIcon}
      title={notification.subject_title}
      message="Until a push lands, the repository keeps the docs it last received, including any restricted since. Fix the cause, then push again."
      action={
        <Button asChild size="sm">
          <Link to={wsPath(`/projects/${notification.subject_id}/settings/repositories`)}>Open Docs in git</Link>
        </Button>
      }
    />
  );
};
