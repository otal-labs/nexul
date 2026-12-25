import { LockIcon, MoonIcon } from "lucide-react";

import { ActionButton } from "@/components/action/ActionButton";
import { NoFillBadge } from "@/components/ui/badge";
import { useHasInstancePermission } from "@/hooks/AccessHooks";
import { useFetchExposures } from "@/hooks/DnsHooks";
import { useDeleteStack } from "@/hooks/StackHooks";
import { useConfirmationDialog } from "@/hooks/useConfirmationDialog";
import { useEntityActions } from "@/hooks/useEntityActions";
import { keptRecordsClause } from "@/models/DNS";
import type { BranchDeployment } from "@/models/Stack";

interface BranchDeploymentRowProps {
  deployment: BranchDeployment;
  // The stack it is a copy of is gone, so no push makes it again.
  orphaned?: boolean;
}

export const BranchDeploymentRow = ({ deployment, orphaned = false }: BranchDeploymentRowProps) => {
  const deleteStack = useDeleteStack();
  const { open: confirm } = useConfirmationDialog();
  const readsDns = useHasInstancePermission("dns:read");
  const { data: exposures } = useFetchExposures(readsDns && !!deployment.hostnames?.length);
  const answer = useEntityActions("stack", deployment.derived_from ?? "", !orphaned && !!deployment.derived_from && !!deployment.project_id);

  // A tear-down deletes the branch's own stack, containers and all; the next matching push makes a new one.
  const consequence = orphaned
    ? "The copy is deleted and its containers are removed. Volumes stay on the machine."
    : `Its stack is deleted and its containers are removed. The next push to ${deployment.branch ?? "the branch"} deploys it again.`;
  const tearDown = async () => {
    const ok = await confirm({
      title: `Tear down ${deployment.name}?`,
      message: `${consequence}${keptRecordsClause(exposures, deployment.hostnames ?? [])}`,
      confirmLabel: "Tear down",
    });
    if (ok) deleteStack.mutate(deployment.id);
  };

  return (
    <li className="flex items-center justify-between gap-3 px-3 py-2.5 text-xs">
      <div className="min-w-0 space-y-0.5">
        <p className="truncate font-mono" title={deployment.name}>
          {deployment.name}
        </p>
        <p className="wrap-anywhere font-mono text-muted-foreground">branch {deployment.branch}{orphaned && ` on ${deployment.machine}`}</p>
        {deployment.require_login && (
          <NoFillBadge icon={LockIcon} color="text-muted-foreground">
            Asks for a sign-in
          </NoFillBadge>
        )}
        {deployment.sleep?.asleep && (
          <NoFillBadge icon={MoonIcon} color="text-muted-foreground">
            Asleep
          </NoFillBadge>
        )}
        {deployment.hostnames?.map((hostname) => (
          <a
            key={hostname}
            href={`https://${hostname}`}
            target="_blank"
            rel="noreferrer"
            className="block w-fit max-w-full py-0.5 font-mono wrap-anywhere underline-offset-4 hover:underline"
          >
            {hostname}
          </a>
        ))}
      </div>
      <ActionButton
        permission="stacks:delete"
        projectId={deployment.project_id || undefined}
        answer={answer("stacks:delete")}
        verb="tear down branch deployments"
        variant="ghost"
        size="sm"
        liveClassName="hover:text-destructive"
        onClick={() => void tearDown()}
        loading={deleteStack.isPending}
      >
        Tear down
      </ActionButton>
    </li>
  );
};
