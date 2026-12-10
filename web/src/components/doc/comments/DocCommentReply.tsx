import { personLabel } from "@nexul/client-core/person";

import { formatUpdatedAgo } from "@/components/doc/docTime";
import { usePersonLookup } from "@/hooks/PeopleHooks";
import type { Message } from "@/models/Chat";
import { useWorkspaceStore } from "@/stores/workspaceStore";

// One line of a comment's thread: who, when, and what they said.
export const DocCommentReply = ({ message }: { message: Message }) => {
  const person = usePersonLookup(useWorkspaceStore((s) => s.selectedWorkspaceId))(message.author_id);
  return (
    <li className="space-y-0.5">
      <p className="flex items-baseline gap-1.5 text-xs text-muted-foreground">
        <span className="truncate font-medium text-foreground">{personLabel(person)}</span>
        <time dateTime={message.created_at}>{formatUpdatedAgo(message.created_at)}</time>
      </p>
      <p className="text-sm break-words whitespace-pre-wrap">{message.body}</p>
    </li>
  );
};
