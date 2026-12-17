import { Link } from "react-router";

import { AutomationAttentionChip } from "@/components/automation/AutomationAttentionChip";
import { ActionSwitch } from "@/components/action/ActionSwitch";
import { AutomationRunOutcome } from "@/enums/Automation";
import { useSwitchAutomation } from "@/hooks/useSwitchAutomation";
import { useWorkspacePath } from "@/hooks/useWorkspacePath";
import { cn } from "@/lib/utils";
import { AutomationState } from "@/models/Automation";
import { runOutcomes } from "@/models/AutomationRun";
import { automationLastRunText, automationWeekText, type AutomationListItem } from "@/utils/AutomationListUtility";

interface AutomationRowProps {
  item: AutomationListItem;
}

// The name and its one chip, then the last error led by its outcome's mark while it fails, else what it does; the switch and the chip say the rest, and an off row dims as a whole.
export const AutomationRow = ({ item: { automation, state, attention } }: AutomationRowProps) => {
  const power = useSwitchAutomation();
  const wsPath = useWorkspacePath();
  const failing = state === AutomationState.Failing;
  const crashed = automation.last_run?.outcome === AutomationRunOutcome.Crash;
  const week = automationWeekText(automation);
  const FailedIcon = runOutcomes[crashed ? AutomationRunOutcome.Crash : AutomationRunOutcome.Failure].icon;

  return (
    <li className="grid grid-cols-[minmax(0,1fr)_auto_2.25rem] items-baseline gap-x-3 px-4 py-2.5 transition-colors duration-150 ease-standard hover:bg-accent">
      <div className="flex h-5 min-w-0 items-baseline gap-3">
        <Link
          to={wsPath(`/automations/${automation.id}`)}
          title={automation.name}
          className={cn("hit-area min-w-0 text-sm font-medium hover:underline", !automation.enabled && "font-normal text-muted-foreground")}
        >
          <span className="block truncate">{automation.name}</span>
        </Link>
        <AutomationAttentionChip automation={automation} attention={attention} muted={failing} />
      </div>
      <span className="font-mono text-xs leading-5 whitespace-nowrap text-muted-foreground tabular-nums">
        {automationLastRunText(automation)}
        {week && ` · ${week}`}
      </span>
      <span className="row-span-2 flex h-5 items-center self-start justify-self-end">
        <ActionSwitch
          permission="automations:write"
          verb="switch automations on or off"
          aria-label={automation.enabled ? `Disable ${automation.name}` : `Enable ${automation.name}`}
          checked={automation.enabled}
          disabled={power.isPending}
          onCheckedChange={(checked) => void power.switchTo(automation, checked)}
        />
      </span>
      {failing && (
        <p className="col-span-2 flex min-w-0 items-center gap-1.5 font-mono text-xs leading-5 text-muted-foreground" title={automation.last_run?.error}>
          <FailedIcon aria-hidden className="size-3.5 shrink-0 text-destructive" />
          <span className="truncate">
            <span className="sr-only">{crashed ? "Crashed: " : "Failed: "}</span>
            {automation.last_run?.error || (crashed ? "Crashed" : "Failed")}
          </span>
        </p>
      )}
      {!failing && automation.description && (
        <p className="col-span-2 truncate text-row leading-5 text-muted-foreground" title={automation.description}>
          {automation.description}
        </p>
      )}
    </li>
  );
};
