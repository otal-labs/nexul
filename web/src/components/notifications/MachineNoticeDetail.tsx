import { HardDriveIcon } from "lucide-react";
import { Link } from "react-router";

import { EmptyState } from "@/components/EmptyState";
import { Button } from "@/components/ui/button";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import type { Notification } from "@/models/Notification";

// A machine's disk notice opens on what happened; the Runners page charts the machine's last day.
export const MachineNoticeDetail = ({ notification }: { notification: Notification }) => {
  const wsPath = useWorkspacePath();
  return (
    <EmptyState
      icon={HardDriveIcon}
      title={notification.subject_title}
      message="The machine's disk and memory over the last day are on the Runners page."
      action={
        <Button asChild size="sm">
          <Link to={wsPath("/runners")}>Open runners</Link>
        </Button>
      }
    />
  );
};
