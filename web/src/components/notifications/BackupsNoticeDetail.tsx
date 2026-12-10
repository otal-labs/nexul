import { DatabaseBackupIcon } from "lucide-react";
import { Link } from "react-router";

import { EmptyState } from "@/components/EmptyState";
import { Button } from "@/components/ui/button";
import type { Notification } from "@/models/Notification";

// The notice's title says what happened to a backup or a restore; the button opens the card that shows the rest.
export const BackupsNoticeDetail = ({ notification }: { notification: Notification }) => (
  <EmptyState
    icon={DatabaseBackupIcon}
    title={notification.subject_title}
    message="The Backups card lists every backup with its state, and is where one is taken or restored."
    action={
      <Button asChild size="sm">
        <Link to="/settings/instance#backups">Open backups</Link>
      </Button>
    }
  />
);
