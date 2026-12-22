import type { ReactNode } from "react";
import { FileTextIcon } from "lucide-react";
import { Link } from "react-router";

import type { Runbook } from "@nexul/client-core/deployStates";

import { useWorkspacePath } from "@/hooks/useWorkspacePath";

interface StackRunbookRowProps {
  runbook: Runbook;
  // The row's own action (Settings' Remove), kept outside the link so the two never nest.
  children?: ReactNode;
}

// The doc opens in its editor; the runbook is only ever text there, so a step runs through its own action.
export const StackRunbookRow = ({ runbook, children }: StackRunbookRowProps) => {
  const wsPath = useWorkspacePath();
  return (
    <li className="flex min-w-0 items-center gap-1 py-1">
      <Link
        to={wsPath(`/docs/${runbook.doc_id}`)}
        className="-mx-2 flex min-w-0 flex-1 items-start gap-3 rounded-md px-2 py-2 transition-colors duration-150 ease-standard hover:bg-accent"
      >
        <FileTextIcon className="mt-0.5 size-4 shrink-0 text-muted-foreground" aria-hidden />
        <span className="min-w-0 flex-1 space-y-0.5">
          <span className="block truncate text-sm font-medium text-foreground">{runbook.title}</span>
          {runbook.snippet && <span className="line-clamp-2 block text-xs text-pretty text-muted-foreground">{runbook.snippet}</span>}
        </span>
      </Link>
      {children}
    </li>
  );
};
