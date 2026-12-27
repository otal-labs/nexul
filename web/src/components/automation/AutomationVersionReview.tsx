import { AutomationVersionAction } from "@/components/automation/AutomationVersionAction";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { HistoryBody } from "@/components/history/HistoryBody";
import { HistoryViewToggle } from "@/components/history/HistoryViewToggle";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { SettingsHint } from "@/components/settings/SettingsHint";
import { automationHistoryUrl, automationVersionUrl } from "@/hooks/AutomationVersionHooks";
import { useHistoryPicker } from "@/hooks/HistoryPickerHooks";
import { useMinWidth } from "@/hooks/useMinWidth";

interface AutomationVersionReviewProps {
  automationId: string;
}

// One version at a time, like a pull request: its message and its action on top, its diff under them, and every version beside it to pick from.
export const AutomationVersionReview = ({ automationId }: AutomationVersionReviewProps) => {
  const picker = useHistoryPicker({
    historyUrl: automationHistoryUrl(automationId),
    versionUrl: (sequence) => automationVersionUrl(automationId, sequence),
    bodyKind: "code",
  });
  const { versions, error, isPending, current, previous, view, setView, compare, stepper } = picker;
  // The strip over the diff holds the view toggle from here up.
  const wide = useMinWidth(1024);

  if (isPending) return <LoadingDisplay />;
  if (error) return <ErrorDisplay error={error} title="Couldn't load the versions." />;
  if (!versions || !current) return null;

  return (
    <section
      aria-labelledby="version-title"
      onKeyDown={stepper.onKeyDown}
      className="flex h-[min(46rem,calc(100dvh-8rem))] min-h-96 flex-col overflow-hidden rounded-lg border border-border bg-popover shadow-card"
    >
      <header className="flex shrink-0 items-start gap-3 px-6 py-4">
        <div className="min-w-0 flex-1">
          <h2 id="version-title" className="text-base font-semibold tracking-tight text-foreground tabular-nums">
            #{current.version} {current.status}
          </h2>
          {current.name && <SettingsHint className="mt-1 max-w-prose [overflow-wrap:anywhere]">{current.name}</SettingsHint>}
          {compare.bundled && <SettingsHint className="mt-1">Built bundle</SettingsHint>}
        </div>
        {!wide && previous && <HistoryViewToggle view={view} onView={setView} code />}
        <AutomationVersionAction automationId={automationId} version={current} />
      </header>
      <HistoryBody picker={picker} versions={versions} current={current} retention="all" />
    </section>
  );
};
