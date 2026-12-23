import { BugIcon } from "lucide-react";
import { useState } from "react";

import { ActionButton } from "@/components/action/ActionButton";
import { EmptyRow } from "@/components/EmptyRow";
import { EnterList } from "@/components/EnterList";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { ErrorGroupRow } from "@/components/errors/ErrorGroupRow";
import { LoadingDisplay } from "@/components/LoadingDisplay";
import { CopyValue } from "@/components/settings/CopyValue";
import { SettingsCard } from "@/components/settings/SettingsCard";
import { SettingsHint } from "@/components/settings/SettingsHint";
import { settingsListClass } from "@/components/settings/SettingsRow";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { useAreaAccess } from "@/hooks/AccessHooks";
import { useFetchStackErrors, useSetErrorTracking } from "@/hooks/ErrorHooks";
import { useStackActions } from "@/hooks/useStackActions";
import type { Stack } from "@/models/Stack";

interface StackErrorsSectionProps {
  stack: Stack;
}

// Events carry what the app printed, so nothing is fetched until the viewer's stacks:logs answer is in, as for logs.
export const StackErrorsSection = ({ stack }: StackErrorsSectionProps) => {
  const canRead = useAreaAccess(stack.project_id || undefined)?.("stackLogs");
  const [archived, setArchived] = useState(false);
  const { data, isPending, error } = useFetchStackErrors(stack.id, archived, canRead === true);
  const setTracking = useSetErrorTracking(stack.id);
  const answer = useStackActions(stack)("stacks:write");
  const projectId = stack.project_id || undefined;
  const gate = { permission: "stacks:write" as const, projectId, answer, verb: "change this stack's error tracking" };

  if (canRead === undefined) return <LoadingDisplay />;
  if (canRead === false) return <EmptyRow className="px-0">You can't read errors for this stack.</EmptyRow>;
  return (
    <div className="space-y-6">
      <SettingsCard
        id="error-tracking"
        title="Error tracking"
        icon={BugIcon}
        description={
          data?.dsn
            ? "Give this DSN to the app's Sentry SDK. Each new error opens a ticket in the project; repeats raise its count."
            : "Point an app's stock Sentry SDK at this stack to group its exceptions here, each new one opening a ticket."
        }
        aside={
          data && (
            <ActionButton {...gate} variant={data.dsn ? "outline" : "default"} size="sm" disabled={setTracking.isPending} onClick={() => setTracking.mutate(!data.dsn)}>
              {data.dsn ? "Turn off" : "Turn on"}
            </ActionButton>
          )
        }
      >
        {data?.dsn && (
          <div className="space-y-2">
            <CopyValue value={data.dsn} label="DSN" />
            <SettingsHint>Turning it off stops this DSN at once; turning it on again issues a new one.</SettingsHint>
          </div>
        )}
      </SettingsCard>
      <SettingsCard
        id="error-groups"
        title="Errors"
        aside={
          <ToggleGroup type="single" variant="segmented" size="xs" value={archived ? "archived" : "current"} onValueChange={(value) => value && setArchived(value === "archived")} aria-label="Show">
            <ToggleGroupItem value="current">Current</ToggleGroupItem>
            <ToggleGroupItem value="archived">Archived</ToggleGroupItem>
          </ToggleGroup>
        }
        footer={<p className="text-xs text-muted-foreground">Grouped by exception type and top frame. Groups unseen for 30 days are deleted.</p>}
      >
        {isPending && <LoadingDisplay />}
        {error && <ErrorDisplay error={error} title="Couldn't load errors." />}
        {data && data.groups.length === 0 && (
          <EmptyRow flush>{archived ? "No archived errors." : data.dsn ? "No errors yet." : "Turn on error tracking to collect errors."}</EmptyRow>
        )}
        {data && data.groups.length > 0 && (
          <EnterList className={settingsListClass}>
            {data.groups.map((g) => (
              <ErrorGroupRow key={g.id} group={g} projectId={projectId} answer={answer} />
            ))}
          </EnterList>
        )}
        {data?.deploys_hidden && data.groups.length > 0 && <SettingsHint className="pt-3">You can't read this stack's deploys, so no error names one.</SettingsHint>}
        {data && data.total > data.groups.length && (
          <p className="pt-3 text-xs text-muted-foreground">{`Showing the ${data.groups.length} most recent of ${data.total.toLocaleString()}.`}</p>
        )}
      </SettingsCard>
    </div>
  );
};
