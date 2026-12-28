import { Controller, type Control } from "react-hook-form";

import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";

interface AutomationConfigSelectProps {
  control: Control<Record<string, string>>;
  name: string;
  options: { value: string; label: string }[];
  placeholder: string;
  disabled?: boolean;
}

// The dropdown of a config knob that picks from a list; each kind brings its own options.
export const AutomationConfigSelect = ({ control, name, options, placeholder, disabled = false }: AutomationConfigSelectProps) => (
  <Controller
    control={control}
    name={name}
    render={({ field }) => (
      <Select value={field.value} onValueChange={field.onChange} disabled={disabled || field.disabled === true}>
        <SelectTrigger id={name}>
          <SelectValue placeholder={placeholder} />
        </SelectTrigger>
        <SelectContent>
          {options.map((option) => (
            <SelectItem key={option.value} value={option.value}>
              {option.label}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    )}
  />
);
