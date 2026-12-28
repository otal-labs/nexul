import { useFormDialogContext } from "@/components/dialogs/FormDialogContext";
import { FormInput } from "@/components/FormInput";
import { FormSelect } from "@/components/ticket/FormSelect";
import { CHECK_KINDS, checkKindLabel, type CheckFormData } from "@/models/StackCheck";

interface StackCheckFormProps {
  hostnames: string[];
  // Editing keeps the kind and the hostname, which never change.
  editing?: boolean;
  onSave: (data: CheckFormData, opened: CheckFormData) => Promise<unknown>;
}

export const StackCheckForm = ({ hostnames, editing = false, onSave }: StackCheckFormProps) => {
  const { control, onSubmit, watch } = useFormDialogContext<CheckFormData>();
  const kind = watch("kind");

  onSubmit(async (data, opened) => {
    await onSave(data, opened);
    return data;
  });

  return (
    <div className="space-y-4">
      {!editing && (
        <FormSelect
          control={control}
          name="kind"
          label="Type"
          options={CHECK_KINDS.map((k) => ({ value: k, label: checkKindLabel[k], disabled: k === "http" && hostnames.length === 0 }))}
        />
      )}
      {kind === "http" && !editing && (
        <FormSelect control={control} name="hostname" label="Hostname" className="font-mono" options={hostnames.map((h) => ({ value: h, label: h }))} />
      )}
      {kind === "http" && <FormInput control={control} name="path" id="check-path" label="Path" className="font-mono" autoComplete="off" />}
      <FormInput control={control} name="name" id="check-name" label="Name (optional)" autoComplete="off" data-1p-ignore />
      <div className="grid grid-cols-1 gap-3 @md:grid-cols-2">
        <FormInput
          control={control}
          name="interval_minutes"
          id="check-interval"
          label={kind === "http" ? "Every (minutes)" : "Pings every (minutes)"}
          type="number"
          inputMode="numeric"
        />
        {kind === "heartbeat" && <FormInput control={control} name="grace_minutes" id="check-grace" label="Late by up to (minutes)" type="number" inputMode="numeric" />}
      </div>
    </div>
  );
};
