import { GaugeIcon } from "lucide-react";
import { Link } from "react-router";

import { EmptyState } from "@/components/EmptyState";
import { Button } from "@/components/ui/button";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import { agentTabPath } from "@/models/Agent";
import type { Notification } from "@/models/Notification";

// A cap notice opens on what happened; Limits on the Agent page raises or removes the cap.
export const RunCapsNoticeDetail = ({ notification }: { notification: Notification }) => {
  const wsPath = useWorkspacePath();
  return (
    <EmptyState
      icon={GaugeIcon}
      title={notification.subject_title}
      message="Runs people start are never capped. Raise or remove the cap under Limits on the Agent page."
      action={
        <Button asChild size="sm">
          <Link to={wsPath(agentTabPath("ticket"))}>Open Agent</Link>
        </Button>
      }
    />
  );
};
