import { BellOffIcon } from "lucide-react";
import { Link } from "react-router";

import { EmptyState } from "@/components/EmptyState";
import { Button } from "@/components/ui/button";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import type { Notification } from "@/models/Notification";

// A destination switched off after its sends kept failing opens where it can be fixed and switched back on.
export const DestinationNoticeDetail = ({ notification }: { notification: Notification }) => {
  const wsPath = useWorkspacePath();
  return (
    <EmptyState
      icon={BellOffIcon}
      title={notification.subject_title}
      message="Its last sends say why. Fix the URL, send a test, then switch it back on."
      action={
        <Button asChild size="sm">
          <Link to={wsPath("/configuration/notifications")}>Open notifications</Link>
        </Button>
      }
    />
  );
};
