import { MailXIcon } from "lucide-react";
import { Link } from "react-router";

import { EmptyState } from "@/components/EmptyState";
import { Button } from "@/components/ui/button";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import type { Notification } from "@/models/Notification";

// The notice names the cap a project's mail reached; the Mail card counts what the hour dropped.
export const MailNoticeDetail = ({ notification }: { notification: Notification }) => {
  const wsPath = useWorkspacePath();
  return (
    <EmptyState
      icon={MailXIcon}
      title={notification.subject_title}
      message="Dropped mail is not kept. If a known sender is being drowned out, turn the address off and on for a new one."
      action={
        <Button asChild size="sm">
          <Link to={wsPath(`/projects/${notification.subject_id}/settings/general#mail`)}>Open mail settings</Link>
        </Button>
      }
    />
  );
};
