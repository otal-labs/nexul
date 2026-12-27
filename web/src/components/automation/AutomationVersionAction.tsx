import { ActionButton } from "@/components/action/ActionButton";
import { useMergeAutomationVersion, useRollbackAutomationVersion } from "@/hooks/AutomationVersionHooks";
import { useConfirmationDialog } from "@/hooks/useConfirmationDialog";
import type { HistoryVersionSummary } from "@/models/History";

interface AutomationVersionActionProps {
  automationId: string;
  version: HistoryVersionSummary;
}

// An automation's versions are never restored: a pending one is merged, an older one is rolled back to, and the active one has nothing to do.
export const AutomationVersionAction = ({ automationId, version }: AutomationVersionActionProps) => {
  const merge = useMergeAutomationVersion(automationId);
  const rollback = useRollbackAutomationVersion(automationId);
  const { open: confirm } = useConfirmationDialog();
  const { id, status } = version;

  const onRollback = async () => {
    const ok = await confirm({
      title: "Roll back this version?",
      message: `#${version.version} becomes the active code and the automation's worker restarts.`,
      destructive: true,
    });
    if (ok && id) rollback.mutate(id);
  };

  return (
    <>
      {status === "pending" && id && (
        <ActionButton permission="automations:write" verb="merge automation versions" size="sm" className="tabular-nums" loading={merge.isPending} onClick={() => merge.mutate(id)}>
          Merge #{version.version}
        </ActionButton>
      )}
      {status === "inactive" && (
        <ActionButton permission="automations:write" verb="roll back automations" variant="outline" size="sm" className="tabular-nums" loading={rollback.isPending} onClick={onRollback}>
          Roll back to #{version.version}
        </ActionButton>
      )}
    </>
  );
};
