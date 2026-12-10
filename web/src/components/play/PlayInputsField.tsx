import { PlusIcon, XIcon } from "lucide-react";
import { Controller, useFieldArray, useWatch, type Control, type UseFormRegister } from "react-hook-form";

import { InlineSelect } from "@/components/autoplay/ComposerControls";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { PLAY_INPUT_TYPE_OPTIONS, type SavePlayFormData } from "@/models/Play";

interface PlayInputsFieldProps {
  control: Control<SavePlayFormData>;
  register: UseFormRegister<SavePlayFormData>;
  disabled?: boolean;
}

// The values a press asks for (ADR 0293): one row per input, its options shown only for a choice.
export const PlayInputsField = ({ control, register, disabled = false }: PlayInputsFieldProps) => {
  const { fields, append, remove } = useFieldArray({ control, name: "inputs" });
  const rows = useWatch({ control, name: "inputs" });

  return (
    <div className="space-y-2">
      {fields.map((field, index) => (
        <div key={field.id} role="group" aria-label={`Input ${index + 1}`} className="flex flex-wrap items-center gap-2">
          <Input aria-label="Input name" placeholder="name" className="technical h-8 w-36" {...register(`inputs.${index}.name`)} />
          <Controller
            control={control}
            name={`inputs.${index}.type`}
            render={({ field: type }) => (
              <InlineSelect label="Input type" value={type.value} options={PLAY_INPUT_TYPE_OPTIONS} onChange={type.onChange} disabled={disabled} className="w-28 justify-between" />
            )}
          />
          {rows[index]?.type === "choice" && (
            <Input aria-label="Options" placeholder="staging, prod" className="h-8 w-44" {...register(`inputs.${index}.options`)} />
          )}
          <Input aria-label="Default" placeholder="Default" className="h-8 w-28" {...register(`inputs.${index}.default`)} />
          <Controller
            control={control}
            name={`inputs.${index}.required`}
            render={({ field: required }) => (
              <label className="flex items-center gap-1.5 text-sm">
                <Checkbox checked={required.value} onCheckedChange={(on) => required.onChange(on === true)} disabled={disabled} />
                Required
              </label>
            )}
          />
          <Button type="button" variant="ghost" size="icon" aria-label={`Remove input ${index + 1}`} onClick={() => remove(index)} disabled={disabled}>
            <XIcon aria-hidden className="size-3.5" />
          </Button>
        </div>
      ))}
      <Button
        type="button"
        variant="outline"
        size="sm"
        disabled={disabled}
        onClick={() => append({ name: "", type: "text", required: false, default: "", options: "" })}
      >
        <PlusIcon aria-hidden className="size-3.5" />
        Add input
      </Button>
      <p className="text-xs text-muted-foreground">Asked for on every press; name them in the instructions</p>
    </div>
  );
};
