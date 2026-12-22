import { Link } from "react-router";

import { noTestTargetLine } from "@nexul/client-core/ticketEvidence";

import { useAreaAccess } from "@/hooks/AccessHooks";
import { useFetchStacks } from "@/hooks/StackHooks";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";

interface NoTestTargetRowProps {
  projectId: string;
  // Set when a rule names an environment that can't be opened, so adding another rule is not the answer.
  reason?: string | undefined;
}

// Never a fallback to production: say so, and point at the place a separate environment is added.
export const NoTestTargetRow = ({ projectId, reason }: NoTestTargetRowProps) => {
  const canOpenStack = useAreaAccess()?.("stacks") ?? false;
  const wsPath = useWorkspacePath();
  const { data: stacks } = useFetchStacks(projectId);
  const stack = stacks?.find((s) => !s.derived_from);
  return (
    <p role="status" className="mx-2 rounded-lg border border-border px-3 py-2.5 text-xs text-muted-foreground">
      {reason}
      {!reason && noTestTargetLine}
      {!reason && stack && canOpenStack && (
        <>
          {" in "}
          <Link to={wsPath(`/stacks/${stack.id}/settings/branches`)} className="text-foreground underline underline-offset-4">
            {stack.name}
          </Link>
        </>
      )}
      {!reason && "."}
    </p>
  );
};
