import type { Control } from "react-hook-form";

import { AutomationConfigSelect } from "@/components/automation/AutomationConfigSelect";
import { useFetchProjectStatuses } from "@/hooks/StatusHooks";
import type { AutomationConfigField } from "@/models/Automation";

interface AutomationConfigStatusFieldProps {
  control: Control<Record<string, string>>;
  field: AutomationConfigField;
}

// The target project's status columns; statuses are project-scoped, so field.project_id picks which.
export const AutomationConfigStatusField = ({ control, field }: AutomationConfigStatusFieldProps) => {
  const { data: statuses = [] } = useFetchProjectStatuses(field.project_id);
  return (
    <AutomationConfigSelect
      control={control}
      name={field.key}
      options={statuses.map((s) => ({ value: s.id, label: s.name }))}
      placeholder={field.project_id ? "Select a status" : "Its code names no project to list statuses from"}
      disabled={!field.project_id}
    />
  );
};
