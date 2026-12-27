import { AutomationSdkSetup } from "@/components/automation/AutomationSdkSetup";
import { AutomationSubscriptionsSection } from "@/components/automation/AutomationSubscriptionsSection";
import { AutomationVersionReview } from "@/components/automation/AutomationVersionReview";
import { EmptyRow } from "@/components/EmptyRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { AutomationKind } from "@/enums/Automation";
import { useFetchAutomationVersionDiff } from "@/hooks/AutomationVersionHooks";
import type { Automation } from "@/models/Automation";

interface AutomationVersionsFeedProps {
  automation: Automation;
}

// The versions, opening on the one waiting to be merged, and how to change the code of an automation of your own.
export const AutomationVersionsFeed = ({ automation }: AutomationVersionsFeedProps) => {
  const { data: diff, error, isPending } = useFetchAutomationVersionDiff(automation.id);
  const custom = automation.kind === AutomationKind.Custom;
  const pushed = !!(diff?.active || diff?.pending);

  return (
    <div className="space-y-6">
      <AutomationSubscriptionsSection subscriptions={automation.subscriptions} unheard={automation.unheard} />
      {isPending && <LoadingDisplay />}
      {error && <ErrorDisplay error={error} />}
      {pushed && <AutomationVersionReview automationId={automation.id} />}
      {diff && custom && <AutomationSdkSetup automationId={automation.id} versions={diff} />}
      {diff && !custom && !pushed && <EmptyRow className="border-y border-border">Nothing pushed yet.</EmptyRow>}
    </div>
  );
};
