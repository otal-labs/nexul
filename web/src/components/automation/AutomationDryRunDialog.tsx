import { useState } from "react";

import { ActionButton } from "@/components/action/ActionButton";
import { AutomationDryRunResult } from "@/components/automation/AutomationDryRunResult";
import { EmptyRow } from "@/components/EmptyRow";
import { ErrorDisplay } from "@/components/ErrorDisplay";
import { Button } from "@/components/ui/button";
import { Dialog, DialogBody, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DialogTrigger } from "@/components/ui/dialog";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { useDryRunAutomation, useFetchDryRunEvents } from "@/hooks/AutomationDryRunHooks";
import { useFetchAutomationVersionDiff } from "@/hooks/AutomationVersionHooks";
import { dryRunEventLabel, type AutomationDryRunEvents } from "@/models/AutomationDryRun";

interface Choice {
  value: string;
  label: string;
  request: { event_id: string } | { topic: string };
}

// Past events newest first, then a sample of each topic the version names.
const choicesOf = (data: AutomationDryRunEvents | undefined): Choice[] => [
  ...(data?.events ?? []).flatMap((event) => (event.id ? [{ value: event.id, label: dryRunEventLabel(event), request: { event_id: event.id } }] : [])),
  ...(data?.topics ?? []).map((topic) => ({ value: topic, label: `Sample ${topic}`, request: { topic } })),
];

const DryRunPanel = ({ automationId }: { automationId: string }) => {
  const { data: diff, error: versionsError } = useFetchAutomationVersionDiff(automationId);
  const versions = [diff?.active, diff?.pending].filter((v) => v != null);
  const [pickedVersion, setPickedVersion] = useState<string>();
  const version = versions.find((v) => v.id === pickedVersion) ?? versions[0];
  const events = useFetchDryRunEvents(automationId, version?.id);
  const choices = choicesOf(events.data);
  const [pickedEvent, setPickedEvent] = useState<string>();
  const choice = choices.find((c) => c.value === pickedEvent) ?? choices[0];
  const dryRun = useDryRunAutomation(automationId);
  const error = versionsError ?? events.error;

  return (
    <>
      <DialogBody className="scroll-edge space-y-4">
        {error && <ErrorDisplay error={error} />}
        {diff && !version && <EmptyRow flush>No code was pushed to this automation yet.</EmptyRow>}
        {version && (
          <div className="grid gap-4 sm:grid-cols-[9rem_minmax(0,1fr)]">
            <div className="space-y-1.5">
              <span id="dry-run-version" className="text-sm font-medium">
                Version
              </span>
              <Select value={version.id} onValueChange={setPickedVersion} disabled={dryRun.isPending}>
                <SelectTrigger aria-labelledby="dry-run-version">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {versions.map((v) => (
                    <SelectItem key={v.id} value={v.id}>
                      #{v.sequence} {v.status}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
            <div className="min-w-0 space-y-1.5">
              <span id="dry-run-event" className="text-sm font-medium">
                Event
              </span>
              <Select value={choice?.value ?? ""} onValueChange={setPickedEvent} disabled={dryRun.isPending || !choice}>
                <SelectTrigger aria-labelledby="dry-run-event" className="[&>span]:truncate">
                  <SelectValue placeholder={events.isPending ? "Loading" : "This version hears no event"} />
                </SelectTrigger>
                <SelectContent className="max-w-[min(36rem,calc(100vw-2rem))]">
                  {choices.map((c) => (
                    <SelectItem key={c.value} value={c.value}>
                      {c.label}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          </div>
        )}
        {choice && "topic" in choice.request && (
          <p className="text-xs text-pretty text-muted-foreground">A sample's ids name nothing here, so reading its records gets a 404. A past event reads real ones.</p>
        )}
        <p className="text-xs text-pretty text-muted-foreground">
          Not a full lock. It stops and lists Nexul calls, web requests and the usual ways to open a connection or start a program. Code that finds another
          way out is not stopped, and could use the automations' own sign-in on that computer.
        </p>
        {dryRun.data && <AutomationDryRunResult run={dryRun.data} />}
      </DialogBody>
      <DialogFooter>
        <Button type="button" disabled={!version || !choice} loading={dryRun.isPending} onClick={() => choice && dryRun.mutate({ version_id: version?.id ?? "", ...choice.request })}>
          {dryRun.data ? "Run again" : "Run"}
        </Button>
      </DialogFooter>
    </>
  );
};

// Runs a version of the automation on a past event or a sample, with what it would write listed and not written.
export const AutomationDryRunDialog = ({ automationId }: { automationId: string }) => (
  <Dialog>
    <DialogTrigger asChild>
      <ActionButton permission="automations:write" verb="dry run automations" type="button" variant="outline" size="sm">
        Dry run
      </ActionButton>
    </DialogTrigger>
    <DialogContent className="sm:max-w-2xl">
      <DialogHeader>
        <DialogTitle>Dry run</DialogTitle>
        <DialogDescription>Reads are real. Writes are listed, not made. Secrets are masked.</DialogDescription>
      </DialogHeader>
      <DryRunPanel automationId={automationId} />
    </DialogContent>
  </Dialog>
);
