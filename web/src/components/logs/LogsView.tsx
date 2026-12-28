import { useMemo, useState, type ReactNode } from "react";
import { toast } from "sonner";

import { LogBlock } from "@/components/logs/LogBlock";
import { LogToolbar } from "@/components/logs/LogToolbar";
import { MessageScrollerProvider } from "@/components/ui/message-scroller";
import { useContainerLogs } from "@/hooks/ContainerLogHooks";
import { copyText } from "@/lib/clipboard";
import type { ContainerLogLine, ContainerLogSource, LogFilter } from "@/models/ContainerLog";
import { containerLogToText, emptyLogMessage, filterLogLines, saveTextFile } from "@/utils/ContainerLogUtility";

interface LogsViewProps {
  source: ContainerLogSource;
  // Rides at the head of the toolbar (a stack's service picker).
  leading?: ReactNode;
}

// Pause freezes what is on screen while the stream keeps buffering; resuming shows everything that arrived.
export const LogsView = ({ source, leading }: LogsViewProps) => {
  const logs = useContainerLogs(source.path);
  const [frozen, setFrozen] = useState<ContainerLogLine[] | null>(null);
  const [filter, setFilter] = useState<LogFilter>("all");

  const shown = useMemo(() => filterLogLines(frozen ?? logs.lines, filter), [frozen, logs.lines, filter]);

  const copy = async () => {
    if (await copyText(containerLogToText(shown))) toast.success("Log copied");
  };

  return (
    <MessageScrollerProvider autoScroll defaultScrollPosition="end">
      <div className="space-y-3">
        <LogToolbar
          filter={filter}
          onFilterChange={setFilter}
          status={logs.status}
          reason={logs.reason}
          paused={frozen !== null}
          onPausedChange={(paused) => setFrozen(paused ? logs.lines : null)}
          onCopy={() => void copy()}
          onDownload={() => saveTextFile(`${source.name}.log`, containerLogToText(shown))}
          empty={shown.length === 0}
          filterable={logs.status === "live" || logs.lines.length > 0}
          leading={leading}
        />
        <LogBlock lines={shown} empty={emptyLogMessage(logs, filter, source.forbidden)} />
      </div>
    </MessageScrollerProvider>
  );
};
