import { ActionButton } from "@/components/action/ActionButton";
import type { HistoryRestore } from "@/models/History";
import { formatVersionTime } from "@/utils/TimeUtility";

// The dialog's footer tray, opaque like the rest of the body.
export const footerTrayClass = "flex h-14 shrink-0 items-baseline gap-2 border-t border-border dialog-tray pt-2.5 pr-4 pl-6";

interface HistoryRestoreFooterProps {
  version: number;
  savedAt: string;
  isCurrent: boolean;
  restore: HistoryRestore;
}

export const HistoryRestoreFooter = ({ version, savedAt, isCurrent, restore }: HistoryRestoreFooterProps) => (
  <div className={footerTrayClass}>
    <p className="min-w-0 flex-1 truncate text-row text-muted-foreground">
      {isCurrent ? "This is the current version" : "Restoring adds a new version; nothing is lost"}
    </p>
    {!isCurrent && (
      <ActionButton
        permission={restore.permission}
        projectId={restore.projectId}
        answer={restore.answer}
        verb="restore versions"
        loading={restore.pending}
        className="tabular-nums"
        onClick={() => restore.run(version)}
      >
        {`Restore ${formatVersionTime(savedAt)}`}
      </ActionButton>
    )}
  </div>
);
