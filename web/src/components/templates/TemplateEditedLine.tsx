import { SettingsStatus } from "@/components/settings/SettingsStatus";
import { usePersonNamer } from "@/hooks/usePersonNamer";
import type { Template } from "@/models/Template";
import { formatRelativeTime } from "@/utils/TimeUtility";

interface TemplateEditedLineProps {
  template: Template;
}

// State by exception: an edited template says so, one that still reads as shipped says nothing.
export const TemplateEditedLine = ({ template }: TemplateEditedLineProps) => {
  // A template of the instance may be another workspace's colleague's, whom this one's people would call a former member.
  const nameOf = usePersonNamer();
  const detail = [template.updated_by && `by ${nameOf(template.updated_by)}`, template.updated_at && formatRelativeTime(template.updated_at)]
    .filter(Boolean)
    .join(" ");
  if (!template.edited) return null;
  return (
    <span className="flex min-w-0">
      <SettingsStatus tone="info" detail={detail || undefined}>
        {template.added ? "Added" : "Edited"}
      </SettingsStatus>
    </span>
  );
};
