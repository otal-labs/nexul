import { DatabaseBackup, Play } from "lucide-react";

import { ActionButton } from "@/components/action/ActionButton";
import { ActionSwitch } from "@/components/action/ActionSwitch";
import { EmptyRow } from "@/components/EmptyRow";
import { EnterList } from "@/components/EnterList";
import { InlineNotice } from "@/components/InlineNotice";
import { SettingsCard } from "@/components/settings/SettingsCard";
import { settingsListClass, SettingsRow, SettingsRows } from "@/components/settings/SettingsRow";
import { SettingsStatus } from "@/components/settings/SettingsStatus";
import { DatabaseLeftoverNotice } from "@/components/stack/DatabaseLeftoverNotice";
import { DatabaseRestoreNotice } from "@/components/stack/DatabaseRestoreNotice";
import { DumpRow } from "@/components/stack/DumpRow";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { useBackUpDatabase, useChangeDatabase } from "@/hooks/StackDatabaseHooks";
import { useActionState } from "@/hooks/useActionState";
import { useStackActions } from "@/hooks/useStackActions";
import { inSentence } from "@/models/Schedule";
import type { Stack } from "@/models/Stack";
import { KEEP_CHOICES, type StackDatabase } from "@/models/StackDatabase";
import { formatAheadTime } from "@/utils/TimeUtility";

interface StackBackupsCardProps {
  stack: Stack;
  database: StackDatabase;
}

const nightlyHint = ({ enabled, next_run_at }: StackDatabase) =>
  enabled && next_run_at ? `Next: ${inSentence(formatAheadTime(next_run_at))}. If the machine is off then, it runs once the machine is back.` : "Between 03:00 and 04:00 UTC.";

const whereHint = ({ bucket, machine }: StackDatabase) =>
  bucket ? `On ${machine}, and a copy in the instance's backup bucket. Whoever can read the bucket can read them.` : `On ${machine} only, in the clear.`;

// Nightly backups of the stack's one database: the switch, how many stay, where they are, then each one with its restore.
export const StackBackupsCard = ({ stack, database }: StackBackupsCardProps) => {
  const answer = useStackActions(stack);
  const change = useChangeDatabase(stack.id);
  const backUp = useBackUpDatabase(stack.id);
  const gate = {
    permission: ["stacks:write", "deploys:write"] as ["stacks:write", "deploys:write"],
    projectId: stack.project_id || undefined,
    answer: answer("stacks:write"),
    verb: "change this database's backups",
  };
  const writable = useActionState({ permission: "stacks:write", projectId: gate.projectId, answer: gate.answer }).state === "live";
  const keeps = [...new Set([...KEEP_CHOICES, database.keep])].sort((a, b) => a - b);

  return (
    <SettingsCard
      id="backups"
      title="Backups"
      icon={DatabaseBackup}
      description={`Dump ${database.name ? `the database ${database.name}` : "the database"} every night, and put a dump back when you need it.`}
      aside={
        <SettingsStatus tone={database.failing ? "destructive" : database.enabled ? "success" : "muted"}>
          {database.failing ? "Last backup failed" : database.enabled ? "On" : "Off"}
        </SettingsStatus>
      }
      footer={
        <ActionButton {...gate} type="button" variant="outline" size="sm" icon={Play} loading={backUp.isPending || database.busy === "backup"} disabled={!!database.busy} onClick={() => backUp.mutate()}>
          Back up now
        </ActionButton>
      }
    >
      {database.last_restore && <DatabaseRestoreNotice restore={database.last_restore} />}
      {database.leftovers?.map((left) => (
        <DatabaseLeftoverNotice key={left.name} stack={stack} database={database} leftover={left} />
      ))}
      {!database.bucket && (
        <InlineNotice tone="warning" title="These backups are on the database's own machine" className="mb-4">
          If its disk goes, they go with it. Once an Owner sets a bucket under Settings, Instance, Backups, each new one is copied there too.
        </InlineNotice>
      )}
      <SettingsRows>
        <SettingsRow label="Back up every night" description={nightlyHint(database)}>
          <ActionSwitch {...gate} aria-label="Back up every night" checked={database.enabled} disabled={change.isPending} onCheckedChange={(enabled) => change.mutate({ enabled })} />
        </SettingsRow>
        <SettingsRow label="Keep" description="How many stay, of the nightly ones and as many made by hand. The oldest past this are deleted after the next good one." htmlFor="database-keep">
          <Select value={String(database.keep)} disabled={!writable || change.isPending} onValueChange={(keep) => change.mutate({ keep: Number(keep) })}>
            <SelectTrigger id="database-keep" aria-label="Keep">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {keeps.map((n) => (
                <SelectItem key={n} value={String(n)}>
                  {n === 1 ? "The newest" : `The newest ${n}`}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </SettingsRow>
        <SettingsRow label="Where they are" description={whereHint(database)} />
      </SettingsRows>
      <section aria-label="Backups" className="mt-4">
        {database.dumps.length === 0 && <EmptyRow flush>No backups yet.</EmptyRow>}
        {database.dumps.length > 0 && (
          <EnterList className={settingsListClass}>
            {database.dumps.map((dump) => (
              <DumpRow key={dump.id} stack={stack} database={database} dump={dump} />
            ))}
          </EnterList>
        )}
      </section>
    </SettingsCard>
  );
};
