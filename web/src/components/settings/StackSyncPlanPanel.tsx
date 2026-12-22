import { errorMessage } from "@/api/client";
import { ActionButton } from "@/components/action/ActionButton";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { Microheader } from "@/components/Microheader";
import { settingsListClass } from "@/components/settings/SettingsRow";
import { StackSyncChangeRow } from "@/components/settings/StackSyncChangeRow";
import { useApplyStackSync, useFetchStackSyncPlan } from "@/hooks/StackSyncHooks";

interface StackSyncPlanPanelProps {
  projectId: string;
}

export const StackSyncPlanPanel = ({ projectId }: StackSyncPlanPanelProps) => {
  const { data: plan, error, isFetching } = useFetchStackSyncPlan(projectId);
  const apply = useApplyStackSync(projectId);

  if (error && !isFetching) return <p role="alert" className="text-sm text-pretty text-destructive">{errorMessage(error)}</p>;
  if (!plan) return <LoadingDisplay />;
  return (
    <section aria-label="Differences" className="space-y-5">
      {plan.changes.length === 0 && <p className="text-sm text-muted-foreground">Nothing to apply.</p>}
      {plan.changes.length > 0 && (
        <ul className={settingsListClass}>
          {plan.changes.map((c) => (
            <StackSyncChangeRow key={`${c.kind} ${c.stack} ${c.machine} ${c.hostname ?? ""}`} change={c} />
          ))}
        </ul>
      )}
      {plan.notes.length > 0 && (
        <div className="space-y-1">
          <Microheader>To do by hand</Microheader>
          <ul className="space-y-1 text-xs text-pretty text-muted-foreground">
            {plan.notes.map((n) => <li key={n}>{n}</li>)}
          </ul>
        </div>
      )}
      {plan.not_in_file.length > 0 && (
        <div className="space-y-1">
          <Microheader>Not in the file, kept</Microheader>
          <ul className="space-y-1 text-xs break-words text-muted-foreground">
            {plan.not_in_file.map((u) => (
              <li key={`${u.stack} ${u.machine} ${u.hostname ?? ""}`}>{u.hostname ? `${u.hostname}, on ${u.stack}` : `${u.stack} on ${u.machine}`}</li>
            ))}
          </ul>
        </div>
      )}
      {plan.changes.length > 0 && (
        <div className="flex justify-end">
          <ActionButton permission="stacks:write" projectId={projectId} verb="apply the stacks file" size="sm" loading={apply.isPending} disabled={plan.blocked || isFetching || apply.isPending} onClick={() => apply.mutate(plan.digest)}>
            Apply {plan.changes.length} {plan.changes.length === 1 ? "change" : "changes"}
          </ActionButton>
        </div>
      )}
    </section>
  );
};
