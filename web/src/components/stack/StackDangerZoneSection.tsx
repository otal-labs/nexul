import { useNavigate } from "react-router";

import { ActionButton } from "@/components/action/ActionButton";
import { DangerAction, dangerButtonClass, DangerZone } from "@/components/settings/DangerZone";
import { useDeleteStack } from "@/hooks/StackHooks";
import { useConfirmationDialog } from "@/hooks/useConfirmationDialog";
import { useStackActions } from "@/hooks/useStackActions";
import type { StackWithBranches } from "@/models/Stack";
import { leftBehind, type StackDatabase } from "@/models/StackDatabase";

interface StackDangerZoneSectionProps {
  stack: StackWithBranches;
  projectPath: string;
  hostnames: string[];
  // The sentence about the DNS records that stay, from keptRecordsClause.
  keptRecords: string;
  database?: StackDatabase | undefined;
}

// A managed stack's runner removes its containers once it is online; an adopted stack's were started outside Nexul.
const containersClause = (managed: boolean) => {
  if (managed) return "its machine's runner removes its containers, once it is online if it is not now";
  return "its containers keep running, because they were started outside Nexul";
};

export const StackDangerZoneSection = ({ stack, projectPath, hostnames, keptRecords, database }: StackDangerZoneSectionProps) => {
  const navigate = useNavigate();
  const deleteStack = useDeleteStack();
  const { open: confirmDelete } = useConfirmationDialog();
  const answer = useStackActions(stack);

  const onDelete = async () => {
    const releaseClause =
      hostnames.length > 0
        ? `${hostnames.join(", ")} stop routing to it`
        : "its hostnames stop routing to it";
    // The runner refuses a template's first deploy over volumes it did not make, so the name is held until they are removed.
    const templateClause = stack.template ? ` While its volumes are there, a new stack from a template can't be named ${stack.name} on ${stack.machine}.` : "";
    const copies = stack.branch_deployments ?? [];
    const copiesClause = copies.length > 0 ? ` Its branch copies go with it: ${copies.map((copy) => copy.name).join(", ")}.` : "";
    const ok = await confirmDelete({
      message: `The stack is deleted and ${containersClause(stack.managed)}.${copiesClause} Volumes stay on the machine, and ${releaseClause}.${keptRecords}${templateClause}${database ? leftBehind(database) : ""} Deploy history is kept.`,
      title: `Delete ${stack.name}?`,
      confirmLabel: "Delete stack",
    });
    if (!ok) return;
    await deleteStack.mutateAsync(stack.id);
    navigate(projectPath);
  };

  return (
    <DangerZone>
      <DangerAction
        title="Delete stack"
        consequence={`Deletes the stack; ${containersClause(stack.managed)}. Its hostnames stop routing to it. Deploy history is kept.`}
        details={
          hostnames.length > 0 && (
            <ul className="space-y-0.5 pt-1">
              {hostnames.map((hostname) => (
                <li key={hostname} className="font-mono text-xs wrap-anywhere text-muted-foreground">
                  {hostname}
                </li>
              ))}
            </ul>
          )
        }
        action={
          <ActionButton
            permission="stacks:delete"
            projectId={stack.project_id || undefined}
            answer={answer("stacks:delete")}
            variant="outline"
            size="sm"
            liveClassName={dangerButtonClass}
            loading={deleteStack.isPending}
            onClick={() => void onDelete()}
          >
            Delete stack
          </ActionButton>
        }
      />
    </DangerZone>
  );
};
