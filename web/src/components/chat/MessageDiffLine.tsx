import { GitPullRequestIcon } from "lucide-react";
import { Link } from "react-router";

import { showHidden, type DiffLineRef } from "@nexul/client-core/patch";

import { useFetchTicket } from "@/hooks/TicketHooks";
import { useActionState } from "@/hooks/useActionState";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import { cn } from "@/lib/utils";

const chipClass = "flex w-fit max-w-full items-center gap-1.5 rounded-md border border-input px-2 py-0.5 text-xs text-muted-foreground pointer-coarse:py-2";

interface MessageDiffLineProps {
  line: DiffLineRef;
  ticketId: string;
  own: boolean;
}

// The line of a diff a thread message is about. It links to the ticket's Changes tab for whoever may read the source code,
// and names the line for everyone else who reads the thread.
export const MessageDiffLine = ({ line, ticketId, own }: MessageDiffLineProps) => {
  const wsPath = useWorkspacePath();
  const { data: ticket } = useFetchTicket(ticketId);
  const readsCode = useActionState({ permission: "repos:code", projectId: ticket?.project_id }).state === "live";
  const path = showHidden(line.path);
  const face = (
    <>
      <GitPullRequestIcon className="size-3.5 shrink-0" aria-hidden />
      <span className="min-w-0 truncate font-mono">
        {path}:{line.line}
      </span>
      <span className="shrink-0 font-mono">#{line.number}</span>
    </>
  );
  return (
    <>
      {readsCode && (
        <Link
          to={wsPath(`/tickets/${ticketId}/changes`)}
          title={path}
          className={cn(chipClass, "transition-colors duration-150 ease-standard hover:bg-accent hover:text-foreground", own && "self-end")}
        >
          {face}
        </Link>
      )}
      {!readsCode && (
        <span title={path} className={cn(chipClass, own && "self-end")}>
          {face}
        </span>
      )}
    </>
  );
};
