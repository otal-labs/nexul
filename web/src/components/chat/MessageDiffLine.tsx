import { GitPullRequestIcon } from "lucide-react";
import { Link } from "react-router";

import { showHidden, type DiffLineRef } from "@nexul/client-core/patch";

import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import { cn } from "@/lib/utils";

// The line of a diff a thread message is about, linking to the ticket's Changes tab.
export const MessageDiffLine = ({ line, ticketId, own }: { line: DiffLineRef; ticketId: string; own: boolean }) => {
  const wsPath = useWorkspacePath();
  return (
    <Link
      to={wsPath(`/tickets/${ticketId}/changes`)}
      title={showHidden(line.path)}
      className={cn(
        "flex w-fit max-w-full items-center gap-1.5 rounded-md border border-input px-2 py-0.5 text-xs text-muted-foreground transition-colors duration-150 ease-standard hover:bg-accent hover:text-foreground pointer-coarse:py-2",
        own && "self-end",
      )}
    >
      <GitPullRequestIcon className="size-3.5 shrink-0" aria-hidden />
      <span className="min-w-0 truncate font-mono">
        {showHidden(line.path)}:{line.line}
      </span>
      <span className="shrink-0 font-mono">#{line.number}</span>
    </Link>
  );
};
