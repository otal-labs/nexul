import { Link } from "react-router";

import { formatShortAgo } from "@/components/doc/docTime";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import { cn } from "@/lib/utils";
import type { ShippedDeploy } from "@nexul/client-core/shipped";
import { deployPath } from "@/models/Stack";
import { formatFullTime } from "@/utils/TimeUtility";

// A deploy that ended: its stack, how it ended in words beside the dot, and the commit it built.
export const ShippedDeployRow = ({ deploy }: { deploy: ShippedDeploy }) => {
  const wsPath = useWorkspacePath();
  const failed = deploy.status === "failed";
  return (
    <li>
      <Link
        to={wsPath(deployPath(deploy))}
        className="-mx-2 flex gap-2.5 rounded-md px-2 py-2 text-row transition-colors duration-150 ease-standard hover:bg-accent inset-focus"
      >
        <span className="flex h-lh w-4 shrink-0 items-center justify-center">
          <span aria-hidden className={cn("size-2 rounded-full", failed ? "bg-destructive" : "bg-success")} />
        </span>
        <span className="min-w-0 flex-1">
          <span className="flex items-baseline gap-1.5">
            <span dir="auto" title={deploy.stack_name} className="truncate font-medium text-foreground">
              {deploy.stack_name}
            </span>
            <span title={`Deployed ${formatFullTime(deploy.at)}`} className="ml-auto shrink-0 pl-3 font-mono text-micro text-muted-foreground tabular-nums">
              {formatShortAgo(deploy.at)}
            </span>
          </span>
          <span className="block truncate text-xs text-muted-foreground">
            {failed ? "Deploy failed" : "Deployed"}
            {deploy.commit_sha && <span className="font-mono"> · {deploy.commit_sha.slice(0, 7)}</span>}
            {deploy.ref && <span className="font-mono"> · {deploy.ref}</span>}
          </span>
        </span>
      </Link>
    </li>
  );
};
