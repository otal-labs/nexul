import { useFormDialogContext } from "@/components/dialogs/FormDialogContext";
import { FormTextarea } from "@/components/ticket/FormTextarea";
import { useDismissSecretFinding } from "@/hooks/SecretScanHooks";
import type { DismissFindingFormData } from "@/models/SecretScan";

interface DismissFindingFormProps {
  projectId: string;
  findingId: string;
}

export const DismissFindingForm = ({ projectId, findingId }: DismissFindingFormProps) => {
  const { control, onSubmit } = useFormDialogContext<DismissFindingFormData>();
  const dismiss = useDismissSecretFinding(projectId);

  onSubmit(async (data) => {
    await dismiss.mutateAsync({ id: findingId, reason: data.reason });
    return data;
  });

  return <FormTextarea control={control} name="reason" label="Why" rows={2} placeholder="A test fixture, or already rotated" className="border-input bg-transparent text-base sm:text-sm" />;
};
