import { InlineNotice } from "@/components/InlineNotice";
import { inSentence } from "@/models/Schedule";
import { type DatabaseRestore, restoreSteps } from "@/models/StackDatabase";
import { formatAheadTime } from "@/utils/TimeUtility";

// The newest restore: the step it is at, then how it ended.
export const DatabaseRestoreNotice = ({ restore }: { restore: DatabaseRestore }) => {
  const taken = inSentence(formatAheadTime(restore.dump_at));
  const at = inSentence(formatAheadTime(restore.ended_at ?? restore.started_at));
  return (
    <div className="mb-4">
      {restore.status === "running" && (
        <InlineNotice tone="info" title={`Restoring the backup taken ${taken}`}>
          {`${restoreSteps[restore.step]}.`}
        </InlineNotice>
      )}
      {restore.status === "failed" && (
        <InlineNotice title={`The restore ${at} failed`}>
          {`${restore.error}.`}
          {restore.says && <pre className="mt-1.5 font-mono text-xs whitespace-pre-wrap">{restore.says.join("\n")}</pre>}
        </InlineNotice>
      )}
      {restore.status === "succeeded" && (
        <InlineNotice tone="info" title={`Restored ${at}`}>
          {`The database is as it was ${taken}.`}
          {restore.before_dump_id && " What it held before is in the list, made before a restore."}
        </InlineNotice>
      )}
    </div>
  );
};
