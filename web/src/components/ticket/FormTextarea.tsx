import type { ComponentProps } from "react";
import {
  Controller,
  get,
  useFormState,
  type Control,
  type FieldError,
  type FieldValues,
  type Path,
} from "react-hook-form";

import { textMax } from "@nexul/client-core/textLimits";

import { cn } from "@/lib/utils";

interface FormTextareaProps<T extends FieldValues>
  extends Omit<ComponentProps<"textarea">, "name"> {
  control: Control<T>;
  name: Path<T>;
  label: string;
}

export const FormTextarea = <T extends FieldValues>({
  control,
  name,
  label,
  id,
  className,
  ...props
}: FormTextareaProps<T>) => {
  const { errors } = useFormState({ control });
  const message = get<typeof errors, FieldError | undefined>(errors, name)?.message;
  const fieldId = id ?? name;

  return (
    <div className="space-y-2">
      <label htmlFor={fieldId} className="text-sm font-medium">
        {label}
      </label>
      <Controller
        control={control}
        name={name}
        render={({ field }) => (
          <textarea
            id={fieldId}
            className={cn("w-full rounded-md border px-3 py-2 text-sm", className)}
            aria-invalid={message != null}
            maxLength={textMax}
            {...props}
            {...field}
          />
        )}
      />
      {message && (
        <p role="alert" className="text-sm text-destructive">
          {message}
        </p>
      )}
    </div>
  );
};
