import { ErrorDisplay } from "@/components/ErrorDisplay";
import { HistoryBody } from "@/components/history/HistoryBody";
import { HistoryHeader } from "@/components/history/HistoryHeader";
import { HistoryOneVersion } from "@/components/history/HistoryOneVersion";
import { HistoryRestoreFooter } from "@/components/history/HistoryRestoreFooter";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { NoDataDisplay } from "@/components/NoDataDisplay";
import { Dialog, DialogContent } from "@/components/ui/dialog";
import { useHistoryPicker } from "@/hooks/HistoryPickerHooks";
import { cn } from "@/lib/utils";
import type { HistoryBodyKind, HistoryFieldChange, HistoryRestore, HistoryRetention } from "@/models/History";

interface HistoryDialogProps {
  /** The entity's history route, and the route of one version. */
  historyUrl: string;
  versionUrl: (version: number) => string;
  /** The item's name, in the header. */
  name: string;
  restore?: HistoryRestore;
  /** How the item stores its versions' bodies; Tiptap JSON unless said otherwise. */
  bodyKind?: HistoryBodyKind;
  /** The version the dialog opens on, instead of the newest. */
  initialVersion?: number;
  /** What the rail says is kept: ten plus named versions (docs), or ten (items that can't name versions). */
  retention?: HistoryRetention;
  /** Turns a field change into the words the rail shows; the rows draw the change as it comes when it is left out. */
  readChange?: (change: HistoryFieldChange) => HistoryFieldChange;
  onClose: () => void;
}

// One dialog for every item that keeps versions; mounted while open, so each open reads the list again.
export const HistoryDialog = ({ historyUrl, versionUrl, name, restore, bodyKind = "tiptap", initialVersion, retention = "ten-plus-named", readChange, onClose }: HistoryDialogProps) => {
  const picker = useHistoryPicker({ historyUrl, versionUrl, bodyKind, initialVersion });
  const { history, versions, error, isPending, current, previous, view, setView } = picker;
  const changes = readChange ? history?.changes?.map(readChange) : history?.changes;
  const single = versions?.length === 1;

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent
        onKeyDown={picker.stepper.onKeyDown}
        className={cn("gap-0 overflow-hidden p-0", single ? "sm:max-w-[30rem]" : "h-[min(46rem,calc(100dvh-4rem))] sm:max-w-[min(64rem,calc(100%-4rem))]")}
      >
        <HistoryHeader name={name} view={previous && view} onView={previous && setView} />
        {isPending && <LoadingDisplay className="flex-1" />}
        {error && <ErrorDisplay error={error} title="Couldn't load the history." className="m-6" />}
        {versions && versions.length === 0 && <NoDataDisplay message="No versions yet" className="flex-1" />}
        {current && single && <HistoryOneVersion version={current} />}
        {versions && current && !single && <HistoryBody picker={picker} versions={versions} current={current} changes={changes} retention={retention} />}
        {current && !single && restore && <HistoryRestoreFooter version={current.version} savedAt={current.created_at} isCurrent={current.current} restore={restore} />}
      </DialogContent>
    </Dialog>
  );
};
