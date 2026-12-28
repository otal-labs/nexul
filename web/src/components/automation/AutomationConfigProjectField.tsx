import type { Control } from "react-hook-form";

import { AutomationConfigSelect } from "@/components/automation/AutomationConfigSelect";
import { useFetchProjects } from "@/hooks/ProjectHooks";
import type { AutomationConfigField } from "@/models/Automation";

interface AutomationConfigProjectFieldProps {
  control: Control<Record<string, string>>;
  field: AutomationConfigField;
}

// The selected workspace's projects, for a "project" config knob.
export const AutomationConfigProjectField = ({ control, field }: AutomationConfigProjectFieldProps) => {
  const { data: projects = [] } = useFetchProjects();
  return <AutomationConfigSelect control={control} name={field.key} options={projects.map((p) => ({ value: p.id, label: p.name }))} placeholder="Select a project" />;
};
