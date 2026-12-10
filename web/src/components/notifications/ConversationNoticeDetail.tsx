import { MessageCircleQuestionIcon } from "lucide-react";
import { Link } from "react-router";

import { EmptyState } from "@/components/EmptyState";
import { Button } from "@/components/ui/button";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import type { Notification } from "@/models/Notification";

// An agent's question opens on what waits; the conversation holds Let my Agent answer and Decline.
export const ConversationNoticeDetail = ({ notification }: { notification: Notification }) => {
  const wsPath = useWorkspacePath();
  return (
    <EmptyState
      icon={MessageCircleQuestionIcon}
      title={notification.subject_title}
      message="Nothing runs until you agree. Your Agent answers on your computer, with your access."
      action={
        <Button asChild size="sm">
          <Link to={wsPath(`/chat/${notification.subject_id}`)}>Open the conversation</Link>
        </Button>
      }
    />
  );
};
