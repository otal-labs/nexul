import { Controller } from "react-hook-form";

import { useFormDialogContext } from "@/components/dialogs/FormDialogContext";
import { FormInput } from "@/components/FormInput";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { CHECK_KINDS, checkKindLabel, type CheckFormData } from "@/models/StackCheck";

interface StackCheckFormProps {
  hostnames: string[];
  // Editing keeps the kind and the hostname, which never change.
  editing?: boolean;
  onSave: (data: CheckFormData, opened: CheckFormData) => Promise<unknown>;
}

const fieldLabel = "text-sm font-medium";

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
        <div className="space-y-2">
          <label htmlFor="check-kind" className={fieldLabel}>
            Type
          </label>
          <Controller
            control={control}
            name="kind"
            render={({ field }) => (
              <Select value={field.value} onValueChange={field.onChange}>
                <SelectTrigger id="check-kind" aria-label="Type" onBlur={field.onBlur}>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {CHECK_KINDS.map((k) => (
                    <SelectItem key={k} value={k} disabled={k === "http" && hostnames.length === 0}>
                      {checkKindLabel[k]}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            )}
          />
        </div>
      )}
      {kind === "http" && !editing && (
        <div className="space-y-2">
          <label htmlFor="check-hostname" className={fieldLabel}>
            Hostname
          </label>
          <Controller
            control={control}
            name="hostname"
            render={({ field }) => (
              <Select value={field.value} onValueChange={field.onChange}>
                <SelectTrigger id="check-hostname" aria-label="Hostname" className="font-mono" onBlur={field.onBlur}>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {hostnames.map((h) => (
                    <SelectItem key={h} value={h} className="font-mono">
                      {h}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            )}
          />
        </div>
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
