import {
  Controller,
  get,
  useFormState,
  type Control,
  type FieldError,
  type FieldValues,
  type Path,
} from "react-hook-form";

import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";

interface FormSelectOption {
  value: string;
  label: string;
  disabled?: boolean;
}

interface FormSelectProps<T extends FieldValues> {
  control: Control<T>;
  name: Path<T>;
  label: string;
  options: FormSelectOption[];
  /** Offered as the empty choice too. */
  placeholder?: string;
  /** Shown while nothing is picked, and never a choice. */
  prompt?: string;
  /** On the picked value and each option, such as font-mono. */
  className?: string;
  // Keeps the accessible name (aria-labelledby) but hides it visually when purpose is obvious.
  hideLabel?: boolean;
  /** Side-effect on selection (e.g. deriving a sibling field) — the form value is already handled. */
  onChangeValue?: (value: string) => void;
}

// Radix bans an empty-string value; this sentinel keeps "" (uncategorized) selectable.
const NONE = "__none__";

export const FormSelect = <T extends FieldValues>({
  control,
  name,
  label,
  options,
  placeholder,
  prompt,
  className,
  hideLabel,
  onChangeValue,
}: FormSelectProps<T>) => {
  const { errors } = useFormState({ control });
  const message = get<typeof errors, FieldError | undefined>(errors, name)?.message;
  const labelId = `${name}-label`;

  return (
    <div className="space-y-2">
      <label id={labelId} htmlFor={name} className={hideLabel ? "sr-only" : "text-sm font-medium"}>
        {label}
      </label>
      <Controller
        control={control}
        name={name}
        render={({ field }) => (
          <Select
            value={field.value as string}
            onValueChange={(value) => {
              const next = value === NONE ? "" : value;
              field.onChange(next);
              onChangeValue?.(next);
            }}
          >
            <SelectTrigger id={name} aria-labelledby={labelId} aria-invalid={message != null} className={className} onBlur={field.onBlur}>
              <SelectValue placeholder={placeholder ?? prompt ?? "Select…"} />
            </SelectTrigger>
            <SelectContent>
              {placeholder && <SelectItem value={NONE}>{placeholder}</SelectItem>}
              {options.map((option) => (
                <SelectItem key={option.value} value={option.value} disabled={option.disabled === true} className={className}>
                  {option.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        )}
      />
      {message && (
        <p
          role="alert"
          className="animate-in fade-in-0 slide-in-from-top-0.5 text-sm text-destructive duration-150 ease-out"
        >
          {message}
        </p>
      )}
    </div>
  );
};
