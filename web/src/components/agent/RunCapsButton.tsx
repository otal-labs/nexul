import { GaugeIcon } from "lucide-react";

import { ActionButton } from "@/components/action/ActionButton";
import { RunCapsForm } from "@/components/agent/RunCapsForm";
import { useFetchRunCaps } from "@/hooks/RunCapsHooks";
import { cn } from "@/lib/utils";
import { useFormDialog } from "@/hooks/useFormDialog";
import { useHasPermission } from "@/hooks/WorkspaceHooks";
import { capText, capsSummary, RunCapsFormSchema, type RunCapsFormData } from "@/models/RunCaps";
import { useWorkspaceStore } from "@/stores/workspaceStore";

// Limits: the workspace's caps on automatic runs and this month's count, which the button reads as "12 of 200 this month".
export const RunCapsButton = () => {
  const workspaceId = useWorkspaceStore((s) => s.selectedWorkspaceId);
  // The caps are read under autoplays:read; anyone without it is refused, so asks nothing and sees no button.
  const readsCaps = useHasPermission("autoplays:read");
  const { data: caps } = useFetchRunCaps(readsCaps ? workspaceId : "");
  const { open } = useFormDialog();
  const reached = !!caps && caps.monthly_runs > 0 && caps.used_this_month >= caps.monthly_runs;

  const onOpen = async () => {
    await open<RunCapsFormData>({
      title: "Limits on automatic runs",
      description: "Counted in runs started, never in money. Runs you start yourself are never capped.",
      schema: RunCapsFormSchema,
      form: <RunCapsForm workspaceId={workspaceId} />,
      formOptions: { defaultValues: { monthly_runs: capText(caps?.monthly_runs ?? 0), breaker_runs: capText(caps?.breaker_runs ?? 0) } },
    });
  };

  return (
    caps && (
      <ActionButton permission="workspaces:write" verb="change the limits" type="button" variant="outline" icon={GaugeIcon} onClick={() => void onOpen()}>
        Limits
        <span className={cn("text-xs tabular-nums", reached ? "text-warning" : "text-muted-foreground")}>{capsSummary(caps)}</span>
      </ActionButton>
    )
  );
};
