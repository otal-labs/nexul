import { useFormDialogContext } from "@/components/dialogs/FormDialogContext";
import { FormTextarea } from "@/components/ticket/FormTextarea";
import { useAcceptFinding } from "@/hooks/StackScanHooks";
import type { AcceptFindingFormData } from "@/models/StackScan";

interface AcceptFindingFormProps {
  stackId: string;
  findingId: string;
}

export const AcceptFindingForm = ({ stackId, findingId }: AcceptFindingFormProps) => {
  const { control, onSubmit } = useFormDialogContext<AcceptFindingFormData>();
  const accept = useAcceptFinding(stackId);

  onSubmit(async (data) => {
    await accept.mutateAsync({ id: findingId, reason: data.reason });
    return data;
  });

  return <FormTextarea control={control} name="reason" label="Why" rows={2} placeholder="Only reachable from our own network" className="border-input bg-transparent text-base sm:text-sm" />;
};
