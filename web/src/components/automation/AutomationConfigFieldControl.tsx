import type { Control } from "react-hook-form";

import { AutomationConfigBooleanField } from "@/components/automation/AutomationConfigBooleanField";
import { AutomationConfigChannelField } from "@/components/automation/AutomationConfigChannelField";
import { AutomationConfigProjectField } from "@/components/automation/AutomationConfigProjectField";
import { AutomationConfigSelect } from "@/components/automation/AutomationConfigSelect";
import { AutomationConfigStatusField } from "@/components/automation/AutomationConfigStatusField";
import { FormInput } from "@/components/FormInput";
import type { AutomationConfigField } from "@/models/Automation";

interface AutomationConfigFieldControlProps {
  control: Control<Record<string, string>>;
  field: AutomationConfigField;
}

// Maps a declared config field's type to a real control, one shared label/row shape for all types.
export const AutomationConfigFieldControl = ({ control, field }: AutomationConfigFieldControlProps) => (
  <div className="space-y-2">
    <label htmlFor={field.key} className="text-sm font-medium">
      {field.label}
      {field.required && <span className="text-destructive"> *</span>}
    </label>
    {field.description && <p className="text-xs text-muted-foreground">{field.description}</p>}
    {field.type === "status" && <AutomationConfigStatusField control={control} field={field} />}
    {field.type === "channel" && <AutomationConfigChannelField control={control} field={field} />}
    {field.type === "project" && <AutomationConfigProjectField control={control} field={field} />}
    {field.type === "boolean" && <AutomationConfigBooleanField control={control} field={field} />}
    {field.type === "number" && (
      <FormInput control={control} name={field.key} label={field.label} hideLabel id={field.key} type="number" />
    )}
    {field.type === "string" && field.options && (
      <AutomationConfigSelect control={control} name={field.key} options={field.options.map((o) => ({ value: o, label: o }))} placeholder="Pick one" />
    )}
    {field.type === "string" && !field.options && (
      <FormInput control={control} name={field.key} label={field.label} hideLabel id={field.key} />
    )}
  </div>
);
