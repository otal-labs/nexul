import { Trash2 } from "lucide-react";

import { formatBytes } from "@nexul/client-core/fileSize";

import { ActionButton } from "@/components/action/ActionButton";
import { InlineNotice } from "@/components/InlineNotice";
import { useRemoveDatabaseLeftover } from "@/hooks/StackDatabaseHooks";
import { useConfirmationDialog } from "@/hooks/useConfirmationDialog";
import { useStackActions } from "@/hooks/useStackActions";
import type { Stack } from "@/models/Stack";
import type { StackDatabase } from "@/models/StackDatabase";

interface DatabaseLeftoverNoticeProps {
  stack: Stack;
  database: StackDatabase;
  leftover: { name: string; bytes: number };
}

// The data a restore that broke off had set aside: it takes room, and nothing but a person removes it.
export const DatabaseLeftoverNotice = ({ stack, database, leftover }: DatabaseLeftoverNoticeProps) => {
  const answer = useStackActions(stack);
  const remove = useRemoveDatabaseLeftover(stack.id);
  const { open: confirm } = useConfirmationDialog();

  const onRemove = async () => {
    const ok = await confirm({
      title: `Remove ${leftover.name}?`,
      message: "It holds data from before a restore that broke off. Look at your data first: once this is gone, only the backups can bring it back.",
      confirmLabel: "Remove",
      destructive: true,
    });
    if (ok) remove.mutate(leftover.name);
  };

  return (
    <InlineNotice tone="warning" title="A restore that broke off left data from before it" className="mb-4">
      <p>
        {"It is still on the server as the database "}
        <span className="font-mono text-xs">{leftover.name}</span>
        {`, about ${formatBytes(leftover.bytes)}. No backup or restore touches it.`}
      </p>
      <ActionButton
        permission={["stacks:write", "deploys:write"]}
        projectId={stack.project_id || undefined}
        answer={answer("stacks:write", "deploys:write")}
        verb="remove what a restore left"
        type="button"
        variant="outline"
        size="sm"
        icon={Trash2}
        className="mt-2"
        loading={remove.isPending}
        disabled={!!database.busy}
        onClick={() => void onRemove()}
      >
        Remove it
      </ActionButton>
    </InlineNotice>
  );
};
