import type { RestoreState } from "@nexul/client-core/backups";

import { InlineNotice } from "@/components/InlineNotice";

// Where a restore stands since the server started: asked for, refused with the reason, or applied with the way back.
export const RestoreNotice = ({ restore }: { restore: RestoreState }) => (
  <>
    {restore.state === "preparing" && (
      <InlineNotice title={`Restoring from ${restore.name}`} tone="warning" className="mb-4">
        The copy is being downloaded and checked. Nothing has changed yet. When it passes, the server restarts and this page reconnects by itself.
      </InlineNotice>
    )}
    {restore.state === "failed" && (
      <InlineNotice title={`The restore from ${restore.name} was refused`} tone="error" className="mb-4">
        {restore.error} Nothing was changed.
      </InlineNotice>
    )}
    {restore.state === "applied" && (
      <InlineNotice title={`Restored from ${restore.name}`} tone="info" className="mb-4">
        {restore.kept_as && (
          <>
            The database from before the restore is kept on the server as <code className="font-mono text-xs break-all">{`data/backups/${restore.kept_as}`}</code>.
          </>
        )}
        {!restore.kept_as && "The instance now holds that copy."}
      </InlineNotice>
    )}
  </>
);
