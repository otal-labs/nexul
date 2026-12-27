import { AutomationDescription } from "@/components/automation/AutomationDescription";
import { AutomationDryRunDialog } from "@/components/automation/AutomationDryRunDialog";
import { AutomationMetaLine } from "@/components/automation/AutomationMetaLine";
import { AutomationProblemChips } from "@/components/automation/AutomationProblemChips";
import { AutomationRunDialog } from "@/components/automation/AutomationRunDialog";
import { ClampedTitle, PageHeader, pageTitleClassFor } from "@/components/PageHeader";
import { ActionSwitch } from "@/components/action/ActionSwitch";
import { useSwitchAutomation } from "@/hooks/useSwitchAutomation";
import { useWorkspaceCrumb } from "@/hooks/useCrumbs";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import type { Automation } from "@/models/Automation";

interface AutomationDetailHeaderProps {
  automation: Automation;
}

export const AutomationDetailHeader = ({ automation }: AutomationDetailHeaderProps) => {
  const power = useSwitchAutomation();
  const wsPath = useWorkspacePath();
  const workspaceCrumb = useWorkspaceCrumb();

  return (
    <PageHeader
      crumbs={[workspaceCrumb, { label: "Automations", to: wsPath("/automations") }]}
      title={
        <>
          <ClampedTitle title={automation.name}>
            <h1 dir="auto" className={pageTitleClassFor(automation.name)}>
              {automation.name}
            </h1>
          </ClampedTitle>
          {automation.description && <AutomationDescription description={automation.description} />}
        </>
      }
      meta={
        <>
          <span className="flex flex-wrap items-center gap-x-2 gap-y-1">
            <AutomationMetaLine automation={automation} />
          </span>
          <span className="flex flex-wrap items-center gap-x-3 gap-y-1 empty:hidden">
            <AutomationProblemChips automation={automation} />
          </span>
        </>
      }
      actions={
        <>
          <AutomationRunDialog automation={automation} />
          <AutomationDryRunDialog automationId={automation.id} />
          <label className="flex h-8 items-center gap-2 text-sm text-muted-foreground">
            {automation.enabled ? "Enabled" : "Disabled"}
            <ActionSwitch
              permission="automations:write"
              verb="switch automations on or off"
              aria-label={automation.enabled ? "Disable automation" : "Enable automation"}
              checked={automation.enabled}
              disabled={power.isPending}
              onCheckedChange={(checked) => void power.switchTo(automation, checked)}
            />
          </label>
        </>
      }
    />
  );
};
