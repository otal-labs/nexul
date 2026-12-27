import { HistoryCompare } from "@/components/history/HistoryCompare";
import { HistoryVersionList } from "@/components/history/HistoryVersionList";
import type { HistoryPicker } from "@/hooks/HistoryPickerHooks";
import type { HistoryFieldChange, HistoryRetention, HistoryVersionSummary } from "@/models/History";
import { restoredLabel } from "@/utils/HistoryVersionUtility";

interface HistoryBodyProps {
  picker: HistoryPicker;
  versions: HistoryVersionSummary[];
  current: HistoryVersionSummary;
  changes?: HistoryFieldChange[] | undefined;
  retention: HistoryRetention;
}

// The picked version's changes on the left, the versions to pick from on the right; each scrolls on its own in the height it is given.
export const HistoryBody = ({ picker, versions, current, changes, retention }: HistoryBodyProps) => {
  const { scroller, previous, compare, view, setView, stepper, bodyKind, pick } = picker;
  return (
    <div className="grid min-h-0 flex-1 grid-cols-[minmax(0,1fr)_auto] border-t border-border">
      <HistoryCompare ref={scroller} picked={current} restored={restoredLabel(current, versions)} previous={previous} compare={compare} view={view} onView={setView} step={stepper.step} onHop={stepper.hop} bodyKind={bodyKind} />
      <HistoryVersionList versions={versions} changes={changes} selected={current.version} retention={retention} onSelect={pick} />
    </div>
  );
};
