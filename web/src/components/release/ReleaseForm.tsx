import { FormInput } from "@/components/FormInput";
import { useFormDialogContext } from "@/components/dialogs/FormDialogContext";
import type { ReleaseFormData } from "@/models/Release";

interface ReleaseFormProps {
  onSave: (input: ReleaseFormData, opened: ReleaseFormData) => Promise<unknown>;
}

// A release's name and day, for New release and Edit alike.
export const ReleaseForm = ({ onSave }: ReleaseFormProps) => {
  const { control, onSubmit } = useFormDialogContext<ReleaseFormData>();
  onSubmit(async (input, opened) => ({ ...((await onSave(input, opened)) as object | undefined), ...input }));
  return (
    <div className="space-y-4">
      <FormInput control={control} name="name" label="Name" placeholder="2.4" autoFocus />
      <FormInput control={control} name="date" label="Day" type="date" />
    </div>
  );
};
