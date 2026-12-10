import { useFormDialogContext } from "@/components/dialogs/FormDialogContext";
import { FormInput } from "@/components/FormInput";
import { useUpdateRunCaps } from "@/hooks/RunCapsHooks";
import { capValue, type RunCapsFormData } from "@/models/RunCaps";

// The two caps on automatic runs, each empty for none; runs people start are never capped.
export const RunCapsForm = ({ workspaceId }: { workspaceId: string }) => {
  const { control, onSubmit } = useFormDialogContext<RunCapsFormData>();
  const update = useUpdateRunCaps();

  onSubmit(async (input) => {
    await update.mutateAsync({ workspace_id: workspaceId, monthly_runs: capValue(input.monthly_runs), breaker_runs: capValue(input.breaker_runs) });
    return input;
  });

  return (
    <div className="space-y-4">
      <div className="space-y-1.5">
        <FormInput control={control} name="monthly_runs" label="Automatic runs a month" inputMode="numeric" placeholder="No cap" className="technical w-32" />
        <p className="text-xs text-muted-foreground">Past it, auto plays, sweeps and automations start nothing until the 1st, UTC. The ticket says why.</p>
      </div>
      <div className="space-y-1.5">
        <FormInput control={control} name="breaker_runs" label="Loop breaker, runs a day per play and ticket" inputMode="numeric" placeholder="Off" className="technical w-32" />
        <p className="text-xs text-muted-foreground">
          Past it, or after the same failure twice, that play stops starting by itself there until someone resets it under Plays.
        </p>
      </div>
    </div>
  );
};
