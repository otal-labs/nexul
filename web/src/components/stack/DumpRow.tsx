import { formatBytes } from "@nexul/client-core/fileSize";

import { SettingsStatus } from "@/components/settings/SettingsStatus";
import { RestoreDatabaseDialog } from "@/components/stack/RestoreDatabaseDialog";
import type { Stack } from "@/models/Stack";
import { type DatabaseDump, dumpState, type StackDatabase } from "@/models/StackDatabase";
import { formatAheadTime, formatFullTime } from "@/utils/TimeUtility";

interface DumpRowProps {
  stack: Stack;
  database: StackDatabase;
  dump: DatabaseDump;
}

// One backup: when, how it stands and where it is, what the database said if anything, its size and the restore.
export const DumpRow = ({ stack, database, dump }: DumpRowProps) => {
  const state = dumpState(dump, database.bucket);
  return (
    <li className="flex min-h-14 items-center gap-3 py-2.5">
      <div className="min-w-0 flex-1 space-y-0.5">
        <time dateTime={dump.started_at} title={formatFullTime(dump.started_at)} className="block text-row">
          {formatAheadTime(dump.started_at)}
        </time>
        <SettingsStatus tone={state.tone} detail={state.detail} className="text-xs">
          {state.label}
        </SettingsStatus>
        {dump.says && <pre className="font-mono text-xs whitespace-pre-wrap text-muted-foreground">{dump.says.join("\n")}</pre>}
      </div>
      {dump.size_bytes > 0 && <span className="shrink-0 font-mono text-xs text-muted-foreground tabular-nums">{formatBytes(dump.size_bytes)}</span>}
      {dump.status === "succeeded" && <RestoreDatabaseDialog stack={stack} database={database} dump={dump} />}
    </li>
  );
};
