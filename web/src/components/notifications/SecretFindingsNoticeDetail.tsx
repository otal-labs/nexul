import { KeyRoundIcon } from "lucide-react";
import { Link } from "react-router";

import { EmptyState } from "@/components/EmptyState";
import { Button } from "@/components/ui/button";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import type { Notification } from "@/models/Notification";

// The notice counts what a push added; the repository's findings name where, to who may see them.
export const SecretFindingsNoticeDetail = ({ notification }: { notification: Notification }) => {
  const wsPath = useWorkspacePath();
  return (
    <EmptyState
      icon={KeyRoundIcon}
      title={notification.subject_title}
      message="A pushed secret stays in git history after the line is removed. Revoke it where it was issued, then dismiss its finding."
      action={
        <Button asChild size="sm">
          <Link to={wsPath(`/projects/${notification.subject_id}/settings/repositories`)}>Open repositories</Link>
        </Button>
      }
    />
  );
};
