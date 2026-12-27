import { Controller, type Control } from "react-hook-form";

import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import type { AutomationConfigField } from "@/models/Automation";

interface AutomationConfigChoiceFieldProps {
  control: Control<Record<string, string>>;
  field: AutomationConfigField;
  options: string[];
}

// Dropdown of the values a declared choice allows.
export const AutomationConfigChoiceField = ({ control, field, options }: AutomationConfigChoiceFieldProps) => (
  <Controller
    control={control}
    name={field.key}
    render={({ field: rhf }) => (
      <Select value={rhf.value} onValueChange={rhf.onChange} disabled={rhf.disabled ?? false}>
        <SelectTrigger id={field.key}>
          <SelectValue placeholder="Pick one" />
        </SelectTrigger>
        <SelectContent>
          {options.map((option) => (
            <SelectItem key={option} value={option}>
              {option}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    )}
  />
);
